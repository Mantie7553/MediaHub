package downloader

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
)

func TestSearchExistingMovie(t *testing.T) {
	tests := []struct {
		name          string
		movie         string
		commandStatus int
		wantSearch    bool
		wantErr       bool
	}{
		{"missing", `{"id":7,"monitored":true,"hasFile":false}`, http.StatusCreated, true, false},
		{"has a file", `{"id":7,"monitored":true,"hasFile":true}`, http.StatusCreated, false, false},
		{"unmonitored", `{"id":7,"monitored":false,"hasFile":false}`, http.StatusCreated, false, false},
		{"search refused", `{"id":7,"monitored":true,"hasFile":false}`, http.StatusInternalServerError, true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var command struct {
				Name     string `json:"name"`
				MovieIDs []int  `json:"movieIds"`
			}
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				switch r.Method + " " + r.URL.Path {
				case "GET /api/v3/movie/7":
					w.Write([]byte(tt.movie))
				case "POST /api/v3/command":
					json.NewDecoder(r.Body).Decode(&command)
					w.WriteHeader(tt.commandStatus)
				default:
					t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
				}
			}))
			defer srv.Close()
			t.Setenv("RADARR_URL", srv.URL)
			t.Setenv("RADARR_API_KEY", "key")

			err := searchExistingMovie(arr.NewArrClient("RADARR_URL", "RADARR_API_KEY"), 7)
			if (err != nil) != tt.wantErr {
				t.Fatalf("error = %v, want one: %v", err, tt.wantErr)
			}
			if !tt.wantSearch {
				if command.Name != "" {
					t.Errorf("sent %+v, want no search", command)
				}
				return
			}
			if command.Name != "MoviesSearch" || len(command.MovieIDs) != 1 || command.MovieIDs[0] != 7 {
				t.Errorf("sent %+v, want a MoviesSearch of movie 7", command)
			}
		})
	}
}
