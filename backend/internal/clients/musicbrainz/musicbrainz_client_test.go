package musicbrainz

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

func TestPickGenres(t *testing.T) {
	got := PickGenres([]Genre{
		{Name: "rock", Count: 3}, {Name: "synth-pop", Count: 12}, {Name: "new wave", Count: 5},
		{Name: "pop", Count: 0},
	})
	if !slices.Equal(got, []string{"Synth-Pop", "New Wave"}) {
		t.Errorf("PickGenres = %v, want the top genre and those with a third of its votes", got)
	}
	if got := PickGenres(nil); len(got) != 0 {
		t.Errorf("no genres should be none, got %v", got)
	}
}

func TestArtistGenres(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("User-Agent") == "" || r.URL.Query().Get("fmt") != "json" {
			t.Errorf("requests should name the client and ask for JSON: %v", r.URL)
		}
		switch {
		case r.URL.Path == "/artist" && strings.Contains(r.URL.Query().Get("query"), "Luma"):
			w.Write([]byte(`{"artists":[{"id":"x1","name":"Lumabelle","score":95},{"id":"a1","name":"luma","score":92}]}`))
		case r.URL.Path == "/artist":
			w.Write([]byte(`{"artists":[{"id":"z","name":"Someone","score":60}]}`))
		case r.URL.Path == "/artist/a1":
			w.Write([]byte(`{"genres":[{"name":"electronic","count":4},{"name":"ambient","count":2}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()
	c := newTestClient(srv.URL)

	got, err := c.ArtistGenres("Luma")
	if err != nil || !slices.Equal(got, []string{"Electronic", "Ambient"}) {
		t.Errorf("ArtistGenres = %v, %v; want the exact name's genres, not the closer-scored lookalike's", got, err)
	}
	if got, err := c.ArtistGenres("Nobody Known"); err != nil || len(got) != 0 {
		t.Errorf("a weak match should give no genres, got %v, %v", got, err)
	}
}

func TestAlbumGenresNeedsTheArtist(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/release-group":
			w.Write([]byte(`{"release-groups":[{"id":"r1","title":"Neon Rivers","score":100,"artist-credit":[{"name":"Other Band"}]}]}`))
		default:
			t.Errorf("an album by someone else shouldn't be looked up: %v", r.URL)
		}
	}))
	defer srv.Close()
	if got, err := newTestClient(srv.URL).AlbumGenres("Luma", "Neon Rivers"); err != nil || len(got) != 0 {
		t.Errorf("AlbumGenres = %v, %v, want none for another artist's album", got, err)
	}
}

func TestTitleCase(t *testing.T) {
	for in, want := range map[string]string{"synth-pop": "Synth-Pop", "r&b": "R&B", "hip hop": "Hip Hop", "": ""} {
		if got := titleCase(in); got != want {
			t.Errorf("titleCase(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestEscape(t *testing.T) {
	if got := escape(`AC"DC\`); got != `AC\"DC\\` {
		t.Errorf("escape = %q", got)
	}
}
