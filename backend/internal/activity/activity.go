/*
Package activity adds up how long each user spends on each title per day: watching video,
listening to music and reading. The players and readers send small amounts as they go, so the
totals survive a closed tab, and each amount is capped so a client counting wrong can't inflate
them
*/
package activity

import (
	"database/sql"
	"fmt"
	"math"
)

// Kind is what the time was spent doing, each with its own table of seconds per user, title and day
type Kind string

const (
	Watch  Kind = "watch"
	Listen Kind = "listen"
	Read   Kind = "read"
)

// MaxPerSave is the most a listening or reading save can add. The player and readers send what
// they have every 30 seconds, so twice that leaves room for a slow timer and nothing more
const MaxPerSave = 60

// Execer is a *sql.DB or a *sql.Tx
type Execer interface {
	Exec(query string, args ...any) (sql.Result, error)
}

/*
Function:	Counted
Purpose:	how much of a save's seconds to count: nothing for a bad value, and no more than max
Params:
  - secs: the seconds the client says were spent since its last save
  - max: the most one save may add
*/
func Counted(secs, max float64) float64 {
	if math.IsNaN(secs) || secs <= 0 {
		return 0
	}
	return math.Min(secs, max)
}

// table is where a kind's seconds are kept, "" for an unknown kind
func (k Kind) table() string {
	switch k {
	case Watch:
		return "watch_time"
	case Listen:
		return "listen_time"
	case Read:
		return "reading_time"
	}
	return ""
}

/*
Function:	Add
Purpose:	add seconds to a user's total for a title today. Seconds that are already counted
(capped, never negative) are expected; nothing is written for none
Params:
  - q: the database or a transaction
  - kind: watching, listening or reading
  - userID: the user
  - titleQuery: SQL selecting the media_item_id to add to, from an id given as $2
  - id: that id (an episode, a movie, a track, ...)
  - secs: the seconds to add
*/
func Add(q Execer, kind Kind, userID, titleQuery, id string, secs float64) error {
	table := kind.table()
	if table == "" {
		return fmt.Errorf("unknown activity kind %q", kind)
	}
	if secs <= 0 {
		return nil
	}
	_, err := q.Exec(
		`INSERT INTO `+table+` (user_id, media_item_id, day, seconds)
		SELECT $1, media_item_id, CURRENT_DATE, $3 FROM (`+titleQuery+`) title
		ON CONFLICT (user_id, media_item_id, day) DO UPDATE SET seconds = `+table+`.seconds + EXCLUDED.seconds`,
		userID, id, secs,
	)
	return err
}
