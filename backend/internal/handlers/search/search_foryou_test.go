package search

import (
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"testing"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/tmdb"
)

func TestForYouRefusesUnknownTypes(t *testing.T) {
	rec := httptest.NewRecorder()
	NewHandler(nil).ForYou(rec, httptest.NewRequest(http.MethodGet, "/api/recommendations?type=music_track", nil))
	if rec.Code != http.StatusBadRequest {
		t.Errorf("status = %d, want 400", rec.Code)
	}
}

func TestTasteKindsLeaveOutMusicAndHiddenTypes(t *testing.T) {
	got := tasteKinds("tv", []string{"anime", "tv"})
	if !slices.Equal(got, []string{"tv", "movie", "manga", "light_novel"}) {
		t.Errorf("kinds = %v", got)
	}
}

func TestSourceGenreNamesGoThroughAliases(t *testing.T) {
	aliases := map[string][]string{
		"science fiction":    {"Sci-Fi"},
		"sci-fi & fantasy":   {"Sci-Fi", "Fantasy"},
		"action & adventure": {"Action", "Adventure"},
	}
	names := map[string]string{}
	for id, name := range tmdb.GenreNames(tmdb.TV) {
		names[name] = strconv.Itoa(id)
	}
	got := sourceGenreNames(names, aliases)
	if !slices.Equal(got["sci-fi"], []string{"10765"}) || !slices.Equal(got["action"], []string{"10759"}) {
		t.Errorf("tv genres = %v", got)
	}
	if !slices.Equal(got["drama"], []string{"18"}) {
		t.Errorf("a genre without an alias keeps its name: %v", got["drama"])
	}
}

func TestSourceCandidatesSkipKnownTitlesAndMergeLists(t *testing.T) {
	aliases := map[string][]string{"science fiction": {"Sci-Fi"}}
	romance := []SearchResult{
		{ExternalID: "1", ExternalSource: "anilist", Title: "Watched", Genres: []string{"Romance"}},
		{ExternalID: "2", ExternalSource: "anilist", Title: "New", Genres: []string{"Romance", "Science Fiction"}},
		{ExternalID: "3", ExternalSource: "anilist", Title: "Season Two", Genres: []string{"Romance"}},
		{ExternalID: "4", ExternalSource: "anilist", Title: "Same’s Name – Movie", Genres: []string{"Romance"}},
	}
	scifi := []SearchResult{
		{ExternalID: "2", ExternalSource: "anilist", Title: "New", Genres: []string{"Romance", "Science Fiction"}},
		{ExternalID: "5", ExternalSource: "anilist", Title: "Other", Genres: []string{"Science Fiction"}},
		{ExternalID: "6", ExternalSource: "anilist", Title: " ", Genres: []string{"Science Fiction"}},
	}
	skip := map[string]bool{"anilist:1": true, "tvdb:77": true, titleKey("Same's  Name - Movie"): true}
	maps := arr.AnimeMaps{AnilistToShow: map[int]arr.TvdbSeason{3: {TvdbID: 77}}}

	got := sourceCandidates([][]SearchResult{romance, scifi}, aliases, skip, maps)
	titles := []string{}
	for _, c := range got {
		titles = append(titles, c.Item.(Recommendation).Title)
	}
	if !slices.Equal(titles, []string{"New", "Other"}) {
		t.Fatalf("candidates = %v", titles)
	}
	if got[0].Popularity != 1 {
		t.Errorf("a result keeps its best place: %v", got[0].Popularity)
	}
	if !slices.Equal(got[0].Genres, []string{"Romance", "Sci-Fi"}) {
		t.Errorf("genres = %v", got[0].Genres)
	}
}
