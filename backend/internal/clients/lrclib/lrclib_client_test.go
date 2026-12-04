package lrclib

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testClient(t *testing.T, handler http.HandlerFunc) *LRCLibClient {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &LRCLibClient{config: LRCLibConfig{BaseURL: srv.URL}, http: &http.Client{Timeout: 5 * time.Second}}
}

func TestFindExact(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/api/get" || q.Get("artist_name") != "Artist" || q.Get("track_name") != "Song" ||
			q.Get("album_name") != "Album" || q.Get("duration") != "200" || r.Header.Get("User-Agent") != "MediaHub" {
			http.Error(w, "unexpected request "+r.URL.String(), http.StatusBadRequest)
			return
		}
		w.Write([]byte(`{"id":1,"duration":200,"instrumental":false,"plainLyrics":"a\nb","syncedLyrics":"[00:01.00]a\n[00:02.00]b"}`))
	})
	got, err := c.Find("Artist", "Song", "Album", 200)
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if got.Plain != "a\nb" || got.Synced != "[00:01.00]a\n[00:02.00]b" || got.Instrumental {
		t.Errorf("Find = %#v", got)
	}
}

func TestFindLeavesOutMissingAlbumAndDuration(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Has("album_name") || q.Has("duration") {
			http.Error(w, "unexpected query "+r.URL.RawQuery, http.StatusBadRequest)
			return
		}
		w.Write([]byte(`{"duration":100,"instrumental":true,"plainLyrics":null,"syncedLyrics":null}`))
	})
	got, err := c.Find("Artist", "Song", "", 0)
	if err != nil || !got.Instrumental {
		t.Errorf("Find = %#v, %v; want instrumental", got, err)
	}
}

func TestFindFallsBackToSearch(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/get":
			w.WriteHeader(http.StatusNotFound)
			w.Write([]byte(`{"code":404,"name":"TrackNotFound"}`))
		case "/api/search":
			// the first hit is another cut of the track, too long to be this one
			w.Write([]byte(`[
				{"duration":260,"plainLyrics":"live version","syncedLyrics":null},
				{"duration":201.5,"plainLyrics":"studio version","syncedLyrics":null}
			]`))
		}
	})
	got, err := c.Find("Artist", "Song", "Album", 200)
	if err != nil || got.Plain != "studio version" {
		t.Errorf("Find = %#v, %v; want the studio version", got, err)
	}
}

func TestFindNothing(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/search" {
			w.Write([]byte(`[]`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	})
	got, err := c.Find("Artist", "Song", "", 0)
	if err != nil || got.Found() {
		t.Errorf("Find = %#v, %v; want nothing", got, err)
	}
}

func TestFindServerError(t *testing.T) {
	c := testClient(t, func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "down", http.StatusBadGateway)
	})
	if _, err := c.Find("Artist", "Song", "", 0); err == nil {
		t.Error("Find on a failing server: want an error")
	}
}
