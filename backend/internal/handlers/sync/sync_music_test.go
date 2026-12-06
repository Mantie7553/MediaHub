package sync

import (
	"path/filepath"
	"testing"
)

func TestArtistFolder(t *testing.T) {
	root := filepath.Join("media", "Music")
	cases := map[string]string{
		filepath.Join(root, "Artist", "Album", "01.mp3"):       "Artist",
		filepath.Join(root, "Other Artist", "Single", "a.mp3"): "Other Artist",
		filepath.Join(root, "Artist", "Album", "CD1", "a.mp3"): "Artist",
	}
	for path, want := range cases {
		if got := artistFolder(root, path); got != want {
			t.Errorf("artistFolder(%q) = %q, want %q", path, got, want)
		}
	}
}
