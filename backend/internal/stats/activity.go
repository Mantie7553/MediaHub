package stats

import "time"

/*
Function:	activity
Purpose:	time spent and parts finished per day, week or month over the range, with a point for
every bucket up to now so the chart doesn't skip quiet days
Params:
  - bucket: day, week or month
  - now: the current time
*/
func activity(q Querier, s Scope, bucket string, now time.Time) (Activity, error) {
	a := Activity{Bucket: bucket, Points: []ActivityPoint{}}
	rows, err := q.Query(ranged()+`
		SELECT date_trunc($5::text, at)::date,
			COALESCE(SUM(secs) FILTER (WHERE kind IN ('anime', 'tv', 'movie')), 0),
			COALESCE(SUM(secs) FILTER (WHERE kind = 'music'), 0),
			COALESCE(SUM(secs) FILTER (WHERE kind IN ('manga', 'light_novel')), 0),
			COALESCE(SUM(units), 0)
		FROM ev
		WHERE at IS NOT NULL
		GROUP BY 1
		ORDER BY 1`, s.args(bucket)...)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	points := []ActivityPoint{}
	for rows.Next() {
		var p ActivityPoint
		if err := rows.Scan(&p.Start, &p.WatchSecs, &p.ListenSecs, &p.ReadSecs, &p.Units); err != nil {
			return a, err
		}
		points = append(points, p)
	}
	if err := rows.Err(); err != nil {
		return a, err
	}
	a.Points = fillBuckets(points, bucket, s.Since, now)
	return a, nil
}

// dateOf is the calendar day of t, as midnight UTC like the dates Postgres sends
func dateOf(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

/*
Function:	bucketStart
Purpose:	the first day of the day, week (from Monday, as Postgres counts) or month a time is in
*/
func bucketStart(t time.Time, bucket string) time.Time {
	d := dateOf(t)
	switch bucket {
	case "week":
		return d.AddDate(0, 0, -((int(d.Weekday()) + 6) % 7))
	case "month":
		return time.Date(d.Year(), d.Month(), 1, 0, 0, 0, 0, time.UTC)
	}
	return d
}

// nextBucket is the start of the bucket after the one starting at t
func nextBucket(t time.Time, bucket string) time.Time {
	switch bucket {
	case "week":
		return t.AddDate(0, 0, 7)
	case "month":
		return t.AddDate(0, 1, 0)
	}
	return t.AddDate(0, 0, 1)
}

/*
Function:	fillBuckets
Purpose:	every bucket from the range's start (or the first with anything in it, for all time) to
the one now is in (or the last with data, if later), with the points that have data and zeros
for the rest
Params:
  - points: buckets with data, in order
  - bucket: day, week or month
  - since: the range's start, nil for all time
  - now: the current time
*/
func fillBuckets(points []ActivityPoint, bucket string, since *time.Time, now time.Time) []ActivityPoint {
	var from time.Time
	switch {
	case since != nil:
		from = bucketStart(*since, bucket)
	case len(points) > 0:
		from = bucketStart(points[0].Start, bucket)
	default:
		return []ActivityPoint{}
	}
	// the database dates time by its own clock, which can be a day ahead of the user's
	to := bucketStart(now, bucket)
	if len(points) > 0 {
		if last := bucketStart(points[len(points)-1].Start, bucket); last.After(to) {
			to = last
		}
	}

	byStart := map[time.Time]ActivityPoint{}
	for _, p := range points {
		byStart[dateOf(p.Start)] = p
	}

	filled := []ActivityPoint{}
	for at := from; !at.After(to); at = nextBucket(at, bucket) {
		p := byStart[at]
		p.Start = at
		filled = append(filled, p)
	}
	return filled
}
