package moviemerge

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"

	"github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
)

// ErrNotMergeable is a merge asked for that can't be done: its message says why
type ErrNotMergeable struct{ Reason string }

func (e ErrNotMergeable) Error() string { return e.Reason }

// every movie, or only the ones asked for
const moviesQuery = `SELECT mi.id, mi.title, COALESCE(EXTRACT(YEAR FROM mi.release_date)::int, 0),
	EXISTS (SELECT 1 FROM radarr_items ri WHERE ri.media_item_id = mi.id), COALESCE(mi.tmdb_id, 0),
	CASE WHEN mi.external_source = 'anilist' THEN mi.external_id ELSE '' END,
	COALESCE(mm.file_path, '') <> '', mi.created_at
	FROM media_items mi LEFT JOIN movie_metadata mm ON mm.media_item_id = mi.id
	WHERE mi.type = 'movie'`

/*
Function:	Load
Purpose:	the library's movies, or only the ones with these ids
Params:
  - db: the database
  - ids: the movies to load, nil for all of them
*/
func Load(db *sql.DB, ids []string) ([]Movie, error) {
	query, args := moviesQuery+` ORDER BY lower(mi.title)`, []any{}
	if ids != nil {
		query, args = moviesQuery+` AND mi.id = ANY($1::uuid[])`, []any{pq.Array(ids)}
	}
	rows, err := db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	movies := []Movie{}
	for rows.Next() {
		var m Movie
		var anilist string
		if err := rows.Scan(&m.ID, &m.Title, &m.Year, &m.Radarr, &m.TmdbID, &anilist, &m.HasFile, &m.CreatedAt); err != nil {
			return nil, err
		}
		m.AnilistID, _ = strconv.Atoi(anilist)
		movies = append(movies, m)
	}
	return movies, rows.Err()
}

/*
Function:	Find
Purpose:	the films with more than one title, and which title each keeps. Changes nothing
Params:
  - db: the database
  - anilistToTmdb: Fribb's AniList → TMDB movie ids
*/
func Find(db *sql.DB, anilistToTmdb map[int]int) ([]Group, error) {
	movies, err := Load(db, nil)
	if err != nil {
		return nil, err
	}
	groups := groupMovies(movies, anilistToTmdb)
	for i := range groups {
		groups[i].Problem = problem(groups[i])
	}
	return groups, nil
}

/*
Function:	problem
Purpose:	why a film's titles can't be merged, "" when they can: two of them linked to different
Radarr movies or with different TMDB ids are two films, whatever their names say
*/
func problem(g Group) string {
	for _, d := range g.Drop {
		if d.Radarr && g.Keep.Radarr {
			return "both are in Radarr, as two movies"
		}
		if d.TmdbID > 0 && g.Keep.TmdbID > 0 && d.TmdbID != g.Keep.TmdbID {
			return "they have different TMDB ids, so they're different films"
		}
	}
	return ""
}

/*
Function:	Merge
Purpose:	merge these movies into one title, in one transaction. Which one is kept is worked out
the way Find does it
Params:
  - db: the database
  - ids: two or more movie titles

Returns: the group as merged; an ErrNotMergeable when the movies can't be merged
*/
func Merge(db *sql.DB, ids []string) (Group, error) {
	seen := map[string]bool{}
	for _, id := range ids {
		seen[id] = true
	}
	if len(seen) < 2 {
		return Group{}, ErrNotMergeable{"pick at least two movies to merge"}
	}
	movies, err := Load(db, ids)
	if err != nil {
		return Group{}, err
	}
	if len(movies) != len(seen) {
		return Group{}, ErrNotMergeable{"some of those aren't movies in the library any more"}
	}
	g := plan(movies)
	if p := problem(g); p != "" {
		return g, ErrNotMergeable{"can't merge: " + p}
	}

	tx, err := db.Begin()
	if err != nil {
		return g, err
	}
	defer tx.Rollback()
	for _, d := range g.Drop {
		if err := moveMovie(tx, d.ID, g.Keep.ID); err != nil {
			return g, fmt.Errorf("merging %s: %w", d.Title, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return g, err
	}
	logger.Info("merged %d movie titles into %s", len(g.Drop), g.Keep.Title)
	return g, nil
}

// a list status's rank: the further along wins a merge
const statusRank = `CASE %s WHEN 'completed' THEN 4 WHEN 'current' THEN 3 WHEN 'dropped' THEN 3
	WHEN 'planned' THEN 2 ELSE 1 END`

/*
Function:	moveMovie
Purpose:	point everything that points at a movie title being merged at the kept one, then
delete it. Where both have the same thing (a list entry, a collection entry, a day of watch
time) the two are combined or the merged one's is dropped
Params:
  - tx: the merge's transaction
  - from: the title merged away
  - to: the title kept
*/
func moveMovie(tx *sql.Tx, from, to string) error {
	steps := []struct {
		what  string
		query string
	}{
		// the further status wins, a rating the user gave the kept title stays
		{"list entries", `INSERT INTO user_media_status (user_id, media_item_id, status, rating, rating_is_set, updated_at)
			SELECT user_id, $2, status, rating, rating_is_set, updated_at FROM user_media_status WHERE media_item_id = $1
			ON CONFLICT (user_id, media_item_id) DO UPDATE SET
			status = CASE WHEN ` + fmt.Sprintf(statusRank, "EXCLUDED.status") + ` > ` + fmt.Sprintf(statusRank, "user_media_status.status") + `
				THEN EXCLUDED.status ELSE user_media_status.status END,
			rating = COALESCE(user_media_status.rating, EXCLUDED.rating),
			rating_is_set = CASE WHEN user_media_status.rating IS NULL THEN EXCLUDED.rating_is_set ELSE user_media_status.rating_is_set END,
			updated_at = GREATEST(user_media_status.updated_at, EXCLUDED.updated_at)`},
		// the newer playback position wins
		{"playback positions", `INSERT INTO user_movie_progress (user_id, media_item_id, position_secs, duration_secs, updated_at)
			SELECT user_id, $2, position_secs, duration_secs, updated_at FROM user_movie_progress WHERE media_item_id = $1
			ON CONFLICT (user_id, media_item_id) DO UPDATE SET
			position_secs = EXCLUDED.position_secs, duration_secs = EXCLUDED.duration_secs, updated_at = EXCLUDED.updated_at
			WHERE EXCLUDED.updated_at > user_movie_progress.updated_at`},
		{"watch time", `INSERT INTO watch_time (user_id, media_item_id, day, seconds)
			SELECT user_id, $2, day, seconds FROM watch_time WHERE media_item_id = $1
			ON CONFLICT (user_id, media_item_id, day) DO UPDATE SET seconds = watch_time.seconds + EXCLUDED.seconds`},
		{"wishlist", `INSERT INTO user_wishlist (user_id, media_item_id, created_at)
			SELECT user_id, $2, created_at FROM user_wishlist WHERE media_item_id = $1
			ON CONFLICT DO NOTHING`},
		{"duplicate collection entries", `DELETE FROM collection_items c WHERE c.media_item_id = $1
			AND EXISTS (SELECT 1 FROM collection_items k WHERE k.collection_id = c.collection_id AND k.media_item_id = $2)`},
		{"collection entries", `UPDATE collection_items SET media_item_id = $2 WHERE media_item_id = $1`},
		{"download requests", `UPDATE download_requests r SET media_item_id = $2 WHERE r.media_item_id = $1
			AND NOT EXISTS (SELECT 1 FROM download_requests o WHERE o.media_item_id = $2 AND o.requested_by = r.requested_by)`},
		{"download jobs", `UPDATE download_jobs SET media_item_id = $2 WHERE media_item_id = $1`},
		// notifications open the kept title's page instead of one that's gone
		{"notification links", `UPDATE notifications SET link = replace(link, $1::text, $2::text)
			WHERE link LIKE '%' || $1::text || '%'`},
		{"Radarr link", `UPDATE radarr_items SET media_item_id = $2 WHERE media_item_id = $1
			AND NOT EXISTS (SELECT 1 FROM radarr_items WHERE media_item_id = $2)`},
		// the kept title takes the file and details it lacks
		{"movie details", `INSERT INTO movie_metadata (media_item_id, runtime_mins, director, genres, file_path)
			SELECT $2, runtime_mins, director, genres, file_path FROM movie_metadata WHERE media_item_id = $1
			ON CONFLICT (media_item_id) DO UPDATE SET
			runtime_mins = COALESCE(movie_metadata.runtime_mins, EXCLUDED.runtime_mins),
			director = COALESCE(movie_metadata.director, EXCLUDED.director),
			genres = COALESCE(movie_metadata.genres, EXCLUDED.genres),
			file_path = COALESCE(NULLIF(movie_metadata.file_path, ''), EXCLUDED.file_path)`},
	}
	for _, s := range steps {
		if _, err := tx.Exec(s.query, from, to); err != nil {
			return fmt.Errorf("%s: %w", s.what, err)
		}
	}
	// a request left behind (its user asked for the kept title too) keeps the name it was for:
	// a request with no title and no name breaks its check once the title is gone
	if _, err := tx.Exec(
		`UPDATE download_requests r SET title_override = COALESCE(r.title_override, mi.title)
		FROM media_items mi WHERE mi.id = $1 AND r.media_item_id = $1`,
		from,
	); err != nil {
		return fmt.Errorf("download requests left behind: %w", err)
	}
	return moveIdentity(tx, from, to)
}

/*
Function:	moveIdentity
Purpose:	delete the merged title, then give the kept one the ids and details it lacks: its TMDB
id, so Radarr finds it, and its AniList id, so saving the film from AniList again lands on it.
The merged title goes first, both ids are unique
*/
func moveIdentity(tx *sql.Tx, from, to string) error {
	var tmdb sql.NullInt64
	var externalID, externalSource, description, cover sql.NullString
	var release sql.NullTime
	var anime bool
	err := tx.QueryRow(
		`DELETE FROM media_items WHERE id = $1
		RETURNING tmdb_id, external_id, external_source::text, description, cover_image_url, release_date, is_anime`,
		from,
	).Scan(&tmdb, &externalID, &externalSource, &description, &cover, &release, &anime)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("deleting the title: %w", err)
	}
	if _, err := tx.Exec(
		`UPDATE media_items SET tmdb_id = COALESCE(tmdb_id, $2), description = COALESCE(description, $3),
		cover_image_url = COALESCE(cover_image_url, $4), release_date = COALESCE(release_date, $5),
		is_anime = is_anime OR $6, updated_at = NOW()
		WHERE id = $1`,
		to, tmdb, description, cover, release, anime,
	); err != nil {
		return fmt.Errorf("updating the kept title: %w", err)
	}
	if externalID.Valid && externalSource.Valid {
		if _, err := tx.Exec(
			`UPDATE media_items SET external_id = $2, external_source = $3::external_source
			WHERE id = $1 AND external_id IS NULL`,
			to, externalID, externalSource,
		); err != nil {
			return fmt.Errorf("updating the kept title's source: %w", err)
		}
	}
	return nil
}
