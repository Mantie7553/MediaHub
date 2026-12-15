package metafill

import (
	"database/sql"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/anilist"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/tmdb"
	"github.com/Mantie7553/MediaHub/backend/internal/locks"
	"github.com/lib/pq"
)

// candidate is a title missing something, and the id its source knows it by
type candidate struct {
	id, title, ref string
}

// list is a list to fill with, nil (fills nothing) when empty
func list(xs []string) any {
	clean := []string{}
	for _, x := range xs {
		if x = strings.TrimSpace(x); x != "" {
			clean = append(clean, x)
		}
	}
	if len(clean) == 0 {
		return nil
	}
	return pq.Array(clean)
}

// text is text to fill with, nil (fills nothing) when blank
func text(s string) any {
	if s = strings.TrimSpace(s); s == "" {
		return nil
	}
	return s
}

// minutes is a length to fill with, nil (fills nothing) when unknown
func minutes(n int) any {
	if n <= 0 {
		return nil
	}
	return n
}

func (f *Filler) candidates(query string) ([]candidate, error) {
	rows, err := f.db.Query(query)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var found []candidate
	for rows.Next() {
		var c candidate
		if err := rows.Scan(&c.id, &c.title, &c.ref); err != nil {
			return nil, err
		}
		found = append(found, c)
	}
	return found, rows.Err()
}

/*
Function:	each
Purpose:	ask a source about each candidate in turn, pausing between them, and fill what it gives.
A source that keeps failing stops the step until the next run
Params:
  - kind: the type, for the counts and errors
  - query: the candidates (id, title, the source's id for it)
  - pause: the wait between requests
  - one: asks about one candidate and fills it; reports whether anything was filled
*/
func (f *Filler) each(kind, query string, pause time.Duration, one func(candidate) (bool, error)) error {
	found, err := f.candidates(query)
	if err != nil {
		return err
	}
	failures := 0
	for i, c := range found {
		if i > 0 {
			time.Sleep(pause)
		}
		filled, err := one(c)
		if err != nil {
			f.fail(kind, fmt.Errorf("%s: %w", c.title, err))
			if failures++; failures >= maxFailuresInARow {
				return fmt.Errorf("stopped after %d failures in a row", failures)
			}
			continue
		}
		failures = 0
		f.asked(c.id)
		f.count(kind, filled)
	}
	return nil
}

/*
Function:	fillMovies
Purpose:	movies missing a director, runtime or genres, from TMDB
*/
func (f *Filler) fillMovies() error {
	if f.src.TMDB == nil {
		return nil
	}
	return f.each("movie", `
		SELECT mi.id, mi.title, mi.tmdb_id::text FROM media_items mi
		LEFT JOIN movie_metadata mm ON mm.media_item_id = mi.id
		WHERE mi.type = 'movie' AND mi.tmdb_id IS NOT NULL AND `+dueSQL+` AND `+f.only+`
			AND (mm.director IS NULL OR mm.runtime_mins IS NULL OR COALESCE(cardinality(mm.genres), 0) = 0)
		ORDER BY mi.title`, f.pauses.tmdb, func(c candidate) (bool, error) {
		id, _ := strconv.Atoi(c.ref)
		d, err := f.src.TMDB.Details(tmdb.Movie, id)
		if err != nil {
			return false, err
		}
		return f.fill("movie_metadata", c.id, []field{
			{lock: locks.Director, column: "director", value: text(d.Director())},
			{lock: locks.RuntimeMins, column: "runtime_mins", value: minutes(d.Runtime)},
			{lock: locks.Genres, column: "genres", value: list(d.GenreNames()), list: true},
		})
	})
}

/*
Function:	fillShows
Purpose:	regular shows missing a network (kept as the studio) or genres, from TMDB
*/
func (f *Filler) fillShows() error {
	if f.src.TMDB == nil {
		return nil
	}
	return f.each("tv", `
		SELECT mi.id, mi.title, mi.tmdb_id::text FROM media_items mi
		LEFT JOIN anime_metadata am ON am.media_item_id = mi.id
		WHERE mi.type = 'tv' AND mi.tmdb_id IS NOT NULL AND `+dueSQL+` AND `+f.only+`
			AND (am.studio IS NULL OR COALESCE(cardinality(am.genres), 0) = 0)
		ORDER BY mi.title`, f.pauses.tmdb, func(c candidate) (bool, error) {
		id, _ := strconv.Atoi(c.ref)
		d, err := f.src.TMDB.Details(tmdb.TV, id)
		if err != nil {
			return false, err
		}
		return f.fill("anime_metadata", c.id, []field{
			{lock: locks.Studio, column: "studio", value: text(d.Network())},
			{lock: locks.Genres, column: "genres", value: list(d.GenreNames()), list: true},
		})
	})
}

/*
Function:	fillAnime
Purpose:	anime linked to AniList missing a studio or genres
*/
func (f *Filler) fillAnime() error {
	if f.src.AniList == nil {
		return nil
	}
	return f.each("anime", `
		SELECT mi.id, mi.title, mi.external_id FROM media_items mi
		LEFT JOIN anime_metadata am ON am.media_item_id = mi.id
		WHERE mi.type = 'anime' AND mi.external_source = 'anilist' AND mi.external_id ~ '^[0-9]+$' AND `+dueSQL+` AND `+f.only+`
			AND (am.studio IS NULL OR COALESCE(cardinality(am.genres), 0) = 0)
		ORDER BY mi.title`, f.pauses.anilist, func(c candidate) (bool, error) {
		m, err := f.anilistEntry(c.ref)
		if err != nil || m == nil {
			return false, err
		}
		var studio string
		if len(m.Studios) > 0 {
			studio = m.Studios[0]
		}
		return f.fill("anime_metadata", c.id, []field{
			{lock: locks.Studio, column: "studio", value: text(studio)},
			{lock: locks.Genres, column: "genres", value: list(m.Genres), list: true},
		})
	})
}

/*
Function:	fillLightNovels
Purpose:	light novels linked to AniList missing an author or genres
*/
func (f *Filler) fillLightNovels() error {
	if f.src.AniList == nil {
		return nil
	}
	return f.each("light_novel", `
		SELECT mi.id, mi.title, mi.external_id FROM media_items mi
		LEFT JOIN light_novel_metadata lm ON lm.media_item_id = mi.id
		WHERE mi.type = 'light_novel' AND mi.external_source = 'anilist' AND mi.external_id ~ '^[0-9]+$' AND `+dueSQL+` AND `+f.only+`
			AND (lm.author IS NULL OR COALESCE(cardinality(lm.genres), 0) = 0)
		ORDER BY mi.title`, f.pauses.anilist, func(c candidate) (bool, error) {
		m, err := f.anilistEntry(c.ref)
		if err != nil || m == nil {
			return false, err
		}
		return f.fill("light_novel_metadata", c.id, []field{
			{lock: locks.Author, column: "author", value: text(m.Author())},
			{lock: locks.Genres, column: "genres", value: list(m.Genres), list: true},
		})
	})
}

/*
Function:	fillManga
Purpose:	manga from MangaDex missing an author or genres. MangaDex links many to AniList, which
fills an author MangaDex doesn't have
*/
func (f *Filler) fillManga() error {
	if f.src.MangaDex == nil {
		return nil
	}
	return f.each("manga", `
		SELECT mi.id, mi.title, mi.external_id FROM media_items mi
		LEFT JOIN manga_metadata mm ON mm.media_item_id = mi.id
		WHERE mi.type = 'manga' AND mi.external_source = 'mangadex' AND COALESCE(mi.external_id, '') <> '' AND `+dueSQL+` AND `+f.only+`
			AND (mm.author IS NULL OR COALESCE(cardinality(mm.genres), 0) = 0)
		ORDER BY mi.title`, f.pauses.mangadex, func(c candidate) (bool, error) {
		m, err := f.src.MangaDex.GetByID(c.ref)
		if err != nil || m == nil {
			return false, err
		}
		author := m.Author()
		if al := m.Attributes.Links["al"]; author == "" && al != "" && f.src.AniList != nil {
			time.Sleep(f.pauses.anilist)
			if entry, err := f.anilistEntry(al); err == nil && entry != nil {
				author = entry.Author()
			}
		}
		return f.fill("manga_metadata", c.id, []field{
			{lock: locks.Author, column: "author", value: text(author)},
			{lock: locks.Genres, column: "genres", value: list(m.Genres()), list: true},
		})
	})
}

// anilistEntry is the AniList entry with this id, nil when AniList has none
func (f *Filler) anilistEntry(ref string) (*anilist.Media, error) {
	id, err := strconv.Atoi(ref)
	if err != nil {
		return nil, fmt.Errorf("AniList id %q isn't a number", ref)
	}
	return f.src.AniList.GetByID(id)
}

/*
Function:	fillMusic
Purpose:	tracks with no genres (their files had none) take their album's genres from
MusicBrainz, or their artist's when the album isn't known there. Each artist and album is
looked up once and remembered, so a library of one artist's hundred tracks makes one request
*/
func (f *Filler) fillMusic() error {
	if f.src.MusicBrainz == nil {
		return nil
	}
	rows, err := f.db.Query(`
		SELECT TRIM(mm.artist), COALESCE(a.title, ''), array_agg(mi.id::text)
		FROM music_metadata mm
		JOIN media_items mi ON mi.id = mm.media_item_id
		LEFT JOIN albums a ON a.id = mm.album_id
		WHERE COALESCE(cardinality(mm.genres), 0) = 0 AND COALESCE(TRIM(mm.artist), '') <> ''
			AND NOT ('` + locks.Genres + `' = ANY(mi.locked_fields)) AND ` + f.only + `
		GROUP BY TRIM(mm.artist), a.title
		ORDER BY 1, 2`)
	if err != nil {
		return err
	}
	type group struct {
		artist, album string
		tracks        []string
	}
	var groups []group
	for rows.Next() {
		var g group
		if err := rows.Scan(&g.artist, &g.album, pq.Array(&g.tracks)); err != nil {
			rows.Close()
			return err
		}
		groups = append(groups, g)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return err
	}

	failures := 0
	for _, g := range groups {
		genres, err := f.musicGenres(g.artist, g.album)
		if err != nil {
			f.fail("music", fmt.Errorf("%s: %w", g.artist, err))
			if failures++; failures >= maxFailuresInARow {
				return fmt.Errorf("stopped after %d failures in a row", failures)
			}
			continue
		}
		failures = 0
		filled := 0
		if len(genres) > 0 {
			res, err := f.db.Exec(`
				UPDATE music_metadata SET `+locks.KeepMeta(locks.Genres, "music_metadata", "genres", "$1")+`
				WHERE media_item_id = ANY($2::uuid[]) AND COALESCE(cardinality(genres), 0) = 0`,
				pq.Array(genres), pq.Array(g.tracks))
			if err != nil {
				return err
			}
			n, _ := res.RowsAffected()
			filled = int(n)
		}
		f.mu.Lock()
		f.status.Checked["music"] += len(g.tracks)
		f.status.Filled["music"] += filled
		f.mu.Unlock()
	}
	return nil
}

// singles is the album a track with none is filed under, which MusicBrainz has no entry for
const singles = "singles"

/*
Function:	musicGenres
Purpose:	an album's genres, or its artist's when the album has none (or is the Singles folder),
from what was looked up before when it's still fresh, else from MusicBrainz
*/
func (f *Filler) musicGenres(artist, album string) ([]string, error) {
	if album != "" && !strings.EqualFold(album, singles) {
		genres, err := f.lookup("album", strings.ToLower(artist)+"\x1f"+strings.ToLower(album), func() ([]string, error) {
			return f.src.MusicBrainz.AlbumGenres(artist, album)
		})
		if err != nil || len(genres) > 0 {
			return genres, err
		}
	}
	return f.lookup("artist", strings.ToLower(artist), func() ([]string, error) {
		return f.src.MusicBrainz.ArtistGenres(artist)
	})
}

/*
Function:	lookup
Purpose:	genres remembered for an artist or album, asking MusicBrainz when there are none yet.
A lookup that found something is kept; one that found nothing is tried again after retryAfter
*/
func (f *Filler) lookup(kind, key string, ask func() ([]string, error)) ([]string, error) {
	var genres []string
	err := f.db.QueryRow(`
		SELECT genres FROM musicbrainz_lookups
		WHERE kind = $1 AND key_lower = $2
			AND (cardinality(genres) > 0 OR looked_up_at > NOW() - INTERVAL '`+retryAfter+`')`,
		kind, key).Scan(pq.Array(&genres))
	if err == nil {
		return genres, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	genres, err = ask()
	if err != nil {
		return nil, err
	}
	if genres == nil {
		genres = []string{}
	}
	_, err = f.db.Exec(`
		INSERT INTO musicbrainz_lookups (kind, key_lower, genres, looked_up_at) VALUES ($1, $2, $3, NOW())
		ON CONFLICT (kind, key_lower) DO UPDATE SET genres = EXCLUDED.genres, looked_up_at = NOW()`,
		kind, key, pq.Array(genres))
	return genres, err
}
