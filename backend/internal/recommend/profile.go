/*
Package recommend works out what a user might like next from what they've already watched and
read: a taste profile of genre weights (from stats.Taste), and a score for each candidate title
by how well its genres fit that profile
*/
package recommend

import (
	"math"
	"sort"
	"strings"

	"github.com/Mantie7553/MediaHub/backend/internal/stats"
)

// how much a title of another kind counts towards a kind's taste: a movie watcher's taste says
// something about the shows they'd like, but less than the shows they watched
const otherKindWeight = 0.4

// how much an unrated title the user spent time on counts, against a rating's factor (an 8 is 1)
const unratedFactor = 0.75

// what a dropped title counts for when it has no rating
const droppedFactor = -0.5

// Profile is a user's taste for one kind: a weight per genre, the best liked genre at 1, and the
// titles behind them, for saying why a candidate is recommended
type Profile struct {
	// lowercased genre to its weight, from -1 to 1 (or below -1 when disliked more than the top
	// genre is liked)
	Weights map[string]float64
	// the name each lowercased genre is shown with
	names map[string]string
	// titles with a positive weight, best first: the user's own kind ahead of other kinds
	liked []likedTitle
}

type likedTitle struct {
	title  string
	weight float64
	genres map[string]bool
}

/*
Function:	TitleWeight
Purpose:	how much one title says about the user's taste, before its kind is weighed: more time,
more parts and finishing it count up, the rating says whether that was liking it (an 8 counts
fully, a 5 not at all, below that against), and dropping it counts against it
*/
func TitleWeight(t stats.TasteTitle) float64 {
	engagement := 1 + math.Log1p(t.Secs/3600) + 0.5*math.Log1p(float64(t.Units))
	dropped := t.Status != nil && *t.Status == "dropped"
	if t.Status != nil && *t.Status == "completed" {
		engagement += 0.5
	}

	factor := unratedFactor
	switch {
	case t.Rating != nil:
		factor = (float64(*t.Rating) - 5) / 3
		if dropped {
			factor = min(factor, 0) + droppedFactor
		}
	case dropped:
		factor = droppedFactor
	}
	return engagement * factor
}

/*
Function:	BuildProfile
Purpose:	the user's taste for a kind from the titles they've done something with. Each title's
weight is shared out over its genres (a title with many genres says less about each), and genres
are matched without regard to case
Params:
  - titles: from stats.Taste, genres already under one name each
  - kind: the kind the profile is for; titles of other kinds count otherKindWeight as much
*/
func BuildProfile(titles []stats.TasteTitle, kind string) Profile {
	p := Profile{Weights: map[string]float64{}, names: map[string]string{}}
	type scored struct {
		likedTitle
		sameKind bool
	}
	var liked []scored
	for _, t := range titles {
		if len(t.Genres) == 0 {
			continue
		}
		w := TitleWeight(t)
		sameKind := t.Kind == kind
		if !sameKind {
			w *= otherKindWeight
		}
		share := w / math.Sqrt(float64(len(t.Genres)))
		genres := map[string]bool{}
		for _, g := range t.Genres {
			key := strings.ToLower(g)
			if genres[key] {
				continue
			}
			genres[key] = true
			p.Weights[key] += share
			if _, ok := p.names[key]; !ok {
				p.names[key] = g
			}
		}
		if w > 0 {
			liked = append(liked, scored{likedTitle{title: t.Title, weight: w, genres: genres}, sameKind})
		}
	}

	top := 0.0
	for _, w := range p.Weights {
		top = max(top, w)
	}
	if top == 0 {
		// nothing liked: no taste to go on
		p.Weights = map[string]float64{}
		return p
	}
	for g := range p.Weights {
		p.Weights[g] /= top
	}

	sort.SliceStable(liked, func(i, j int) bool {
		if liked[i].sameKind != liked[j].sameKind {
			return liked[i].sameKind
		}
		return liked[i].weight > liked[j].weight
	})
	for _, l := range liked {
		p.liked = append(p.liked, l.likedTitle)
	}
	return p
}

// Empty says whether there's no taste to recommend from
func (p Profile) Empty() bool {
	return len(p.Weights) == 0
}

/*
Function:	TopGenres
Purpose:	the n best liked genres, best first, as they're shown. Only genres liked overall count
Params:
  - allowed: when not nil, only genres this says yes to (a source's genres, say)
*/
func (p Profile) TopGenres(n int, allowed func(genre string) bool) []string {
	keys := make([]string, 0, len(p.Weights))
	for g, w := range p.Weights {
		if w > 0 && (allowed == nil || allowed(p.names[g])) {
			keys = append(keys, g)
		}
	}
	sort.Slice(keys, func(i, j int) bool {
		if p.Weights[keys[i]] != p.Weights[keys[j]] {
			return p.Weights[keys[i]] > p.Weights[keys[j]]
		}
		return keys[i] < keys[j]
	})
	out := []string{}
	for _, g := range keys[:min(n, len(keys))] {
		out = append(out, p.names[g])
	}
	return out
}

/*
Function:	Canonical
Purpose:	a source's genre names under the names stats use, through genre_aliases: "Science
Fiction" is Sci-Fi, "Action & Adventure" is both, "Anime" is none. Each genre once
Params:
  - aliases: from stats.GenreAliases
*/
func Canonical(raw []string, aliases map[string][]string) []string {
	out := []string{}
	seen := map[string]bool{}
	for _, r := range raw {
		r = strings.TrimSpace(r)
		if r == "" {
			continue
		}
		names, ok := aliases[strings.ToLower(r)]
		if !ok {
			names = []string{r}
		}
		for _, n := range names {
			if !seen[strings.ToLower(n)] {
				seen[strings.ToLower(n)] = true
				out = append(out, n)
			}
		}
	}
	return out
}
