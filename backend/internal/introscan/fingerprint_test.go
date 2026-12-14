package introscan

import (
	"context"
	"fmt"
	"math"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestParseRaw(t *testing.T) {
	got := parseRaw([]byte{1, 0, 0, 0, 0xff, 0xff, 0xff, 0xff, 9})
	if len(got) != 2 || got[0] != 1 || got[1] != math.MaxUint32 {
		t.Errorf("parseRaw = %v, want [1 4294967295] (a trailing partial point dropped)", got)
	}
}

func TestScanLength(t *testing.T) {
	cases := map[float64]float64{0: 600, 300: 120, 1320: 330, 2700: 600, 7200: 600}
	for duration, want := range cases {
		if got := scanLength(duration); got != want {
			t.Errorf("scanLength(%v) = %v, want %v", duration, got, want)
		}
	}
}

/*
Fingerprints made-up episodes with the real ffmpeg: noise of different lengths, then the same
40 s tune, then more noise. Skipped where ffmpeg has no Chromaprint (Windows "essentials"
builds); the Docker image's has
*/
func TestFingerprintFindsARealIntro(t *testing.T) {
	if !Available() {
		t.Skip("ffmpeg has no Chromaprint")
	}
	dir := t.TempDir()
	const tune = "aevalsrc=exprs='0.4*sin(2*PI*t*(220+110*floor(mod(t*2\\,8))))+0.3*sin(2*PI*t*(330+55*floor(mod(t*3\\,5))))':d=40:s=44100"
	colds := []int{5, 30, 70}
	paths := make([]string, len(colds))
	for i, cold := range colds {
		paths[i] = filepath.Join(dir, fmt.Sprintf("ep%d.wav", i))
		// each episode's own sound around the tune: chirps no other episode has (noise won't do,
		// pink noise sounds the same to Chromaprint whatever its seed)
		own := func(d int, k float64) string {
			return fmt.Sprintf("aevalsrc=exprs='0.4*sin(2*PI*t*(250+400*abs(sin(t*%.3f))))+0.2*sin(2*PI*t*(900+300*abs(cos(t*%.3f))))':d=%d:s=44100",
				k, k*1.7, d)
		}
		filter := fmt.Sprintf("%s[a];%s[b];%s[c];[a][b][c]concat=n=3:v=0:a=1",
			own(cold, 0.31+0.23*float64(i)), tune, own(120, 0.53+0.19*float64(i)))
		cmd := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error", "-y", "-filter_complex", filter, paths[i])
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("making %s: %v: %s", paths[i], err, out)
		}
	}

	fps := make([][]uint32, len(paths))
	for i, p := range paths {
		fp, err := Fingerprint(context.Background(), p)
		if err != nil {
			t.Fatal(err)
		}
		fps[i] = fp
	}
	for i, r := range Season(fps) {
		if r == nil {
			t.Errorf("episode %d: no intro found", i)
			continue
		}
		t.Logf("episode %d: intro %.1f-%.1f", i, r.Start, r.End)
		if math.Abs(r.Start-float64(colds[i])) > 3 || math.Abs(r.Len()-40) > 4 {
			t.Errorf("episode %d: intro %.1f-%.1f, want about %d-%d", i, r.Start, r.End, colds[i], colds[i]+40)
		}
	}
}
