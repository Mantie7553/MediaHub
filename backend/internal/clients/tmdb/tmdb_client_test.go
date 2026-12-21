package tmdb

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func testClient(t *testing.T, key string, handler http.HandlerFunc) *Client {
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &Client{baseURL: srv.URL, key: key, http: &http.Client{Timeout: 5 * time.Second}}
}

func TestNotConfigured(t *testing.T) {
	c := testClient(t, "", func(w http.ResponseWriter, r *http.Request) {
		t.Error("TMDB was asked without a key")
	})
	if _, err := c.List(TV, Popular, 1); !errors.Is(err, ErrNotConfigured) {
		t.Errorf("err = %v, want ErrNotConfigured", err)
	}
}

func TestListPaths(t *testing.T) {
	var got []string
	c := testClient(t, "abc123", func(w http.ResponseWriter, r *http.Request) {
		got = append(got, r.URL.Path)
		if r.URL.Query().Get("api_key") != "abc123" || r.Header.Get("Authorization") != "" {
			t.Errorf("a v3 key goes in api_key: %s", r.URL.RawQuery)
		}
		w.Write([]byte(`{"results":[{"id":1396,"name":"Breaking Bad","poster_path":"/bb.jpg","original_language":"en","genre_ids":[18]}]}`))
	})
	c.List(TV, Trending, 1)
	c.List(Movie, Popular, 2)
	items, err := c.List(TV, TopRated, 1)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"/trending/tv/week", "/movie/popular", "/tv/top_rated"}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("request %d = %s, want %s", i, got[i], want[i])
		}
	}
	if items[0].DisplayTitle() != "Breaking Bad" || items[0].PosterURL() != "https://image.tmdb.org/t/p/w500/bb.jpg" {
		t.Errorf("item = %+v", items[0])
	}
}

func TestBearerToken(t *testing.T) {
	token := "eyJhbGciOiJIUzI1NiJ9.eyJhdWQiOiJ4In0.sig"
	c := testClient(t, token, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token || r.URL.Query().Has("api_key") {
			t.Errorf("a read access token goes in Authorization: %q %s", r.Header.Get("Authorization"), r.URL.RawQuery)
		}
		w.Write([]byte(`{"results":[]}`))
	})
	if _, err := c.Search(Movie, "heat"); err != nil {
		t.Fatal(err)
	}
}

func TestDetails(t *testing.T) {
	c := testClient(t, "k", func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/tv/1396":
			if r.URL.Query().Get("append_to_response") != "external_ids" {
				t.Errorf("show details without external ids: %s", r.URL.RawQuery)
			}
			w.Write([]byte(`{"id":1396,"name":"Breaking Bad","status":"Ended","first_air_date":"2008-01-20",
				"genres":[{"id":18,"name":"Drama"}],"networks":[{"name":"AMC"}],"external_ids":{"tvdb_id":81189}}`))
		case "/movie/949":
			w.Write([]byte(`{"id":949,"title":"Heat","release_date":"1995-12-15","runtime":170,
				"credits":{"crew":[{"job":"Producer","name":"Art Linson"},{"job":"Director","name":"Michael Mann"}]}}`))
		default:
			http.NotFound(w, r)
		}
	})
	show, err := c.Details(TV, 1396)
	if err != nil {
		t.Fatal(err)
	}
	if show.ExternalIDs.TvdbID != 81189 || show.Network() != "AMC" || show.LibraryStatus() != "finished" ||
		show.Date() != "2008-01-20" || show.GenreNames()[0] != "Drama" {
		t.Errorf("show = %+v", show)
	}
	movie, err := c.Details(Movie, 949)
	if err != nil {
		t.Fatal(err)
	}
	if movie.Director() != "Michael Mann" || movie.Runtime != 170 || movie.Date() != "1995-12-15" {
		t.Errorf("movie = %+v", movie)
	}
	if _, err := c.Details(TV, 1); err == nil {
		t.Error("a 404 should be an error")
	}
}

func TestIsAnime(t *testing.T) {
	cases := []struct {
		item Item
		want bool
	}{
		{Item{OriginalLanguage: "ja", GenreIDs: []int{16, 10759}}, true},
		// Japanese live action
		{Item{OriginalLanguage: "ja", GenreIDs: []int{18}}, false},
		// western animation
		{Item{OriginalLanguage: "en", GenreIDs: []int{16, 35}}, false},
	}
	for _, c := range cases {
		if got := c.item.IsAnime(); got != c.want {
			t.Errorf("%+v: IsAnime = %v, want %v", c.item, got, c.want)
		}
	}
}

func TestLibraryStatus(t *testing.T) {
	for status, want := range map[string]string{
		"Returning Series": "airing", "Ended": "finished", "Canceled": "finished",
		"In Production": "upcoming", "Planned": "upcoming", "Released": "",
	} {
		if got := (Details{Status: status}).LibraryStatus(); got != want {
			t.Errorf("%s = %q, want %q", status, got, want)
		}
	}
}

func TestDiscoverAsksForAnyOfTheGenres(t *testing.T) {
	c := testClient(t, "abc123", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if r.URL.Path != "/discover/tv" || q.Get("with_genres") != "18|80" || q.Get("sort_by") != "popularity.desc" || q.Get("page") != "2" {
			t.Errorf("asked %s?%s", r.URL.Path, r.URL.RawQuery)
		}
		w.Write([]byte(`{"results":[{"id":1,"name":"The Wire","genre_ids":[18,80,999]}]}`))
	})
	items, err := c.Discover(TV, []int{18, 80}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got := items[0].Genres(TV); len(got) != 2 || got[0] != "Drama" || got[1] != "Crime" {
		t.Errorf("genres = %v, unknown ids left out", got)
	}
}
