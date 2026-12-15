package arr

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestQualityProfileID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/qualityprofile" || r.Header.Get("X-Api-Key") != "key" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		w.Write([]byte(`[{"id":1,"name":"Any"},{"id":7,"name":"Anime"}]`))
	}))
	defer srv.Close()
	c := &ArrClient{config: ArrConfig{BaseURL: srv.URL, APIKey: "key"}, http: &http.Client{Timeout: 5 * time.Second}}

	if id, err := c.QualityProfileID("anime"); err != nil || id != 7 {
		t.Errorf("anime = %d, %v; want 7", id, err)
	}
	if _, err := c.QualityProfileID("Ultra-HD"); err == nil {
		t.Error("missing profile should be an error")
	}
}

func TestDeleteSeriesAndMovie(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodDelete || r.Header.Get("X-Api-Key") != "key" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		got = append(got, r.URL.Path+"?"+r.URL.RawQuery)
		switch r.URL.Path {
		case "/api/v3/series/5", "/api/v3/movie/9":
			w.WriteHeader(http.StatusOK)
		case "/api/v3/series/404":
			http.Error(w, "NotFound", http.StatusNotFound)
		default:
			http.Error(w, "database is locked", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	c := &ArrClient{config: ArrConfig{BaseURL: srv.URL, APIKey: "key"}, http: &http.Client{Timeout: 5 * time.Second}}

	if err := c.DeleteSeries(5); err != nil {
		t.Errorf("DeleteSeries: %v", err)
	}
	if err := c.DeleteMovie(9); err != nil {
		t.Errorf("DeleteMovie: %v", err)
	}
	if err := c.DeleteSeries(404); err != nil {
		t.Errorf("already deleted series should succeed, got %v", err)
	}
	if err := c.DeleteSeries(1); err == nil || !strings.Contains(err.Error(), "database is locked") {
		t.Errorf("server error should be returned with its message, got %v", err)
	}

	if len(got) < 2 || !strings.Contains(got[0], "deleteFiles=true") || !strings.Contains(got[1], "deleteFiles=true") {
		t.Errorf("files must be deleted too: %v", got)
	}
}

func TestRemoveOneEpisode(t *testing.T) {
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Api-Key") != "key" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		got = append(got, r.Method+" "+r.URL.Path)
		switch r.Method + " " + r.URL.Path {
		case "PUT /api/v3/episode/monitor":
			body, _ := io.ReadAll(r.Body)
			if string(body) != `{"episodeIds":[12],"monitored":false}` {
				http.Error(w, "bad body "+string(body), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusAccepted)
		case "GET /api/v3/episode/12":
			w.Write([]byte(`{"id":12,"episodeFileId":40,"hasFile":true}`))
		case "GET /api/v3/episode/13":
			w.Write([]byte(`{"id":13,"episodeFileId":0,"hasFile":false}`))
		case "GET /api/v3/episode/99":
			http.Error(w, "NotFound", http.StatusNotFound)
		case "DELETE /api/v3/episodefile/40":
			w.WriteHeader(http.StatusOK)
		default:
			http.Error(w, "unexpected", http.StatusInternalServerError)
		}
	}))
	defer srv.Close()
	c := &ArrClient{config: ArrConfig{BaseURL: srv.URL, APIKey: "key"}, http: &http.Client{Timeout: 5 * time.Second}}

	if err := c.UnmonitorEpisode(12); err != nil {
		t.Errorf("UnmonitorEpisode: %v", err)
	}
	if id, err := c.EpisodeFileID(12); err != nil || id != 40 {
		t.Errorf("EpisodeFileID(12) = %d, %v; want 40", id, err)
	}
	if id, err := c.EpisodeFileID(13); err != nil || id != 0 {
		t.Errorf("an episode without a file = %d, %v; want 0", id, err)
	}
	if id, err := c.EpisodeFileID(99); err != nil || id != 0 {
		t.Errorf("an episode Sonarr forgot = %d, %v; want 0", id, err)
	}
	if err := c.DeleteEpisodeFile(40); err != nil {
		t.Errorf("DeleteEpisodeFile: %v", err)
	}
	if err := c.UnmonitorEpisode(5); err == nil {
		t.Error("a failed unmonitor must be an error")
	}
}

func TestSeasonMalMap(t *testing.T) {
	season := func(n int) *int { return &n }
	e := func(tvdb, s, mal int) fribbEntry {
		entry := fribbEntry{TvdbID: tvdb, MalID: mal}
		if s >= 0 {
			entry.Season.Tvdb = season(s)
		}
		return entry
	}
	got := seasonMalMap([]fribbEntry{
		e(72025, 1, 290),
		e(72025, 2, 396),
		e(72025, 0, 1124), // specials, several entries
		e(72025, 0, 1125),
		e(80000, 1, 10), // a split cour, two entries in one season
		e(80000, 1, 11),
		e(90000, 1, 20), // listed twice for the same entry
		e(90000, 1, 20),
		e(95000, -1, 30), // no season
		e(0, 1, 40),
		e(96000, 1, 0),
	})
	want := map[TvdbSeason]int{{72025, 1}: 290, {72025, 2}: 396, {90000, 1}: 20}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%v = %d, want %d", k, got[k], v)
		}
	}
}

func TestBuildAnimeMapsMonogatari(t *testing.T) {
	season := func(n int) *int { return &n }
	e := func(typ string, tvdb, s, anilist, anidb int) fribbEntry {
		entry := fribbEntry{Type: typ, TvdbID: tvdb, AnilistID: anilist, MalID: anilist + 1000, AnidbID: anidb}
		if s >= 0 {
			entry.Season.Tvdb = season(s)
		}
		return entry
	}
	// shaped like Monogatari: every entry has its own name, TVDB keeps them in one series
	m := buildAnimeMaps([]fribbEntry{
		e("TV", 102261, 2, 17074, 9000), // Monogatari Second Season, listed before the first
		e("TV", 102261, 0, 15689, 8000), // Nekomonogatari: Kuro, a special
		e("TV", 102261, 1, 5081, 6327),  // Bakemonogatari
		e("TV", 102261, 1, 11597, 8658), // Nisemonogatari, the second entry in season 1
		e("MOVIE", 102261, -1, 9260, 8357),
		e("TV", 200, -1, 77, 1), // a series Fribb gives no season for
	})

	if got := m.TvdbToAnilist[102261]; got != 5081 {
		t.Errorf("series entry = %d, want Bakemonogatari 5081", got)
	}
	if got := m.TvdbToAnilist[200]; got != 77 {
		t.Errorf("series without seasons = %d, want 77", got)
	}
	at, seasons, ok := m.Show(11597)
	if !ok || at != (TvdbSeason{102261, 1}) {
		t.Fatalf("Show(Nisemonogatari) = %v, %v", at, ok)
	}
	var order []int
	for _, s := range seasons {
		order = append(order, s.AnilistID)
	}
	want := []int{5081, 11597, 17074, 15689}
	if fmt.Sprint(order) != fmt.Sprint(want) {
		t.Errorf("watch order = %v, want %v", order, want)
	}
	if _, _, ok := m.Show(9260); ok {
		t.Error("a movie must stay its own title")
	}
}

func TestEpisodeListed(t *testing.T) {
	now := time.Date(2026, 11, 19, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name string
		ep   SonarrEpisode
		want bool
	}{
		{"downloaded", SonarrEpisode{SeasonNumber: 2, HasFile: true}, true},
		{"a downloaded special", SonarrEpisode{SeasonNumber: 0, HasFile: true}, true},
		{"aired, not downloaded", SonarrEpisode{SeasonNumber: 2, AirDateUtc: "2020-01-05T15:00:00Z"}, true},
		{"aired just now", SonarrEpisode{SeasonNumber: 1, AirDateUtc: "2026-11-19T12:00:00Z"}, true},
		{"still to air", SonarrEpisode{SeasonNumber: 3, AirDateUtc: "2026-11-26T12:00:00Z"}, false},
		{"no air date", SonarrEpisode{SeasonNumber: 3}, false},
		{"a special without a file", SonarrEpisode{SeasonNumber: 0, AirDateUtc: "2020-01-05T15:00:00Z"}, false},
	}
	for _, tt := range tests {
		if got := tt.ep.Listed(now); got != tt.want {
			t.Errorf("%s: Listed = %v, want %v", tt.name, got, tt.want)
		}
	}
}

func TestBuildAnimeMapsMovieIDs(t *testing.T) {
	movie := fribbEntry{Type: "MOVIE", AnilistID: 21519}
	movie.TmdbID.Movie = []int{372058}
	noTmdb := fribbEntry{Type: "MOVIE", AnilistID: 47}
	tv := fribbEntry{Type: "TV", AnilistID: 5081, TvdbID: 102261}
	tv.TmdbID.Movie = []int{1}
	m := buildAnimeMaps([]fribbEntry{movie, noTmdb, tv})

	if got := m.AnilistToTmdb[21519]; got != 372058 {
		t.Errorf("AnilistToTmdb[21519] = %d, want 372058", got)
	}
	if got := m.TmdbToAnilist[372058]; got != 21519 {
		t.Errorf("TmdbToAnilist[372058] = %d, want 21519", got)
	}
	if _, ok := m.AnilistToTmdb[47]; ok {
		t.Error("a movie with no TMDB id must have no entry")
	}
	if _, ok := m.AnilistToTmdb[5081]; ok {
		t.Error("only movies map to TMDB movie ids")
	}
}

func TestLookupMovies(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v3/movie/lookup" || r.Header.Get("X-Api-Key") != "key" {
			http.Error(w, "unexpected request", http.StatusBadRequest)
			return
		}
		if r.URL.Query().Get("term") != "tmdb:372058" {
			w.Write([]byte(`[]`))
			return
		}
		w.Write([]byte(`[{"id":3,"title":"Your Name.","tmdbId":372058,"year":2016}]`))
	}))
	defer srv.Close()
	c := &ArrClient{config: ArrConfig{BaseURL: srv.URL, APIKey: "key"}, http: &http.Client{Timeout: 5 * time.Second}}

	got, err := c.LookupMovies("tmdb:372058")
	if err != nil || len(got) != 1 || got[0].ID != 3 || got[0].TmdbID != 372058 || got[0].Year != 2016 {
		t.Errorf("LookupMovies = %+v, %v", got, err)
	}
	if got, err := c.LookupMovies("nothing"); err != nil || len(got) != 0 {
		t.Errorf("no match = %+v, %v", got, err)
	}
}

func TestSeriesAndMovieDetailsDecode(t *testing.T) {
	var s SonarrSeries
	if err := json.Unmarshal([]byte(`{"id":1,"title":"Show","network":"HBO"}`), &s); err != nil || s.Network != "HBO" {
		t.Errorf("series network = %q, %v", s.Network, err)
	}
	var m RadarrMovie
	if err := json.Unmarshal([]byte(`{"id":2,"title":"Film","runtime":118}`), &m); err != nil || m.Runtime != 118 {
		t.Errorf("movie runtime = %d, %v", m.Runtime, err)
	}
}
