package downloader

import (
	"errors"
	"testing"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
)

func TestResolveTmdbID(t *testing.T) {
	// Your Name: AniList 21519, TMDB 372058
	fribb := map[int]int{21519: 372058}
	radarr := map[string][]arr.RadarrMovie{
		"tmdb:372058":     {{ID: 0, TmdbID: 372058, Title: "Your Name.", Year: 2016}},
		"tmdb:129":        {{ID: 4, TmdbID: 129, Title: "Spirited Away", Year: 2001}},
		"Akira 1988":      {{TmdbID: 999, Title: "Akira", Year: 2020}, {ID: 7, TmdbID: 149, Title: "Akira", Year: 1988}},
		"perfect blue":    {{TmdbID: 10494, Title: "Perfect Blue", Year: 1997}},
		"Paprika":         {{TmdbID: 4977, Title: "Paprika 2", Year: 2006}},
		"Unknown Movie 2": nil,
	}
	var terms []string
	lookup := func(term string) ([]arr.RadarrMovie, error) {
		terms = append(terms, term)
		if term == "tmdb:500" {
			return nil, errors.New("radarr down")
		}
		return radarr[term], nil
	}

	cases := []struct {
		name       string
		ref        movieRef
		wantTmdb   int
		wantRadarr int
		wantErr    bool
	}{
		{"saved tmdb_id wins over the AniList id", movieRef{TmdbID: 372058, ExternalID: "21519", Source: "anilist"}, 372058, 0, false},
		{"tmdb source used as is", movieRef{ExternalID: "129", Source: "tmdb"}, 129, 4, false},
		{"AniList id mapped through Fribb", movieRef{ExternalID: "21519", Source: "anilist"}, 372058, 0, false},
		{"lookup failing still adds by the known id", movieRef{TmdbID: 500}, 500, 0, false},
		{"unmapped AniList id searched by title and year", movieRef{Title: "Akira", Year: 1988, ExternalID: "47", Source: "anilist"}, 149, 7, false},
		{"no year needs the exact title", movieRef{Title: "perfect blue", ExternalID: "437", Source: "anilist"}, 10494, 0, false},
		{"no year and a different title is an error", movieRef{Title: "Paprika", Source: "anilist", ExternalID: "2"}, 0, 0, true},
		{"no year match is an error, not a guess", movieRef{Title: "Akira", Year: 1999, ExternalID: "47", Source: "anilist"}, 0, 0, true},
		{"no results is an error", movieRef{Title: "Unknown Movie", Year: 2, Source: "anilist", ExternalID: "1"}, 0, 0, true},
		{"no title and no id is an error", movieRef{Source: "manual"}, 0, 0, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			terms = nil
			tmdb, radarrID, err := resolveTmdbID(c.ref, fribb, lookup)
			if (err != nil) != c.wantErr {
				t.Fatalf("err = %v, wantErr %v", err, c.wantErr)
			}
			if tmdb != c.wantTmdb || radarrID != c.wantRadarr {
				t.Errorf("got tmdb %d radarr %d, want %d %d", tmdb, radarrID, c.wantTmdb, c.wantRadarr)
			}
			for _, term := range terms {
				if c.ref.Source == "anilist" && term == "tmdb:"+c.ref.ExternalID {
					t.Errorf("AniList id %s was sent to Radarr as a TMDB id", c.ref.ExternalID)
				}
			}
		})
	}
}
