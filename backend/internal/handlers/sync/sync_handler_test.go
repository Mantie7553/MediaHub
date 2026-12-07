package sync

import "testing"

func TestNotifyAddedOnlyWhenSomethingIsNew(t *testing.T) {
	type call struct {
		id    string
		added int
	}
	var calls []call
	h := &Handler{arrived: func(id string, added int) { calls = append(calls, call{id, added}) }}

	h.notifyAdded("a", 0) // a sync that found only files it already knew, or ones given back
	h.notifyAdded("b", 3)
	h.notifyAdded("c", 1)

	want := []call{{"b", 3}, {"c", 1}}
	if len(calls) != len(want) || calls[0] != want[0] || calls[1] != want[1] {
		t.Errorf("notified %v, want %v", calls, want)
	}

	// a handler without one (as in other tests) doesn't panic
	(&Handler{}).notifyAdded("d", 2)
}
