package arr

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAddMovieSearchesForIt(t *testing.T) {
	var got struct {
		TmdbID     int  `json:"tmdbId"`
		Monitored  bool `json:"monitored"`
		AddOptions struct {
			SearchForMovie bool `json:"searchForMovie"`
		} `json:"addOptions"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		json.NewDecoder(r.Body).Decode(&got)
		w.WriteHeader(http.StatusCreated)
		w.Write([]byte(`{"id":7}`))
	}))
	defer srv.Close()

	c := &ArrClient{config: ArrConfig{BaseURL: srv.URL, APIKey: "key"}, http: &http.Client{Timeout: 5 * time.Second}}
	id, err := c.AddMovie(438631, 1, "/media/Movies")
	if err != nil || id != 7 {
		t.Fatalf("AddMovie = %d, %v; want 7", id, err)
	}
	if got.TmdbID != 438631 || !got.Monitored || !got.AddOptions.SearchForMovie {
		t.Errorf("sent %+v, want the movie monitored and searched for", got)
	}
}
