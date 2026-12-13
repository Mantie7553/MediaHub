package music

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestSessionUpdateNormalize(t *testing.T) {
	queue := json.RawMessage(`{"queue":[{"id":"a"}],"order":[0],"position":0}`)
	tests := []struct {
		name    string
		update  SessionUpdate
		wantErr bool
	}{
		{"valid", SessionUpdate{DeviceID: "d1", DeviceName: "iPhone · Safari", State: queue}, false},
		{"no device id", SessionUpdate{DeviceID: "  ", State: queue}, true},
		{"device id too long", SessionUpdate{DeviceID: strings.Repeat("x", maxDeviceIDLen+1), State: queue}, true},
		{"no state", SessionUpdate{DeviceID: "d1"}, true},
		{"state not an object", SessionUpdate{DeviceID: "d1", State: json.RawMessage(`[1,2]`)}, true},
		{"state without a queue", SessionUpdate{DeviceID: "d1", State: json.RawMessage(`{"order":[]}`)}, true},
	}
	for _, tt := range tests {
		msg := tt.update.normalize()
		if (msg != "") != tt.wantErr {
			t.Errorf("%s: normalize() = %q, want error %v", tt.name, msg, tt.wantErr)
		}
	}
}

func TestSessionUpdateNormalizeTrims(t *testing.T) {
	u := SessionUpdate{
		DeviceID:     " d1 ",
		DeviceName:   strings.Repeat("é", maxDeviceNameLen+10),
		State:        json.RawMessage(`{"queue":[]}`),
		PositionSecs: -3,
	}
	if msg := u.normalize(); msg != "" {
		t.Fatalf("normalize() = %q, want no error", msg)
	}
	if u.DeviceID != "d1" {
		t.Errorf("device id = %q, want trimmed", u.DeviceID)
	}
	if n := len([]rune(u.DeviceName)); n != maxDeviceNameLen {
		t.Errorf("device name is %d characters, want cut to %d", n, maxDeviceNameLen)
	}
	if u.PositionSecs != 0 {
		t.Errorf("position = %v, want 0", u.PositionSecs)
	}

	unnamed := SessionUpdate{DeviceID: "d1", State: json.RawMessage(`{"queue":[]}`)}
	unnamed.normalize()
	if unnamed.DeviceName == "" {
		t.Error("an unnamed device should get a fallback name")
	}
}
