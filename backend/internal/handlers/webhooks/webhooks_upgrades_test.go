package webhooks

import (
	"reflect"
	"testing"
	"time"
)

func TestUpgradedSummary(t *testing.T) {
	tests := []struct {
		eps  []episodeNumber
		want string
	}{
		{nil, ""},
		{[]episodeNumber{{1, 5}}, "S01E05"},
		// a season pack, in any order and with a file sent twice
		{[]episodeNumber{{1, 3}, {1, 1}, {1, 2}, {1, 2}}, "S01E01-E03"},
		{[]episodeNumber{{2, 1}, {2, 4}}, "2 episodes of season 2"},
		{[]episodeNumber{{1, 12}, {2, 1}}, "2 episodes"},
	}
	for _, tt := range tests {
		if got := upgradedSummary(tt.eps); got != tt.want {
			t.Errorf("upgradedSummary(%v) = %q, want %q", tt.eps, got, tt.want)
		}
	}
}

func TestUpgradeBatcherGathersASeasonPack(t *testing.T) {
	told := make(chan upgrade, 4)
	b := newUpgradeBatcher(50*time.Millisecond, time.Minute, func(u upgrade) { told <- u })
	for n := 1; n <= 3; n++ {
		b.add(upgrade{"sonarr_items", "sonarr_series_id", 12, []episodeNumber{{1, n}}, "Bluray-1080p"})
	}
	// another series is told on its own
	b.add(upgrade{"sonarr_items", "sonarr_series_id", 13, []episodeNumber{{1, 1}}, "WEBDL-1080p"})

	got := map[int]upgrade{}
	for range 2 {
		select {
		case u := <-told:
			got[u.arrID] = u
		case <-time.After(2 * time.Second):
			t.Fatalf("told only %+v", got)
		}
	}
	if want := []episodeNumber{{1, 1}, {1, 2}, {1, 3}}; !reflect.DeepEqual(got[12].episodes, want) || got[12].quality != "Bluray-1080p" {
		t.Errorf("series 12 told %+v, want episodes %v in Bluray-1080p", got[12], want)
	}
	if len(got[13].episodes) != 1 {
		t.Errorf("series 13 told %+v", got[13])
	}
	select {
	case u := <-told:
		t.Errorf("told again: %+v", u)
	case <-time.After(100 * time.Millisecond):
	}
}

func TestUpgradeBatcherMixedQualities(t *testing.T) {
	told := make(chan upgrade, 1)
	b := newUpgradeBatcher(20*time.Millisecond, time.Minute, func(u upgrade) { told <- u })
	b.add(upgrade{"sonarr_items", "sonarr_series_id", 1, []episodeNumber{{1, 1}}, "Bluray-1080p"})
	b.add(upgrade{"sonarr_items", "sonarr_series_id", 1, []episodeNumber{{1, 2}}, "WEBDL-1080p"})
	select {
	case u := <-told:
		if u.quality != "" {
			t.Errorf("mixed qualities told as %q", u.quality)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("nothing told")
	}
}

func TestUpgradeBatcherLongestWait(t *testing.T) {
	told := make(chan upgrade, 1)
	// upgrades keep coming faster than the quiet time, the longest wait still tells them
	b := newUpgradeBatcher(time.Second, 80*time.Millisecond, func(u upgrade) { told <- u })
	deadline := time.After(2 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for n := 1; ; n++ {
		select {
		case <-told:
			return
		case <-deadline:
			t.Fatal("never told while upgrades kept coming")
		case <-tick.C:
			b.add(upgrade{"sonarr_items", "sonarr_series_id", 1, []episodeNumber{{1, n}}, "Bluray-1080p"})
		}
	}
}
