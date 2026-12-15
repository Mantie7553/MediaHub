package activity

import (
	"math"
	"testing"
)

func TestCounted(t *testing.T) {
	for _, tt := range []struct{ in, want float64 }{
		{12.5, 12.5},
		{0, 0},
		{-3, 0},
		{math.NaN(), 0},
		{math.Inf(1), MaxPerSave},
		{600, MaxPerSave},
	} {
		if got := Counted(tt.in, MaxPerSave); got != tt.want {
			t.Errorf("Counted(%v) = %v, want %v", tt.in, got, tt.want)
		}
	}
}

func TestAddRejectsUnknownKind(t *testing.T) {
	if err := Add(nil, Kind("nap"), "u", "SELECT $2", "x", 5); err == nil {
		t.Error("an unknown kind should be refused before anything is written")
	}
}

func TestAddSkipsNothing(t *testing.T) {
	// a nil Execer would panic if Add tried to write
	if err := Add(nil, Listen, "u", "SELECT $2", "x", 0); err != nil {
		t.Errorf("no seconds should write nothing, got %v", err)
	}
}
