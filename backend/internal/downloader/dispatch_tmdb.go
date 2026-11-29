package downloader

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
)

// movieRef: what a movie's media_items row says about where it came from
type movieRef struct {
	Title      string
	Year       int // 0 when its release date is unknown
	TmdbID     int // media_items.tmdb_id, 0 when unset
	ExternalID string
	Source     string // external_source: anilist, tmdb, manual, ...
}

/*
Function:	resolveTmdbID
Purpose:	the TMDB id Radarr adds a movie by, and Radarr's own id for it when Radarr already has
it (0 otherwise). Tried in order: the saved tmdb_id, a TMDB external id, Fribb's TMDB id for an
AniList id, then Radarr's search by title, which must match the year (or, with no year, the
title exactly). An AniList id is never sent as a TMDB id: with no match it's an error
Params:
  - ref: the movie's row
  - anilistToTmdb: Fribb's AniList → TMDB movie ids
  - lookup: Radarr's movie search
*/
func resolveTmdbID(ref movieRef, anilistToTmdb map[int]int,
	lookup func(term string) ([]arr.RadarrMovie, error)) (tmdbID int, radarrID int, err error) {
	switch {
	case ref.TmdbID > 0:
		tmdbID = ref.TmdbID
	case ref.Source == "tmdb" || ref.Source == "":
		if id, convErr := strconv.Atoi(ref.ExternalID); convErr == nil && id > 0 {
			tmdbID = id
		}
	case ref.Source == "anilist":
		if id, convErr := strconv.Atoi(ref.ExternalID); convErr == nil {
			tmdbID = anilistToTmdb[id]
		}
	}

	if tmdbID > 0 {
		// whether Radarr has it already; adding a movie twice is refused. If the search fails,
		// adding it still works for a movie Radarr doesn't have
		if found, lookupErr := lookup(fmt.Sprintf("tmdb:%d", tmdbID)); lookupErr == nil {
			for _, m := range found {
				if m.TmdbID == tmdbID {
					return tmdbID, m.ID, nil
				}
			}
		}
		return tmdbID, 0, nil
	}

	title := strings.TrimSpace(ref.Title)
	if title == "" {
		return 0, 0, fmt.Errorf("the movie has no title to search Radarr with")
	}
	term := title
	if ref.Year > 0 {
		term = fmt.Sprintf("%s %d", title, ref.Year)
	}
	found, err := lookup(term)
	if err != nil {
		return 0, 0, err
	}
	for _, m := range found {
		if m.TmdbID <= 0 {
			continue
		}
		if ref.Year > 0 && m.Year == ref.Year {
			return m.TmdbID, m.ID, nil
		}
		if ref.Year == 0 && strings.EqualFold(strings.TrimSpace(m.Title), title) {
			return m.TmdbID, m.ID, nil
		}
	}
	return 0, 0, fmt.Errorf("no Radarr match for %q", term)
}
