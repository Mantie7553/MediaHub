package arr

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestIsAnimeSeries(t *testing.T) {
	maps := AnimeMaps{
		TvdbToAnilist: map[int]int{100: 1},
		// a series Fribb only knows through its seasons, or an admin link laid over it
		ShowSeasons: map[int][]SeasonEntry{200: {{AnilistID: 2}}},
	}
	cases := []struct {
		name   string
		series SonarrSeries
		want   bool
	}{
		{"in Fribb's list", SonarrSeries{TvdbID: 100, SeriesType: "standard"}, true},
		{"only its seasons mapped", SonarrSeries{TvdbID: 200, SeriesType: "standard"}, true},
		{"added to Sonarr as anime", SonarrSeries{TvdbID: 300, SeriesType: "anime"}, true},
		{"regular show", SonarrSeries{TvdbID: 300, SeriesType: "standard"}, false},
		{"daily show", SonarrSeries{TvdbID: 300, SeriesType: "daily"}, false},
		{"no TVDB id", SonarrSeries{SeriesType: "standard"}, false},
	}
	for _, c := range cases {
		if got := IsAnimeSeries(c.series, maps); got != c.want {
			t.Errorf("%s: IsAnimeSeries = %v, want %v", c.name, got, c.want)
		}
	}
}

func TestAnimeMapsLoaded(t *testing.T) {
	if (AnimeMaps{}).Loaded() {
		t.Error("empty maps (Fribb's list never came) should not count as loaded")
	}
	if !(AnimeMaps{TvdbToAnilist: map[int]int{1: 2}}).Loaded() {
		t.Error("maps with entries should count as loaded")
	}
}

func TestAddSeriesSendsSeriesType(t *testing.T) {
	for _, seriesType := range []string{SeriesTypeAnime, SeriesTypeStandard} {
		var got map[string]any
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			body, _ := io.ReadAll(r.Body)
			json.Unmarshal(body, &got)
			w.WriteHeader(http.StatusCreated)
			w.Write([]byte(`{"id":42}`))
		}))
		c := &ArrClient{config: ArrConfig{BaseURL: srv.URL, APIKey: "key"}, http: &http.Client{Timeout: 5 * time.Second}}
		id, err := c.AddSeries(81189, 3, "/media/TV Shows", "Breaking Bad", seriesType)
		srv.Close()
		if err != nil || id != 42 {
			t.Fatalf("AddSeries = %d, %v; want 42", id, err)
		}
		if got["seriesType"] != seriesType {
			t.Errorf("seriesType = %v, want %s", got["seriesType"], seriesType)
		}
	}
}
