/*
Package metafill fills in the details titles are missing (genres, studios, directors, runtimes,
authors) from the sources that have them, so stats can group everything by genre and by who
made it. It only ever fills what's empty: a value already there stays, and a field an admin
locked is never touched. A title it asked about is left alone for a while, so one the sources
can't help with isn't asked about on every sync
*/
package metafill

import (
	"database/sql"
	"fmt"
	"strings"
	gosync "sync"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/anilist"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/mangadex"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/musicbrainz"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/tmdb"
	"github.com/Mantie7553/MediaHub/backend/internal/locks"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
)

// how long a title the sources were asked about is left before asking again
const retryAfter = "30 days"

// a source failing this many times in a row is down (or refusing), so the rest of its step waits
// for the next run
const maxFailuresInARow = 5

// the most errors the status keeps
const maxErrors = 10

// TMDB gives movies' directors and runtimes, and shows' networks
type TMDB interface {
	Details(kind string, id int) (tmdb.Details, error)
}

// AniList gives anime studios and book authors
type AniList interface {
	GetByID(id int) (*anilist.Media, error)
}

// MangaDex gives manga authors and genres
type MangaDex interface {
	GetByID(id string) (*mangadex.Manga, error)
}

// MusicBrainz gives artists' and albums' genres
type MusicBrainz interface {
	ArtistGenres(artist string) ([]string, error)
	AlbumGenres(artist, album string) ([]string, error)
}

// Sources are where the details come from; a nil one is skipped
type Sources struct {
	TMDB        TMDB
	AniList     AniList
	MangaDex    MangaDex
	MusicBrainz MusicBrainz
}

/*
Function:	DefaultSources
Purpose:	the real sources. TMDB only when it has an API key
*/
func DefaultSources() Sources {
	s := Sources{
		AniList:     anilist.NewAnilistClient(""),
		MangaDex:    mangadex.NewMangaDexClient("MANGADEX_URL"),
		MusicBrainz: musicbrainz.NewClient(),
	}
	if c := tmdb.NewClient(); c.Configured() {
		s.TMDB = c
	}
	return s
}

// pauses keep to each source's rate limit
type pauses struct {
	tmdb, anilist, mangadex time.Duration
}

var defaultPauses = pauses{tmdb: 100 * time.Millisecond, anilist: time.Second, mangadex: 300 * time.Millisecond}

// Status is the current or last fill
type Status struct {
	Running    bool       `json:"running"`
	Stage      string     `json:"stage,omitempty"`
	StartedAt  *time.Time `json:"started_at,omitempty"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
	// titles (or tracks) given something they were missing, by type
	Filled map[string]int `json:"filled"`
	// titles asked about, by type
	Checked map[string]int `json:"checked"`
	// problems with single titles, and steps that stopped
	Errors []string `json:"errors"`
	// the steps that stopped early: a source down, or the database failing
	Stopped []string `json:"stopped"`
}

type Filler struct {
	db     *sql.DB
	src    Sources
	pauses pauses
	// a condition on mi the titles must meet too, "TRUE" for all: tests keep to their own rows
	only string

	mu     gosync.Mutex
	status Status
}

func New(db *sql.DB, src Sources) *Filler {
	return &Filler{db: db, src: src, pauses: defaultPauses, only: "TRUE",
		status: Status{Filled: map[string]int{}, Checked: map[string]int{}, Errors: []string{}, Stopped: []string{}}}
}

/*
Function:	Status
Purpose:	a copy of the current or last fill's progress
*/
func (f *Filler) Status() Status {
	f.mu.Lock()
	defer f.mu.Unlock()
	st := f.status
	st.Filled = copyCounts(st.Filled)
	st.Checked = copyCounts(st.Checked)
	st.Errors = append([]string{}, st.Errors...)
	st.Stopped = append([]string{}, st.Stopped...)
	return st
}

func copyCounts(m map[string]int) map[string]int {
	out := make(map[string]int, len(m))
	for k, v := range m {
		out[k] = v
	}
	return out
}

/*
Function:	Start
Purpose:	fill in the background. False when a fill is already running
*/
func (f *Filler) Start() bool {
	if !f.begin() {
		return false
	}
	go f.run()
	return true
}

/*
Function:	Run
Purpose:	fill now, returning when done: how many titles were given something, false when a
fill was already running, and an error when a step stopped early. A title a source couldn't
help with is only noted in the status, it isn't a failure of the fill
*/
func (f *Filler) Run() (filled int, ran bool, err error) {
	if !f.begin() {
		return 0, false, nil
	}
	f.run()
	st := f.Status()
	for _, n := range st.Filled {
		filled += n
	}
	if len(st.Stopped) > 0 {
		err = fmt.Errorf("stopped early: %s", strings.Join(st.Stopped, "; "))
	}
	return filled, true, err
}

func (f *Filler) begin() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.status.Running {
		return false
	}
	now := time.Now()
	f.status = Status{Running: true, StartedAt: &now, Filled: map[string]int{}, Checked: map[string]int{}, Errors: []string{}, Stopped: []string{}}
	return true
}

func (f *Filler) run() {
	logger.Info("Metadata fill started")
	defer func() {
		if r := recover(); r != nil {
			f.fail("fill", fmt.Errorf("panicked: %v", r))
		}
		now := time.Now()
		f.mu.Lock()
		f.status.Running = false
		f.status.Stage = ""
		f.status.FinishedAt = &now
		f.mu.Unlock()
		logger.Info("Metadata fill finished")
	}()

	for _, step := range []struct {
		name string
		run  func() error
	}{
		{"movies", f.fillMovies},
		{"tv", f.fillShows},
		{"anime", f.fillAnime},
		{"light novels", f.fillLightNovels},
		{"manga", f.fillManga},
		{"music", f.fillMusic},
	} {
		f.mu.Lock()
		f.status.Stage = step.name
		f.mu.Unlock()
		if err := step.run(); err != nil {
			f.fail(step.name, err)
			f.mu.Lock()
			f.status.Stopped = append(f.status.Stopped, step.name+": "+err.Error())
			f.mu.Unlock()
		}
	}
}

// fail notes a problem in the status and the log
func (f *Filler) fail(where string, err error) {
	logger.Warn("metadata fill (%s): %s", where, err.Error())
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.status.Errors) < maxErrors {
		f.status.Errors = append(f.status.Errors, where+": "+err.Error())
	}
}

// count adds to a type's checked and filled counts
func (f *Filler) count(kind string, filled bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.status.Checked[kind]++
	if filled {
		f.status.Filled[kind]++
	}
}

// field is a column to fill and what to fill it with. A nil, "" or empty list value fills nothing
type field struct {
	lock, column string
	value        any
	list         bool
}

/*
Function:	fill
Purpose:	give a title's metadata row the values it's missing: an empty column takes the new
value, one with a value keeps it, and a locked one is left alone. Creates the row if the title
has none. Returns whether anything changed
Params:
  - table: the type's metadata table
  - id: the title
  - fields: what to fill
*/
func (f *Filler) fill(table, id string, fields []field) (bool, error) {
	cols, vals, sets := []string{"media_item_id"}, []string{"$1"}, []string{}
	args := []any{id}
	changed := []string{}
	for _, fd := range fields {
		args = append(args, fd.value)
		n := fmt.Sprintf("$%d", len(args))
		cols, vals = append(cols, fd.column), append(vals, n)
		current := table + "." + fd.column
		keep := "COALESCE(" + current + ", EXCLUDED." + fd.column + ")"
		empty := current + " IS NULL"
		if fd.list {
			keep = "COALESCE(NULLIF(" + current + ", '{}'), EXCLUDED." + fd.column + ")"
			empty = "COALESCE(cardinality(" + current + "), 0) = 0"
		}
		sets = append(sets, locks.KeepMeta(fd.lock, table, fd.column, keep))
		changed = append(changed, "("+empty+" AND EXCLUDED."+fd.column+" IS NOT NULL)")
	}
	// RETURNING says whether a row was written with something new; one that only kept what it
	// had is skipped by the WHERE
	query := `INSERT INTO ` + table + ` (` + strings.Join(cols, ", ") + `) VALUES (` + strings.Join(vals, ", ") + `)
		ON CONFLICT (media_item_id) DO UPDATE SET ` + strings.Join(sets, ", ") + `
		WHERE ` + strings.Join(changed, " OR ") + `
		RETURNING 1`
	var one int
	err := f.db.QueryRow(query, args...).Scan(&one)
	if err == sql.ErrNoRows {
		return false, nil
	}
	return err == nil, err
}

// asked notes that the sources were asked about a title, so it waits retryAfter before the next try
func (f *Filler) asked(id string) {
	if _, err := f.db.Exec(`UPDATE media_items SET metadata_filled_at = NOW() WHERE id = $1`, id); err != nil {
		f.fail("marking a title asked", err)
	}
}

// dueSQL is a condition that the title mi hasn't been asked about recently
const dueSQL = `(mi.metadata_filled_at IS NULL OR mi.metadata_filled_at < NOW() - INTERVAL '` + retryAfter + `')`
