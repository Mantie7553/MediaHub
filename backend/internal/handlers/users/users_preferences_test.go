package users

import "testing"

func TestValidPreferences(t *testing.T) {
	tests := []struct {
		p  preferences
		ok bool
	}{
		{preferences{"jpn", "eng", nil, nil, nil, nil}, true},
		{preferences{"default", "off", nil, nil, nil, nil}, true},
		{preferences{"eng", "off", nil, nil, nil, nil}, true},
		{preferences{"", "eng", nil, nil, nil, nil}, false},
		{preferences{"jpn", "", nil, nil, nil, nil}, false},
		{preferences{"off", "eng", nil, nil, nil, nil}, false},
		{preferences{"jpn", "default", nil, nil, nil, nil}, false},
		{preferences{"JPN", "eng", nil, nil, nil, nil}, false},
		{preferences{"japanese", "eng", nil, nil, nil, nil}, false},
		{preferences{"jpn", "eng", nil, ptr("overview"), nil, nil}, true},
		{preferences{"jpn", "eng", nil, ptr("music"), nil, nil}, true},
		{preferences{"jpn", "eng", nil, ptr("light_novel"), nil, nil}, true},
		{preferences{"jpn", "eng", nil, ptr(""), nil, nil}, false},
		{preferences{"jpn", "eng", nil, ptr("music_album"), nil, nil}, false},
		{preferences{"jpn", "eng", nil, ptr("Music"), nil, nil}, false},
	}
	for _, tt := range tests {
		if got := validPreferences(tt.p); got != tt.ok {
			t.Errorf("validPreferences(%+v) = %v, want %v", tt.p, got, tt.ok)
		}
	}
}

func TestValidHiddenTypes(t *testing.T) {
	tests := []struct {
		types *[]string
		ok    bool
	}{
		{nil, true},
		{&[]string{}, true},
		{&[]string{"anime", "manga", "light_novel"}, true},
		{&[]string{"tv"}, true},
		// the overview can't be hidden, and every type hidden would leave nothing
		{&[]string{"overview"}, false},
		{&[]string{"anime", "tv", "movie", "manga", "music", "light_novel"}, false},
		{&[]string{"anime", "anime"}, false},
		{&[]string{"music_album"}, false},
		{&[]string{"Anime"}, false},
	}
	for _, tt := range tests {
		p := preferences{"jpn", "eng", nil, nil, tt.types, nil}
		if got := validPreferences(p); got != tt.ok {
			t.Errorf("hidden %v: valid = %v, want %v", tt.types, got, tt.ok)
		}
	}
}

func ptr(s string) *string { return &s }
