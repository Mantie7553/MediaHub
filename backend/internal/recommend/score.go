package recommend

import (
	"math"
	"sort"
	"strings"
)

// how much a candidate's popularity in the lists it came from adds, at most, to its genre fit
const popularityWeight = 0.25

// what being on the server already adds: it can be watched or read right away
const libraryBonus = 0.15

// Candidate is a title that might be recommended
type Candidate struct {
	// any value the caller wants back with the result
	Item any
	// its genres under the names stats use (see Canonical)
	Genres []string
	// how popular it is among the candidates its source gave, 1 the most and 0 the least
	Popularity float64
	// on the server already
	InLibrary bool
}

// Pick is a recommended candidate, with its score and why it's recommended
type Pick struct {
	Candidate
	Score  float64
	Reason string
}

/*
Function:	Fit
Purpose:	how well a set of genres fits the taste: the weights of its genres, shared out like a
title's weight is (many genres fit each less), so a title in two genres the user loves beats one
in those two and five they don't care about
*/
func (p Profile) Fit(genres []string) float64 {
	if len(genres) == 0 {
		return 0
	}
	sum := 0.0
	for _, g := range genres {
		sum += p.Weights[strings.ToLower(g)]
	}
	return sum / math.Sqrt(float64(len(genres)))
}

/*
Function:	Rank
Purpose:	the candidates that fit the taste, best first, at most limit of them. A candidate with
no genres the user likes overall isn't recommended, however popular
*/
func (p Profile) Rank(candidates []Candidate, limit int) []Pick {
	picks := []Pick{}
	for _, c := range candidates {
		fit := p.Fit(c.Genres)
		if fit <= 0 {
			continue
		}
		score := fit + popularityWeight*min(max(c.Popularity, 0), 1)
		if c.InLibrary {
			score += libraryBonus
		}
		picks = append(picks, Pick{Candidate: c, Score: score})
	}
	sort.SliceStable(picks, func(i, j int) bool { return picks[i].Score > picks[j].Score })
	picks = picks[:min(limit, len(picks))]
	for i := range picks {
		picks[i].Reason = p.Reason(picks[i].Genres)
	}
	return picks
}

/*
Function:	Reason
Purpose:	why a title with these genres is recommended: a title the user liked that shares at
least two of them (all of them, for a title with one), or else its genres the user likes best
*/
func (p Profile) Reason(genres []string) string {
	keys := map[string]bool{}
	for _, g := range genres {
		keys[strings.ToLower(g)] = true
	}
	need := min(2, len(keys))
	best, bestScore := "", 0.0
	for _, l := range p.liked {
		shared := 0
		for g := range keys {
			if l.genres[g] {
				shared++
			}
		}
		// liked is best first, so a later title needs more in common to win
		if shared >= need && float64(shared)*l.weight > bestScore {
			best, bestScore = l.title, float64(shared)*l.weight
		}
	}
	if best != "" {
		return "Because you liked " + best
	}

	liked := []string{}
	for _, g := range genres {
		if p.Weights[strings.ToLower(g)] > 0 {
			liked = append(liked, g)
		}
	}
	sort.SliceStable(liked, func(i, j int) bool {
		return p.Weights[strings.ToLower(liked[i])] > p.Weights[strings.ToLower(liked[j])]
	})
	switch len(liked) {
	case 0:
		return ""
	case 1:
		return "For fans of " + p.display(liked[0])
	}
	return "For fans of " + p.display(liked[0]) + " and " + p.display(liked[1])
}

// display is a genre as the user's own titles name it
func (p Profile) display(genre string) string {
	if name, ok := p.names[strings.ToLower(genre)]; ok {
		return name
	}
	return genre
}
