/*
Package stats works out one user's own numbers: what they watched, listened to and read most,
by genre, by rating and by how far they got, for every type or one. The genre and rating figures
are the user's taste, so recommendations can build on the same queries later
*/
package stats

import (
	"database/sql"
	"errors"
	"slices"
	"time"

	"github.com/lib/pq"
)

// Querier is a *sql.DB or a *sql.Tx
type Querier interface {
	Query(query string, args ...any) (*sql.Rows, error)
	QueryRow(query string, args ...any) *sql.Row
}

// Kinds are the home page types stats are split by. Music covers tracks and albums, and anime
// films count as anime for a user who keeps them off the Movies page
var Kinds = []string{"anime", "tv", "movie", "manga", "music", "light_novel"}

// All asks for every kind the user hasn't hidden
const All = "all"

// Range is how far back the numbers go
type Range string

const (
	AllTime   Range = "all"
	Last30    Range = "30d"
	ThisYear  Range = "year"
	lastNDays       = 30
)

// ErrBadRange and ErrBadKind are a request asking for something stats don't have
var (
	ErrBadRange = errors.New("range must be all, 30d or year")
	ErrBadKind  = errors.New("type must be all, anime, tv, movie, manga, music or light_novel")
)

/*
Function:	ParseRange
Purpose:	the range a request asks for, all time when it doesn't say
*/
func ParseRange(s string) (Range, error) {
	switch Range(s) {
	case "", AllTime:
		return AllTime, nil
	case Last30, ThisYear:
		return Range(s), nil
	}
	return "", ErrBadRange
}

/*
Function:	Since
Purpose:	when the range starts, nil for all time: the last 30 days counts today as one of them,
and this year starts on January 1st
Params:
  - now: the current time, in the zone days are counted in
*/
func (r Range) Since(now time.Time) *time.Time {
	var since time.Time
	switch r {
	case Last30:
		since = time.Date(now.Year(), now.Month(), now.Day()-(lastNDays-1), 0, 0, 0, 0, now.Location())
	case ThisYear:
		since = time.Date(now.Year(), time.January, 1, 0, 0, 0, 0, now.Location())
	default:
		return nil
	}
	return &since
}

/*
Function:	Bucket
Purpose:	how the activity chart groups time for this range: days for a month, weeks for a year
and months for all time, so each has a readable number of columns
*/
func (r Range) Bucket() string {
	switch r {
	case Last30:
		return "day"
	case ThisYear:
		return "week"
	}
	return "month"
}

// Scope is whose numbers, of which kinds, from when
type Scope struct {
	UserID string
	// the kinds counted, from Kinds
	Kinds []string
	// nil for all time
	Since *time.Time
	// whether anime films count as movies rather than anime
	AnimeMoviesAsMovies bool
}

/*
Function:	KindsFor
Purpose:	the kinds a request covers: one kind, or every kind the user hasn't hidden. A hidden kind
asked for by name is still answered, it's the user's own data
Params:
  - kind: a kind from Kinds, or All
  - hidden: the home page types the user hides
*/
func KindsFor(kind string, hidden []string) ([]string, error) {
	if kind == "" || kind == All {
		kinds := []string{}
		for _, k := range Kinds {
			if !slices.Contains(hidden, k) {
				kinds = append(kinds, k)
			}
		}
		return kinds, nil
	}
	if !slices.Contains(Kinds, kind) {
		return nil, ErrBadKind
	}
	return []string{kind}, nil
}

// Has says whether the scope covers a kind
func (s Scope) Has(kind string) bool {
	return slices.Contains(s.Kinds, kind)
}

// args are the parameters every query shares: $1 the user, $2 the kinds, $3 the start or null,
// $4 whether anime films are movies
func (s Scope) args(extra ...any) []any {
	var since any
	if s.Since != nil {
		since = *s.Since
	}
	return append([]any{s.UserID, pq.Array(s.Kinds), since, s.AnimeMoviesAsMovies}, extra...)
}

// after is a condition that a timestamp column falls in the range
func after(col string) string {
	return "($3::timestamptz IS NULL OR " + col + " >= $3::timestamptz)"
}

// afterDay is a condition that a date column falls in the range
func afterDay(col string) string {
	return "($3::timestamptz IS NULL OR " + col + " >= $3::timestamptz::date)"
}
