package stats

import "time"

/*
Function:	Build
Purpose:	everything the Stats page shows for a scope. Lists that don't apply to the kinds asked
for are sent empty: music's tracks, albums and listening hours need music, and the people behind
the titles are only grouped for a single kind, since a studio and an author don't compare
Params:
  - q: the database
  - s: whose numbers, which kinds, from when
  - kind: the kind asked for, or All
  - r: the range, for the activity chart's buckets
  - now: the current time
  - zone: the user's time zone, for the hours of the day music is played in
*/
func Build(q Querier, s Scope, kind string, r Range, now time.Time, zone string) (Report, error) {
	rep := Report{
		Type: kind, Range: r, Since: s.Since, Kinds: s.Kinds,
		TopTracks: []TrackStat{}, TopAlbums: []AlbumStat{}, People: []NamedStat{}, ListeningHours: []int{},
	}
	if len(s.Kinds) == 0 {
		rep.TopTitles, rep.Genres, rep.InProgress = []TitleStat{}, []GenreStat{}, []ProgressTitle{}
		rep.Revisited = []RevisitedTitle{}
		rep.Ratings = Ratings{Counts: make([]int, 10), Top: []RatedTitle{}}
		rep.Statuses = map[string]int{}
		rep.Activity = Activity{Bucket: r.Bucket(), Points: []ActivityPoint{}}
		return rep, nil
	}

	var err error
	if rep.TimeSince, err = timeSince(q); err != nil {
		return rep, err
	}
	if rep.Totals, err = totals(q, s); err != nil {
		return rep, err
	}
	if rep.TopTitles, err = topTitles(q, s); err != nil {
		return rep, err
	}
	if rep.Genres, err = genreStats(q, s); err != nil {
		return rep, err
	}
	if rep.Ratings, err = ratings(q, s); err != nil {
		return rep, err
	}
	if rep.Statuses, err = statuses(q, s); err != nil {
		return rep, err
	}
	if rep.InProgress, err = inProgress(q, s); err != nil {
		return rep, err
	}
	if rep.Revisited, err = revisited(q, s); err != nil {
		return rep, err
	}
	if rep.Activity, err = activity(q, s, r.Bucket(), now); err != nil {
		return rep, err
	}
	if kind != All && kind != "" && kind != "manga" {
		if rep.People, err = peopleStats(q, s); err != nil {
			return rep, err
		}
	}
	if s.Has("music") {
		if rep.TopTracks, err = topTracks(q, s); err != nil {
			return rep, err
		}
		if rep.TopAlbums, err = topAlbums(q, s); err != nil {
			return rep, err
		}
		if rep.ListeningHours, err = listeningHours(q, s, zone); err != nil {
			return rep, err
		}
	}
	return rep, nil
}
