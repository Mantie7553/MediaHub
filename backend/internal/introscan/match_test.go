package introscan

import (
	"math"
	"math/rand"
	"testing"
)

// random points: no two stretches of them sound alike
func noise(r *rand.Rand, n int) []uint32 {
	out := make([]uint32, n)
	for i := range out {
		out[i] = r.Uint32()
	}
	return out
}

// an episode: noise with the intro laid in at a time, a few of its points a bit off
func fakeEpisode(r *rand.Rand, intro []uint32, atSecs, totalSecs float64) []uint32 {
	fp := noise(r, int(totalSecs/pointSecs))
	at := int(atSecs / pointSecs)
	for i, v := range intro {
		if r.Intn(10) == 0 {
			v ^= 1 << uint(r.Intn(32)) // one bit off, as a re-encode gives
		}
		fp[at+i] = v
	}
	return fp
}

func secs(n float64) int { return int(n / pointSecs) }

func near(got, want float64) bool { return math.Abs(got-want) < 1 }

func TestCompareFindsTheSharedIntro(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	intro := noise(r, secs(90))
	// a cold open of different lengths before it
	a := fakeEpisode(r, intro, 30, 600)
	b := fakeEpisode(r, intro, 95, 600)
	ra, rb, ok := Compare(a, b)
	if !ok {
		t.Fatal("no intro found")
	}
	if !near(ra.Start, 30) || !near(ra.End, 120) || !near(rb.Start, 95) || !near(rb.End, 185) {
		t.Errorf("a %+v, b %+v; want 30-120 and 95-185", ra, rb)
	}
}

func TestCompareWithNothingShared(t *testing.T) {
	r := rand.New(rand.NewSource(2))
	if _, _, ok := Compare(noise(r, secs(600)), noise(r, secs(600))); ok {
		t.Error("found an intro in noise")
	}
}

func TestCompareIgnoresShortAndLongRuns(t *testing.T) {
	r := rand.New(rand.NewSource(3))
	short := noise(r, secs(8)) // a sting, not an intro
	if _, _, ok := Compare(fakeEpisode(r, short, 10, 300), fakeEpisode(r, short, 40, 300)); ok {
		t.Error("an 8 s match counted as an intro")
	}
	long := noise(r, secs(200)) // a rerun of the same episode, not an intro
	if _, _, ok := Compare(fakeEpisode(r, long, 10, 300), fakeEpisode(r, long, 20, 300)); ok {
		t.Error("a 200 s match counted as an intro")
	}
}

func TestCompareBridgesAQuietBeat(t *testing.T) {
	r := rand.New(rand.NewSource(4))
	intro := noise(r, secs(60))
	a := fakeEpisode(r, intro, 20, 400)
	b := fakeEpisode(r, intro, 50, 400)
	// 2 s in the middle of b's intro sound different
	gap := secs(2)
	mid := secs(50) + len(intro)/2
	copy(b[mid:mid+gap], noise(r, gap))
	ra, _, ok := Compare(a, b)
	if !ok || !near(ra.Len(), 60) {
		t.Errorf("found %v %+v, want the whole 60 s", ok, ra)
	}
}

func TestSeason(t *testing.T) {
	r := rand.New(rand.NewSource(5))
	intro := noise(r, secs(45))
	fps := [][]uint32{
		fakeEpisode(r, intro, 0, 300),
		fakeEpisode(r, intro, 62, 300),
		nil,                            // couldn't be read
		noise(r, secs(300)),            // a special with no intro
		fakeEpisode(r, intro, 10, 300), // only matches episodes two away
	}
	got := Season(fps)
	wantStart := []float64{0, 62, -1, -1, 10}
	for i, want := range wantStart {
		switch {
		case want < 0 && got[i] != nil:
			t.Errorf("episode %d: found %+v, want none", i, *got[i])
		case want >= 0 && (got[i] == nil || !near(got[i].Start, want) || !near(got[i].Len(), 45)):
			t.Errorf("episode %d: %v, want 45 s from %v", i, got[i], want)
		}
	}
}

func TestSeasonCredits(t *testing.T) {
	r := rand.New(rand.NewSource(6))
	// an ending song longer than any intro
	credits := noise(r, secs(150))
	fps := [][]uint32{
		fakeEpisode(r, credits, 100, 300),
		fakeEpisode(r, credits, 120, 300),
		noise(r, secs(300)), // a finale with its own ending
	}
	got := SeasonCredits(fps)
	for i, want := range []float64{100, 120} {
		if got[i] == nil || !near(got[i].Start, want) || !near(got[i].Len(), 150) {
			t.Errorf("episode %d: %v, want 150 s from %v", i, got[i], want)
		}
	}
	if got[2] != nil {
		t.Errorf("finale: found %+v, want none", *got[2])
	}
	// the intro bounds wouldn't take it
	if Season(fps)[0] != nil {
		t.Error("150 s counted as an intro")
	}
}
