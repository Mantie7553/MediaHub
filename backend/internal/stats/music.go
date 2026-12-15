package stats

/*
Function:	topTracks
Purpose:	the tracks the user played most in the range, then listened to longest
*/
func topTracks(q Querier, s Scope) ([]TrackStat, error) {
	rows, err := q.Query(ranged()+`
		SELECT t.id, t.title, mm.artist, mm.album_id, COALESCE(a.cover_image_url, t.cover), p.units, p.secs
		FROM per_title p
		JOIN titles t ON t.id = p.media_item_id
		JOIN music_metadata mm ON mm.media_item_id = t.id
		LEFT JOIN albums a ON a.id = mm.album_id
		WHERE t.kind = 'music' AND (p.units > 0 OR p.secs > 0)
		ORDER BY p.units DESC, p.secs DESC, p.last DESC NULLS LAST
		LIMIT $5`, s.args(topLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []TrackStat{}
	for rows.Next() {
		var t TrackStat
		if err := rows.Scan(&t.ID, &t.Title, &t.Artist, &t.AlbumID, &t.Cover, &t.Plays, &t.Secs); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

/*
Function:	topAlbums
Purpose:	the albums whose tracks the user played most in the range
*/
func topAlbums(q Querier, s Scope) ([]AlbumStat, error) {
	rows, err := q.Query(ranged()+`
		SELECT a.id, a.title, a.artist, a.cover_image_url, SUM(p.units)::int, SUM(p.secs), COUNT(*)
		FROM per_title p
		JOIN titles t ON t.id = p.media_item_id
		JOIN music_metadata mm ON mm.media_item_id = t.id
		JOIN albums a ON a.id = mm.album_id
		WHERE t.kind = 'music' AND (p.units > 0 OR p.secs > 0)
		GROUP BY a.id, a.title, a.artist, a.cover_image_url
		ORDER BY 5 DESC, 6 DESC, 2
		LIMIT $5`, s.args(topLimit)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []AlbumStat{}
	for rows.Next() {
		var a AlbumStat
		if err := rows.Scan(&a.ID, &a.Title, &a.Artist, &a.Cover, &a.Plays, &a.Secs, &a.Tracks); err != nil {
			return nil, err
		}
		list = append(list, a)
	}
	return list, rows.Err()
}

/*
Function:	listeningHours
Purpose:	how many plays in the range started in each hour of the day, in the user's time zone
Params:
  - zone: an IANA time zone name Postgres knows, such as Europe/London
*/
func listeningHours(q Querier, s Scope, zone string) ([]int, error) {
	hours := make([]int, 24)
	rows, err := q.Query(snapshot()+`
		SELECT EXTRACT(HOUR FROM mp.played_at AT TIME ZONE $5::text)::int, COUNT(*)
		FROM music_plays mp
		JOIN titles t ON t.id = mp.media_item_id
		WHERE mp.user_id = $1 AND `+after("mp.played_at")+`
		GROUP BY 1`, s.args(zone)...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var hour, n int
		if err := rows.Scan(&hour, &n); err != nil {
			return nil, err
		}
		if hour >= 0 && hour < 24 {
			hours[hour] = n
		}
	}
	return hours, rows.Err()
}
