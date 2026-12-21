package stream

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
)

const (
	manifestFile = "stream.json"
	playlistFile = "playlist.m3u8"
	logFile      = "transcode.log"

	segmentSecs = 4
	// segments from the start position that must exist before the player is pointed at it. The
	// player's requests for the ones after wait for ffmpeg, so this is just the first
	readySegments = 1
	readyTimeout  = 90 * time.Second
	// how long a segment request waits for ffmpeg, under the player's 40s first-byte timeout
	segmentTimeout = 30 * time.Second
	readyPoll      = 200 * time.Millisecond
	// a request this many segments past what a run has written starts a new run there instead of waiting
	restartAheadSegments = 6
	// ffmpeg runs one transcode may have at once, for viewers far apart in the same video.
	// Consumer NVIDIA cards limit how many encodes run at the same time
	maxRunsPerTranscode = 3
	// a run no viewer has asked for segments from in this long is stopped
	runIdleTimeout = 2 * time.Minute
	// how often idle and caught up runs are looked for while no segment is requested
	reapInterval = 15 * time.Second
	// a run this many segments ahead of the furthest one its viewers asked for is paused, and
	// goes on once they're within resumeAheadSegments. Without it a run reads the whole source
	// from the NAS as fast as it can: an audio run read a 4K movie end to end, starving the
	// picture's run of the server's Wi-Fi
	pauseAheadSegments  = 45
	resumeAheadSegments = 30
	// segments between the speed lines a run writes to transcode.log
	speedLogSegments = 30
)

var (
	errSegmentMissing = errors.New("segment was not written")
	errTimedOut       = errors.New("timed out waiting for transcode")
)

// a transcode folder for one media and audio track, shared by every request for it. Viewers at
// different places in the video each get an ffmpeg run writing from where they are
type transcode struct {
	dir      string
	manifest streamManifest

	mu      sync.Mutex
	runs    []*ffmpegRun // running runs, and runs that wrote to the end by themselves
	reaping bool         // reapIdle is running
	err     error        // a run failed and the folder was removed, the next play starts over
}

// one ffmpeg process writing segments from start onwards
type ffmpegRun struct {
	cmd      *exec.Cmd
	start    int
	head     int // last segment written without a gap from start
	limit    int // the first segment after start that is on disk or another run writes, segmentCount if none
	lastUsed time.Time
	viewed   int  // the furthest segment a viewer asked for from this run
	paused   bool // stopped with SIGSTOP for being far ahead of its viewers
	stopped  bool // killed, so exiting isn't a failure
	done     chan struct{}

	log      io.Writer // the transcode's log, for speed lines
	markHead int       // head and time the last speed line was measured from
	markTime time.Time
}

/*
Function:	getTranscode
Purpose:	the transcode for a media and audio track, reusing its folder (and the segments in it)
when it was made from the same file, otherwise clearing it and starting a new one.
ffmpeg isn't started here, waitForSegment starts it where it's needed
Params:
  - key: type-id-a<audio> of the media and audio track
  - dir: the transcode folder for this media and audio track
  - manifest: what the transcode should contain
*/
func (h *Handler) getTranscode(key, dir string, manifest streamManifest) (*transcode, error) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if tc, ok := h.transcodes[key]; ok {
		if tc.usable() && sameSource(tc.manifest, manifest) {
			tc.update(manifest)
			return tc, nil
		}
		// the file changed under a running transcode, which must not write into the new folder
		tc.stop()
	}

	tc := &transcode{dir: dir, manifest: manifest}
	if existing, ok := loadManifest(dir); !ok || !sameSource(existing, manifest) {
		// a failed run, a changed file, or a folder from before playlists were written up front
		if err := tc.create(); err != nil {
			return nil, err
		}
	} else {
		tc.manifest = existing
		tc.update(manifest)
	}
	h.transcodes[key] = tc
	return tc, nil
}

/*
Function:	update
Purpose:	take what a new play knows that the transcode's manifest doesn't: a subtitle extracted
since it was made (so new runs stop reading the whole video for it), and the audio tracks.
The segments stay, they're the same picture either way
Params:
  - wanted: the manifest for this play, from the same source and tracks
*/
func (tc *transcode) update(wanted streamManifest) {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	if wanted.BurnFile == tc.manifest.BurnFile && wanted.FontsDir == tc.manifest.FontsDir &&
		len(wanted.Audio) == len(tc.manifest.Audio) && wanted.HDR == tc.manifest.HDR &&
		wanted.PixFmt == tc.manifest.PixFmt {
		return
	}
	tc.manifest.BurnFile, tc.manifest.FontsDir = wanted.BurnFile, wanted.FontsDir
	tc.manifest.PixFmt = wanted.PixFmt
	tc.manifest.Audio, tc.manifest.HDR = wanted.Audio, wanted.HDR
	tc.manifest.Width, tc.manifest.Height = wanted.Width, wanted.Height
	if err := writeJSONAtomic(filepath.Join(tc.dir, manifestFile), tc.manifest); err != nil {
		logger.Warn("updating %s: %v", tc.dir, err)
	}
}

/*
Function:	snapshot
Purpose:	a copy of the manifest, safe to read while runs start
*/
func (tc *transcode) snapshot() streamManifest {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	return tc.manifest
}

/*
Function:	stopIdle
Purpose:	kill the runs no viewer has asked for segments from in idle, to free the encoder
Params:
  - now: the current time
  - idle: how long unused counts as idle
*/
func (tc *transcode) stopIdle(now time.Time, idle time.Duration) {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	for _, run := range tc.runs {
		if run.live() && now.Sub(run.lastUsed) > idle {
			tc.killRun(run)
		}
	}
	tc.prune()
}

/*
Function:	touchSegment
Purpose:	note that a segment on disk was served, so the run writing ahead of that viewer isn't
stopped as idle. Transcodes not in use are left alone
Params:
  - key: type-id-a<audio> of the media and audio track
  - seg: the segment served
*/
func (h *Handler) touchSegment(key string, seg int) {
	h.mu.Lock()
	tc := h.transcodes[key]
	h.mu.Unlock()
	if tc != nil {
		tc.touch(seg)
	}
}

/*
Function:	loadTranscode
Purpose:	the transcode for a segment request: the one in use, or one left on disk from before a
restart of the server. False if the folder has no transcode
Params:
  - key: type-id-a<audio> of the media and audio track
  - dir: the transcode folder
*/
func (h *Handler) loadTranscode(key, dir string) (*transcode, bool) {
	h.mu.Lock()
	defer h.mu.Unlock()

	if tc, ok := h.transcodes[key]; ok && tc.usable() {
		return tc, true
	}
	manifest, ok := loadManifest(dir)
	if !ok || manifest.Source == "" || manifest.Duration <= 0 {
		return nil, false
	}
	tc := &transcode{dir: dir, manifest: manifest}
	h.transcodes[key] = tc
	return tc, true
}

/*
Function:	usable
Purpose:	whether a transcode can still be used: no run failed and the folder hasn't been
swept away since
*/
func (tc *transcode) usable() bool {
	tc.mu.Lock()
	failed := tc.err != nil
	tc.mu.Unlock()
	if failed {
		return false
	}
	return fileExists(filepath.Join(tc.dir, manifestFile))
}

/*
Function:	create
Purpose:	start the folder over with a playlist listing every segment and the manifest
*/
func (tc *transcode) create() error {
	if tc.manifest.Duration <= 0 {
		return errors.New("ffprobe found no duration")
	}
	if err := os.RemoveAll(tc.dir); err != nil {
		return err
	}
	if err := os.MkdirAll(tc.dir, 0755); err != nil {
		return err
	}
	err := os.WriteFile(filepath.Join(tc.dir, playlistFile), []byte(vodPlaylist(tc.manifest.Duration)), 0644)
	if err == nil {
		// written last, so a folder with stream.json is ready to use
		err = writeJSONAtomic(filepath.Join(tc.dir, manifestFile), tc.manifest)
	}
	if err != nil {
		os.RemoveAll(tc.dir)
	}
	return err
}

/*
Function:	loadManifest
Purpose:	the stream.json of a transcode folder, if it has one
Params:
  - dir: the transcode folder
*/
func loadManifest(dir string) (streamManifest, bool) {
	var manifest streamManifest
	data, err := os.ReadFile(filepath.Join(dir, manifestFile))
	if err != nil || json.Unmarshal(data, &manifest) != nil {
		return manifest, false
	}
	return manifest, true
}

/*
Function:	sameSource
Purpose:	whether a transcode folder was made from the same file and tracks, so its segments can be reused
Params:
  - existing: the manifest in the folder
  - wanted: the manifest for this play
*/
func sameSource(existing, wanted streamManifest) bool {
	return existing.Kind == wanted.Kind && existing.Source != "" && existing.Source == wanted.Source &&
		existing.Duration > 0 && existing.Duration == wanted.Duration &&
		existing.AudioIndex == wanted.AudioIndex && existing.BurnIndex == wanted.BurnIndex
}

/*
Function:	segmentCount
Purpose:	how many segments a video of this length is cut into
Params:
  - duration: length in seconds
*/
func segmentCount(duration float64) int {
	return int(math.Ceil(duration/segmentSecs - 1e-9))
}

/*
Function:	segmentName
Purpose:	file name of a segment, as ffmpeg writes it
Params:
  - n: the segment number
*/
func segmentName(n int) string {
	return fmt.Sprintf("playlist%d.ts", n)
}

var segmentNameRe = regexp.MustCompile(`^playlist(\d+)\.ts$`)

/*
Function:	vodPlaylist
Purpose:	a playlist listing every segment of the video before any exist, so the player knows the
whole length and can seek anywhere. Segments are cut every segmentSecs, the last one
holds what's left
Params:
  - duration: length in seconds
*/
func vodPlaylist(duration float64) string {
	var b strings.Builder
	fmt.Fprintf(&b, "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n", segmentSecs)
	count := segmentCount(duration)
	for i := 0; i < count; i++ {
		length := math.Min(segmentSecs, duration-float64(i*segmentSecs))
		fmt.Fprintf(&b, "#EXTINF:%.6f,\n%s\n", length, segmentName(i))
	}
	b.WriteString("#EXT-X-ENDLIST\n")
	return b.String()
}

type action int

const (
	actionWait action = iota
	actionStart
	actionMissing
)

// what waitForSegment knows about an ffmpeg run
type runState struct {
	running  bool
	finished bool // exited by itself after writing from start to the end
	start    int
	head     int
	limit    int
}

/*
Function:	segmentAction
Purpose:	what to do about a segment that doesn't exist yet: wait for the run that will write it
soon, start a new run there (no run is close before it), or give up because a finished run
passed it without writing it. Returns the index of the run to wait on
Params:
  - seg: the segment wanted
  - runs: the transcode's runs
*/
func segmentAction(seg int, runs []runState) (action, int) {
	wait := -1
	for i, run := range runs {
		covers := run.running && seg >= run.start && seg < run.limit && seg <= run.head+restartAheadSegments
		if covers && (wait < 0 || run.head > runs[wait].head) {
			wait = i
		}
	}
	if wait >= 0 {
		return actionWait, wait
	}
	for _, run := range runs {
		if run.finished && seg >= run.start {
			return actionMissing, -1
		}
	}
	return actionStart, -1
}

/*
Function:	waitForSegment
Purpose:	block until a segment exists, starting an ffmpeg run at it when no run would get there soon.
Stops when ctx is done: a player that changed subtitles cancels its requests for the picture it
left, whose runs were just stopped, and they mustn't start it again
Params:
  - ctx: the request
  - seg: the segment wanted
  - deadline: when to give up
*/
func (tc *transcode) waitForSegment(ctx context.Context, seg int, deadline time.Time) error {
	if seg < 0 || seg >= segmentCount(tc.manifest.Duration) {
		return errSegmentMissing
	}
	path := filepath.Join(tc.dir, segmentName(seg))

	for {
		if fileExists(path) {
			return nil
		}

		if err := ctx.Err(); err != nil {
			return err
		}
		tc.mu.Lock()
		if tc.err != nil {
			err := tc.err
			tc.mu.Unlock()
			return err
		}
		now := time.Now()
		var run *ffmpegRun
		switch act, i := segmentAction(seg, tc.refresh(now)); act {
		case actionMissing:
			tc.mu.Unlock()
			return errSegmentMissing
		case actionStart:
			var err error
			if run, err = tc.startRun(seg, now); err != nil {
				tc.mu.Unlock()
				return err
			}
		default:
			run = tc.runs[i]
			run.lastUsed = now
			// a paused run the viewer reached goes on
			run.view(seg)
		}
		done := run.done
		tc.mu.Unlock()

		select {
		case <-done:
		case <-time.After(readyPoll):
		case <-ctx.Done():
			return ctx.Err()
		}
		if time.Now().After(deadline) {
			return errTimedOut
		}
	}
}

/*
Function:	touch
Purpose:	note that a viewer asked for a segment already on disk, so the run writing ahead of them
isn't stopped as idle
Params:
  - seg: the segment served
*/
func (tc *transcode) touch(seg int) {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	now := time.Now()
	for _, run := range tc.runs {
		if seg >= run.start && seg < run.limit {
			run.lastUsed = now
			run.view(seg)
		}
	}
}

/*
Function:	view
Purpose:	note that a viewer asked for a segment from the run, and pause or resume it for how far
ahead of them it is. tc.mu must be held
Params:
  - seg: the segment asked for
*/
func (run *ffmpegRun) view(seg int) {
	run.viewed = max(run.viewed, seg)
	run.pace(time.Now())
}

// pauses and resumes an ffmpeg process, replaced in tests
var signalRun = func(run *ffmpegRun, pause bool) error {
	return pauseProcess(run.cmd.Process, pause)
}

/*
Function:	pace
Purpose:	pause a running run that got pauseAheadSegments ahead of its viewers, and resume a paused
one they've come within resumeAheadSegments of. A platform that can't pause leaves it running.
tc.mu must be held
Params:
  - now: the current time
*/
func (run *ffmpegRun) pace(now time.Time) {
	if !run.live() {
		return
	}
	ahead := run.head - run.viewed
	switch {
	case !run.paused && ahead >= pauseAheadSegments:
		if signalRun(run, true) == nil {
			run.paused = true
		}
	case run.paused && ahead < resumeAheadSegments:
		if signalRun(run, false) == nil {
			run.paused = false
			// the time it was paused isn't encoding time
			run.markHead, run.markTime = run.head, now
		}
	}
}

/*
Function:	logSpeed
Purpose:	write how fast the run encodes to transcode.log every speedLogSegments, as a multiple of
realtime: under 1x the player runs out and waits. tc.mu must be held
Params:
  - now: the current time
*/
func (run *ffmpegRun) logSpeed(now time.Time) {
	if run.log == nil || run.paused || run.head-run.markHead < speedLogSegments {
		return
	}
	if elapsed := now.Sub(run.markTime).Seconds(); elapsed > 0 {
		fmt.Fprintf(run.log, "--- %s segments %d-%d at %.2fx realtime\n", now.Format(time.RFC3339),
			run.markHead+1, run.head, float64((run.head-run.markHead)*segmentSecs)/elapsed)
	}
	run.markHead, run.markTime = run.head, now
}

/*
Function:	refresh
Purpose:	move each run's head past segments written since, stop runs that reached segments
already on disk or written by another run, or that no viewer has used in a while, and
drop runs that were stopped or failed. Returns the state of the runs left. tc.mu must be held
Params:
  - now: the current time
*/
func (tc *transcode) refresh(now time.Time) []runState {
	count := segmentCount(tc.manifest.Duration)
	for _, run := range tc.runs {
		for run.head+1 < run.limit && fileExists(filepath.Join(tc.dir, segmentName(run.head+1))) {
			run.head++
		}
		if run.live() && (caughtUp(run, count) || now.Sub(run.lastUsed) > runIdleTimeout) {
			tc.killRun(run)
			continue
		}
		run.logSpeed(now)
		run.pace(now)
	}
	tc.prune()

	states := make([]runState, len(tc.runs))
	for i, run := range tc.runs {
		states[i] = runState{start: run.start, head: run.head, limit: run.limit}
		if run.live() {
			states[i].running = true
		} else {
			states[i].finished = true
		}
	}
	return states
}

/*
Function:	caughtUp
Purpose:	whether a run has written up to segments that are on disk or written by another run,
so going on would only write them again
Params:
  - run: the run
  - count: segments in the video
*/
func caughtUp(run *ffmpegRun, count int) bool {
	return run.limit < count && run.head+1 >= run.limit
}

/*
Function:	prune
Purpose:	drop runs that were stopped or failed, keeping running ones and ones that wrote to the
end by themselves. tc.mu must be held
*/
func (tc *transcode) prune() {
	kept := tc.runs[:0]
	for _, run := range tc.runs {
		if run.live() || run.finished() {
			kept = append(kept, run)
		}
	}
	clear(tc.runs[len(kept):])
	tc.runs = kept
}

/*
Function:	live
Purpose:	whether ffmpeg is still running
*/
func (run *ffmpegRun) live() bool {
	select {
	case <-run.done:
		return false
	default:
		return true
	}
}

/*
Function:	finished
Purpose:	whether ffmpeg exited by itself without an error
*/
func (run *ffmpegRun) finished() bool {
	return !run.live() && !run.stopped && run.cmd.ProcessState != nil && run.cmd.ProcessState.Success()
}

/*
Function:	leastRecentlyUsed
Purpose:	the running run no viewer has used for the longest, nil if none is running
Params:
  - runs: the transcode's runs
*/
func leastRecentlyUsed(runs []*ffmpegRun) *ffmpegRun {
	var oldest *ffmpegRun
	for _, run := range runs {
		if run.live() && (oldest == nil || run.lastUsed.Before(oldest.lastUsed)) {
			oldest = run
		}
	}
	return oldest
}

/*
Function:	runLimit
Purpose:	the first segment after seg a new run would only write again: one on disk or the start
of a later run, segmentCount if there is none
Params:
  - dir: the transcode folder
  - seg: where the new run starts
  - count: segments in the video
  - runs: the transcode's runs
*/
func runLimit(dir string, seg, count int, runs []*ffmpegRun) int {
	limit := count
	// one listing instead of a stat per segment, the folder may be on the NAS
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		if match := segmentNameRe.FindStringSubmatch(entry.Name()); match != nil {
			if n, _ := strconv.Atoi(match[1]); n > seg && n < limit {
				limit = n
			}
		}
	}
	for _, run := range runs {
		if run.live() && run.start > seg && run.start < limit {
			limit = run.start
		}
	}
	return limit
}

/*
Function:	stop
Purpose:	kill every ffmpeg run
*/
func (tc *transcode) stop() {
	tc.mu.Lock()
	defer tc.mu.Unlock()
	for _, run := range tc.runs {
		tc.killRun(run)
	}
	tc.prune()
}

/*
Function:	killRun
Purpose:	kill a run if it's running and wait for it to exit. tc.mu must be held
Params:
  - run: the run
*/
func (tc *transcode) killRun(run *ffmpegRun) {
	if !run.live() {
		return
	}
	run.stopped = true
	run.cmd.Process.Kill()
	// done closes before the exit handler locks tc.mu, so this can't deadlock
	<-run.done
}

/*
Function:	startRun
Purpose:	start an ffmpeg run writing segments from seg, stopping the least recently used run
first when there are already maxRunsPerTranscode. Other runs keep going, a run before seg
now stops when it gets there. tc.mu must be held
Params:
  - seg: the first segment to write
  - now: the current time
*/
func (tc *transcode) startRun(seg int, now time.Time) (*ffmpegRun, error) {
	live := 0
	for _, run := range tc.runs {
		if run.live() {
			live++
		}
	}
	if live >= maxRunsPerTranscode {
		tc.killRun(leastRecentlyUsed(tc.runs))
		tc.prune()
	}

	// every run appends, so the log shows each start. Runs at the same time interleave their warnings
	log, err := os.OpenFile(filepath.Join(tc.dir, logFile), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0644)
	if err != nil {
		return nil, err
	}
	fmt.Fprintf(log, "--- %s starting at segment %d\n", now.Format(time.RFC3339), seg)

	cmd := exec.Command("ffmpeg", transcodeArgs(tc.dir, tc.manifest, seg)...)
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		log.Close()
		return nil, err
	}

	count := segmentCount(tc.manifest.Duration)
	run := &ffmpegRun{cmd: cmd, start: seg, head: seg - 1, limit: runLimit(tc.dir, seg, count, tc.runs),
		lastUsed: now, viewed: seg, done: make(chan struct{}), log: log, markHead: seg - 1, markTime: now}
	for _, other := range tc.runs {
		if other.live() && other.start < seg && seg < other.limit {
			other.limit = seg
		}
	}
	tc.runs = append(tc.runs, run)
	if !tc.reaping {
		tc.reaping = true
		go tc.reapIdle()
	}

	go func() {
		err := cmd.Wait()
		log.Close()
		close(run.done)

		tc.mu.Lock()
		defer tc.mu.Unlock()
		if err != nil && !run.stopped {
			logger.Error("transcode %s failed: %v\n%s", tc.dir, err, tailFile(filepath.Join(tc.dir, logFile), 2048))
			tc.err = err
			// the others must not write into the folder once it's gone
			for _, other := range tc.runs {
				tc.killRun(other)
			}
			tc.prune()
			os.RemoveAll(tc.dir)
		}
	}()
	return run, nil
}

/*
Function:	reapIdle
Purpose:	while runs are going, stop the ones no viewer uses any more (the tab was closed) or that
caught up with segments already written, even when no segment is requested
*/
func (tc *transcode) reapIdle() {
	ticker := time.NewTicker(reapInterval)
	defer ticker.Stop()
	for range ticker.C {
		tc.mu.Lock()
		tc.refresh(time.Now())
		running := false
		for _, run := range tc.runs {
			running = running || run.live()
		}
		if !running {
			tc.reaping = false
			tc.mu.Unlock()
			return
		}
		tc.mu.Unlock()
	}
}

/*
Function:	fileExists
Purpose:	whether a file exists
Params:
  - path: the file
*/
func fileExists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// the largest picture a transcode sends: 4K is scaled down, which the 1050 Ti encodes several
// times faster and the connection out of the house carries better
const (
	maxOutputWidth  = 1920
	maxOutputHeight = 1080
)

/*
Function:	outputSize
Purpose:	the size a video is encoded at: its own, or fitted inside maxOutputWidth x
maxOutputHeight keeping its shape, in even numbers. 0, 0 when the size isn't known
Params:
  - width, height: the source's size
*/
func outputSize(width, height int) (int, int) {
	if width <= 0 || height <= 0 {
		return 0, 0
	}
	if width <= maxOutputWidth && height <= maxOutputHeight {
		return width, height
	}
	scale := math.Min(float64(maxOutputWidth)/float64(width), float64(maxOutputHeight)/float64(height))
	even := func(v float64) int { return int(math.Round(v/2)) * 2 }
	return even(float64(width) * scale), even(float64(height) * scale)
}

// HDR (PQ or HLG) to SDR in BT.709 on the CPU, after the picture is scaled down. Hable keeps
// highlights from clipping. Only for encoders without OpenCL beside them: on the server's 8
// cores it runs at ~1x realtime for 4K, taking the CPU from every other transcode
const toneMapFilter = "zscale=t=linear:npl=100,format=gbrpf32le,zscale=p=bt709," +
	"tonemap=tonemap=hable:desat=0,zscale=t=bt709:m=bt709:r=tv"

// the same tone map on the GPU through OpenCL, from 10-bit frames in memory to 8-bit NV12 in
// memory: ~3x realtime for 4K on the 1050 Ti. Needs -filter_hw_device to be an OpenCL device
const openCLToneMapFilter = "format=p010le,hwupload," +
	"tonemap_opencl=tonemap=hable:desat=0:t=bt709:m=bt709:p=bt709:format=nv12,hwdownload,format=nv12"

// how a run decodes the picture and fits it to the size and range that's sent
type picturePipeline struct {
	input   []string // ffmpeg options before -i
	filters string   // scaling and tone mapping, "" for none
	onGPU   bool     // the filters end with CUDA frames, which NVENC takes as they are
}

/*
Function:	pictureFor
Purpose:	how a video is decoded, scaled down to outputSize when it's bigger, and tone mapped when
it's HDR. With NVENC and a source NVDEC decodes, frames stay on the GPU to be scaled there
(7x realtime for 4K, against under 2x copying them to the CPU) and only come down for a filter
that runs on the CPU: the tone map, which goes through OpenCL, or a burned in subtitle
Params:
  - manifest: the source's codec, pixel format, size and whether it's HDR
  - encoder: the encoder from transcodeEncoder
  - cpuAfter: a filter on the CPU (a subtitle) follows, so the frames must end in memory
*/
func pictureFor(manifest streamManifest, encoder string, cpuAfter bool) picturePipeline {
	var p picturePipeline
	accel := hwaccelFor(manifest.VideoCodec, manifest.PixFmt, encoder)
	if accel != "" {
		p.input = append(p.input, "-hwaccel", accel)
	}
	openCL := encoder == "nvenc" && manifest.HDR
	if openCL {
		p.input = append(p.input, "-init_hw_device", "opencl=ocl", "-filter_hw_device", "ocl")
	}

	w, h := outputSize(manifest.Width, manifest.Height)
	resize := w > 0 && (w != manifest.Width || h != manifest.Height)

	if accel == "cuda" {
		p.input = append(p.input, "-hwaccel_output_format", "cuda")
		format := "nv12"
		if manifest.HDR {
			format = "p010le"
		}
		scale := "scale_cuda=format=" + format
		if resize {
			scale = fmt.Sprintf("scale_cuda=w=%d:h=%d:format=%s", w, h, format)
		}
		switch {
		case manifest.HDR:
			// openCLToneMapFilter starts by naming the downloaded frames P010
			p.filters = scale + ",hwdownload," + openCLToneMapFilter
		case cpuAfter:
			p.filters = scale + ",hwdownload,format=nv12"
		default:
			p.filters, p.onGPU = scale, true
		}
		return p
	}

	var filters []string
	if resize {
		filters = append(filters, fmt.Sprintf("scale=%d:%d", w, h))
	}
	switch {
	case manifest.HDR && openCL:
		filters = append(filters, openCLToneMapFilter)
	case manifest.HDR:
		filters = append(filters, toneMapFilter)
	}
	p.filters = strings.Join(filters, ",")
	return p
}

// joins filters into a chain, leaving out empty ones
func chain(filters ...string) string {
	var kept []string
	for _, f := range filters {
		if f != "" {
			kept = append(kept, f)
		}
	}
	return strings.Join(kept, ",")
}

/*
Function:	imageBurnFilter
Purpose:	the filter graph drawing a picture subtitle (PGS, VobSub) over the video, then the
encoder's filter. The picture is scaled down and tone mapped first, and the subtitle scaled to
that size, so the overlay runs on the smaller frame. Only a manifest saved before the size was
kept falls back to scale2ref, deprecated since ffmpeg 7
Params:
  - manifest: the source's video size and the subtitle to burn in
  - picture: the picture's filters from pictureFor, ending on the CPU
  - filter: the encoder's filter, after the overlay
*/
func imageBurnFilter(manifest streamManifest, picture, filter string) string {
	overlay := "overlay=eof_action=pass," + filter + "[out]"
	w, h := outputSize(manifest.Width, manifest.Height)
	if w > 0 {
		if picture == "" {
			return fmt.Sprintf("[0:%d]scale=%d:%d[sub];[0:v:0][sub]%s", manifest.BurnIndex, w, h, overlay)
		}
		return fmt.Sprintf("[0:v:0]%s[video];[0:%d]scale=%d:%d[sub];[video][sub]%s",
			picture, manifest.BurnIndex, w, h, overlay)
	}
	video, before := "[0:v:0]", ""
	if picture != "" {
		video, before = "[picture]", "[0:v:0]"+picture+"[picture];"
	}
	return fmt.Sprintf("%s[0:%d]%sscale2ref[sub][video];[video][sub]%s", before, manifest.BurnIndex, video, overlay)
}

/*
Function:	transcodeArgs
Purpose:	ffmpeg arguments for an HLS transcode of the chosen video and audio tracks from a segment
onwards. Timestamps stay those of the whole video, so segments from different runs
and the subtitles line up
Params:
  - dir: the transcode folder
  - manifest: the source file and chosen tracks
  - startSeg: the first segment to write
*/
func transcodeArgs(dir string, manifest streamManifest, startSeg int) []string {
	if manifest.Kind == kindAudio {
		return audioArgs(dir, manifest, startSeg)
	}
	encoder := transcodeEncoder()
	args := []string{"-y", "-v", "warning"}
	if encoder == "vaapi" {
		args = append(args, "-vaapi_device", vaapiDevice())
	}
	burn, burning := findSubtitle(manifest.Subtitles, manifest.BurnIndex)
	picture := pictureFor(manifest, encoder, burning)
	args = append(args, picture.input...)
	if startSeg > 0 {
		args = append(args, "-ss", strconv.Itoa(startSeg*segmentSecs))
	}
	args = append(args, inputOnlyLocal...)
	args = append(args, "-i", manifest.Source)

	filter, codec := encoderArgs(encoder)
	switch {
	case burning && burn.Image:
		// the subtitle is scaled to the video first, DVD subtitles are often a smaller canvas.
		// The overlay runs on the CPU before any upload to the GPU
		args = append(args, "-filter_complex", imageBurnFilter(manifest, picture.filters, filter), "-map", "[out]")
	case burning:
		// drawn after scaling, so libass draws at the size that's sent
		args = append(args, "-map", "0:v:0", "-vf", chain(picture.filters, textBurnFilter(manifest, burn, startSeg*segmentSecs), filter))
	case picture.onGPU:
		// NVENC encodes the CUDA frames as they are
		args = append(args, "-map", "0:v:0", "-vf", picture.filters)
	default:
		args = append(args, "-map", "0:v:0", "-vf", chain(picture.filters, filter))
	}
	// only the picture is mapped: the audio is its own transcode, an HLS rendition beside this one
	args = append(args, codec...)
	args = append(args,
		// keyframe every segment so HLS can cut there
		"-force_key_frames", fmt.Sprintf("expr:gte(t,n_forced*%d)", segmentSecs),
	)
	return append(args, hlsArgs(dir, startSeg)...)
}

/*
Function:	audioArgs
Purpose:	ffmpeg arguments for an audio track's own HLS transcode, from a segment onwards: AAC
stereo, cut every segmentSecs like the picture, on the whole video's timestamps
Params:
  - dir: the transcode folder
  - manifest: the source file and the audio track
  - startSeg: the first segment to write
*/
func audioArgs(dir string, manifest streamManifest, startSeg int) []string {
	args := []string{"-y", "-v", "warning"}
	if startSeg > 0 {
		args = append(args, "-ss", strconv.Itoa(startSeg*segmentSecs))
	}
	args = append(args, inputOnlyLocal...)
	args = append(args, "-i", manifest.Source,
		"-map", fmt.Sprintf("0:%d", manifest.AudioIndex), "-vn", "-sn", "-dn",
		"-c:a", "aac", "-b:a", "192k", "-ac", "2")
	return append(args, hlsArgs(dir, startSeg)...)
}

/*
Function:	hlsArgs
Purpose:	the output half of a transcode's ffmpeg arguments: timestamps moved to the segment's
place in the whole video, then HLS segments numbered from it
Params:
  - dir: the transcode folder
  - startSeg: the first segment to write
*/
func hlsArgs(dir string, startSeg int) []string {
	var args []string
	if startSeg > 0 {
		args = append(args, "-output_ts_offset", strconv.Itoa(startSeg*segmentSecs))
	}
	args = append(args,
		"-hls_time", strconv.Itoa(segmentSecs),
		"-hls_list_size", "0",
		"-start_number", strconv.Itoa(startSeg),
		"-hls_segment_filename", filepath.Join(dir, "playlist%d.ts"),
		// segments are written to .tmp and renamed, so one that exists is complete
		"-hls_flags", "temp_file",
		"-f", "hls",
		// ffmpeg's own playlist, never served (playlist.m3u8 lists every segment up front).
		// One per run, so runs at the same time don't write the same file
		filepath.Join(dir, fmt.Sprintf("ffmpeg-%d.m3u8", startSeg)),
	)
	return args
}

/*
Function:	textBurnFilter
Purpose:	the filters that draw a text subtitle into the video with libass: from the subtitle
extracted from the file with its fonts when there is one, otherwise from the file itself, which
libass reads all of first (minutes for a big movie on the NAS). After -ss the frames start at 0,
so they're moved back to their time in the file while libass draws, and libass shows the lines
for that place
Params:
  - manifest: the source file, and the extracted subtitle and fonts if there are some
  - burn: the subtitle
  - offset: seconds into the file the run starts at
*/
func textBurnFilter(manifest streamManifest, burn subtitleTrack, offset int) string {
	subtitles := fmt.Sprintf("subtitles=filename=%s:si=%d", escapeFilterValue(filepath.ToSlash(manifest.Source)), burn.SubIndex)
	if manifest.BurnFile != "" {
		subtitles = "subtitles=filename=" + escapeFilterValue(filepath.ToSlash(manifest.BurnFile))
		if manifest.FontsDir != "" {
			subtitles += ":fontsdir=" + escapeFilterValue(filepath.ToSlash(manifest.FontsDir))
		}
	}
	if offset == 0 {
		return subtitles
	}
	return fmt.Sprintf("setpts=PTS+%d/TB,%s,setpts=PTS-%d/TB", offset, subtitles, offset)
}

// characters special to a filter option's value, then to the filter graph around it
var (
	filterOptionEscaper = strings.NewReplacer(`\`, `\\`, `'`, `\'`, `:`, `\:`)
	filterGraphEscaper  = strings.NewReplacer(`\`, `\\`, `'`, `\'`, `[`, `\[`, `]`, `\]`, `,`, `\,`, `;`, `\;`)
)

/*
Function:	escapeFilterValue
Purpose:	escape a value (a file path) to go inside a -vf filter graph, so a drive letter's colon
or a comma or quote in a name isn't read as part of the graph
Params:
  - value: the value as it is
*/
func escapeFilterValue(value string) string {
	return filterGraphEscaper.Replace(filterOptionEscaper.Replace(value))
}

/*
Function:	transcodeEncoder
Purpose:	H.264 encoder to use: "amf" (AMD on Windows), "vaapi" (AMD/Intel GPU on Linux), "nvenc"
(NVIDIA GPU) or "libx264" (CPU). TRANSCODE_ENCODER overrides the platform default
*/
func transcodeEncoder() string {
	switch enc := os.Getenv("TRANSCODE_ENCODER"); enc {
	case "amf", "vaapi", "nvenc", "libx264":
		return enc
	case "":
	default:
		logger.Warn("unknown TRANSCODE_ENCODER %q, using the platform default", enc)
	}
	if runtime.GOOS == "windows" {
		return "amf"
	}
	return "libx264"
}

/*
Function:	vaapiDevice
Purpose:	render node for VAAPI encoding, TRANSCODE_VAAPI_DEVICE overrides the usual first GPU
*/
func vaapiDevice() string {
	if dev := os.Getenv("TRANSCODE_VAAPI_DEVICE"); dev != "" {
		return dev
	}
	return "/dev/dri/renderD128"
}

/*
Function:	encoderArgs
Purpose:	the video filter an encoder from transcodeEncoder needs, and its encoder arguments.
All of them cap the bitrate, uncapped AMF output was 9-22 Mbps which stalls over the tunnel
Params:
  - encoder: "amf", "vaapi", "nvenc" or "libx264"
*/
func encoderArgs(encoder string) (string, []string) {
	rate := []string{"-b:v", "6M", "-maxrate", "8M", "-bufsize", "12M"}
	switch encoder {
	case "amf":
		// forced_idr makes AMF's forced keyframes real cut points, libx264 and VAAPI already do
		return "format=yuv420p", append([]string{"-c:v", "h264_amf", "-rc", "vbr_peak", "-forced_idr", "1"}, rate...)
	case "vaapi":
		// frames are uploaded to the GPU after converting, the encoder only takes GPU surfaces
		return "format=nv12,hwupload", append([]string{"-c:v", "h264_vaapi"}, rate...)
	case "nvenc":
		// 8-bit first, h264_nvenc has no 10-bit mode. NV12, which the GPU and OpenCL filters
		// already give: converting it to yuv420p took a 4K HDR movie from 3.1x to 1.35x realtime.
		// forced-idr makes the forced keyframes cut points
		return "format=nv12", append([]string{"-c:v", "h264_nvenc", "-preset", "p4", "-rc", "vbr", "-forced-idr", "1"}, rate...)
	default:
		return "format=yuv420p", append([]string{"-c:v", "libx264", "-preset", "veryfast"}, rate...)
	}
}

// pixel formats NVDEC decodes, by codec, on a Pascal card like the server's 1050 Ti: 4:2:0
// only, 10-bit only for HEVC and VP9 (not H.264 Hi10P, common in anime), and no AV1. With
// -hwaccel_output_format cuda ffmpeg can't fall back to the CPU for the rest, so the rest decodes
// on the CPU from the start
var nvdecFormats = map[string][]string{
	"h264":       {"yuv420p", "yuvj420p"},
	"mpeg2video": {"yuv420p"},
	"hevc":       {"yuv420p", "yuv420p10le"},
	"vp9":        {"yuv420p", "yuv420p10le"},
}

/*
Function:	hwaccelFor
Purpose:	GPU decoder to use for a source. With NVENC, NVDEC decodes what it can (see
nvdecFormats): 4K HEVC 10-bit is too slow to decode on the server's CPU. Otherwise only AV1 gets
one: this ffmpeg decodes it with libaom at ~3.5x realtime vs ~15x on the GPU, while 1080p
HEVC/H.264 are fast on the CPU (and slower with -hwaccel auto). TRANSCODE_HWACCEL sets the AV1
decoder for other encoders, and "none" turns GPU decoding off for all of them
Params:
  - codec: the source video codec from ffprobe
  - pixFmt: the source's pixel format from ffprobe, "" when unknown (decoded on the CPU)
  - encoder: the encoder from transcodeEncoder
*/
func hwaccelFor(codec, pixFmt, encoder string) string {
	accel := os.Getenv("TRANSCODE_HWACCEL")
	if accel == "none" {
		return ""
	}
	if encoder == "nvenc" {
		if slices.Contains(nvdecFormats[codec], pixFmt) {
			return "cuda"
		}
		return ""
	}
	if codec != "av1" {
		return ""
	}
	if accel == "" && runtime.GOOS == "windows" {
		accel = "d3d11va"
	}
	return accel
}

/*
Function:	writeJSONAtomic
Purpose:	write JSON to a temp file then rename so readers never see a partial file
Params:
  - path: destination file
  - v: the value to encode
*/
func writeJSONAtomic(path string, v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

/*
Function:	tailFile
Purpose:	last n bytes of a file, for logging ffmpeg errors
Params:
  - path: the file
  - n: how many bytes
*/
func tailFile(path string, n int64) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > n {
		f.Seek(-n, io.SeekEnd)
	}
	data, _ := io.ReadAll(f)
	return strings.TrimSpace(string(data))
}
