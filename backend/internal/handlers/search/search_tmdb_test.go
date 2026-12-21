package search

import (
	"errors"
	"testing"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/tmdb"
)

type fakeTmdb struct {
	configured bool
	lists      map[string][]tmdb.Item
	failPage   int
}

func (f fakeTmdb) Configured() bool { return f.configured }
func (f fakeTmdb) List(kind, list string, page int) ([]tmdb.Item, error) {
	if page == f.failPage {
		return nil, errors.New("down")
	}
	if page > 1 {
		return nil, nil
	}
	return f.lists[kind+"/"+list], nil
}
func (f fakeTmdb) Search(kind, query string) ([]tmdb.Item, error) {
	return f.lists[kind+"/search"], nil
}
func (f fakeTmdb) Details(kind string, id int) (tmdb.Details, error) {
	return tmdb.Details{}, nil
}

func TestUsesTmdb(t *testing.T) {
	on, off := fakeTmdb{configured: true}, fakeTmdb{}
	if !usesTmdb("tv", off) {
		t.Error("shows only come from TMDB, set up or not (the error says so)")
	}
	if !usesTmdb("movie", on) || usesTmdb("movie", off) {
		t.Error("movies use TMDB when it's set up, else AniList's anime films")
	}
	if usesTmdb("anime", on) || usesTmdb("manga", on) {
		t.Error("anime and manga stay on AniList and MangaDex")
	}
}

func TestTmdbExternalIDs(t *testing.T) {
	if got := tmdbExternalID("tv", 1396); got != "tv:1396" {
		t.Errorf("show id = %s", got)
	}
	if got := tmdbExternalID("movie", 949); got != "949" {
		t.Errorf("movie id = %s", got)
	}
	cases := []struct {
		mediaType, id string
		want          int
		ok            bool
	}{
		{"tv", "tv:1396", 1396, true},
		{"movie", "949", 949, true},
		// a movie id sent as a show, or the other way round
		{"tv", "1396", 0, false},
		{"movie", "tv:949", 0, false},
		{"movie", "abc", 0, false},
		{"movie", "-3", 0, false},
	}
	for _, c := range cases {
		got, ok := parseTmdbExternalID(c.mediaType, c.id)
		if ok != c.ok || (ok && got != c.want) {
			t.Errorf("parse(%s, %s) = %d, %v; want %d, %v", c.mediaType, c.id, got, ok, c.want, c.ok)
		}
	}
}

func TestFromTmdbLeavesAnimeShowsOut(t *testing.T) {
	items := []tmdb.Item{
		{ID: 1396, Name: "Breaking Bad", PosterPath: "/bb.jpg", OriginalLanguage: "en", GenreIDs: []int{18}},
		{ID: 209867, Name: "Frieren", OriginalLanguage: "ja", GenreIDs: []int{16}},
		{ID: 1396, Name: "Breaking Bad"},
	}
	got := fromTmdb(items, "tv")
	if len(got) != 1 || got[0].Title != "Breaking Bad" || got[0].ExternalID != "tv:1396" ||
		got[0].ExternalSource != "tmdb" || got[0].Type != "tv" || got[0].CoverImageURL != "https://image.tmdb.org/t/p/w500/bb.jpg" {
		t.Errorf("shows = %+v", got)
	}
	// anime films stay on the Movies tab
	movies := fromTmdb([]tmdb.Item{{ID: 372058, Title: "Your Name.", OriginalLanguage: "ja", GenreIDs: []int{16}}}, "movie")
	if len(movies) != 1 || movies[0].ExternalID != "372058" {
		t.Errorf("movies = %+v", movies)
	}
}

func TestLoadTmdbDiscovery(t *testing.T) {
	src := fakeTmdb{configured: true, lists: map[string][]tmdb.Item{
		"tv/trending":  {{ID: 1, Name: "A"}},
		"tv/popular":   {{ID: 2, Name: "B"}},
		"tv/top_rated": {{ID: 3, Name: "C"}},
	}}
	d, err := loadTmdbDiscovery(src, "tv")
	if err != nil {
		t.Fatal(err)
	}
	if len(d.Trending) != 1 || d.Trending[0].Title != "A" || d.Popular[0].Title != "B" || d.TopRated[0].Title != "C" {
		t.Errorf("lists = %+v", d)
	}
	src.failPage = 1
	if _, err := loadTmdbDiscovery(src, "tv"); err == nil {
		t.Error("a first page failing should fail the lists")
	}
}
func (f fakeTmdb) Discover(kind string, genreIDs []int, page int) ([]tmdb.Item, error) {
	if page > 1 {
		return nil, nil
	}
	return f.lists[kind+"/discover"], nil
}
