package mediatype

import "testing"

func TestIsSeries(t *testing.T) {
	for typ, want := range map[string]bool{
		"anime": true, "tv": true, "movie": false, "manga": false, "light_novel": false, "music_track": false, "": false,
	} {
		if got := IsSeries(typ); got != want {
			t.Errorf("IsSeries(%q) = %v, want %v", typ, got, want)
		}
	}
}
