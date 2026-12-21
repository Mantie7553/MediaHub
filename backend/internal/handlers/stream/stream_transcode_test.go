package stream

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestVodPlaylist(t *testing.T) {
	got := vodPlaylist(9.5)
	want := "#EXTM3U\n#EXT-X-VERSION:3\n#EXT-X-TARGETDURATION:4\n#EXT-X-MEDIA-SEQUENCE:0\n#EXT-X-PLAYLIST-TYPE:VOD\n" +
		"#EXTINF:4.000000,\nplaylist0.ts\n#EXTINF:4.000000,\nplaylist1.ts\n#EXTINF:1.500000,\nplaylist2.ts\n" +
		"#EXT-X-ENDLIST\n"
	if got != want {
		t.Fatalf("got:\n%s\nwant:\n%s", got, want)
	}

	if n := segmentCount(8); n != 2 {
		t.Errorf("an exact multiple of the segment length = %d segments, want 2", n)
	}
	if n := segmentCount(8.01); n != 3 {
		t.Errorf("8.01s = %d segments, want 3", n)
	}
}

func TestSegmentAction(t *testing.T) {
	running := func(start, head, limit int) runState {
		return runState{running: true, start: start, head: head, limit: limit}
	}
	tests := []struct {
		name    string
		seg     int
		runs    []runState
		want    action
		wantRun int
	}{
		{"nothing running yet", 10, nil, actionStart, -1},
		{"next segment", 10, []runState{running(0, 9, 500)}, actionWait, 0},
		{"a little ahead", 15, []runState{running(0, 9, 500)}, actionWait, 0},
		{"seek far ahead", 16, []runState{running(0, 9, 500)}, actionStart, -1},
		{"seek back before the run", 3, []runState{running(50, 60, 500)}, actionStart, -1},
		{"just started there", 50, []runState{running(50, 49, 500)}, actionWait, 0},
		// a second viewer far from the first gets their own run, the first keeps going
		{"waits on the run near it", 205, []runState{running(0, 30, 200), running(200, 203, 500)}, actionWait, 1},
		{"past a run's limit", 201, []runState{running(0, 199, 200)}, actionStart, -1},
		{"picks the run furthest along", 12, []runState{running(0, 8, 500), running(10, 11, 500)}, actionWait, 1},
		{"gap before a finished run", 3, []runState{{finished: true, start: 50, head: 400, limit: 401}}, actionStart, -1},
		{"finished run never wrote it", 401, []runState{{finished: true, start: 50, head: 400, limit: 402}}, actionMissing, -1},
	}
	for _, tt := range tests {
		got, run := segmentAction(tt.seg, tt.runs)
		if got != tt.want || run != tt.wantRun {
			t.Errorf("%s: got %v run %d, want %v run %d", tt.name, got, run, tt.want, tt.wantRun)
		}
	}
}

// a run whose ffmpeg is still going, or has exited when done is closed
func testRun(start, head, limit int, lastUsed time.Time, exited bool) *ffmpegRun {
	run := &ffmpegRun{start: start, head: head, limit: limit, lastUsed: lastUsed, done: make(chan struct{})}
	if exited {
		close(run.done)
	}
	return run
}

func TestLeastRecentlyUsed(t *testing.T) {
	now := time.Now()
	recent := testRun(0, 10, 100, now, false)
	old := testRun(100, 110, 200, now.Add(-time.Minute), false)
	exited := testRun(200, 210, 300, now.Add(-time.Hour), true)
	if got := leastRecentlyUsed([]*ffmpegRun{recent, old, exited}); got != old {
		t.Errorf("got run from %d, want the oldest running one from 100", got.start)
	}
	if got := leastRecentlyUsed([]*ffmpegRun{exited}); got != nil {
		t.Errorf("got a run that already exited")
	}
}

func TestCaughtUp(t *testing.T) {
	if caughtUp(testRun(0, 98, 100, time.Now(), false), 500) {
		t.Error("caught up before reaching its limit")
	}
	if !caughtUp(testRun(0, 99, 100, time.Now(), false), 500) {
		t.Error("not caught up at the segment before its limit")
	}
	// the last segment is the end of the video, not another run's segments
	if caughtUp(testRun(0, 499, 500, time.Now(), false), 500) {
		t.Error("a run at the end of the video counted as caught up")
	}
}

func TestRunLimit(t *testing.T) {
	dir := t.TempDir()
	for _, seg := range []int{3, 40, 41} {
		if err := os.WriteFile(filepath.Join(dir, segmentName(seg)), []byte("ts"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	runs := []*ffmpegRun{testRun(30, 32, 40, now, false), testRun(20, 25, 30, now, true)}

	if got := runLimit(dir, 10, 100, runs); got != 30 {
		t.Errorf("limit from 10 = %d, want 30 where a later run starts", got)
	}
	// an exited run's start doesn't count, segments on disk do
	if got := runLimit(dir, 15, 100, runs[1:]); got != 40 {
		t.Errorf("limit from 15 = %d, want 40 where segments are on disk", got)
	}
	if got := runLimit(dir, 50, 100, runs); got != 100 {
		t.Errorf("limit from 50 = %d, want the segment count", got)
	}
}

func TestRefreshAndTouch(t *testing.T) {
	dir := t.TempDir()
	for _, seg := range []int{10, 11, 12} {
		if err := os.WriteFile(filepath.Join(dir, segmentName(seg)), []byte("ts"), 0644); err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now()
	tc := &transcode{dir: dir, manifest: streamManifest{Duration: 400}}
	run := testRun(10, 9, 50, now.Add(-time.Minute), false)
	tc.runs = []*ffmpegRun{run}

	states := tc.refresh(now)
	if len(states) != 1 || !states[0].running || states[0].head != 12 {
		t.Fatalf("states = %+v, want one running run with head 12", states)
	}

	// a viewer served segments already on disk keeps their run from going idle
	tc.touch(11)
	if !run.lastUsed.After(now.Add(-time.Second)) {
		t.Errorf("touching a segment of the run didn't mark it used")
	}
	before := run.lastUsed
	tc.touch(60)
	if run.lastUsed != before {
		t.Errorf("touching a segment past the run's limit marked it used")
	}

	// exited runs that didn't finish by themselves are dropped
	tc.runs = append(tc.runs, testRun(100, 99, 200, now, true))
	tc.runs[1].stopped = true
	if states := tc.refresh(now); len(states) != 1 {
		t.Errorf("kept a stopped run: %+v", states)
	}
}

func TestPaceRunAheadOfViewers(t *testing.T) {
	var signals []bool
	old := signalRun
	signalRun = func(_ *ffmpegRun, pause bool) error {
		signals = append(signals, pause)
		return nil
	}
	t.Cleanup(func() { signalRun = old })

	now := time.Now()
	run := testRun(0, pauseAheadSegments-1, 1000, now, false)
	run.pace(now)
	if run.paused {
		t.Fatal("paused a run less than pauseAheadSegments ahead")
	}
	run.head = pauseAheadSegments
	run.pace(now)
	if !run.paused {
		t.Fatal("didn't pause a run pauseAheadSegments ahead of its viewer")
	}

	// still too far ahead: stays paused
	run.view(pauseAheadSegments - resumeAheadSegments)
	if !run.paused {
		t.Fatal("resumed a run still resumeAheadSegments ahead")
	}
	// the viewer came close: goes on
	run.view(pauseAheadSegments - resumeAheadSegments + 1)
	if run.paused {
		t.Fatal("didn't resume a run the viewer came close to")
	}
	if want := []bool{true, false}; !slices.Equal(signals, want) {
		t.Errorf("signals = %v, want %v", signals, want)
	}

	// an exited run isn't signalled
	exited := testRun(0, pauseAheadSegments, 1000, now, true)
	exited.pace(now)
	if exited.paused || len(signals) != 2 {
		t.Error("signalled an exited run")
	}
}

func TestPaceWithoutPausing(t *testing.T) {
	old := signalRun
	signalRun = func(*ffmpegRun, bool) error { return errors.ErrUnsupported }
	t.Cleanup(func() { signalRun = old })

	run := testRun(0, pauseAheadSegments, 1000, time.Now(), false)
	run.pace(time.Now())
	if run.paused {
		t.Error("marked a run paused that the platform couldn't pause")
	}
}

func TestLogSpeed(t *testing.T) {
	var log strings.Builder
	start := time.Now()
	run := testRun(0, speedLogSegments-2, 1000, start, false)
	run.log, run.markHead, run.markTime = &log, -1, start

	run.logSpeed(start.Add(time.Minute))
	if log.Len() != 0 {
		t.Fatalf("logged before speedLogSegments: %q", log.String())
	}
	// 30 segments of 4s in 60s: 2x
	run.head = speedLogSegments - 1
	run.logSpeed(start.Add(time.Minute))
	if got := log.String(); !strings.Contains(got, "segments 0-29 at 2.00x realtime") {
		t.Errorf("log = %q", got)
	}
	if run.markHead != run.head {
		t.Errorf("markHead = %d, want %d", run.markHead, run.head)
	}
}

func TestWaitForSegment(t *testing.T) {
	dir := t.TempDir()
	tc := &transcode{dir: dir, manifest: streamManifest{Duration: 20}}
	if err := os.WriteFile(filepath.Join(dir, segmentName(2)), []byte("ts"), 0644); err != nil {
		t.Fatal(err)
	}

	// already written: no ffmpeg needed
	if err := tc.waitForSegment(context.Background(), 2, time.Now().Add(time.Second)); err != nil {
		t.Fatal(err)
	}
	if len(tc.runs) != 0 {
		t.Fatal("started ffmpeg for a segment on disk")
	}
	for _, seg := range []int{-1, 5} {
		if err := tc.waitForSegment(context.Background(), seg, time.Now().Add(time.Second)); !errors.Is(err, errSegmentMissing) {
			t.Errorf("segment %d of 5: err = %v, want errSegmentMissing", seg, err)
		}
	}

	// a cancelled request doesn't start ffmpeg
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := tc.waitForSegment(ctx, 3, time.Now().Add(time.Second)); !errors.Is(err, context.Canceled) || len(tc.runs) != 0 {
		t.Errorf("cancelled request: err = %v, runs = %d", err, len(tc.runs))
	}

	tc.err = errors.New("exit status 1")
	if err := tc.waitForSegment(context.Background(), 3, time.Now().Add(time.Second)); err != tc.err {
		t.Errorf("failed transcode: err = %v", err)
	}
}

func TestTranscodeArgs(t *testing.T) {
	t.Setenv("TRANSCODE_ENCODER", "amf")
	video := streamManifest{Kind: kindVideo, Source: "in.mkv", BurnIndex: -1, AudioIndex: -1}
	args := strings.Join(transcodeArgs("out", video, 0), " ")
	for _, want := range []string{
		"-map 0:v:0", "-b:v 6M", "-maxrate 8M", "-forced_idr 1",
		"-hls_time 4", "-start_number 0", "-hls_flags temp_file",
		// the input may only be read as a local file
		"-protocol_whitelist file -i in.mkv",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args missing %q: %s", want, args)
		}
	}
	// the audio is its own rendition
	if strings.Contains(args, "-c:a") || strings.Contains(args, "-map 0:2") {
		t.Errorf("the picture's transcode has audio: %s", args)
	}
	if strings.Contains(args, "-ss") || strings.Contains(args, "-output_ts_offset") {
		t.Errorf("a run from the start seeks: %s", args)
	}
	// ffmpeg's playlist must not replace the one listing every segment
	if strings.HasSuffix(args, playlistFile) {
		t.Errorf("ffmpeg writes the served playlist: %s", args)
	}

	resumed := strings.Join(transcodeArgs("out", video, 150), " ")
	// each run has its own ffmpeg playlist, so runs at the same time don't share one
	if !strings.HasSuffix(args, "ffmpeg-0.m3u8") || !strings.HasSuffix(resumed, "ffmpeg-150.m3u8") {
		t.Errorf("runs don't write their own ffmpeg playlist: %s / %s", args, resumed)
	}
	for _, want := range []string{"-ss 600 -protocol_whitelist file -i in.mkv", "-output_ts_offset 600", "-start_number 150"} {
		if !strings.Contains(resumed, want) {
			t.Errorf("resumed args missing %q: %s", want, resumed)
		}
	}

	if strings.Contains(args, "-map 0:-1") {
		t.Errorf("mapped a missing audio track: %s", args)
	}
}

func TestAudioTranscodeArgs(t *testing.T) {
	t.Setenv("TRANSCODE_ENCODER", "nvenc")
	audio := streamManifest{Kind: kindAudio, Source: "in.mkv", BurnIndex: -1, AudioIndex: 2, VideoCodec: "hevc"}
	args := strings.Join(transcodeArgs("out", audio, 0), " ")
	for _, want := range []string{"-protocol_whitelist file -i in.mkv", "-map 0:2", "-vn", "-c:a aac", "-ac 2",
		"-hls_time 4", "-start_number 0", "-hls_flags temp_file"} {
		if !strings.Contains(args, want) {
			t.Errorf("audio args missing %q: %s", want, args)
		}
	}
	// nothing of the picture: no encoder, no GPU
	for _, bad := range []string{"-c:v", "-hwaccel", "-force_key_frames", "-vf"} {
		if strings.Contains(args, bad) {
			t.Errorf("audio args contain %q: %s", bad, args)
		}
	}
	resumed := strings.Join(transcodeArgs("out", audio, 150), " ")
	for _, want := range []string{"-ss 600 -protocol_whitelist file -i in.mkv", "-output_ts_offset 600", "-start_number 150"} {
		if !strings.Contains(resumed, want) {
			t.Errorf("resumed audio args missing %q: %s", want, resumed)
		}
	}
}

func TestOutputSize(t *testing.T) {
	for _, tt := range []struct{ w, h, wantW, wantH int }{
		{1920, 1080, 1920, 1080},
		{1280, 720, 1280, 720},
		{3840, 2160, 1920, 1080},
		// scope films keep their shape
		{3840, 1600, 1920, 800},
		{4096, 2160, 1920, 1012},
		{0, 0, 0, 0},
	} {
		if w, h := outputSize(tt.w, tt.h); w != tt.wantW || h != tt.wantH {
			t.Errorf("outputSize(%d, %d) = %d, %d, want %d, %d", tt.w, tt.h, w, h, tt.wantW, tt.wantH)
		}
	}
}

// a 4K HDR movie is decoded and scaled on the GPU, tone mapped through OpenCL, and only then has
// anything drawn on it
func TestTranscodeArgs4KHDR(t *testing.T) {
	t.Setenv("TRANSCODE_ENCODER", "nvenc")
	t.Setenv("TRANSCODE_HWACCEL", "")
	movie := streamManifest{Kind: kindVideo, Source: "in.mkv", BurnIndex: -1, AudioIndex: -1,
		VideoCodec: "hevc", PixFmt: "yuv420p10le", Width: 3840, Height: 2160, HDR: true}
	args := strings.Join(transcodeArgs("out", movie, 0), " ")
	picture := "scale_cuda=w=1920:h=1080:format=p010le,hwdownload," + openCLToneMapFilter
	for _, want := range []string{
		"-hwaccel cuda -init_hw_device opencl=ocl -filter_hw_device ocl -hwaccel_output_format cuda -protocol_whitelist",
		"-vf " + picture + ",format=nv12",
	} {
		if !strings.Contains(args, want) {
			t.Errorf("args missing %q: %s", want, args)
		}
	}
	if strings.Contains(args, "zscale") {
		t.Errorf("tone mapped on the CPU: %s", args)
	}

	// a text subtitle is drawn at the smaller size, after the tone mapping
	movie.BurnIndex = 3
	movie.Subtitles = []subtitleTrack{{Index: 3, SubIndex: 0}, {Index: 4, SubIndex: 1, Image: true}}
	movie.BurnFile, movie.FontsDir = "/cache/x/sub-0.ass", "/cache/x/fonts"
	args = strings.Join(transcodeArgs("out", movie, 0), " ")
	want := "-vf " + picture + ",subtitles=filename=/cache/x/sub-0.ass:fontsdir=/cache/x/fonts,format=nv12"
	if !strings.Contains(args, want) {
		t.Errorf("args missing %q: %s", want, args)
	}

	// a picture subtitle is scaled to the smaller size and laid over the scaled picture
	movie.BurnIndex = 4
	args = strings.Join(transcodeArgs("out", movie, 0), " ")
	want = "-filter_complex [0:v:0]" + picture + "[video];[0:4]scale=1920:1080[sub];[video][sub]overlay=eof_action=pass,format=nv12[out]"
	if !strings.Contains(args, want) {
		t.Errorf("args missing %q: %s", want, args)
	}
}

func TestPictureFor(t *testing.T) {
	t.Setenv("TRANSCODE_HWACCEL", "")
	sdr4K := streamManifest{VideoCodec: "hevc", PixFmt: "yuv420p10le", Width: 3840, Height: 2160}
	episode := streamManifest{VideoCodec: "h264", PixFmt: "yuv420p", Width: 1920, Height: 1080}
	hi10p := streamManifest{VideoCodec: "h264", PixFmt: "yuv420p10le", Width: 1920, Height: 1080}
	av1 := streamManifest{VideoCodec: "av1", PixFmt: "yuv420p10le", Width: 1920, Height: 1080}
	hdr4K := sdr4K
	hdr4K.HDR = true

	for _, tt := range []struct {
		name     string
		manifest streamManifest
		encoder  string
		cpuAfter bool
		input    string
		filters  string
		onGPU    bool
	}{
		// nothing for the CPU to do: the frames never leave the GPU
		{"4K SDR", sdr4K, "nvenc", false, "-hwaccel cuda -hwaccel_output_format cuda",
			"scale_cuda=w=1920:h=1080:format=nv12", true},
		{"1080p", episode, "nvenc", false, "-hwaccel cuda -hwaccel_output_format cuda", "scale_cuda=format=nv12", true},
		// a subtitle is drawn on the CPU
		{"1080p burning", episode, "nvenc", true, "-hwaccel cuda -hwaccel_output_format cuda",
			"scale_cuda=format=nv12,hwdownload,format=nv12", false},
		// NVDEC can't: H.264 10-bit and AV1 on the 1050 Ti
		{"Hi10P", hi10p, "nvenc", false, "", "", false},
		{"AV1", av1, "nvenc", false, "", "", false},
		// a manifest from before the pixel format was kept decodes on the CPU
		{"unknown format", streamManifest{VideoCodec: "hevc", Width: 1920, Height: 1080}, "nvenc", false, "", "", false},
		// HDR without NVENC tone maps on the CPU
		{"4K HDR libx264", hdr4K, "libx264", false, "", "scale=1920:1080," + toneMapFilter, false},
	} {
		p := pictureFor(tt.manifest, tt.encoder, tt.cpuAfter)
		if got := strings.Join(p.input, " "); got != tt.input || p.filters != tt.filters || p.onGPU != tt.onGPU {
			t.Errorf("%s: pictureFor = %q, %q, %v, want %q, %q, %v", tt.name, got, p.filters, p.onGPU, tt.input, tt.filters, tt.onGPU)
		}
	}

	// HDR the GPU can't decode still tone maps through OpenCL
	t.Setenv("TRANSCODE_HWACCEL", "none")
	p := pictureFor(hdr4K, "nvenc", false)
	if got := strings.Join(p.input, " "); got != "-init_hw_device opencl=ocl -filter_hw_device ocl" ||
		p.filters != "scale=1920:1080,"+openCLToneMapFilter {
		t.Errorf("HDR decoded on the CPU: %q, %q", got, p.filters)
	}
}

// NVENC takes CUDA frames as they are, so no format filter follows them
func TestTranscodeArgsOnGPU(t *testing.T) {
	t.Setenv("TRANSCODE_ENCODER", "nvenc")
	t.Setenv("TRANSCODE_HWACCEL", "")
	episode := streamManifest{Kind: kindVideo, Source: "in.mkv", BurnIndex: -1, AudioIndex: -1,
		VideoCodec: "h264", PixFmt: "yuv420p", Width: 1920, Height: 1080}
	args := strings.Join(transcodeArgs("out", episode, 0), " ")
	if !strings.Contains(args, "-vf scale_cuda=format=nv12 -c:v h264_nvenc") {
		t.Errorf("args = %s", args)
	}
}

func TestTranscodeEncoder(t *testing.T) {
	t.Setenv("TRANSCODE_ENCODER", "")
	def := "libx264"
	if runtime.GOOS == "windows" {
		def = "amf"
	}
	if got := transcodeEncoder(); got != def {
		t.Errorf("default = %q, want %q", got, def)
	}

	t.Setenv("TRANSCODE_ENCODER", "bogus")
	if got := transcodeEncoder(); got != def {
		t.Errorf("unknown encoder = %q, want the default %q", got, def)
	}

	t.Setenv("TRANSCODE_ENCODER", "vaapi")
	t.Setenv("TRANSCODE_VAAPI_DEVICE", "")
	args := strings.Join(transcodeArgs("out", streamManifest{Kind: kindVideo, Source: "in.mkv", BurnIndex: -1, AudioIndex: -1}, 0), " ")
	for _, want := range []string{"-vaapi_device /dev/dri/renderD128", "format=nv12,hwupload", "-c:v h264_vaapi", "-maxrate 8M"} {
		if !strings.Contains(args, want) {
			t.Errorf("vaapi args missing %q: %s", want, args)
		}
	}
	// the device has to be set up before the input
	if strings.Index(args, "-vaapi_device") > strings.Index(args, "-i in.mkv") {
		t.Errorf("-vaapi_device after the input: %s", args)
	}

	t.Setenv("TRANSCODE_ENCODER", "nvenc")
	args = strings.Join(transcodeArgs("out", streamManifest{Source: "in.mkv", BurnIndex: -1, AudioIndex: 1}, 0), " ")
	for _, want := range []string{"-vf format=nv12 ", "-c:v h264_nvenc", "-forced-idr 1", "-maxrate 8M", "-force_key_frames"} {
		if !strings.Contains(args, want) {
			t.Errorf("nvenc args missing %q: %s", want, args)
		}
	}
	if strings.Contains(args, "-vaapi_device") {
		t.Errorf("nvenc args contain -vaapi_device: %s", args)
	}

	t.Setenv("TRANSCODE_ENCODER", "libx264")
	args = strings.Join(transcodeArgs("out", streamManifest{Source: "in.mkv", BurnIndex: -1, AudioIndex: 1}, 0), " ")
	for _, want := range []string{"-c:v libx264", "-preset veryfast", "-maxrate 8M", "-force_key_frames"} {
		if !strings.Contains(args, want) {
			t.Errorf("libx264 args missing %q: %s", want, args)
		}
	}
	for _, bad := range []string{"-vaapi_device", "-forced_idr", "h264_amf"} {
		if strings.Contains(args, bad) {
			t.Errorf("libx264 args contain %q: %s", bad, args)
		}
	}
}

func TestTranscodeArgsBurnIn(t *testing.T) {
	manifest := streamManifest{Source: "in.mkv", AudioIndex: 1, BurnIndex: 4, Width: 1920, Height: 1080,
		Subtitles: []subtitleTrack{{Index: 3, SubIndex: 0}, {Index: 4, SubIndex: 1, Image: true}}}
	for encoder, chain := range map[string]string{
		"libx264": "overlay=eof_action=pass,format=yuv420p[out]",
		"nvenc":   "overlay=eof_action=pass,format=nv12[out]",
		// the overlay has to happen before the frames go to the GPU
		"vaapi": "overlay=eof_action=pass,format=nv12,hwupload[out]",
	} {
		t.Setenv("TRANSCODE_ENCODER", encoder)
		args := strings.Join(transcodeArgs("out", manifest, 0), " ")
		for _, want := range []string{"-filter_complex [0:4]scale=1920:1080[sub];[0:v:0][sub]" + chain, "-map [out]"} {
			if !strings.Contains(args, want) {
				t.Errorf("%s args missing %q: %s", encoder, want, args)
			}
		}
		if strings.Contains(args, "-vf") || strings.Contains(args, "-map 0:v:0") {
			t.Errorf("%s args use -vf with burn in: %s", encoder, args)
		}
	}
}

func TestImageBurnFilterWithoutSize(t *testing.T) {
	// a manifest saved before the video's size was kept still burns in
	got := imageBurnFilter(streamManifest{BurnIndex: 4}, "", "format=yuv420p")
	want := "[0:4][0:v:0]scale2ref[sub][video];[video][sub]overlay=eof_action=pass,format=yuv420p[out]"
	if got != want {
		t.Errorf("imageBurnFilter = %q, want %q", got, want)
	}
	// the picture's filters (frames coming down from the GPU) still run first
	got = imageBurnFilter(streamManifest{BurnIndex: 4}, "hwdownload,format=nv12", "format=yuv420p")
	want = "[0:v:0]hwdownload,format=nv12[picture];[0:4][picture]scale2ref[sub][video];[video][sub]overlay=eof_action=pass,format=yuv420p[out]"
	if got != want {
		t.Errorf("imageBurnFilter = %q, want %q", got, want)
	}
}

func TestTranscodeArgsTextBurnIn(t *testing.T) {
	t.Setenv("TRANSCODE_ENCODER", "libx264")
	manifest := streamManifest{Source: "in.mkv", AudioIndex: 1, BurnIndex: 3,
		Subtitles: []subtitleTrack{{Index: 3, SubIndex: 0}, {Index: 4, SubIndex: 1, Image: true}}}

	args := transcodeArgs("out", manifest, 0)
	joined := strings.Join(args, " ")
	if !strings.Contains(joined, "-vf subtitles=filename=in.mkv:si=0,format=yuv420p") {
		t.Errorf("args don't draw the subtitle: %s", joined)
	}
	if strings.Contains(joined, "setpts") || strings.Contains(joined, "-filter_complex") {
		t.Errorf("a run from the start shifts frames or overlays: %s", joined)
	}

	// a run from a seek moves the frames to their time in the file while libass draws
	resumed := strings.Join(transcodeArgs("out", manifest, 10), " ")
	want := "-vf setpts=PTS+40/TB,subtitles=filename=in.mkv:si=0,setpts=PTS-40/TB,format=yuv420p"
	if !strings.Contains(resumed, want) {
		t.Errorf("resumed args missing %q: %s", want, resumed)
	}

	// one extracted from the file is drawn from there, with the file's fonts, not read from the file
	extracted := manifest
	extracted.BurnFile, extracted.FontsDir = "D:/cache/ab/sub-0.ass", "D:/cache/ab/fonts"
	got := strings.Join(transcodeArgs("out", extracted, 10), " ")
	want = `-vf setpts=PTS+40/TB,subtitles=filename=D\\:/cache/ab/sub-0.ass:fontsdir=D\\:/cache/ab/fonts,setpts=PTS-40/TB,format=yuv420p`
	if !strings.Contains(got, want) {
		t.Errorf("extracted subtitle args missing %q: %s", want, got)
	}

	// a subtitle the file doesn't have is never burned
	missing := manifest
	missing.BurnIndex = 9
	if got := strings.Join(transcodeArgs("out", missing, 0), " "); strings.Contains(got, "subtitles=") {
		t.Errorf("burned a missing subtitle: %s", got)
	}
}

func TestEscapeFilterValue(t *testing.T) {
	for in, want := range map[string]string{
		"/media/anime/show.mkv": "/media/anime/show.mkv",
		// a drive letter's colon is escaped for the option, the backslash it adds for the graph
		"D:/Media/a, b [x].mkv": `D\\:/Media/a\, b \[x\].mkv`,
		"/media/it's.mkv":       `/media/it\\\'s.mkv`,
		"/media/semi;colon.mkv": `/media/semi\;colon.mkv`,
	} {
		if got := escapeFilterValue(in); got != want {
			t.Errorf("escapeFilterValue(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVariantRe(t *testing.T) {
	for v, want := range map[string]bool{
		"v": true, "v-b5": true, "a1": true, "a12": true,
		"a-1": false, "a2-b5": false, "v-b": false, "v-b-1": false, "b5": false, "v-b5-b6": false,
		"v/b5": false, "a": false, "va1": false,
	} {
		if got := variantRe.MatchString(v); got != want {
			t.Errorf("variantRe(%q) = %v, want %v", v, got, want)
		}
	}
}

func TestHwaccelFor(t *testing.T) {
	t.Setenv("TRANSCODE_HWACCEL", "")
	if got := hwaccelFor("hevc", "yuv420p10le", "libx264"); got != "" {
		t.Errorf("hevc should decode on the CPU without NVENC, got %q", got)
	}
	// with NVENC, NVDEC decodes what the 1050 Ti can
	for _, src := range [][2]string{{"hevc", "yuv420p10le"}, {"hevc", "yuv420p"}, {"h264", "yuv420p"}, {"vp9", "yuv420p10le"}} {
		if got := hwaccelFor(src[0], src[1], "nvenc"); got != "cuda" {
			t.Errorf("%s %s with nvenc = %q, want cuda", src[0], src[1], got)
		}
	}
	for _, src := range [][2]string{{"av1", "yuv420p10le"}, {"h264", "yuv420p10le"}, {"hevc", "yuv444p"}, {"hevc", ""}, {"mpeg4", "yuv420p"}} {
		if got := hwaccelFor(src[0], src[1], "nvenc"); got != "" {
			t.Errorf("%s %s with nvenc = %q, NVDEC can't decode it", src[0], src[1], got)
		}
	}

	t.Setenv("TRANSCODE_HWACCEL", "vaapi")
	if got := hwaccelFor("av1", "yuv420p", "vaapi"); got != "vaapi" {
		t.Errorf("override not used: %q", got)
	}
	if got := hwaccelFor("h264", "yuv420p", "vaapi"); got != "" {
		t.Errorf("override applied to h264: %q", got)
	}

	t.Setenv("TRANSCODE_HWACCEL", "none")
	if got := hwaccelFor("av1", "yuv420p", "libx264"); got != "" {
		t.Errorf("none should disable it, got %q", got)
	}
	if got := hwaccelFor("hevc", "yuv420p", "nvenc"); got != "" {
		t.Errorf("none should disable it with nvenc, got %q", got)
	}

	args := strings.Join(transcodeArgs("out", streamManifest{Source: "in.mkv", BurnIndex: -1, VideoCodec: "av1", AudioIndex: 1}, 0), " ")
	if strings.Contains(args, "-hwaccel") {
		t.Errorf("hwaccel added while disabled: %s", args)
	}
}

func TestGetTranscodeReusesSegments(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "episode-1-a1")
	manifest := streamManifest{Source: "in.mkv", Duration: 30, AudioIndex: 1}

	h := NewHandler(nil)
	if _, err := h.getTranscode("episode-1-a1", dir, manifest); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(dir, playlistFile)) || !fileExists(filepath.Join(dir, manifestFile)) {
		t.Fatal("playlist and manifest not written")
	}
	if err := os.WriteFile(filepath.Join(dir, segmentName(0)), []byte("ts"), 0644); err != nil {
		t.Fatal(err)
	}

	// a restarted server finds the folder and keeps its segments
	if _, err := NewHandler(nil).getTranscode("episode-1-a1", dir, manifest); err != nil {
		t.Fatal(err)
	}
	if !fileExists(filepath.Join(dir, segmentName(0))) {
		t.Fatal("segments from the same file were thrown away")
	}

	// a replaced file starts over
	manifest.Duration = 31
	if _, err := NewHandler(nil).getTranscode("episode-1-a1", dir, manifest); err != nil {
		t.Fatal(err)
	}
	if fileExists(filepath.Join(dir, segmentName(0))) {
		t.Fatal("segments from a different file were kept")
	}

	// folders from before playlists were written up front have no source or duration
	if sameSource(streamManifest{AudioIndex: 1}, manifest) {
		t.Fatal("old folder treated as the same source")
	}
	burned := manifest
	burned.BurnIndex = 4
	if sameSource(burned, manifest) {
		t.Fatal("a burned in subtitle treated as the same transcode")
	}
}
