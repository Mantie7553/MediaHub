package stats

import (
	"slices"
	"testing"
	"time"
)

func TestParseRange(t *testing.T) {
	for in, want := range map[string]Range{"": AllTime, "all": AllTime, "30d": Last30, "year": ThisYear} {
		if got, err := ParseRange(in); err != nil || got != want {
			t.Errorf("ParseRange(%q) = %q, %v, want %q", in, got, err, want)
		}
	}
	if _, err := ParseRange("week"); err == nil {
		t.Error("an unknown range should be refused")
	}
}

func TestSince(t *testing.T) {
	now := time.Date(2026, time.December, 14, 15, 30, 0, 0, time.UTC)
	if AllTime.Since(now) != nil {
		t.Error("all time has no start")
	}
	if got := *Last30.Since(now); !got.Equal(time.Date(2026, time.November, 15, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("last 30 days start %v, want Nov 15 so today is the 30th day", got)
	}
	if got := *ThisYear.Since(now); !got.Equal(time.Date(2026, time.January, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("this year starts %v", got)
	}
}

func TestKindsFor(t *testing.T) {
	got, err := KindsFor(All, []string{"manga", "music"})
	if err != nil || !slices.Equal(got, []string{"anime", "tv", "movie", "light_novel"}) {
		t.Errorf("all without hidden = %v, %v", got, err)
	}
	if got, _ := KindsFor("manga", []string{"manga"}); !slices.Equal(got, []string{"manga"}) {
		t.Errorf("a hidden type asked for by name is still the user's data, got %v", got)
	}
	if _, err := KindsFor("music_track", nil); err == nil {
		t.Error("a media type that isn't a home page type should be refused")
	}
}

func TestBucketStart(t *testing.T) {
	// Thursday Dec 10 2026
	thu := time.Date(2026, time.December, 10, 22, 0, 0, 0, time.UTC)
	if got := bucketStart(thu, "week"); !got.Equal(time.Date(2026, time.December, 7, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("week starts %v, want Monday Dec 7", got)
	}
	sun := time.Date(2026, time.December, 13, 1, 0, 0, 0, time.UTC)
	if got := bucketStart(sun, "week"); !got.Equal(time.Date(2026, time.December, 7, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("a Sunday's week starts %v, want the Monday before", got)
	}
	if got := bucketStart(thu, "month"); !got.Equal(time.Date(2026, time.December, 1, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("month starts %v", got)
	}
	if got := bucketStart(thu, "day"); !got.Equal(time.Date(2026, time.December, 10, 0, 0, 0, 0, time.UTC)) {
		t.Errorf("day starts %v", got)
	}
}

func TestFillBuckets(t *testing.T) {
	now := time.Date(2026, time.December, 14, 12, 0, 0, 0, time.UTC)
	day := func(d int) time.Time { return time.Date(2026, time.December, d, 0, 0, 0, 0, time.UTC) }
	since := day(10)

	got := fillBuckets([]ActivityPoint{{Start: day(12), WatchSecs: 60}}, "day", &since, now)
	if len(got) != 5 {
		t.Fatalf("Dec 10 to 14 is 5 days, got %d", len(got))
	}
	if got[2].WatchSecs != 60 || got[0].WatchSecs != 0 || !got[4].Start.Equal(day(14)) {
		t.Errorf("filled = %+v", got)
	}

	// all time starts at the first month with anything in it
	months := fillBuckets([]ActivityPoint{{Start: time.Date(2026, time.October, 1, 0, 0, 0, 0, time.UTC), Units: 2}}, "month", nil, now)
	if len(months) != 3 || months[0].Units != 2 {
		t.Errorf("Oct to Dec is 3 months, got %+v", months)
	}

	// a day the database counts as tomorrow still shows
	ahead := fillBuckets([]ActivityPoint{{Start: day(15), ReadSecs: 5}}, "day", &since, now)
	if len(ahead) != 6 || ahead[5].ReadSecs != 5 {
		t.Errorf("a point after today should extend the chart, got %+v", ahead)
	}

	if empty := fillBuckets(nil, "month", nil, now); len(empty) != 0 {
		t.Errorf("all time with nothing is no points, got %d", len(empty))
	}
}

func TestFraction(t *testing.T) {
	for _, tt := range []struct {
		done, total        int
		position, duration float64
		want               float64
	}{
		{1, 4, 0, 0, 0.25},
		{5, 4, 0, 0, 1},
		{0, 0, 600, 6000, 0.1},
		{0, 0, 0, 0, 0},
		{0, 0, 7000, 6000, 1},
	} {
		if got := fraction(tt.done, tt.total, tt.position, tt.duration); got != tt.want {
			t.Errorf("fraction(%d, %d, %v, %v) = %v, want %v", tt.done, tt.total, tt.position, tt.duration, got, tt.want)
		}
	}
}
