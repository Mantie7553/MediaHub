/*
Package introscan finds the intros and credits of TV episodes that have no chapters and no
AniSkip times, the way Jellyfin's intro skipper does: an intro is the stretch of audio a season's
episodes share near their start, the credits the one they share near their end. Each episode's
start and end are fingerprinted with Chromaprint (ffmpeg's chromaprint muxer), and neighbouring
episodes are compared for their longest common run
*/
package introscan

import (
	"math/bits"
	"sort"
)

const (
	// how long one Chromaprint point covers, in seconds
	pointSecs = 0.1238
	// two points this close (in differing bits) are the same sound
	maxBitDiff = 6
	// a run carries on over a gap this long, in seconds: a quiet beat in an intro
	maxGapSecs = 3.5
	// what counts as an intro, in seconds
	minIntroSecs = 15.0
	maxIntroSecs = 120.0
	// what counts as the credits: a whole ending song, or a show's credits roll
	minCreditsSecs = 15.0
	maxCreditsSecs = 240.0
	// the most offsets between two episodes tried, the likeliest first
	maxShifts = 64
)

// Range is where an intro is in one episode, in seconds from its start
type Range struct {
	Start float64
	End   float64
}

// Len is how long the range is
func (r Range) Len() float64 { return r.End - r.Start }

/*
Function:	shifts
Purpose:	the offsets (b's index minus a's) at which a and b have identical points, the ones
with the most first. Points heard in many places (silence) only count a few times
*/
func shifts(a, b []uint32) []int {
	index := map[uint32][]int{}
	for j, v := range b {
		if len(index[v]) < 8 {
			index[v] = append(index[v], j)
		}
	}
	count := map[int]int{}
	for i, v := range a {
		for _, j := range index[v] {
			count[j-i]++
		}
	}
	out := make([]int, 0, len(count))
	for s, n := range count {
		if n >= 2 {
			out = append(out, s)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if count[out[i]] != count[out[j]] {
			return count[out[i]] > count[out[j]]
		}
		return out[i] < out[j]
	})
	if len(out) > maxShifts {
		out = out[:maxShifts]
	}
	return out
}

// how many points around one its match is judged over, about a second: unrelated sound has a
// close point every few seconds by chance, a shared intro is close all along
const window = 8

/*
Function:	longestRun
Purpose:	the longest stretch where a and b (b moved by shift) sound the same, allowing short
gaps. A point matches when the points around it differ by maxBitDiff bits or fewer on average.
Returns the first and last matching index in a, and false when nothing matches
*/
func longestRun(a, b []uint32, shift int) (int, int, bool) {
	gapSecs, perPoint := maxGapSecs, pointSecs
	maxGap := int(gapSecs / perPoint)
	from := max(0, -shift)
	to := min(len(a), len(b)-shift)
	if to <= from {
		return 0, -1, false
	}
	// sums[k] is the bits differing over the first k overlapping points
	sums := make([]int, to-from+1)
	for i := from; i < to; i++ {
		sums[i-from+1] = sums[i-from] + bits.OnesCount32(a[i]^b[i+shift])
	}
	bestStart, bestEnd, found := 0, -1, false
	runStart, last := -1, -1
	for i := from; i < to; i++ {
		lo, hi := max(i-window/2, from), min(i+window/2, to)
		if sums[hi-from]-sums[lo-from] > maxBitDiff*(hi-lo) {
			continue
		}
		if runStart < 0 || i-last > maxGap {
			runStart = i
		}
		last = i
		if !found || last-runStart > bestEnd-bestStart {
			bestStart, bestEnd, found = runStart, last, true
		}
	}
	return bestStart, bestEnd, found
}

// how long a shared run may be to count, in seconds
type bounds struct{ min, max float64 }

var (
	introBounds   = bounds{minIntroSecs, maxIntroSecs}
	creditsBounds = bounds{minCreditsSecs, maxCreditsSecs}
)

/*
Function:	Compare
Purpose:	the intro two episodes share: their longest common run between minIntroSecs and
maxIntroSecs long, where it is in each. False when they share none
Params:
  - a, b: the episodes' fingerprints
*/
func Compare(a, b []uint32) (Range, Range, bool) {
	return compareWithin(a, b, introBounds)
}

/*
Function:	compareWithin
Purpose:	the longest common run of two fingerprints whose length is within the bounds, where it
is in each. False when they share none
*/
func compareWithin(a, b []uint32, within bounds) (Range, Range, bool) {
	var ra, rb Range
	found := false
	for _, shift := range shifts(a, b) {
		start, end, ok := longestRun(a, b, shift)
		if !ok {
			continue
		}
		r := Range{float64(start) * pointSecs, float64(end+1) * pointSecs}
		if r.Len() < within.min || r.Len() > within.max {
			continue
		}
		if !found || r.Len() > ra.Len() {
			ra = r
			rb = Range{float64(start+shift) * pointSecs, float64(end+1+shift) * pointSecs}
			found = true
		}
	}
	return ra, rb, found
}

/*
Function:	Season
Purpose:	each episode's intro, from the fingerprint of its start and its season's. nil for an
episode with none
Params:
  - fps: the season's fingerprints in episode order; nil for an episode that couldn't be read
*/
func Season(fps [][]uint32) []*Range { return season(fps, introBounds) }

/*
Function:	SeasonCredits
Purpose:	each episode's credits, from the fingerprint of its end and its season's, in seconds
from where that fingerprint starts. nil for an episode with none
Params:
  - fps: the season's end fingerprints in episode order; nil for one that couldn't be read
*/
func SeasonCredits(fps [][]uint32) []*Range { return season(fps, creditsBounds) }

/*
Function:	season
Purpose:	the run each episode shares with its season: every episode is compared with the next,
and one that matched neither neighbour with the others (a few at most). An episode keeps the
longest run it was found to share. nil for an episode with none
*/
func season(fps [][]uint32, within bounds) []*Range {
	out := make([]*Range, len(fps))
	keep := func(i int, r Range) {
		if out[i] == nil || r.Len() > out[i].Len() {
			out[i] = &r
		}
	}
	try := func(i, j int) {
		if len(fps[i]) == 0 || len(fps[j]) == 0 {
			return
		}
		if ri, rj, ok := compareWithin(fps[i], fps[j], within); ok {
			keep(i, ri)
			keep(j, rj)
		}
	}
	for i := 0; i+1 < len(fps); i++ {
		try(i, i+1)
	}
	const extraTries = 4
	for i := range fps {
		tries := 0
		for j := range fps {
			if out[i] != nil || tries >= extraTries {
				break
			}
			if j == i || j == i-1 || j == i+1 {
				continue
			}
			try(i, j)
			tries++
		}
	}
	return out
}
