package stream

import (
	"database/sql"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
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
	"github.com/go-chi/chi/v5"
)

type Handler struct {
	db      *sql.DB
	aniskip *aniskip.AniSkipClient

	mu         sync.Mutex
	transcodes map[string]*transcode // transcodes in use by type-id-a<audio>
	probes     probeCache
	warmups    chan struct{} // a slot per warm-up running, up to maxWarmups
}

func NewHandler(db *sql.DB) *Handler {
	return &Handler{db: db, aniskip: aniskip.NewAniSkipClient(), transcodes: map[string]*transcode{},
		warmups: make(chan struct{}, maxWarmups)}
}

// one transcode folder per media, audio track and burned in subtitle, e.g. a2 or a2-b5
var variantRe = regexp.MustCompile(`^a(-1|\d+)(-b\d+)?$`)

// warm-ups (PrepareMedia) waiting for their first segment at once, across all titles. Consumer
// NVIDIA cards only run a few encodes together, browsing shouldn't use them all
const maxWarmups = 2

// the longest a video's URLs are signed for, however long the video
const maxNativeTokenTTL = 8 * time.Hour

// what prepareStream set up for a play
type preparedStream struct {
	tc      *transcode
	variant string
	streams []probeStream
	prefs   languagePreferences
	start   float64
}

/*
Function:	StreamMedia
Purpose:	Start (or reuse) the transcode of an episode or movie and return signed playlist and
subtitle URLs once enough of it exists to play from the optional ?start= position,
where ffmpeg starts when those segments don't exist yet.
?audio= picks an audio stream, otherwise the user's preferred language is used.
?burn= picks the subtitle burned into the video, -1 for none; without it the one the
user's preferences pick is burned in. ?native=1 signs the URLs for the whole length of the
video, for players that can't remint them (Safari's own HLS player, AirPlay)
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) StreamMedia(w http.ResponseWriter, r *http.Request) {
	p, ok := h.prepareStream(w, r)
	if !ok {
		return
	}

	if err := waitUntilReady(p.tc, p.start); err != nil {
		logger.Error("transcode %s not ready: %v", p.tc.dir, err)
		utils.Error(w, http.StatusInternalServerError, "transcode failed to start")
		return
	}

	ttl := auth.MediaTokenTTL
	if r.URL.Query().Get("native") == "1" {
		ttl = nativeTokenTTL(p.tc.manifest.Duration)
	}
	writeStreamURLs(w, r, chi.URLParam(r, "type"), chi.URLParam(r, "id"), p.variant, p.tc.manifest,
		audioTracks(p.streams), p.prefs, ttl)
}

/*
Function:	PrepareMedia
Purpose:	start transcoding an episode or movie from ?start= before it's played (its details
page is open, or it's up next), with the same tracks a play would pick, so pressing play
finds the first segments and subtitles ready. Responds 202 straight away; a run nobody
plays is stopped by the idle reaper
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) PrepareMedia(w http.ResponseWriter, r *http.Request) {
	p, ok := h.prepareStream(w, r)
	if !ok {
		return
	}

	select {
	case h.warmups <- struct{}{}:
		go func() {
			defer func() { <-h.warmups }()
			if err := waitUntilReady(p.tc, p.start); err != nil {
				logger.Warn("warming up %s: %v", p.tc.dir, err)
			}
		}()
	default:
		// enough warm-ups are running, this one would only compete with them
	}
	w.WriteHeader(http.StatusAccepted)
}

/*
Function:	prepareStream
Purpose:	everything a play of an episode or movie needs before waiting for ffmpeg: the file,
its tracks, the audio and burned in subtitle to use (from ?audio=, ?burn= or the user's
preferences) and the transcode for them. Responds with the error when it returns false
Params:
  - w: http response writer, for errors
  - r: the stream or prepare request
*/
func (h *Handler) prepareStream(w http.ResponseWriter, r *http.Request) (preparedStream, bool) {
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

	manifest := buildManifest(filePath, probe, audioIndex, -1)
	if requested := r.URL.Query().Get("burn"); requested != "" {
		idx, err := strconv.Atoi(requested)
		if _, found := findSubtitle(manifest.Subtitles, idx); err != nil || (idx != -1 && !found) {
			utils.Error(w, http.StatusBadRequest, "invalid subtitle track")
			return preparedStream{}, false
		}
		manifest.BurnIndex = idx
	} else {
		manifest.BurnIndex = defaultSubtitle(manifest.Subtitles, manifest.AudioLanguage, prefs.Subtitle)
	}

	variant := "a" + strconv.Itoa(audioIndex)
	if manifest.BurnIndex >= 0 {
		variant += "-b" + strconv.Itoa(manifest.BurnIndex)
	}
	key := mediaType + "-" + mediaID + "-" + variant
	tempDir := filepath.Join(os.Getenv("MEDIA_ROOT"), "temp", key)

	tc, err := h.getTranscode(key, tempDir, manifest)
	if utils.InternalError(w, err) {
		return preparedStream{}, false
	}
	return preparedStream{tc: tc, variant: variant, streams: streams, prefs: prefs, start: start}, true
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
		if err := tc.waitForSegment(seg, deadline); err != nil && seg == first {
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
Purpose:	respond with the playlist URL, the audio tracks to choose from, and the subtitle
tracks, all signed with a media token for this episode/movie
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
  - mediaType: episode or movie
  - mediaID: the id of the episode or movie
  - variant: the transcode folder suffix for the chosen audio and subtitle, e.g. a2-b5
  - manifest: what the transcode contains
  - audio: every audio track in the file
  - prefs: the user's language preferences, used to pick the default subtitle
  - ttl: how long the URLs stay signed for, auth.MediaTokenTTL unless the player can't remint
*/
func writeStreamURLs(w http.ResponseWriter, r *http.Request, mediaType, mediaID, variant string,
	manifest streamManifest, audio []audioTrack, prefs languagePreferences, ttl time.Duration) {
	token, err := auth.GenerateLongMediaToken(auth.GetUser(r).UserID, auth.MediaScope{MediaType: mediaType, MediaID: mediaID}, ttl)
	if utils.InternalError(w, err) {
		return
	}
	query := "?" + auth.MediaTokenParam + "=" + url.QueryEscape(token)
	base := "/stream/segments/" + mediaType + "/" + mediaID + "/" + variant

	resp := streamResponse{
		Playlist:  base + "/" + playlistFile + query,
		Audio:     []audioResponse{},
		Subtitles: []subtitleResponse{},
		Burned:    manifest.BurnIndex,
	}
	for _, a := range audio {
		resp.Audio = append(resp.Audio, audioResponse{
			Index:    a.Index,
			Language: a.Language,
			Label:    a.Label,
			Selected: a.Index == manifest.AudioIndex,
		})
	}

	defaultIndex := defaultSubtitle(manifest.Subtitles, manifest.AudioLanguage, prefs.Subtitle)
	for _, s := range manifest.Subtitles {
		resp.Subtitles = append(resp.Subtitles, subtitleResponse{
			Index:    s.Index,
			Language: s.Language,
			Label:    s.Label,
			Default:  s.Index == defaultIndex,
		})
	}

	utils.JSON(w, resp)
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
		(filepath.Ext(file) == ".m3u8" && file != playlistFile) {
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

	// signed with the token it was requested with
	if filepath.Ext(file) == ".m3u8" {
		// one line per play, showing which device and player asked (an AirPlay TV fetches the
		// playlist itself, from its own address)
		logger.Info("playlist %s-%s-%s requested by %s (%s)", mediaType, mediaID, variant,
			r.Header.Get("X-Real-IP"), r.UserAgent())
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
		w.Write([]byte(signPlaylist(string(content), r.URL.Query().Get(auth.MediaTokenParam))))
		return
	}

	// the playlist lists every segment, so the player can ask for one ffmpeg hasn't written
	key := mediaType + "-" + mediaID + "-" + variant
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
		if err := tc.waitForSegment(seg, time.Now().Add(segmentTimeout)); err != nil {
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
