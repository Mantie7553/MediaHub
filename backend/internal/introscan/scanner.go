package introscan

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strconv"
	"sync"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/aniskip"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
)

// Source is what skip_times rows the scan writes are marked with
const Source = "fingerprint"

// ScanVersion is what the scan finds, kept with its rows: 1 found intros, 2 credits as well.
// An episode scanned by an older version is scanned again
const ScanVersion = 2

// an episode needs no scan: it has times for its current file, from somewhere else or from
// this version of the scan
var scannedSQL = `EXISTS (SELECT 1 FROM skip_times st WHERE st.episode_id = e.id AND st.file_path = e.file_path
	AND (st.source <> '` + Source + `' OR st.scan_version >= ` + strconv.Itoa(ScanVersion) + `))`

// the episodes a scan looks at: regular shows' and the anime seasons AniSkip can't cover (no
// MyAnimeList id for the season), with a file
const scope = `COALESCE(e.file_path, '') <> '' AND (mi.type = 'tv' OR (mi.type = 'anime' AND NOT EXISTS (
	SELECT 1 FROM anime_season_mal m WHERE m.media_item_id = e.media_item_id AND m.season_number = e.season_number)))`

// Status is how scanning is going, for the admins' Settings page
type Status struct {
	// whether ffmpeg can fingerprint at all
	Available bool `json:"available"`
	Running   bool `json:"running"`
	// titles waiting to be scanned, the one being scanned included
	Queued int `json:"queued"`
	// since the server started: seasons scanned, and the episodes an intro and credits were
	// found in
	Seasons  int        `json:"seasons"`
	Found    int        `json:"found"`
	Credits  int        `json:"credits"`
	LastDone *time.Time `json:"last_done,omitempty"`
}

// Scanner scans one title at a time in the background
type Scanner struct {
	db *sql.DB
	// fingerprints a file: Fingerprint, or a stand-in in tests
	fingerprint func(ctx context.Context, path string) (Prints, error)

	mu      sync.Mutex
	queued  map[string]bool
	order   []string
	wake    chan struct{}
	status  Status
	started bool
}

func New(db *sql.DB) *Scanner {
	return &Scanner{db: db, fingerprint: Fingerprint, queued: map[string]bool{}, wake: make(chan struct{}, 1)}
}

/*
Function:	Start
Purpose:	start scanning queued titles in the background, one at a time. Does nothing when ffmpeg
can't fingerprint (logged once)
*/
func (s *Scanner) Start(ctx context.Context) {
	if s == nil {
		return
	}
	available := Available()
	s.mu.Lock()
	s.status.Available = available
	s.started = available
	s.mu.Unlock()
	if !available {
		logger.Warn("ffmpeg has no Chromaprint, so TV intros won't be found (Debian's ffmpeg in the Docker image has it)")
		return
	}
	go s.loop(ctx)
}

func (s *Scanner) loop(ctx context.Context) {
	for {
		id, ok := s.next()
		if !ok {
			select {
			case <-ctx.Done():
				return
			case <-s.wake:
				continue
			}
		}
		seasons, found, credits := s.scanTitle(ctx, id)
		now := time.Now()
		s.mu.Lock()
		delete(s.queued, id)
		s.status.Seasons += seasons
		s.status.Found += found
		s.status.Credits += credits
		s.status.LastDone = &now
		s.status.Running = len(s.order) > 0
		s.status.Queued = len(s.queued)
		s.mu.Unlock()
	}
}

// the next title to scan, still counted as queued until it's done
func (s *Scanner) next() (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.order) == 0 {
		s.status.Running = false
		return "", false
	}
	id := s.order[0]
	s.order = s.order[1:]
	s.status.Running = true
	return id, true
}

/*
Function:	QueueTitle
Purpose:	scan a title's seasons for intros soon, unless it's waiting already
Params:
  - mediaItemID: the title
*/
func (s *Scanner) QueueTitle(mediaItemID string) {
	if s == nil {
		return
	}
	s.mu.Lock()
	if !s.started || s.queued[mediaItemID] {
		s.mu.Unlock()
		return
	}
	s.queued[mediaItemID] = true
	s.order = append(s.order, mediaItemID)
	s.status.Queued = len(s.queued)
	s.mu.Unlock()
	select {
	case s.wake <- struct{}{}:
	default:
	}
}

/*
Function:	QueueAll
Purpose:	queue every title with an episode not scanned for its current file. Returns how many
were queued
*/
func (s *Scanner) QueueAll() (int, error) {
	if s == nil {
		return 0, nil
	}
	rows, err := s.db.Query(
		`SELECT DISTINCT e.media_item_id FROM episodes e JOIN media_items mi ON mi.id = e.media_item_id
		WHERE ` + scope + ` AND NOT ` + scannedSQL,
	)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return 0, err
		}
		ids = append(ids, id)
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	for _, id := range ids {
		s.QueueTitle(id)
	}
	return len(ids), nil
}

/*
Function:	Status
Purpose:	how scanning is going
*/
func (s *Scanner) Status() Status {
	if s == nil {
		return Status{}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.status
}

// an episode a scan looks at
type episode struct {
	id, path string
	season   int
	// whether it was scanned for this file already
	done bool
}

/*
Function:	scanTitle
Purpose:	find the intros and credits of a title's seasons that have an episode not scanned for
its current file. A season needs two episodes with files. Returns the seasons scanned and the
episodes an intro and credits were found in
*/
func (s *Scanner) scanTitle(ctx context.Context, mediaItemID string) (int, int, int) {
	rows, err := s.db.Query(
		`SELECT e.id, e.file_path, e.season_number, `+scannedSQL+`
		FROM episodes e JOIN media_items mi ON mi.id = e.media_item_id
		WHERE e.media_item_id = $1 AND `+scope+`
		ORDER BY e.season_number, e.episode_number`,
		mediaItemID,
	)
	if err != nil {
		logger.Warn("listing the episodes of %s to find intros: %v", mediaItemID, err)
		return 0, 0, 0
	}
	bySeason := map[int][]episode{}
	var seasons []int
	for rows.Next() {
		var e episode
		if err := rows.Scan(&e.id, &e.path, &e.season, &e.done); err != nil {
			rows.Close()
			logger.Warn("reading the episodes of %s: %v", mediaItemID, err)
			return 0, 0, 0
		}
		if _, ok := bySeason[e.season]; !ok {
			seasons = append(seasons, e.season)
		}
		bySeason[e.season] = append(bySeason[e.season], e)
	}
	rows.Close()

	scanned, found, credits := 0, 0, 0
	for _, season := range seasons {
		eps := bySeason[season]
		if allDone(eps) {
			continue
		}
		// one episode has nothing to compare with: it's marked looked at, so the title isn't
		// queued every night, and the season is scanned once another episode arrives
		if len(eps) < 2 {
			if err := s.save(eps[0], []aniskip.Segment{}); err != nil {
				logger.Warn("marking episode %s scanned: %v", eps[0].id, err)
			}
			continue
		}
		if ctx.Err() != nil {
			return scanned, found, credits
		}
		f, c := s.scanSeason(ctx, eps)
		found += f
		credits += c
		scanned++
	}
	return scanned, found, credits
}

func allDone(eps []episode) bool {
	for _, e := range eps {
		if !e.done {
			return false
		}
	}
	return true
}

/*
Function:	scanSeason
Purpose:	fingerprint a season's episodes, find their intros and credits and save them, an empty
list for an episode with neither so it isn't scanned again until its file changes. An episode
that couldn't be read is saved nothing and tried again on the next scan. Returns the episodes
with an intro and those with credits
*/
func (s *Scanner) scanSeason(ctx context.Context, eps []episode) (int, int) {
	prints := make([]Prints, len(eps))
	starts := make([][]uint32, len(eps))
	ends := make([][]uint32, len(eps))
	read := make([]bool, len(eps))
	for i, e := range eps {
		p, err := s.fingerprint(ctx, e.path)
		if err != nil {
			logger.Warn("fingerprinting %s: %v", e.path, err)
			continue
		}
		prints[i], starts[i], ends[i], read[i] = p, p.Start, p.End, true
	}
	intros, endings := Season(starts), SeasonCredits(ends)
	found, credits := 0, 0
	for i := range eps {
		if !read[i] {
			continue
		}
		segments := []aniskip.Segment{}
		if r := intros[i]; r != nil {
			segments = append(segments, aniskip.Segment{Type: "op", Start: r.Start, End: r.End})
			found++
		}
		if r := endings[i]; r != nil {
			offset := prints[i].EndOffset
			segments = append(segments, aniskip.Segment{Type: "ed", Start: offset + r.Start, End: offset + r.End})
			credits++
		}
		if err := s.save(eps[i], segments); err != nil {
			logger.Warn("saving the intro of episode %s: %v", eps[i].id, err)
		}
	}
	return found, credits
}

// save an episode's times for its file. AniSkip's times, when it has some, are never replaced
func (s *Scanner) save(e episode, segments []aniskip.Segment) error {
	encoded, err := json.Marshal(segments)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(
		`INSERT INTO skip_times (episode_id, file_path, segments, fetched_at, source, scan_version)
		VALUES ($1, $2, $3, NOW(), $4, $5)
		ON CONFLICT (episode_id) DO UPDATE SET
		file_path = EXCLUDED.file_path, segments = EXCLUDED.segments, fetched_at = EXCLUDED.fetched_at,
		source = EXCLUDED.source, scan_version = EXCLUDED.scan_version
		WHERE skip_times.source = $4 OR skip_times.file_path <> EXCLUDED.file_path`,
		e.id, e.path, encoded, Source, ScanVersion,
	)
	return err
}

/*
Function:	Saved
Purpose:	the intro and credits the scan found for an episode's current file, nil when it
wasn't scanned for it or found neither
Params:
  - db: the database
  - episodeID: the episode
  - filePath: its file now
*/
func Saved(db *sql.DB, episodeID, filePath string) ([]aniskip.Segment, error) {
	var raw []byte
	err := db.QueryRow(
		`SELECT segments FROM skip_times WHERE episode_id = $1 AND file_path = $2 AND source = $3`,
		episodeID, filePath, Source,
	).Scan(&raw)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var segments []aniskip.Segment
	if err := json.Unmarshal(raw, &segments); err != nil {
		return nil, err
	}
	return segments, nil
}
