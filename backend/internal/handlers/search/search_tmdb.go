package search

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/tmdb"
	"github.com/Mantie7553/MediaHub/backend/internal/locks"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
	"github.com/lib/pq"
)

// what Discover, search and saving need of TMDB: *tmdb.Client, or a stand-in in tests
type tmdbSource interface {
	Configured() bool
	List(kind, list string, page int) ([]tmdb.Item, error)
	Search(kind, query string) ([]tmdb.Item, error)
	Details(kind string, id int) (tmdb.Details, error)
	Discover(kind string, genreIDs []int, page int) ([]tmdb.Item, error)
}

// how many of TMDB's pages of 20 each Discover list reads
const tmdbDiscoverPages = 3

// TMDB's show and movie ids overlap, and a title's external id is unique per source, so a show's
// is kept as "tv:<id>" and a movie's as the bare id (which dispatch's resolveTmdbID reads)
const tvIDPrefix = "tv:"

// usesTmdb says whether Discover and search find this type on TMDB. Movies fall back to
// AniList's anime films when TMDB isn't set up
func usesTmdb(mediaType string, client tmdbSource) bool {
	return mediaType == "tv" || (mediaType == "movie" && client.Configured())
}

// tmdbKind is TMDB's name for a media type
func tmdbKind(mediaType string) string {
	if mediaType == "tv" {
		return tmdb.TV
	}
	return tmdb.Movie
}

// tmdbExternalID is the external id a TMDB result is saved with
func tmdbExternalID(mediaType string, id int) string {
	if mediaType == "tv" {
		return tvIDPrefix + strconv.Itoa(id)
	}
	return strconv.Itoa(id)
}

/*
Function:	parseTmdbExternalID
Purpose:	the TMDB id in a saved external id, checking it is the right kind for the type
Returns:	false when it isn't a TMDB id of that kind
*/
func parseTmdbExternalID(mediaType, externalID string) (int, bool) {
	raw, isShow := strings.CutPrefix(externalID, tvIDPrefix)
	if isShow != (mediaType == "tv") {
		return 0, false
	}
	id, err := strconv.Atoi(raw)
	return id, err == nil && id > 0
}

/*
Function:	fromTmdb
Purpose:	TMDB shows or movies as results. Anime shows are left out: the Anime tab finds them on
AniList with their seasons, and saved from here they'd be a second title for the same series
*/
func fromTmdb(items []tmdb.Item, mediaType string) []SearchResult {
	out := make([]SearchResult, 0, len(items))
	seen := map[int]bool{}
	for _, it := range items {
		if seen[it.ID] || (mediaType == "tv" && it.IsAnime()) {
			continue
		}
		seen[it.ID] = true
		out = append(out, SearchResult{
			ExternalID:     tmdbExternalID(mediaType, it.ID),
			ExternalSource: "tmdb",
			Title:          it.DisplayTitle(),
			CoverImageURL:  it.PosterURL(),
			Type:           mediaType,
			Genres:         it.Genres(tmdbKind(mediaType)),
		})
	}
	return out
}

/*
Function:	loadTmdbDiscovery
Purpose:	Discover's trending, popular and top rated shows or movies. A later page failing keeps
what was read
*/
func loadTmdbDiscovery(client tmdbSource, mediaType string) (discoveryResponse, error) {
	kind := tmdbKind(mediaType)
	lists := [3][]tmdb.Item{}
	for i, name := range []string{tmdb.Trending, tmdb.Popular, tmdb.TopRated} {
		for page := 1; page <= tmdbDiscoverPages; page++ {
			items, err := client.List(kind, name, page)
			if err != nil {
				if page == 1 {
					return discoveryResponse{}, err
				}
				logger.Warn("page %d of TMDB's %s %s: %s", page, name, kind, err.Error())
				break
			}
			lists[i] = append(lists[i], items...)
			if len(items) < 20 {
				break
			}
		}
	}
	return discoveryResponse{
		Trending: fromTmdb(lists[0], mediaType),
		Popular:  fromTmdb(lists[1], mediaType),
		TopRated: fromTmdb(lists[2], mediaType),
	}, nil
}

// search results for a query from TMDB
func loadTmdbSearch(client tmdbSource, mediaType, q string) ([]SearchResult, error) {
	items, err := client.Search(tmdbKind(mediaType), q)
	if err != nil {
		return nil, err
	}
	return fromTmdb(items, mediaType), nil
}

// a TMDB title being saved, with its details when TMDB gave them
type tmdbSave struct {
	id      int
	details *tmdb.Details
}

/*
Function:	tmdbOf
Purpose:	for a save of a TMDB show or movie, its id and details. TMDB being down doesn't stop the
save; the title is kept with what the request had
Returns:	nil for a save that isn't a TMDB title, a badRequest for one whose id is wrong
*/
func (h *Handler) tmdbOf(req saveRequest) (*tmdbSave, error) {
	if req.ExternalSource != "tmdb" {
		if req.Type == "tv" {
			return nil, badRequest("TV shows are saved from TMDB")
		}
		return nil, nil
	}
	if req.Type != "tv" && req.Type != "movie" {
		return nil, badRequest("only TV shows and movies come from TMDB")
	}
	id, ok := parseTmdbExternalID(req.Type, req.ExternalID)
	if !ok {
		return nil, badRequest("that isn't a TMDB id for a " + map[bool]string{true: "show", false: "movie"}[req.Type == "tv"])
	}
	save := &tmdbSave{id: id}
	if d, err := h.tmdb.Details(tmdbKind(req.Type), id); err != nil {
		logger.Warn("TMDB details of %s %d: %s", req.Type, id, err.Error())
	} else {
		save.details = &d
	}
	return save, nil
}

/*
Function:	titleOfTmdb
Purpose:	the title already in the library for a TMDB show or movie: a series by its TVDB id (as
Sonarr's sync saves it), a movie by its TMDB id (as Radarr's does)
Returns:	sql.ErrNoRows when there is none
*/
func (h *Handler) titleOfTmdb(mediaType string, save *tmdbSave) (string, error) {
	var id string
	if mediaType == "movie" {
		err := h.db.QueryRow(`SELECT id FROM media_items WHERE type = 'movie' AND tmdb_id = $1`, save.id).Scan(&id)
		return id, err
	}
	if save.details == nil || save.details.ExternalIDs.TvdbID <= 0 {
		return "", sql.ErrNoRows
	}
	err := h.db.QueryRow(`SELECT id FROM media_items WHERE type IN ('anime', 'tv') AND tvdb_id = $1`,
		save.details.ExternalIDs.TvdbID).Scan(&id)
	return id, err
}

/*
Function:	fillTmdb
Purpose:	give a title saved from TMDB its ids, description, date and details: the TVDB id Sonarr
adds a show by, the TMDB id Radarr adds a movie by, and whether a movie is an anime film. Fields
an admin set stay as they are
Params:
  - mediaItemID: the title
  - mediaType: tv or movie
  - save: its TMDB id and details
*/
func (h *Handler) fillTmdb(mediaItemID, mediaType string, save *tmdbSave) error {
	if mediaType == "movie" {
		maps, err := arr.LoadAnimeMaps()
		if err != nil {
			logger.Warn("anime maps unavailable for TMDB movie %d: %v", save.id, err)
		}
		_, isAnime := maps.TmdbToAnilist[save.id]
		if d := save.details; d != nil {
			isAnime = isAnime || arr.LooksAnime(d.OriginalLanguage, d.GenreNames())
		}
		if _, err := h.db.Exec(
			`UPDATE media_items SET tmdb_id = $1, is_anime = is_anime OR $2 WHERE id = $3 AND tmdb_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM media_items o WHERE o.type = 'movie' AND o.tmdb_id = $1 AND o.id <> $3)`,
			save.id, isAnime, mediaItemID,
		); err != nil {
			return fmt.Errorf("saving the TMDB id: %w", err)
		}
	}
	d := save.details
	if d == nil {
		return nil
	}
	if mediaType == "tv" && d.ExternalIDs.TvdbID > 0 {
		if _, err := h.db.Exec(
			`UPDATE media_items SET tvdb_id = $1 WHERE id = $2 AND tvdb_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM media_items o WHERE o.type IN ('anime', 'tv') AND o.tvdb_id = $1)`,
			d.ExternalIDs.TvdbID, mediaItemID,
		); err != nil {
			return fmt.Errorf("saving the TVDB id: %w", err)
		}
	}
	if _, err := h.db.Exec(
		`UPDATE media_items SET
		`+locks.Keep(locks.Description, "description", "COALESCE(description, $1)")+`,
		`+locks.Keep(locks.ReleaseDate, "release_date", "COALESCE(release_date, $2::date)")+`
		WHERE id = $3`,
		utils.NullString(d.Overview), utils.NullString(d.Date()), mediaItemID,
	); err != nil {
		return fmt.Errorf("saving the description: %w", err)
	}

	var err error
	if mediaType == "tv" {
		// a show's network stands where an anime's studio does
		_, err = h.db.Exec(
			`INSERT INTO anime_metadata (media_item_id, studio, status, genres)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (media_item_id) DO UPDATE SET
			`+locks.KeepMeta(locks.Studio, "anime_metadata", "studio", "COALESCE(EXCLUDED.studio, anime_metadata.studio)")+`,
			`+locks.KeepMeta(locks.Status, "anime_metadata", "status", "COALESCE(EXCLUDED.status, anime_metadata.status)")+`,
			`+locks.KeepMeta(locks.Genres, "anime_metadata", "genres", "EXCLUDED.genres"),
			mediaItemID, utils.NullString(d.Network()), utils.NullString(d.LibraryStatus()), pq.Array(d.GenreNames()),
		)
	} else {
		runtime := d.Runtime
		_, err = h.db.Exec(
			`INSERT INTO movie_metadata (media_item_id, runtime_mins, director, genres)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (media_item_id) DO UPDATE SET
			`+locks.KeepMeta(locks.RuntimeMins, "movie_metadata", "runtime_mins", "COALESCE(EXCLUDED.runtime_mins, movie_metadata.runtime_mins)")+`,
			`+locks.KeepMeta(locks.Director, "movie_metadata", "director", "COALESCE(EXCLUDED.director, movie_metadata.director)")+`,
			`+locks.KeepMeta(locks.Genres, "movie_metadata", "genres", "EXCLUDED.genres"),
			mediaItemID, utils.NullInt(&runtime), utils.NullString(d.Director()), pq.Array(d.GenreNames()),
		)
	}
	if err != nil {
		return fmt.Errorf("saving the details: %w", err)
	}
	return nil
}

// isTmdbOff says whether a failure is TMDB not being set up, which the user can't fix by retrying
func isTmdbOff(err error) bool {
	return errors.Is(err, tmdb.ErrNotConfigured)
}
