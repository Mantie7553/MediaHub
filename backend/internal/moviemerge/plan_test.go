package moviemerge

import (
	"testing"
	"time"
)

func TestNormalTitle(t *testing.T) {
	cases := map[string]string{
		"The Garden of Words":             "gardenofwords",
		"Garden of Words!":                "gardenofwords",
		"Kizumonogatari Part 1: Tekketsu": "kizumonogataripart1tekketsu",
		"The":                             "the",
		"  ":                              "",
	}
	for in, want := range cases {
		if got := normalTitle(in); got != want {
			t.Errorf("normalTitle(%q) = %q, want %q", in, got, want)
		}
	}
}

func ids(ms []Movie) []string {
	out := make([]string, len(ms))
	for i, m := range ms {
		out[i] = m.ID
	}
	return out
}

func TestGroupMovies(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	movies := []Movie{
		// saved from AniList before Radarr had it: Fribb maps it to Radarr's TMDB id
		{ID: "anilist-yourname", Title: "Kimi no Na wa.", Year: 2016, AnilistID: 21519, CreatedAt: day},
		{ID: "radarr-yourname", Title: "Your Name.", Year: 2016, Radarr: true, TmdbID: 372058, HasFile: true, CreatedAt: day.Add(time.Hour)},
		// no Fribb match: found by name and year
		{ID: "old-garden", Title: "The Garden of Words", Year: 2013, CreatedAt: day},
		{ID: "new-garden", Title: "Garden of Words", Year: 2013, TmdbID: 198375, CreatedAt: day.Add(time.Hour)},
		// same name, other year: a remake, not a duplicate
		{ID: "dune-1984", Title: "Dune", Year: 1984, TmdbID: 841},
		{ID: "dune-2021", Title: "Dune", Year: 2021, TmdbID: 438631},
		// no year: never matched by name
		{ID: "noyear-1", Title: "Untitled"},
		{ID: "noyear-2", Title: "Untitled"},
	}
	groups := groupMovies(movies, map[int]int{21519: 372058})
	if len(groups) != 2 {
		t.Fatalf("got %d groups, want 2: %+v", len(groups), groups)
	}
	// sorted by the kept title
	if g := groups[0]; g.Keep.ID != "new-garden" || len(g.Drop) != 1 || g.Drop[0].ID != "old-garden" {
		t.Errorf("garden: keep %s, drop %v", g.Keep.ID, ids(g.Drop))
	}
	if g := groups[1]; g.Keep.ID != "radarr-yourname" || len(g.Drop) != 1 || g.Drop[0].ID != "anilist-yourname" {
		t.Errorf("your name: keep %s, drop %v", g.Keep.ID, ids(g.Drop))
	}
}

func TestGroupMoviesChains(t *testing.T) {
	// A and B share a TMDB id, B and C a name and year: all three are one film
	movies := []Movie{
		{ID: "a", Title: "Something Else", Year: 2001, TmdbID: 5},
		{ID: "b", Title: "Spirited Away", Year: 2001, AnilistID: 199},
		{ID: "c", Title: "Spirited Away!", Year: 2001},
	}
	groups := groupMovies(movies, map[int]int{199: 5})
	if len(groups) != 1 || len(groups[0].Drop) != 2 || groups[0].Keep.ID != "a" {
		t.Fatalf("groups = %+v", groups)
	}
}

func TestPlanKeepOrder(t *testing.T) {
	day := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	cases := []struct {
		name   string
		movies []Movie
		keep   string
	}{
		{"radarr first", []Movie{{ID: "x", TmdbID: 1, HasFile: true}, {ID: "r", Radarr: true}}, "r"},
		{"then a TMDB id", []Movie{{ID: "x", HasFile: true}, {ID: "t", TmdbID: 1}}, "t"},
		{"then a file", []Movie{{ID: "x"}, {ID: "f", HasFile: true}}, "f"},
		{"then the oldest", []Movie{{ID: "new", CreatedAt: day.Add(time.Hour)}, {ID: "old", CreatedAt: day}}, "old"},
	}
	for _, c := range cases {
		if got := plan(c.movies).Keep.ID; got != c.keep {
			t.Errorf("%s: kept %s, want %s", c.name, got, c.keep)
		}
	}
}

func TestProblem(t *testing.T) {
	if p := problem(Group{Keep: Movie{Radarr: true}, Drop: []Movie{{Radarr: true}}}); p == "" {
		t.Error("two Radarr movies must not merge")
	}
	if p := problem(Group{Keep: Movie{TmdbID: 1}, Drop: []Movie{{TmdbID: 2}}}); p == "" {
		t.Error("two TMDB ids must not merge")
	}
	if p := problem(Group{Keep: Movie{Radarr: true, TmdbID: 1}, Drop: []Movie{{AnilistID: 9}, {TmdbID: 1}}}); p != "" {
		t.Errorf("mergeable group refused: %s", p)
	}
}
