package stats

import (
	"database/sql"
	"strings"
)

/*
The queries share their first parameters (see Scope.args) and build on these common parts:
  - params names and types them, so a query that doesn't use the range still knows what $3 is
  - titles is every media item of the scope's kinds, with its kind
  - events is everything the user did in the range, one row per thing: seconds from the time
    tables, a unit for each episode watched, chapter or volume finished and track played, and a
    bare row for a title they only moved on their list
  - ev is events for the scope's titles, per_title those added up per title
*/

const paramsCTE = `params AS (
	SELECT $1::uuid AS user_id, $2::text[] AS kinds, $3::timestamptz AS since, $4::boolean AS anime_movies
)`

const titlesCTE = `titles AS (
	SELECT * FROM (
		SELECT mi.id, mi.type::text AS type, mi.title, mi.cover_image_url AS cover, mi.is_anime,
			CASE
				WHEN mi.type IN ('music_track', 'music_album') THEN 'music'
				WHEN mi.type = 'movie' AND mi.is_anime AND NOT $4::boolean THEN 'anime'
				ELSE mi.type::text
			END AS kind
		FROM media_items mi
	) t
	WHERE kind = ANY($2::text[])
)`

var eventsCTE = `events AS (
	SELECT media_item_id, seconds AS secs, 0 AS units, day::timestamptz AS at
	FROM watch_time WHERE user_id = $1 AND ` + afterDay("day") + `
	UNION ALL
	SELECT media_item_id, seconds, 0, day::timestamptz
	FROM listen_time WHERE user_id = $1 AND ` + afterDay("day") + `
	UNION ALL
	SELECT media_item_id, seconds, 0, day::timestamptz
	FROM reading_time WHERE user_id = $1 AND ` + afterDay("day") + `
	UNION ALL
	SELECT e.media_item_id, 0, 1, p.watched_at
	FROM user_anime_progress p JOIN episodes e ON e.id = p.episode_id
	WHERE p.user_id = $1 AND p.watched AND ` + after("p.watched_at") + `
	UNION ALL
	SELECT e.media_item_id, 0, 0, p.updated_at
	FROM user_episode_progress p JOIN episodes e ON e.id = p.episode_id
	WHERE p.user_id = $1 AND ` + after("p.updated_at") + `
	UNION ALL
	SELECT media_item_id, 0, 0, updated_at
	FROM user_movie_progress WHERE user_id = $1 AND ` + after("updated_at") + `
	UNION ALL
	SELECT media_item_id, 0, CASE WHEN completed THEN 1 ELSE 0 END, COALESCE(completed_at, updated_at)
	FROM manga_progress WHERE user_id = $1 AND ` + after("COALESCE(completed_at, updated_at)") + `
	UNION ALL
	SELECT media_item_id, 0, CASE WHEN completed THEN 1 ELSE 0 END, COALESCE(completed_at, updated_at)
	FROM light_novel_progress WHERE user_id = $1 AND ` + after("COALESCE(completed_at, updated_at)") + `
	UNION ALL
	SELECT media_item_id, 0, 1, played_at
	FROM music_plays WHERE user_id = $1 AND ` + after("played_at") + `
	UNION ALL
	SELECT media_item_id, 0, 0, updated_at
	FROM user_media_status
	WHERE user_id = $1 AND media_item_id IS NOT NULL AND status IN ('current', 'completed', 'dropped')
		AND ` + after("updated_at") + `
)`

const evCTE = `ev AS (
	SELECT e.media_item_id, e.secs, e.units, e.at, t.kind, t.type
	FROM events e JOIN titles t ON t.id = e.media_item_id
)`

const perTitleCTE = `per_title AS (
	SELECT media_item_id, SUM(secs) AS secs, SUM(units)::int AS units, MAX(at) AS last
	FROM ev GROUP BY media_item_id
)`

// genresCTE is each title's genres, one row each, from whichever metadata table it has, under
// one name per genre: genre_aliases turns the names sources differ on into the same genre
// ("Science Fiction" is Sci-Fi), splits pairs ("Action & Adventure") and drops ones that only
// say what the title is ("Anime"). A title is counted once per genre, whatever the case
const genresCTE = `genres AS (
	SELECT DISTINCT ON (raw.media_item_id, LOWER(c.genre)) raw.media_item_id, c.genre FROM (
		SELECT media_item_id, TRIM(unnest(genres)) AS g FROM anime_metadata
		UNION ALL SELECT media_item_id, TRIM(unnest(genres)) FROM movie_metadata
		UNION ALL SELECT media_item_id, TRIM(unnest(genres)) FROM music_metadata
		UNION ALL SELECT media_item_id, TRIM(unnest(genres)) FROM manga_metadata
		UNION ALL SELECT media_item_id, TRIM(unnest(genres)) FROM light_novel_metadata
	) raw
	LEFT JOIN genre_aliases ga ON ga.alias = LOWER(raw.g)
	CROSS JOIN LATERAL unnest(COALESCE(ga.canonical, ARRAY[raw.g])) AS c(genre)
	WHERE raw.g <> ''
	ORDER BY raw.media_item_id, LOWER(c.genre), c.genre
)`

// peopleCTE is who made each title: the studio of a series, a film's director, a light novel's
// author, a track's artist. Manga has none stored
const peopleCTE = `people AS (
	SELECT media_item_id, TRIM(name) AS name FROM (
		SELECT media_item_id, studio AS name FROM anime_metadata
		UNION ALL SELECT media_item_id, director FROM movie_metadata
		UNION ALL SELECT media_item_id, author FROM light_novel_metadata
		UNION ALL SELECT media_item_id, artist FROM music_metadata
	) p
	WHERE COALESCE(TRIM(name), '') <> ''
)`

// ranged is the common start of a query that looks at what the user did in the range
func ranged(more ...string) string {
	return "WITH " + strings.Join(append([]string{paramsCTE, titlesCTE, eventsCTE, evCTE, perTitleCTE}, more...), ",\n") + "\n"
}

// snapshot is the common start of a query about the user's list as it is now, whatever the range
func snapshot(more ...string) string {
	return "WITH " + strings.Join(append([]string{paramsCTE, titlesCTE}, more...), ",\n") + "\n"
}

// how many of each list to send
const (
	topLimit      = 10
	genreLimit    = 15
	progressLimit = 12
)

/*
Function:	totals
Purpose:	the headline counts: time by kind, titles, parts finished and plays in the range
*/
func totals(q Querier, s Scope) (Totals, error) {
	var t Totals
	var movieRepeats int
	err := q.QueryRow(ranged()+`
		SELECT
			COALESCE(SUM(secs) FILTER (WHERE kind IN ('anime', 'tv', 'movie')), 0),
			COALESCE(SUM(secs) FILTER (WHERE kind = 'music'), 0),
			COALESCE(SUM(secs) FILTER (WHERE kind IN ('manga', 'light_novel')), 0),
			COUNT(DISTINCT media_item_id) FILTER (WHERE kind <> 'music'),
			COUNT(DISTINCT media_item_id) FILTER (WHERE kind = 'music'),
			COALESCE(SUM(units) FILTER (WHERE type IN ('anime', 'tv')), 0),
			COALESCE(SUM(units) FILTER (WHERE type = 'manga'), 0),
			COALESCE(SUM(units) FILTER (WHERE type = 'light_novel'), 0),
			COALESCE(SUM(units) FILTER (WHERE kind = 'music'), 0),
			(SELECT COUNT(*) FROM user_media_status st JOIN titles t ON t.id = st.media_item_id
				WHERE st.user_id = $1 AND st.status = 'completed' AND `+after("st.updated_at")+`),
			(SELECT COUNT(*) FROM user_media_status st JOIN titles t ON t.id = st.media_item_id
				WHERE st.user_id = $1 AND st.status = 'completed' AND t.type = 'movie' AND `+after("st.updated_at")+`),
			(SELECT COUNT(*) FROM title_repeats rp JOIN titles t ON t.id = rp.media_item_id
				WHERE rp.user_id = $1 AND `+after("rp.finished_at")+`),
			(SELECT COUNT(*) FROM title_repeats rp JOIN titles t ON t.id = rp.media_item_id
				WHERE rp.user_id = $1 AND t.type = 'movie' AND `+after("rp.finished_at")+`),
			(SELECT COALESCE(SUM(c.page_count), 0) FROM manga_progress p
				JOIN manga_chapters c ON c.id = p.chapter_id
				JOIN titles t ON t.id = p.media_item_id
				WHERE p.user_id = $1 AND p.completed AND `+after("p.completed_at")+`)
		FROM ev`, s.args()...).Scan(
		&t.WatchSecs, &t.ListenSecs, &t.ReadSecs, &t.Titles, &t.Tracks,
		&t.Episodes, &t.Chapters, &t.Volumes, &t.Plays, &t.Completed, &t.Movies, &t.Repeats, &movieRepeats, &t.Pages,
	)
	// finishing a title again is finishing it
	t.Completed += t.Repeats
	t.Movies += movieRepeats
	return t, err
}

/*
Function:	revisited
Purpose:	the titles the user has watched or read the most times, whatever the range: a rewatch
isn't spread over days the way time is, and the count can be set by hand for ones before it was kept
*/
func revisited(q Querier, s Scope) ([]RevisitedTitle, error) {
	rows, err := q.Query(snapshot()+`
		SELECT t.id, t.type, t.title, t.cover, t.is_anime, st.repeat_count + 1
		FROM user_media_status st JOIN titles t ON t.id = st.media_item_id
		WHERE st.user_id = $1 AND st.repeat_count > 0
		ORDER BY st.repeat_count DESC, st.updated_at DESC
		LIMIT $5`, s.args(topLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []RevisitedTitle{}
	for rows.Next() {
		var t RevisitedTitle
		if err := rows.Scan(&t.ID, &t.Type, &t.Title, &t.Cover, &t.IsAnime, &t.Times); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

/*
Function:	topTitles
Purpose:	the titles (not tracks) the user spent the most time on in the range, then the most
episodes, chapters or volumes, then the latest
*/
func topTitles(q Querier, s Scope) ([]TitleStat, error) {
	rows, err := q.Query(ranged()+`
		SELECT t.id, t.type, t.title, t.cover, t.is_anime, p.secs, p.units, st.rating, st.status::text
		FROM per_title p
		JOIN titles t ON t.id = p.media_item_id
		LEFT JOIN user_media_status st ON st.user_id = $1 AND st.media_item_id = t.id
		WHERE t.kind <> 'music'
		ORDER BY p.secs DESC, p.units DESC, p.last DESC NULLS LAST
		LIMIT $5`, s.args(topLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []TitleStat{}
	for rows.Next() {
		var t TitleStat
		if err := rows.Scan(&t.ID, &t.Type, &t.Title, &t.Cover, &t.IsAnime, &t.Secs, &t.Units, &t.Rating, &t.Status); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

/*
Function:	genreStats
Purpose:	each genre across the titles the user spent time on in the range: how many, how long,
how many finished and how they rated them. Genres differing only in case are one
*/
func genreStats(q Querier, s Scope) ([]GenreStat, error) {
	rows, err := q.Query(ranged(genresCTE)+`
		SELECT MIN(g.genre), COUNT(DISTINCT p.media_item_id), COALESCE(SUM(p.secs), 0), COALESCE(SUM(p.units), 0),
			COUNT(*) FILTER (WHERE st.status = 'completed'),
			COUNT(st.rating), AVG(st.rating)::float8
		FROM per_title p
		JOIN genres g ON g.media_item_id = p.media_item_id
		LEFT JOIN user_media_status st ON st.user_id = $1 AND st.media_item_id = p.media_item_id
		GROUP BY LOWER(g.genre)
		ORDER BY 2 DESC, 3 DESC, 1
		LIMIT $5`, s.args(genreLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []GenreStat{}
	for rows.Next() {
		var g GenreStat
		if err := rows.Scan(&g.Genre, &g.Titles, &g.Secs, &g.Units, &g.Completed, &g.Rated, &g.AvgRating); err != nil {
			return nil, err
		}
		list = append(list, g)
	}
	return list, rows.Err()
}

/*
Function:	peopleStats
Purpose:	the studios, directors, authors or artists behind what the user spent time on in the
range, most time first, then most parts or plays
*/
func peopleStats(q Querier, s Scope) ([]NamedStat, error) {
	rows, err := q.Query(ranged(peopleCTE)+`
		SELECT MIN(pp.name), COUNT(DISTINCT p.media_item_id), COALESCE(SUM(p.secs), 0), COALESCE(SUM(p.units), 0),
			AVG(st.rating)::float8
		FROM per_title p
		JOIN people pp ON pp.media_item_id = p.media_item_id
		LEFT JOIN user_media_status st ON st.user_id = $1 AND st.media_item_id = p.media_item_id
		GROUP BY LOWER(pp.name)
		ORDER BY 3 DESC, 4 DESC, 2 DESC, 1
		LIMIT $5`, s.args(topLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []NamedStat{}
	for rows.Next() {
		var n NamedStat
		if err := rows.Scan(&n.Name, &n.Titles, &n.Secs, &n.Units, &n.AvgRating); err != nil {
			return nil, err
		}
		list = append(list, n)
	}
	return list, rows.Err()
}

// ratedCTE is every score the user has given to a title of the scope, and to albums when music is in it
const ratedCTE = `rated AS (
	SELECT st.rating, st.updated_at, t.id, t.type, t.title, NULL::text AS artist, t.cover, t.is_anime
	FROM user_media_status st JOIN titles t ON t.id = st.media_item_id
	WHERE st.user_id = $1 AND st.rating IS NOT NULL
	UNION ALL
	SELECT st.rating, st.updated_at, a.id, 'album', a.title, a.artist, a.cover_image_url, false
	FROM user_media_status st JOIN albums a ON a.id = st.album_id
	WHERE st.user_id = $1 AND st.rating IS NOT NULL AND 'music' = ANY($2::text[])
)`

/*
Function:	ratings
Purpose:	how the user scores: how many titles got each score, the average and their favourites.
Scores aren't dated by when the title was watched, so these ignore the range
*/
func ratings(q Querier, s Scope) (Ratings, error) {
	r := Ratings{Counts: make([]int, 10), Top: []RatedTitle{}}
	rows, err := q.Query(snapshot(ratedCTE)+`SELECT rating, COUNT(*) FROM rated GROUP BY rating`, s.args()...)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	sum := 0
	for rows.Next() {
		var score, n int
		if err := rows.Scan(&score, &n); err != nil {
			return r, err
		}
		if score >= 1 && score <= 10 {
			r.Counts[score-1] = n
			r.Count += n
			sum += score * n
		}
	}
	if err := rows.Err(); err != nil {
		return r, err
	}
	if r.Count > 0 {
		avg := float64(sum) / float64(r.Count)
		r.Average = &avg
	}

	top, err := q.Query(snapshot(ratedCTE)+`
		SELECT id, type, title, artist, cover, is_anime, rating FROM rated
		ORDER BY rating DESC, updated_at DESC
		LIMIT $5`, s.args(topLimit)...)
	if err != nil {
		return r, err
	}
	defer top.Close()
	for top.Next() {
		var t RatedTitle
		if err := top.Scan(&t.ID, &t.Type, &t.Title, &t.Artist, &t.Cover, &t.IsAnime, &t.Rating); err != nil {
			return r, err
		}
		r.Top = append(r.Top, t)
	}
	return r, top.Err()
}

/*
Function:	statuses
Purpose:	how many titles (and albums, for music) are on each list right now
*/
func statuses(q Querier, s Scope) (map[string]int, error) {
	rows, err := q.Query(snapshot()+`
		SELECT st.status::text, COUNT(*)
		FROM user_media_status st
		LEFT JOIN titles t ON t.id = st.media_item_id
		WHERE st.user_id = $1 AND (t.id IS NOT NULL OR (st.album_id IS NOT NULL AND 'music' = ANY($2::text[])))
		GROUP BY 1`, s.args()...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var status string
		var n int
		if err := rows.Scan(&status, &n); err != nil {
			return nil, err
		}
		counts[status] = n
	}
	return counts, rows.Err()
}

/*
Function:	inProgress
Purpose:	the titles the user is watching or reading now, latest first, with how far through
each they are. Parts the user says they've done beyond the files (progress_count) count
*/
func inProgress(q Querier, s Scope) ([]ProgressTitle, error) {
	rows, err := q.Query(snapshot()+`
		SELECT t.id, t.type, t.title, t.cover, t.is_anime, st.updated_at,
			GREATEST(COALESCE(ep.done, ch.done, vol.done, 0), COALESCE(st.progress_count, 0)),
			COALESCE(ep.total, ch.total, vol.total, 0),
			mv.position_secs, mv.duration_secs
		FROM user_media_status st
		JOIN titles t ON t.id = st.media_item_id
		LEFT JOIN LATERAL (
			SELECT COUNT(*) FILTER (WHERE p.watched) AS done, COUNT(*) AS total
			FROM episodes e
			LEFT JOIN user_anime_progress p ON p.episode_id = e.id AND p.user_id = $1
			WHERE e.media_item_id = t.id
		) ep ON t.type IN ('anime', 'tv')
		LEFT JOIN LATERAL (
			SELECT COUNT(*) FILTER (WHERE p.completed) AS done,
				GREATEST(COUNT(*), COALESCE((SELECT total_chapters FROM manga_metadata WHERE media_item_id = t.id), 0)) AS total
			FROM manga_chapters c
			LEFT JOIN manga_progress p ON p.chapter_id = c.id AND p.user_id = $1
			WHERE c.media_item_id = t.id
		) ch ON t.type = 'manga'
		LEFT JOIN LATERAL (
			SELECT COUNT(*) FILTER (WHERE p.completed) AS done,
				GREATEST(COUNT(*), COALESCE((SELECT total_volumes FROM light_novel_metadata WHERE media_item_id = t.id), 0)) AS total
			FROM light_novel_volumes v
			LEFT JOIN light_novel_progress p ON p.volume_id = v.id AND p.user_id = $1
			WHERE v.media_item_id = t.id
		) vol ON t.type = 'light_novel'
		LEFT JOIN user_movie_progress mv ON mv.user_id = $1 AND mv.media_item_id = t.id AND t.type = 'movie'
		WHERE st.user_id = $1 AND st.status = 'current'
		ORDER BY st.updated_at DESC
		LIMIT $5`, s.args(progressLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []ProgressTitle{}
	for rows.Next() {
		var p ProgressTitle
		var position, duration sql.NullFloat64
		if err := rows.Scan(&p.ID, &p.Type, &p.Title, &p.Cover, &p.IsAnime, &p.UpdatedAt, &p.Done, &p.Total, &position, &duration); err != nil {
			return nil, err
		}
		p.Fraction = fraction(p.Done, p.Total, position.Float64, duration.Float64)
		list = append(list, p)
	}
	return list, rows.Err()
}

/*
Function:	fraction
Purpose:	how far through a title someone is, 0 to 1: parts done of the total, or for a movie the
position in it
*/
func fraction(done, total int, position, duration float64) float64 {
	var f float64
	switch {
	case total > 0:
		f = float64(done) / float64(total)
	case duration > 0:
		f = position / duration
	}
	return min(max(f, 0), 1)
}

/*
Function:	timeSince
Purpose:	the first day the server counted each kind of time on, for anyone. Hours before then
weren't recorded
*/
func timeSince(q Querier) (TimeSince, error) {
	var t TimeSince
	err := q.QueryRow(`SELECT (SELECT MIN(day) FROM watch_time), (SELECT MIN(day) FROM listen_time),
		(SELECT MIN(day) FROM reading_time)`).Scan(&t.Watch, &t.Listen, &t.Read)
	return t, err
}
