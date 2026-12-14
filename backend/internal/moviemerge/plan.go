/*
Package moviemerge folds duplicate movie titles into one. A movie saved from AniList before
titles followed Radarr (or before media_items.tmdb_id) can sit beside the title Radarr's sync
made for the same film. A merge keeps one, carries everyone's status, rating, progress, watch
time, wishlist and collections over to it, moves its downloads, and deletes the others
*/
package moviemerge

import (
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode"
)

// Movie is a movie title in the library, as the merge sees it
type Movie struct {
	ID    string `json:"id"`
	Title string `json:"title"`
	// its release year, 0 when unknown
	Year int `json:"year"`
	// linked to a Radarr movie
	Radarr bool `json:"radarr"`
	TmdbID int  `json:"tmdb_id"`
	// the AniList entry it was saved from, 0 for none
	AnilistID int       `json:"anilist_id"`
	HasFile   bool      `json:"has_file"`
	CreatedAt time.Time `json:"-"`
}

// Group is a film with more than one title in the library
type Group struct {
	// the title the others fold into
	Keep Movie   `json:"keep"`
	Drop []Movie `json:"drop"`
	// why they can't be merged, "" when they can
	Problem string `json:"problem,omitempty"`
}

/*
Function:	normalTitle
Purpose:	a title as duplicates are matched by: lower case, letters and digits only, without a
leading "the". "The Garden of Words" and "Garden of Words!" match
*/
func normalTitle(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		} else {
			b.WriteRune(' ')
		}
	}
	words := strings.Fields(b.String())
	if len(words) > 1 && words[0] == "the" {
		words = words[1:]
	}
	return strings.Join(words, "")
}

/*
Function:	matchKeys
Purpose:	what makes two movies the same film: the same TMDB id (its own, or the one Fribb's list
gives its AniList entry), or the same title and release year. A title with no year never
matches by name, two films can share one
Params:
  - m: the movie
  - anilistToTmdb: Fribb's AniList → TMDB movie ids
*/
func matchKeys(m Movie, anilistToTmdb map[int]int) []string {
	var keys []string
	if m.TmdbID > 0 {
		keys = append(keys, "tmdb:"+strconv.Itoa(m.TmdbID))
	}
	if tmdb := anilistToTmdb[m.AnilistID]; m.AnilistID > 0 && tmdb > 0 && tmdb != m.TmdbID {
		keys = append(keys, "tmdb:"+strconv.Itoa(tmdb))
	}
	if t := normalTitle(m.Title); t != "" && m.Year > 0 {
		keys = append(keys, "title:"+t+":"+strconv.Itoa(m.Year))
	}
	return keys
}

/*
Function:	groupMovies
Purpose:	the films with more than one title, each with the title it keeps. Movies sharing any
match key are one film, also through a third one (A matches B by TMDB id, B matches C by name)
Params:
  - movies: every movie title
  - anilistToTmdb: Fribb's AniList → TMDB movie ids
*/
func groupMovies(movies []Movie, anilistToTmdb map[int]int) []Group {
	parent := make([]int, len(movies))
	for i := range parent {
		parent[i] = i
	}
	var find func(int) int
	find = func(i int) int {
		if parent[i] != i {
			parent[i] = find(parent[i])
		}
		return parent[i]
	}
	owner := map[string]int{}
	for i, m := range movies {
		for _, k := range matchKeys(m, anilistToTmdb) {
			if j, ok := owner[k]; ok {
				parent[find(i)] = find(j)
			} else {
				owner[k] = i
			}
		}
	}

	byRoot := map[int][]Movie{}
	for i, m := range movies {
		byRoot[find(i)] = append(byRoot[find(i)], m)
	}
	var groups []Group
	for _, ms := range byRoot {
		if len(ms) > 1 {
			groups = append(groups, plan(ms))
		}
	}
	sort.Slice(groups, func(i, j int) bool {
		return strings.ToLower(groups[i].Keep.Title) < strings.ToLower(groups[j].Keep.Title)
	})
	return groups
}

/*
Function:	plan
Purpose:	which of a film's titles to keep: the one linked to Radarr, else one with a TMDB id,
else one with a file, else the oldest
Params:
  - movies: the film's titles, at least one
*/
func plan(movies []Movie) Group {
	ms := append([]Movie(nil), movies...)
	sort.SliceStable(ms, func(i, j int) bool {
		a, b := ms[i], ms[j]
		if a.Radarr != b.Radarr {
			return a.Radarr
		}
		if (a.TmdbID > 0) != (b.TmdbID > 0) {
			return a.TmdbID > 0
		}
		if a.HasFile != b.HasFile {
			return a.HasFile
		}
		return a.CreatedAt.Before(b.CreatedAt)
	})
	return Group{Keep: ms[0], Drop: ms[1:]}
}
