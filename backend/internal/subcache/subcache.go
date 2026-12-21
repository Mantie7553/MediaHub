/*
Package subcache pulls a video's text subtitle tracks (and the fonts attached to it) out into
small files, once per file, so they can be burned into a transcode without reading the video
for them.

libass's subtitles filter loads a track by reading the whole file it's given before it draws
the first frame. For a 1 GB episode that's seconds; for a 19 GB 4K movie on the NAS it was five
minutes before the first segment, every time a transcode started. Extracting still reads the
whole file, but only once, and it can happen before anyone presses play (when the movie is
imported, or its details page is opened)
*/
package subcache

import (
	"crypto/sha1"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"sync"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
)

const (
	fontsDir = "fonts"
	// written last, so a folder with it holds every track
	doneFile = "done"
	// extractions at once: each reads a whole video from the NAS
	maxRunning = 2
	// an extraction that takes longer than this is stuck
	extractTimeout = 45 * time.Minute
)

// text subtitle codecs libass can draw; the ones extracted
var textCodecs = map[string]bool{
	"ass": true, "ssa": true, "subrip": true, "srt": true,
	"mov_text": true, "webvtt": true, "text": true,
}

// a font file name extension kept from an attachment's name, anything else is saved as .ttf
var fontExtRe = regexp.MustCompile(`(?i)^\.(ttf|otf|ttc|otc|woff2?)$`)

// attachment types that are fonts (cover images are attached too)
var fontMimeRe = regexp.MustCompile(`(?i)font|truetype|opentype|sfnt`)

// Cache keeps the extracted subtitles under root, one folder per version of a video file
type Cache struct {
	root  string
	mu    sync.Mutex
	jobs  map[string]*job // by folder, while extracting
	slots chan struct{}
}

type job struct {
	done chan struct{}
}

// New keeps extracted subtitles under root
func New(root string) *Cache {
	return &Cache{root: root, jobs: map[string]*job{}, slots: make(chan struct{}, maxRunning)}
}

/*
Function:	dirFor
Purpose:	the folder a version of a video's subtitles go in: named from its path, size and
modification time, so a replaced or upgraded file is extracted again
Params:
  - source: the video file
*/
func (c *Cache) dirFor(source string) (string, error) {
	info, err := os.Stat(source)
	if err != nil {
		return "", err
	}
	sum := sha1.Sum([]byte(fmt.Sprintf("%s|%d|%d", source, info.Size(), info.ModTime().UnixNano())))
	return filepath.Join(c.root, hex.EncodeToString(sum[:10])), nil
}

// SubtitleFile is the name of an extracted track in a video's folder, by its place among the
// video's subtitle streams (libass's si)
func SubtitleFile(subIndex int) string {
	return fmt.Sprintf("sub-%d.ass", subIndex)
}

/*
Function:	Lookup
Purpose:	an extracted subtitle track and the folder of the video's fonts. ok is false while the
video isn't extracted yet, or when this track couldn't be (the caller then reads the video)
Params:
  - source: the video file
  - subIndex: the track's place among the video's subtitle streams
*/
func (c *Cache) Lookup(source string, subIndex int) (file, fonts string, ok bool) {
	dir, err := c.dirFor(source)
	if err != nil || !exists(filepath.Join(dir, doneFile)) {
		return "", "", false
	}
	file = filepath.Join(dir, SubtitleFile(subIndex))
	if !exists(file) {
		return "", "", false
	}
	// used, so the sweep of old folders leaves it
	now := time.Now()
	os.Chtimes(dir, now, now)
	return file, filepath.Join(dir, fontsDir), true
}

/*
Function:	Ready
Purpose:	whether a video's subtitles have been extracted (a video without text subtitles is
ready straight away once looked at)
Params:
  - source: the video file
*/
func (c *Cache) Ready(source string) bool {
	dir, err := c.dirFor(source)
	return err == nil && exists(filepath.Join(dir, doneFile))
}

/*
Function:	Start
Purpose:	begin extracting a video's text subtitles in the background, unless they're extracted
or being extracted. Returns a channel closed when there's nothing more to wait for
Params:
  - source: the video file
*/
func (c *Cache) Start(source string) <-chan struct{} {
	finished := make(chan struct{})
	dir, err := c.dirFor(source)
	if err != nil || exists(filepath.Join(dir, doneFile)) {
		close(finished)
		return finished
	}

	c.mu.Lock()
	if j, ok := c.jobs[dir]; ok {
		c.mu.Unlock()
		return j.done
	}
	j := &job{done: finished}
	c.jobs[dir] = j
	c.mu.Unlock()

	go func() {
		defer func() {
			c.mu.Lock()
			delete(c.jobs, dir)
			c.mu.Unlock()
			close(j.done)
		}()
		c.slots <- struct{}{}
		defer func() { <-c.slots }()
		started := time.Now()
		if err := extract(source, dir); err != nil {
			logger.Warn("extracting the subtitles of %s: %v", source, err)
			return
		}
		logger.Info("extracted the subtitles of %s in %s", source, time.Since(started).Round(time.Second))
	}()
	return finished
}

/*
Function:	Wait
Purpose:	start extracting a video's subtitles if needed and wait up to d for it
Params:
  - source: the video file
  - d: the longest to wait

Returns:	whether they're extracted
*/
func (c *Cache) Wait(source string, d time.Duration) bool {
	select {
	case <-c.Start(source):
	case <-time.After(d):
	}
	return c.Ready(source)
}

/*
Function:	Sweep
Purpose:	remove the folders of videos nobody played or opened in maxAge, which also clears out
ones for files that were replaced or deleted
Params:
  - maxAge: how long an unused folder is kept
*/
func (c *Cache) Sweep(maxAge time.Duration) {
	entries, err := os.ReadDir(c.root)
	if err != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, e := range entries {
		dir := filepath.Join(c.root, e.Name())
		info, err := e.Info()
		if err != nil || !e.IsDir() || time.Since(info.ModTime()) < maxAge || c.jobs[dir] != nil {
			continue
		}
		os.RemoveAll(dir)
	}
}

/*
Function:	SweepEvery
Purpose:	run Sweep every interval, in the background
Params:
  - interval: how often
  - maxAge: how long an unused folder is kept
*/
func (c *Cache) SweepEvery(interval, maxAge time.Duration) {
	go func() {
		for range time.Tick(interval) {
			c.Sweep(maxAge)
		}
	}()
}

// the streams extract needs from ffprobe
type probedStream struct {
	Index     int    `json:"index"`
	CodecType string `json:"codec_type"`
	CodecName string `json:"codec_name"`
	Tags      struct {
		Filename string `json:"filename"`
		Mimetype string `json:"mimetype"`
	} `json:"tags"`
}

// whether an attachment is a font: by its type, or its name when the type is missing
func isFont(s probedStream) bool {
	return fontMimeRe.MatchString(s.Tags.Mimetype) ||
		(s.Tags.Mimetype == "" && fontExtRe.MatchString(filepath.Ext(s.Tags.Filename)))
}

/*
Function:	extractArgs
Purpose:	ffmpeg arguments writing each text subtitle stream to SubtitleFile (ASS copied as it
is, others converted to ASS) and each attached font into fonts/, in one read of the video.
Nil when the video has no text subtitles
Params:
  - source: the video file
  - streams: its streams from ffprobe
*/
func extractArgs(source string, streams []probedStream) []string {
	var outputs, dumps []string
	subIndex := -1
	for _, s := range streams {
		switch s.CodecType {
		case "subtitle":
			subIndex++
			if !textCodecs[s.CodecName] {
				continue
			}
			codec := "ass"
			if s.CodecName == "ass" || s.CodecName == "ssa" {
				codec = "copy"
			}
			outputs = append(outputs, "-map", fmt.Sprintf("0:%d", s.Index), "-c:s", codec, SubtitleFile(subIndex))
		case "attachment":
			if !isFont(s) {
				continue
			}
			// named by its stream, never by the name in the file, which could point anywhere
			ext := filepath.Ext(s.Tags.Filename)
			if !fontExtRe.MatchString(ext) {
				ext = ".ttf"
			}
			dumps = append(dumps, "-dump_attachment:"+strconv.Itoa(s.Index),
				filepath.Join(fontsDir, fmt.Sprintf("font-%d%s", s.Index, ext)))
		}
	}
	if len(outputs) == 0 {
		return nil
	}
	args := append([]string{"-v", "error", "-y"}, dumps...)
	// only local files, like every other ffmpeg the server runs
	args = append(args, "-protocol_whitelist", "file", "-i", source)
	return append(args, outputs...)
}

/*
Function:	extract
Purpose:	write a video's text subtitles and fonts into dir, through a temporary folder renamed
into place, so dir only ever holds a complete set. When ffmpeg fails the folder is still
finished, without subtitles, so plays read them from the video instead of waiting on an
extraction that fails each time; a new version of the file is tried again
Params:
  - source: the video file
  - dir: its folder in the cache
*/
func extract(source, dir string) error {
	out, err := exec.Command("ffprobe", "-v", "error", "-protocol_whitelist", "file",
		"-show_entries", "stream=index,codec_type,codec_name:stream_tags=filename,mimetype", "-of", "json", source).Output()
	if err != nil {
		return fmt.Errorf("ffprobe: %w", err)
	}
	var parsed struct {
		Streams []probedStream `json:"streams"`
	}
	if err := json.Unmarshal(out, &parsed); err != nil {
		return fmt.Errorf("ffprobe output: %w", err)
	}

	tmp := dir + ".tmp"
	if err := os.RemoveAll(tmp); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Join(tmp, fontsDir), 0755); err != nil {
		return err
	}
	defer os.RemoveAll(tmp)

	var failed error
	if args := extractArgs(source, parsed.Streams); args != nil {
		failed = runFFmpeg(tmp, args)
	}
	if failed != nil {
		// a track cut off part way would show some lines and drop the rest
		subs, _ := filepath.Glob(filepath.Join(tmp, "sub-*.ass"))
		for _, f := range subs {
			os.Remove(f)
		}
	}

	if err := os.WriteFile(filepath.Join(tmp, doneFile), nil, 0644); err != nil {
		return err
	}
	os.RemoveAll(dir)
	if err := os.Rename(tmp, dir); err != nil {
		return err
	}
	return failed
}

/*
Function:	runFFmpeg
Purpose:	run ffmpeg in dir, stopping it after extractTimeout
Params:
  - dir: where it writes
  - args: its arguments
*/
func runFFmpeg(dir string, args []string) error {
	cmd := exec.Command("ffmpeg", args...)
	cmd.Dir = dir
	var stderr limitedBuffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return err
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case err := <-done:
		if err != nil {
			return fmt.Errorf("ffmpeg: %w: %s", err, stderr.String())
		}
		return nil
	case <-time.After(extractTimeout):
		cmd.Process.Kill()
		<-done
		return errors.New("ffmpeg took too long")
	}
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// the last few KB ffmpeg wrote to stderr, for the log
type limitedBuffer struct {
	b []byte
}

func (l *limitedBuffer) Write(p []byte) (int, error) {
	const keep = 4096
	l.b = append(l.b, p...)
	if len(l.b) > keep {
		l.b = l.b[len(l.b)-keep:]
	}
	return len(p), nil
}

func (l *limitedBuffer) String() string { return string(l.b) }
