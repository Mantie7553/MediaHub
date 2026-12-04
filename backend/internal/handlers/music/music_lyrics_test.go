package music

import (
	"reflect"
	"testing"

	"github.com/Mantie7553/MediaHub/backend/internal/lyrics"
)

func TestFromTags(t *testing.T) {
	if got := fromTags("[00:01.00]a\n[00:02.00]b"); got.Synced == "" || got.Plain != "" {
		t.Errorf("LRC in the tags = %#v, want it read as synced", got)
	}
	if got := fromTags("a\nb"); got.Plain != "a\nb" || got.Synced != "" {
		t.Errorf("plain lyrics in the tags = %#v", got)
	}
}

func TestLyricsResponse(t *testing.T) {
	synced := stored{Synced: "[00:01.00]a\n[00:02.00]b"}.response()
	if want := []lyrics.Line{{At: 1, Text: "a"}, {At: 2, Text: "b"}}; !reflect.DeepEqual(synced.Lines, want) {
		t.Errorf("synced lines = %#v, want %#v", synced.Lines, want)
	}
	if synced.Plain == nil || *synced.Plain != "a\nb" {
		t.Errorf("synced lyrics without plain text: plain = %v, want the lines", synced.Plain)
	}

	plain := stored{Plain: "words"}.response()
	if plain.Lines != nil || plain.Plain == nil || *plain.Plain != "words" {
		t.Errorf("plain = %#v", plain)
	}

	none := stored{}.response()
	if none.Lines != nil || none.Plain != nil || none.Instrumental {
		t.Errorf("no lyrics = %#v", none)
	}
}
