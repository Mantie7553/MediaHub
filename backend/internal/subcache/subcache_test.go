package subcache

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stream(index int, kind, codec, filename, mimetype string) probedStream {
	s := probedStream{Index: index, CodecType: kind, CodecName: codec}
	s.Tags.Filename, s.Tags.Mimetype = filename, mimetype
	return s
}

func TestExtractArgs(t *testing.T) {
	streams := []probedStream{
		stream(0, "video", "hevc", "", ""),
		stream(1, "audio", "eac3", "", ""),
		stream(2, "subtitle", "ass", "", ""),
		// a picture subtitle isn't extracted but still counts in libass's si
		stream(3, "subtitle", "hdmv_pgs_subtitle", "", ""),
		stream(4, "subtitle", "subrip", "", ""),
		stream(5, "attachment", "ttf", "Font.TTF", "application/x-truetype-font"),
		// no type: known by its name
		stream(6, "attachment", "", "other.otf", ""),
		// an odd extension is saved as .ttf, a path in the name is never used
		stream(7, "attachment", "", "../../evil.sh", "font/sfnt"),
		stream(8, "attachment", "", "cover.jpg", "image/jpeg"),
	}
	got := strings.Join(extractArgs("/media/movie.mkv", streams), " ")
	fonts := func(name string) string { return filepath.Join(fontsDir, name) }
	want := "-v error -y" +
		" -dump_attachment:5 " + fonts("font-5.TTF") +
		" -dump_attachment:6 " + fonts("font-6.otf") +
		" -dump_attachment:7 " + fonts("font-7.ttf") +
		" -protocol_whitelist file -i /media/movie.mkv" +
		" -map 0:2 -c:s copy sub-0.ass" +
		" -map 0:4 -c:s ass sub-2.ass"
	if got != want {
		t.Errorf("extractArgs =\n%s\nwant\n%s", got, want)
	}

	// nothing to do for a video with only picture subtitles, its fonts aren't needed
	if args := extractArgs("x.mkv", []probedStream{stream(0, "subtitle", "dvd_subtitle", "", ""), streams[5]}); args != nil {
		t.Errorf("args for a video without text subtitles: %v", args)
	}
}

func TestSweep(t *testing.T) {
	root := t.TempDir()
	c := New(root)
	old, fresh := filepath.Join(root, "old"), filepath.Join(root, "fresh")
	for _, d := range []string{old, fresh} {
		if err := os.MkdirAll(d, 0755); err != nil {
			t.Fatal(err)
		}
	}
	long := time.Now().Add(-100 * 24 * time.Hour)
	os.Chtimes(old, long, long)

	c.Sweep(90 * 24 * time.Hour)
	if exists(old) || !exists(fresh) {
		t.Errorf("sweep kept the old folder or removed the fresh one: old %v, fresh %v", exists(old), exists(fresh))
	}
}

// a whole extraction against a small video made here, when ffmpeg is installed
func TestExtract(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	dir := t.TempDir()
	srt := filepath.Join(dir, "subs.srt")
	if err := os.WriteFile(srt, []byte("1\n00:00:00,000 --> 00:00:01,000\nHello there\n"), 0644); err != nil {
		t.Fatal(err)
	}
	video := filepath.Join(dir, "video.mkv")
	out, err := exec.Command("ffmpeg", "-v", "error", "-y",
		"-f", "lavfi", "-i", "color=c=black:s=64x64:d=1", "-i", srt,
		"-map", "0", "-map", "1", "-c:v", "mpeg4", "-c:s", "srt", video).CombinedOutput()
	if err != nil {
		t.Fatalf("making the test video: %v: %s", err, out)
	}

	c := New(filepath.Join(dir, "cache"))
	if _, _, ok := c.Lookup(video, 0); ok || c.Ready(video) {
		t.Fatal("found before it was extracted")
	}
	if !c.Wait(video, time.Minute) {
		t.Fatal("not extracted")
	}
	file, fonts, ok := c.Lookup(video, 0)
	if !ok {
		t.Fatal("extracted track not found")
	}
	content, err := os.ReadFile(file)
	if err != nil || !strings.Contains(string(content), "Hello there") {
		t.Errorf("extracted subtitle = %q, %v", content, err)
	}
	if !exists(fonts) {
		t.Errorf("fonts folder %s missing", fonts)
	}
	// a track the video doesn't have isn't there, the caller reads the video
	if _, _, ok := c.Lookup(video, 1); ok {
		t.Error("found a track the video doesn't have")
	}

	// a changed file is extracted again
	later := time.Now().Add(time.Hour)
	os.Chtimes(video, later, later)
	if c.Ready(video) {
		t.Error("a changed file counts as extracted")
	}
}
