package recommend

import (
	"slices"
	"testing"

	"github.com/Mantie7553/MediaHub/backend/internal/stats"
)

func ptr[T any](v T) *T { return &v }

func title(name, kind string, rating *int, status string, hours float64, genres ...string) stats.TasteTitle {
	t := stats.TasteTitle{Title: name, Kind: kind, Rating: rating, Secs: hours * 3600, Genres: genres}
	if status != "" {
		t.Status = ptr(status)
	}
	return t
}

func TestTitleWeightFollowsTheRating(t *testing.T) {
	loved := TitleWeight(title("a", "anime", ptr(10), "completed", 5))
	liked := TitleWeight(title("b", "anime", ptr(8), "completed", 5))
	meh := TitleWeight(title("c", "anime", ptr(5), "completed", 5))
	hated := TitleWeight(title("d", "anime", ptr(2), "completed", 5))
	if !(loved > liked && liked > 0 && meh == 0 && hated < 0) {
		t.Errorf("weights = %v %v %v %v", loved, liked, meh, hated)
	}
}

func TestTitleWeightCountsTimeAndDropping(t *testing.T) {
	long := TitleWeight(title("a", "anime", nil, "current", 40))
	short := TitleWeight(title("b", "anime", nil, "current", 1))
	if long <= short || short <= 0 {
		t.Errorf("more time should count more: %v vs %v", long, short)
	}
	if TitleWeight(title("c", "anime", nil, "dropped", 1)) >= 0 {
		t.Error("an unrated dropped title should count against its genres")
	}
	if TitleWeight(title("d", "anime", ptr(9), "dropped", 1)) >= 0 {
		t.Error("dropping a title counts against it whatever its rating")
	}
}

func TestBuildProfileWeighsTheKindAndNormalises(t *testing.T) {
	p := BuildProfile([]stats.TasteTitle{
		title("Toradora!", "anime", ptr(9), "completed", 10, "Romance", "Comedy"),
		title("Heat", "movie", ptr(9), "completed", 10, "Action", "Crime"),
		title("Boring", "anime", ptr(2), "dropped", 1, "Mecha"),
	}, "anime")
	if p.Weights["romance"] != 1 {
		t.Errorf("the best liked genre should be 1: %v", p.Weights)
	}
	if p.Weights["action"] <= 0 || p.Weights["action"] >= p.Weights["romance"] {
		t.Errorf("another kind's genres should count, less: %v", p.Weights)
	}
	if p.Weights["mecha"] >= 0 {
		t.Errorf("a disliked genre should weigh against: %v", p.Weights)
	}
	if got := p.TopGenres(3, nil); !slices.Equal(got, []string{"Comedy", "Romance", "Action"}) {
		t.Errorf("top genres = %v", got)
	}
	onlyAction := func(g string) bool { return g == "Action" }
	if got := p.TopGenres(3, onlyAction); !slices.Equal(got, []string{"Action"}) {
		t.Errorf("allowed top genres = %v", got)
	}
}

func TestBuildProfileWithNothingLiked(t *testing.T) {
	p := BuildProfile([]stats.TasteTitle{title("x", "anime", ptr(1), "dropped", 1, "Drama")}, "anime")
	if !p.Empty() || len(p.TopGenres(3, nil)) != 0 {
		t.Errorf("a user who liked nothing has no taste yet: %v", p.Weights)
	}
	if !BuildProfile(nil, "tv").Empty() {
		t.Error("no titles should be an empty profile")
	}
}

func TestRankPrefersGenreFitThenPopularity(t *testing.T) {
	p := BuildProfile([]stats.TasteTitle{
		title("Toradora!", "anime", ptr(10), "completed", 10, "Romance", "Comedy"),
		title("Gundam", "anime", ptr(2), "dropped", 1, "Mecha"),
	}, "anime")
	picks := p.Rank([]Candidate{
		{Item: "popular mecha", Genres: []string{"Mecha", "Action"}, Popularity: 1},
		{Item: "romcom", Genres: []string{"Romance", "Comedy"}, Popularity: 0.2},
		{Item: "romance with lots", Genres: []string{"Romance", "Drama", "Sports", "Music", "Ecchi"}, Popularity: 0.9},
		{Item: "on the server", Genres: []string{"Romance", "Comedy"}, Popularity: 0.2, InLibrary: true},
		{Item: "no genres", Popularity: 1},
	}, 10)
	got := []any{}
	for _, p := range picks {
		got = append(got, p.Item)
	}
	want := []any{"on the server", "romcom", "romance with lots"}
	if !slices.Equal(got, want) {
		t.Errorf("ranked %v, want %v", got, want)
	}
	if picks[0].Reason != "Because you liked Toradora!" {
		t.Errorf("reason = %q", picks[0].Reason)
	}
	if len(p.Rank([]Candidate{{Genres: []string{"Romance"}}, {Genres: []string{"Comedy"}}}, 1)) != 1 {
		t.Error("rank should stop at the limit")
	}
}

func TestReasonFallsBackToGenres(t *testing.T) {
	p := BuildProfile([]stats.TasteTitle{
		title("Toradora!", "anime", ptr(10), "completed", 10, "Romance", "Comedy"),
		title("Haikyu!!", "anime", ptr(8), "completed", 10, "Sports", "Drama"),
	}, "anime")
	if got := p.Reason([]string{"Romance", "Sports", "Horror"}); got != "For fans of Romance and Sports" {
		t.Errorf("reason = %q", got)
	}
	if got := p.Reason([]string{"Comedy"}); got != "Because you liked Toradora!" {
		t.Errorf("a title of one genre needs just that one shared: %q", got)
	}
	if got := p.Reason([]string{"Horror"}); got != "" {
		t.Errorf("nothing liked in common should give no reason: %q", got)
	}
}

func TestCanonicalUsesAliases(t *testing.T) {
	aliases := map[string][]string{
		"science fiction":    {"Sci-Fi"},
		"action & adventure": {"Action", "Adventure"},
		"anime":              {},
	}
	got := Canonical([]string{"Science Fiction", "Action & Adventure", "Anime", "action", " Drama ", ""}, aliases)
	if !slices.Equal(got, []string{"Sci-Fi", "Action", "Adventure", "Drama"}) {
		t.Errorf("canonical = %v", got)
	}
}
