package tracking

import (
	"database/sql"
	"errors"
	"time"
)

/*
A run is one more time through a title the user already completed: a rewatch or a reread. Their
list entry stays completed the whole way; run_started_at says when this time through began, and a
part counts as done in it once it's finished after then (its last_done_at). Finishing every part
with a file ends the run and adds one to repeat_count. Movies have no parts, so their run ends
when the movie is watched into the credits
*/

// ErrNotCompleted is returned by StartRun for a title that isn't completed on the user's list
var ErrNotCompleted = errors.New("only a completed title can be watched or read again")

// CreditsSecs is how close to the end of a video counts as finished for runs and the Continue
// row: the credits
const CreditsSecs = 120

/*
Function:	StartRun
Purpose:	Begin watching or reading a completed title again. One already under way carries on
Params:
  - q: the database or a transaction
  - userID: the user
  - mediaItemID: the title, which must be completed on their list

Returns:	when the run began, or ErrNotCompleted
*/
func StartRun(q Querier, userID, mediaItemID string) (time.Time, error) {
	var started time.Time
	err := q.QueryRow(
		`UPDATE user_media_status SET run_started_at = COALESCE(run_started_at, NOW())
		WHERE user_id = $1 AND media_item_id = $2 AND status = 'completed'
		RETURNING run_started_at`,
		userID, mediaItemID,
	).Scan(&started)
	if errors.Is(err, sql.ErrNoRows) {
		return started, ErrNotCompleted
	}
	return started, err
}

/*
Function:	StopRun
Purpose:	Give up on watching or reading a title again; nothing is counted
Params:
  - q: the database or a transaction
  - userID: the user
  - mediaItemID: the title
*/
func StopRun(q Querier, userID, mediaItemID string) error {
	_, err := q.Exec(`UPDATE user_media_status SET run_started_at = NULL WHERE user_id = $1 AND media_item_id = $2`,
		userID, mediaItemID)
	return err
}

/*
Function:	FinishRun
Purpose:	End a user's run through a title and count it: repeat_count goes up and the time is kept
for stats. Nothing happens when they aren't on one
Params:
  - q: the database or a transaction
  - userID: the user
  - mediaItemID: the title

Returns:	whether a run was ended
*/
func FinishRun(q Querier, userID, mediaItemID string) (bool, error) {
	res, err := q.Exec(
		`UPDATE user_media_status SET repeat_count = repeat_count + 1, run_started_at = NULL
		WHERE user_id = $1 AND media_item_id = $2 AND run_started_at IS NOT NULL`,
		userID, mediaItemID,
	)
	if err != nil {
		return false, err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return false, nil
	}
	_, err = q.Exec(`INSERT INTO title_repeats (user_id, media_item_id) VALUES ($1, $2)`, userID, mediaItemID)
	return err == nil, err
}

// runPartsQuery counts a title's parts with a file, and those of them not finished since the run
// began ($1 user, $2 title, $3 the run's start); "" for types without parts. An episode stopped in
// its credits counts as finished, like on the Continue row
func runPartsQuery(mediaType string) string {
	switch mediaType {
	case "anime", "tv":
		return `SELECT COUNT(*), COUNT(*) FILTER (WHERE NOT (
				COALESCE(p.last_done_at >= $3, false)
				OR COALESCE(ep.duration_secs > 0 AND ep.position_secs >= ep.duration_secs - 120 AND ep.updated_at >= $3, false)))
			FROM episodes e
			LEFT JOIN user_anime_progress p ON p.episode_id = e.id AND p.user_id = $1
			LEFT JOIN user_episode_progress ep ON ep.episode_id = e.id AND ep.user_id = $1
			WHERE e.media_item_id = $2 AND e.file_path IS NOT NULL`
	case "manga":
		return `SELECT COUNT(*), COUNT(*) FILTER (WHERE NOT COALESCE(p.last_done_at >= $3, false))
			FROM manga_chapters c
			LEFT JOIN manga_progress p ON p.chapter_id = c.id AND p.user_id = $1
			WHERE c.media_item_id = $2 AND c.file_path IS NOT NULL`
	case "light_novel":
		return `SELECT COUNT(*), COUNT(*) FILTER (WHERE NOT COALESCE(p.last_done_at >= $3, false))
			FROM light_novel_volumes v
			LEFT JOIN light_novel_progress p ON p.volume_id = v.id AND p.user_id = $1
			WHERE v.media_item_id = $2 AND v.file_path IS NOT NULL`
	default:
		return ""
	}
}

/*
Function:	FinishRunIfDone
Purpose:	End and count a user's run through a title with parts once every part with a file has
been finished since it began
Params:
  - q: the database or a transaction
  - userID: the user
  - mediaItemID: the title

Returns:	whether a run was ended
*/
func FinishRunIfDone(q Querier, userID, mediaItemID string) (bool, error) {
	var started sql.NullTime
	err := q.QueryRow(`SELECT run_started_at FROM user_media_status WHERE user_id = $1 AND media_item_id = $2`,
		userID, mediaItemID).Scan(&started)
	if errors.Is(err, sql.ErrNoRows) || (err == nil && !started.Valid) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	t, err := mediaType(q, mediaItemID)
	if err != nil {
		return false, err
	}
	query := runPartsQuery(t)
	if query == "" {
		return false, nil
	}
	var parts, left int
	if err := q.QueryRow(query, userID, mediaItemID, started.Time).Scan(&parts, &left); err != nil {
		return false, err
	}
	if parts == 0 || left > 0 {
		return false, nil
	}
	return FinishRun(q, userID, mediaItemID)
}

/*
Function:	FinishRunOf
Purpose:	FinishRunIfDone for the title a part (episode, chapter, volume) belongs to
Params:
  - q: the database or a transaction
  - userID: the user
  - lookup: a query taking the part's id as $1 and giving its media_item_id
  - partID: the part
*/
func FinishRunOf(q Querier, userID, lookup, partID string) error {
	var mediaItemID string
	err := q.QueryRow(lookup, partID).Scan(&mediaItemID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = FinishRunIfDone(q, userID, mediaItemID)
	return err
}

// InCredits is whether a saved position is in the last CreditsSecs of a video
func InCredits(position, duration float64) bool {
	return duration > 0 && position > 0 && position >= duration-CreditsSecs
}
