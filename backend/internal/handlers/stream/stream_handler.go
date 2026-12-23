package stream

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/aniskip"
	"github.com/Mantie7553/MediaHub/backend/internal/covers"
	"github.com/Mantie7553/MediaHub/backend/internal/musicfiles"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/auth"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/cache"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
	"github.com/Mantie7553/MediaHub/backend/internal/subcache"
	"github.com/go-chi/chi/v5"
)

type Handler struct {
	db      *sql.DB
	aniskip *aniskip.AniSkipClient
	subs    *subcache.Cache

	mu         sync.Mutex
	transcodes map[string]*transcode // transcodes in use by type-id-variant
	probes     probeCache
	warmups    chan struct{} // a slot per warm-up running, up to maxWarmups
}

func NewHandler(db *sql.DB) *Handler {
	return &Handler{db: db, aniskip: aniskip.NewAniSkipClient(), transcodes: map[string]*transcode{},
		warmups: make(chan struct{}, maxWarmups)}
}

// UseSubtitleCache sets where text subtitles are extracted to, so burning one in doesn't read the
// whole video first. Without one they're read from the video
func (h *Handler) UseSubtitleCache(c *subcache.Cache) { h.subs = c }

// one transcode folder per media and picture (v, or v-b5 with a subtitle burned in) or audio
// track (a2). The picture and the chosen audio play together as HLS renditions
var variantRe = regexp.MustCompile(`^(v(-b\d+)?|a\d+)$`)

// warm-ups (PrepareMedia) waiting for their first segment at once, across all titles. Consumer
// NVIDIA cards only run a few encodes together, browsing shouldn't use them all
const maxWarmups = 2

// the longest a video's URLs are signed for, however long the video
const maxNativeTokenTTL = 8 * time.Hour

const (
	// the master playlist: the picture with every audio track as a rendition
	masterFile = "master.m3u8"
	// how long a play waits for its subtitle to be extracted before starting without it. An
	// episode's take seconds; a big movie's minutes, so it plays and the subtitle comes later
	subtitleWait = 20 * time.Second
	// before trying a failed transcode again, runs nobody has used in this long are stopped
	idleBeforeRetry = 20 * time.Second
)

// what a failed play tells the player
var (
	errBusy = errors.New("the server is busy transcoding other videos, try again in a moment")
	errSlow = errors.New("the video took too long to start transcoding, try again in a moment")
)

// what prepareStream set up for a play
type preparedStream struct {
	video         *transcode
	audio         *transcode // nil when the file has no audio
	videoVariant  string
	audioIndex    int
	audioLanguage string
	burned        int // the subtitle burned into the picture, -1 for none
	pendingSub    int // a subtitle still being extracted, burned in once it is; -1 for none
	streams       []probeStream
	prefs         languagePreferences
	start         float64
}

/*
Function:	StreamMedia
Purpose:	Start (or reuse) the transcodes of an episode or movie, its picture and its audio
tracks, and return signed playlist and subtitle URLs once enough of them exists to play from the
optional ?start= position, where ffmpeg starts when those segments don't exist yet.
?audio= picks the audio track played first, otherwise the user's preferred language is used;
the others are renditions the player can change to without asking again.
?burn= picks the subtitle burned into the video, -1 for none; without it the one the user's
preferences pick is burned in. A text subtitle that's still being extracted from the file is
left out and reported as subtitle_pending. ?replaces= is the picture the player is leaving (a
subtitle change), whose encoding stops. ?native=1 signs the URLs for the whole length of the
video, for players that can't remint them (Safari's own HLS player, AirPlay)
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) StreamMedia(w http.ResponseWriter, r *http.Request) {
	p, ok := h.prepareStream(w, r, subtitleWait)
	if !ok {
		return
	}
	// the encoder only runs a few encodes at once, the one being left shouldn't hold one
	h.stopReplaced(r, p.videoVariant)

	err := p.waitUntilReady()
	if err != nil && !errors.Is(err, errTimedOut) {
		// ffmpeg failed, most likely as the encoder had no room: make some and try once more
		logger.Warn("transcode %s failed to start, trying again: %v", p.video.dir, err)
		h.stopIdleRuns(idleBeforeRetry)
		if p, ok = h.prepareStream(w, r, 0); !ok {
			return
		}
		err = p.waitUntilReady()
	}
	if err != nil {
		// as JSON, so the player can tell the reason from a proxy's error page
		logger.Error("transcode %s not ready: %v", p.video.dir, err)
		if errors.Is(err, errTimedOut) {
			utils.JSON(w, map[string]string{"error": errSlow.Error()}, http.StatusGatewayTimeout)
		} else {
			utils.JSON(w, map[string]string{"error": errBusy.Error()}, http.StatusServiceUnavailable)
		}
		return
	}

	ttl := auth.MediaTokenTTL
	if r.URL.Query().Get("native") == "1" {
		ttl = nativeTokenTTL(p.video.manifest.Duration)
	}
	writeStreamURLs(w, r, chi.URLParam(r, "type"), chi.URLParam(r, "id"), p, ttl)
}

/*
Function:	PrepareMedia
Purpose:	start transcoding an episode or movie from ?start= before it's played (its details
page is open, or it's up next), with the same tracks a play would pick, so pressing play
finds the first segments and subtitles ready. A text subtitle starts being extracted. Responds
202 straight away; a run nobody plays is stopped by the idle reaper
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) PrepareMedia(w http.ResponseWriter, r *http.Request) {
	p, ok := h.prepareStream(w, r, 0)
	if !ok {
		return
	}
	// any text subtitle, so changing to one later doesn't wait on it either
	if h.subs != nil && slices.ContainsFunc(p.video.manifest.Subtitles, func(s subtitleTrack) bool { return !s.Image }) {
		h.subs.Start(p.video.manifest.Source)
	}

	select {
	case h.warmups <- struct{}{}:
		go func() {
			defer func() { <-h.warmups }()
			if err := p.waitUntilReady(); err != nil {
				logger.Warn("warming up %s: %v", p.video.dir, err)
			}
		}()
	default:
		// enough warm-ups are running, this one would only compete with them
	}
	w.WriteHeader(http.StatusAccepted)
}

/*
Function:	SubtitleStatus
Purpose:	whether an episode's or movie's text subtitles have been extracted, so the player
knows when to burn in the one it's waiting for (subtitle_pending)
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) SubtitleStatus(w http.ResponseWriter, r *http.Request) {
	mediaID, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	filePath, ok := h.videoFile(w, chi.URLParam(r, "type"), mediaID)
	if !ok {
		return
	}
	utils.JSON(w, map[string]bool{"ready": h.subs == nil || h.subs.Ready(filePath)})
}

/*
Function:	prepareStream
Purpose:	everything a play of an episode or movie needs before waiting for ffmpeg: the file,
its tracks, the audio and burned in subtitle to use (from ?audio=, ?burn= or the user's
preferences), and the transcodes: the picture, and one per audio track (each just a playlist
until it's played). Responds with the error when it returns false
Params:
  - w: http response writer, for errors
  - r: the stream or prepare request
  - wait: how long to wait for a text subtitle to be extracted, 0 to only start extracting it
*/
func (h *Handler) prepareStream(w http.ResponseWriter, r *http.Request, wait time.Duration) (preparedStream, bool) {
	mediaType := chi.URLParam(r, "type")
	mediaID, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return preparedStream{}, false
	}
	filePath, ok := h.videoFile(w, mediaType, mediaID)
	if !ok {
		return preparedStream{}, false
	}

	start, _ := strconv.ParseFloat(r.URL.Query().Get("start"), 64)
	if start < 0 {
		start = 0
	}

	probe, err := h.probes.get(filePath)
	if utils.InternalError(w, err) {
		return preparedStream{}, false
	}
	streams := probe.Streams
	prefs := h.languagePreferences(auth.GetUser(r).UserID)

	audioIndex := -1
	if requested := r.URL.Query().Get("audio"); requested != "" {
		idx, err := strconv.Atoi(requested)
		if err != nil || !hasAudioStream(streams, idx) {
			utils.Error(w, http.StatusBadRequest, "invalid audio track")
			return preparedStream{}, false
		}
		audioIndex = idx
	} else if audio := selectAudio(streams, prefs.Audio); audio != nil {
		audioIndex = audio.Index
	}

	full := buildManifest(filePath, probe, audioIndex, -1)
	burnIndex := defaultSubtitle(full.Subtitles, full.AudioLanguage, prefs.Subtitle)
	if requested := r.URL.Query().Get("burn"); requested != "" {
		idx, err := strconv.Atoi(requested)
		if _, found := findSubtitle(full.Subtitles, idx); err != nil || (idx != -1 && !found) {
			utils.Error(w, http.StatusBadRequest, "invalid subtitle track")
			return preparedStream{}, false
		}
		burnIndex = idx
	}

	video := full
	video.Kind, video.AudioIndex, video.BurnIndex = kindVideo, -1, burnIndex
	video.Audio = audioTracks(streams)
	pending := h.useExtractedSubtitle(&video, wait)

	videoVariant := "v"
	if video.BurnIndex >= 0 {
		videoVariant += "-b" + strconv.Itoa(video.BurnIndex)
	}
	prefix := mediaType + "-" + mediaID + "-"
	root := filepath.Join(os.Getenv("MEDIA_ROOT"), "temp")
	videoTC, err := h.getTranscode(prefix+videoVariant, filepath.Join(root, prefix+videoVariant), video)
	if utils.InternalError(w, err) {
		return preparedStream{}, false
	}

	// every track's folder, so the player finds the one it changes to
	var audioTC *transcode
	for _, track := range video.Audio {
		variant := "a" + strconv.Itoa(track.Index)
		manifest := streamManifest{Kind: kindAudio, Source: filePath, Duration: probe.Duration,
			AudioIndex: track.Index, AudioLanguage: track.Language, BurnIndex: -1}
		tc, err := h.getTranscode(prefix+variant, filepath.Join(root, prefix+variant), manifest)
		if utils.InternalError(w, err) {
			return preparedStream{}, false
		}
		if track.Index == audioIndex {
			audioTC = tc
		}
	}

	return preparedStream{
		video: videoTC, audio: audioTC, videoVariant: videoVariant,
		audioIndex: audioIndex, audioLanguage: full.AudioLanguage,
		burned: video.BurnIndex, pendingSub: pending,
		streams: streams, prefs: prefs, start: start,
	}, true
}

/*
Function:	useExtractedSubtitle
Purpose:	point a picture's manifest at its text subtitle extracted from the file, so ffmpeg
doesn't read the whole video for it. While it's still being extracted (after waiting up to
wait) the subtitle is left out and returned, to be burned in once it's ready. A subtitle the
extraction couldn't get is read from the video as before
Params:
  - video: the picture's manifest, changed in place
  - wait: how long to wait for the extraction, 0 to only start it

Returns:	the subtitle left out for now, -1 for none
*/
func (h *Handler) useExtractedSubtitle(video *streamManifest, wait time.Duration) int {
	track, ok := findSubtitle(video.Subtitles, video.BurnIndex)
	if !ok || track.Image || h.subs == nil {
		return -1
	}
	if !h.subs.Ready(video.Source) {
		if wait > 0 {
			h.subs.Wait(video.Source, wait)
		} else {
			h.subs.Start(video.Source)
		}
	}
	if file, fonts, ok := h.subs.Lookup(video.Source, track.SubIndex); ok {
		video.BurnFile, video.FontsDir = file, fonts
		return -1
	}
	if h.subs.Ready(video.Source) {
		return -1
	}
	pending := video.BurnIndex
	video.BurnIndex = -1
	return pending
}

/*
Function:	waitUntilReady
Purpose:	wait for the picture and the chosen audio track to reach the start position
*/
func (p preparedStream) waitUntilReady() error {
	errs := make(chan error, 2)
	waiting := 1
	go func() { errs <- waitUntilReady(p.video, p.start) }()
	if p.audio != nil {
		waiting++
		go func() { errs <- waitUntilReady(p.audio, p.start) }()
	}
	var first error
	for range waiting {
		if err := <-errs; err != nil && first == nil {
			first = err
		}
	}
	return first
}

/*
Function:	stopReplaced
Purpose:	stop encoding the picture a player is leaving for another (?replaces=, after a
subtitle change). Anyone else watching it gets it started again where they are
Params:
  - r: the stream request
  - current: the picture it changes to
*/
func (h *Handler) stopReplaced(r *http.Request, current string) {
	old := r.URL.Query().Get("replaces")
	if old == "" || old == current || !variantRe.MatchString(old) || !strings.HasPrefix(old, "v") {
		return
	}
	key := chi.URLParam(r, "type") + "-" + chi.URLParam(r, "id") + "-" + old
	h.mu.Lock()
	tc := h.transcodes[key]
	h.mu.Unlock()
	if tc != nil {
		tc.stop()
	}
}

/*
Function:	stopIdleRuns
Purpose:	stop every ffmpeg run no viewer has used in idle, across all transcodes, to make room
on the encoder
Params:
  - idle: how long unused counts as idle
*/
func (h *Handler) stopIdleRuns(idle time.Duration) {
	h.mu.Lock()
	tcs := make([]*transcode, 0, len(h.transcodes))
	for _, tc := range h.transcodes {
		tcs = append(tcs, tc)
	}
	h.mu.Unlock()
	now := time.Now()
	for _, tc := range tcs {
		tc.stopIdle(now, idle)
	}
}

/*
Function:	videoFile
Purpose:	the file of an episode or movie, responding with an error when there isn't one
Params:
  - w: http response writer, for the error
  - mediaType: episode or movie
  - mediaID: the id of the episode or movie
*/
func (h *Handler) videoFile(w http.ResponseWriter, mediaType, mediaID string) (string, bool) {
	var filePath string
	var err error
	switch mediaType {
	case "episode":
		err = h.db.QueryRow(
			`SELECT file_path FROM episodes WHERE id = $1`,
			mediaID,
		).Scan(&filePath)
	case "movie":
		err = h.db.QueryRow(
			`SELECT file_path FROM movie_metadata WHERE media_item_id = $1`,
			mediaID,
		).Scan(&filePath)
	default:
		utils.Error(w, http.StatusBadRequest, "invalid media type")
		return "", false
	}

	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, mediaType+" not found")
		return "", false
	}
	if utils.InternalError(w, err) {
		return "", false
	}
	return filePath, true
}

/*
Function:	waitUntilReady
Purpose:	wait for the segment at the start position and a few after it, so playback doesn't
stall straight away. Only the first is required, a slow machine gets what exists
Params:
  - tc: the transcode
  - start: the position (seconds) the player will start from
*/
func waitUntilReady(tc *transcode, start float64) error {
	count := segmentCount(tc.manifest.Duration)
	first := min(max(int(start/segmentSecs), 0), count-1)
	deadline := time.Now().Add(readyTimeout)
	for seg := first; seg < min(first+readySegments, count); seg++ {
		if err := tc.waitForSegment(context.Background(), seg, deadline); err != nil && seg == first {
			return err
		} else if err != nil {
			break
		}
	}
	return nil
}

/*
Function:	languagePreferences
Purpose:	the user's preferred audio and subtitle languages, falling back to Japanese/English
Params:
  - userID: the current user
*/
func (h *Handler) languagePreferences(userID string) languagePreferences {
	prefs := languagePreferences{Audio: defaultAudioLanguage, Subtitle: defaultSubtitleLanguage}
	if err := h.db.QueryRow(
		`SELECT preferred_audio_language, preferred_subtitle_language FROM users WHERE id = $1`,
		userID,
	).Scan(&prefs.Audio, &prefs.Subtitle); err != nil {
		logger.Warn("could not load language preferences for %s: %v", userID, err)
	}
	return prefs
}

/*
Function:	hasAudioStream
Purpose:	whether index is an audio stream in the file
Params:
  - streams: the file's streams from ffprobe
  - index: the requested stream index
*/
func hasAudioStream(streams []probeStream, index int) bool {
	for _, s := range streams {
		if s.Index == index && s.CodecType == "audio" {
			return true
		}
	}
	return false
}

/*
Function:	writeStreamURLs
Purpose:	respond with the master playlist URL, the audio tracks to choose from, and the
subtitle tracks, all signed with a media token for this episode/movie
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
  - mediaType: episode or movie
  - mediaID: the id of the episode or movie
  - p: the play
  - ttl: how long the URLs stay signed for, auth.MediaTokenTTL unless the player can't remint
*/
func writeStreamURLs(w http.ResponseWriter, r *http.Request, mediaType, mediaID string, p preparedStream, ttl time.Duration) {
	token, err := auth.GenerateLongMediaToken(auth.GetUser(r).UserID, auth.MediaScope{MediaType: mediaType, MediaID: mediaID}, ttl)
	if utils.InternalError(w, err) {
		return
	}
	query := "?" + auth.MediaTokenParam + "=" + url.QueryEscape(token)
	base := "/stream/segments/" + mediaType + "/" + mediaID + "/" + p.videoVariant

	resp := streamResponse{
		Playlist:        base + "/" + masterFile + query + "&audio=" + strconv.Itoa(p.audioIndex),
		Audio:           []audioResponse{},
		Subtitles:       []subtitleResponse{},
		Burned:          p.burned,
		Variant:         p.videoVariant,
		SubtitlePending: p.pendingSub,
	}
	audio := audioTracks(p.streams)
	names := renditionNames(audio)
	for i, a := range audio {
		resp.Audio = append(resp.Audio, audioResponse{
			Index:    a.Index,
			Language: a.Language,
			Label:    a.Label,
			Name:     names[i],
			Selected: a.Index == p.audioIndex,
		})
	}

	subtitles := subtitleTracks(p.streams)
	defaultIndex := defaultSubtitle(subtitles, p.audioLanguage, p.prefs.Subtitle)
	for _, s := range subtitles {
		resp.Subtitles = append(resp.Subtitles, subtitleResponse{
			Index:    s.Index,
			Language: s.Language,
			Label:    s.Label,
			Default:  s.Index == defaultIndex,
		})
	}

	utils.JSON(w, resp)
}

// HLS language codes are letters and dashes; anything else is left off a rendition
var languageRe = regexp.MustCompile(`^[A-Za-z]{2,8}(-[A-Za-z0-9]{1,8})*$`)

/*
Function:	renditionNames
Purpose:	the name of each audio track in the master playlist, all different. Safari lists the
tracks in no fixed order, so the frontend finds one by this name
Params:
  - tracks: the file's audio tracks
*/
func renditionNames(tracks []audioTrack) []string {
	names := make([]string, len(tracks))
	seen := map[string]int{}
	for i, a := range tracks {
		name := strings.ReplaceAll(a.Label, `"`, "'")
		if name == "" {
			name = "Track " + strconv.Itoa(a.Index)
		}
		if seen[name]++; seen[name] > 1 {
			name += fmt.Sprintf(" (%d)", seen[name])
		}
		names[i] = name
	}
	return names
}

/*
Function:	masterPlaylist
Purpose:	the playlist a player opens: the picture, with each audio track as a rendition it can
change to without a new transcode of the picture. Every URL carries the token
Params:
  - manifest: the picture's manifest, with the audio tracks
  - defaultAudio: the track to start with, the first when it isn't one of them
  - query: ?<token param>=<token>, added to each URL
*/
func masterPlaylist(manifest streamManifest, defaultAudio int, query string) string {
	var b strings.Builder
	b.WriteString("#EXTM3U\n#EXT-X-VERSION:3\n")

	group := ""
	if len(manifest.Audio) > 0 {
		group = `,AUDIO="audio"`
		if !slices.ContainsFunc(manifest.Audio, func(a audioTrack) bool { return a.Index == defaultAudio }) {
			defaultAudio = manifest.Audio[0].Index
		}
		names := renditionNames(manifest.Audio)
		for i, a := range manifest.Audio {
			attrs := fmt.Sprintf(`TYPE=AUDIO,GROUP-ID="audio",NAME="%s"`, names[i])
			if a.Language != "und" && languageRe.MatchString(a.Language) {
				attrs += fmt.Sprintf(`,LANGUAGE="%s"`, a.Language)
			}
			// only the chosen one is for players to pick by themselves. Safari still picks by the
			// device's language, so the frontend turns the chosen one on there
			if a.Index == defaultAudio {
				attrs += ",DEFAULT=YES,AUTOSELECT=YES"
			} else {
				attrs += ",DEFAULT=NO,AUTOSELECT=NO"
			}
			attrs += fmt.Sprintf(`,URI="../a%d/%s%s"`, a.Index, playlistFile, query)
			b.WriteString("#EXT-X-MEDIA:" + attrs + "\n")
		}
	}

	codecs := "avc1.64002a"
	if group != "" {
		codecs += ",mp4a.40.2"
	}
	resolution := ""
	if w, h := outputSize(manifest.Width, manifest.Height); w > 0 {
		resolution = fmt.Sprintf(",RESOLUTION=%dx%d", w, h)
	}
	// the most the encoder sends (maxrate) and the audio
	fmt.Fprintf(&b, "#EXT-X-STREAM-INF:BANDWIDTH=8400000,CODECS=\"%s\"%s%s\n", codecs, resolution, group)
	b.WriteString(playlistFile + query + "\n")
	return b.String()
}

/*
Function:	nativeTokenTTL
Purpose:	how long to sign a video's URLs for a player that can't remint them: long enough to
watch all of it with an hour of pauses to spare, never shorter than usual and at most 8h
Params:
  - duration: the video's length in seconds
*/
func nativeTokenTTL(duration float64) time.Duration {
	// tokens are issued on the hour, so one lasts at least ttl-1h
	ttl := time.Duration(duration*float64(time.Second)) + 2*time.Hour
	return min(max(ttl, auth.MediaTokenTTL), maxNativeTokenTTL)
}

/*
Function:	SignTrackURL
Purpose:	return the stream URL for a music track signed with a media token
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) SignTrackURL(w http.ResponseWriter, r *http.Request) {
	id, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}

	var filePath sql.NullString
	err := h.db.QueryRow(
		`SELECT file_path FROM music_metadata WHERE media_item_id = $1`,
		id,
	).Scan(&filePath)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !filePath.Valid) {
		utils.Error(w, http.StatusNotFound, "track not found")
		return
	}
	if utils.InternalError(w, err) {
		return
	}
	// a URL is signed just before it's played (or ahead, for the next track in the queue):
	// start copying the file off the NAS now
	cache.Disk().Local(filePath.String)

	token, err := auth.GenerateMediaToken(auth.GetUser(r).UserID, auth.MediaScope{MediaType: "music", MediaID: id})
	if utils.InternalError(w, err) {
		return
	}
	coverToken, err := auth.GenerateCoverToken(auth.GetUser(r).UserID, auth.MediaScope{MediaType: auth.ScopeMusicCover, MediaID: id})
	if utils.InternalError(w, err) {
		return
	}

	utils.JSON(w, map[string]string{
		"url":   "/stream/music/" + id + "?" + auth.MediaTokenParam + "=" + url.QueryEscape(token),
		"cover": "/stream/music/" + id + "/cover?" + auth.MediaTokenParam + "=" + url.QueryEscape(coverToken),
	})
}

/*
Function:	signPlaylist
Purpose:	append the media token to every segment URI so HLS.js relative fetches stay authorized
Params:
  - playlist: contents of the m3u8 written by ffmpeg
  - token: the media token the playlist was requested with
*/
func signPlaylist(playlist, token string) string {
	param := auth.MediaTokenParam + "=" + url.QueryEscape(token)
	lines := strings.Split(playlist, "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") {
			continue
		}
		sep := "?"
		if strings.Contains(trimmed, "?") {
			sep = "&"
		}
		lines[i] = trimmed + sep + param
	}
	return strings.Join(lines, "\n")
}

/*
Function: ServeSegment
Purpose: serve the file the frontend will display
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) ServeSegment(w http.ResponseWriter, r *http.Request) {
	mediaType := chi.URLParam(r, "type")
	mediaID := chi.URLParam(r, "id")
	variant := chi.URLParam(r, "variant")
	file := chi.URLParam(r, "file")

	// only the playlist and segments; not stream.json, transcode.log, ffmpeg's own playlist or
	// .tmp files.
	// Types are set here because the system MIME table (Debian's) calls .ts a text file, and the
	// proxy then compresses every segment
	contentTypes := map[string]string{
		".m3u8": "application/vnd.apple.mpegurl",
		".ts":   "video/mp2t",
	}
	contentType, servable := contentTypes[filepath.Ext(file)]
	if (mediaType != "episode" && mediaType != "movie") || !utils.SafeFileName(mediaID) ||
		!variantRe.MatchString(variant) || !utils.SafeFileName(file) || !servable ||
		(filepath.Ext(file) == ".m3u8" && file != playlistFile && file != masterFile) ||
		(file == masterFile && !strings.HasPrefix(variant, "v")) {
		utils.Error(w, http.StatusBadRequest, "invalid segment path")
		return
	}

	mediaRoot := os.Getenv("MEDIA_ROOT")
	tempDir := filepath.Join(mediaRoot, "temp", mediaType+"-"+mediaID+"-"+variant)
	filePath := filepath.Join(tempDir, file)
	if !utils.IsWithin(tempDir, filePath) {
		utils.Error(w, http.StatusBadRequest, "invalid segment path")
		return
	}

	key := mediaType + "-" + mediaID + "-" + variant
	token := r.URL.Query().Get(auth.MediaTokenParam)

	// made from the picture's manifest, with the audio track asked for as the default
	if file == masterFile {
		tc, ok := h.loadTranscode(key, tempDir)
		if !ok {
			utils.Error(w, http.StatusNotFound, "playlist not found")
			return
		}
		audio, err := strconv.Atoi(r.URL.Query().Get("audio"))
		if err != nil {
			audio = -1
		}
		logger.Info("playlist %s requested by %s (%s)", key, r.Header.Get("X-Real-IP"), r.UserAgent())
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte(masterPlaylist(tc.snapshot(), audio, "?"+auth.MediaTokenParam+"="+url.QueryEscape(token))))
		return
	}

	// signed with the token it was requested with
	if filepath.Ext(file) == ".m3u8" {
		content, err := os.ReadFile(filePath)
		if os.IsNotExist(err) {
			utils.Error(w, http.StatusNotFound, "playlist not found")
			return
		}
		if utils.InternalError(w, err) {
			return
		}
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Cache-Control", "no-store")
		w.Write([]byte(signPlaylist(string(content), token)))
		return
	}

	// the playlist lists every segment, so the player can ask for one ffmpeg hasn't written
	if match := segmentNameRe.FindStringSubmatch(file); match != nil && fileExists(filePath) {
		seg, _ := strconv.Atoi(match[1])
		h.touchSegment(key, seg)
	} else if match != nil {
		tc, ok := h.loadTranscode(key, tempDir)
		if !ok {
			utils.Error(w, http.StatusNotFound, "segment not found")
			return
		}
		seg, _ := strconv.Atoi(match[1])
		if err := tc.waitForSegment(r.Context(), seg, time.Now().Add(segmentTimeout)); err != nil {
			logger.Warn("segment %s of %s not ready: %v", file, tempDir, err)
			utils.Error(w, http.StatusNotFound, "segment not ready")
			return
		}
	}

	// ServeFile keeps a Content-Type that is already set
	w.Header().Set("Content-Type", contentType)
	http.ServeFile(w, r, filePath)
}

func (h *Handler) ServeTrack(w http.ResponseWriter, r *http.Request) {
	id, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}

	var filePath string
	err := h.db.QueryRow(
		`SELECT file_path FROM music_metadata WHERE media_item_id = $1`,
		id,
	).Scan(&filePath)
	if err != nil {
		utils.Error(w, http.StatusNotFound, "track not found")
		return
	}

	w.Header().Set("Content-Type", "audio/mpeg")
	// the player reuses a track's signed URL, so playing it again comes from the browser
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeFile(w, r, cache.Disk().Local(filePath))
}

func (h *Handler) ServeCover(w http.ResponseWriter, r *http.Request) {
	id, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}

	var filePath string
	err := h.db.QueryRow(
		`SELECT file_path FROM music_metadata WHERE media_item_id = $1`,
		id,
	).Scan(&filePath)
	if err != nil {
		utils.Error(w, http.StatusNotFound, "track not found")
		return
	}

	covers.Serve(w, r, musicfiles.CoverPath(filePath))
}
