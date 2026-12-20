package introscan

import (
	"context"
	"database/sql"
	"fmt"
	"math/rand"
	"os"
	"testing"

	_ "github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/database"
)

/*
Runs the scan's SQL against a real Postgres when MEDIAHUB_TEST_DB is a connection string to a
scratch database (it is migrated and written to), with made-up fingerprints. Skipped otherwise
*/
func TestScanOnPostgres(t *testing.T) {
	dsn := os.Getenv("MEDIAHUB_TEST_DB")
	if dsn == "" {
		t.Skip("MEDIAHUB_TEST_DB not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	id := func(query string, args ...any) string {
		t.Helper()
		var v string
		if err := db.QueryRow(query, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return v
	}
	exec(`DELETE FROM media_items WHERE title LIKE 'introscan-%'`)

	show := id(`INSERT INTO media_items (type, title) VALUES ('tv', 'introscan-show') RETURNING id`)
	// an anime season AniSkip covers is left to AniSkip
	anime := id(`INSERT INTO media_items (type, title) VALUES ('anime', 'introscan-anime') RETURNING id`)
	exec(`INSERT INTO anime_season_mal (media_item_id, season_number, mal_id) VALUES ($1, 1, 5114)`, anime)

	r := rand.New(rand.NewSource(7))
	intro := noise(r, secs(50))
	credits := noise(r, secs(90))
	fps := map[string]Prints{}
	var eps []string
	for n, cold := range []float64{0, 20, 45} {
		path := fmt.Sprintf("/tv/introscan/s01e%02d.mkv", n+1)
		// the end fingerprint starts 1200 s in; the credits are at its 100 s
		fps[path] = Prints{Start: fakeEpisode(r, intro, cold, 300), End: fakeEpisode(r, credits, 100, 300), EndOffset: 1200}
		eps = append(eps, id(`INSERT INTO episodes (media_item_id, season_number, episode_number, file_path)
			VALUES ($1, 1, $2, $3) RETURNING id`, show, n+1, path))
	}
	// a season with one episode can't be compared: left alone
	exec(`INSERT INTO episodes (media_item_id, season_number, episode_number, file_path) VALUES ($1, 2, 1, '/tv/introscan/s02e01.mkv')`, show)
	for n := 1; n <= 2; n++ {
		exec(`INSERT INTO episodes (media_item_id, season_number, episode_number, file_path) VALUES ($1, 1, $2, $3)`,
			anime, n, fmt.Sprintf("/anime/introscan/%d.mkv", n))
	}

	s := New(db)
	s.started = true
	s.fingerprint = func(_ context.Context, path string) (Prints, error) {
		if fp, ok := fps[path]; ok {
			return fp, nil
		}
		return Prints{}, fmt.Errorf("unexpected file %s", path)
	}

	queued, err := s.QueueAll()
	if err != nil {
		t.Fatal(err)
	}
	if !s.queued[show] || s.queued[anime] {
		t.Errorf("queued %v (%d): want the show only", s.queued, queued)
	}

	seasons, found, credited := s.scanTitle(context.Background(), show)
	if seasons != 1 || found != 3 || credited != 3 {
		t.Fatalf("scanned %d seasons, found %d intros and %d credits; want 1, 3 and 3", seasons, found, credited)
	}
	for n, cold := range []float64{0, 20, 45} {
		segs, err := Saved(db, eps[n], fmt.Sprintf("/tv/introscan/s01e%02d.mkv", n+1))
		if err != nil {
			t.Fatal(err)
		}
		if len(segs) != 2 || segs[0].Type != "op" || !near(segs[0].Start, cold) || !near(segs[0].End, cold+50) ||
			segs[1].Type != "ed" || !near(segs[1].Start, 1300) || !near(segs[1].End, 1390) {
			t.Errorf("episode %d: %+v, want an op %v-%v and an ed 1300-1390", n+1, segs, cold, cold+50)
		}
	}
	// a new file is scanned again; the old file's times aren't served for it
	if segs, _ := Saved(db, eps[0], "/tv/introscan/other.mkv"); segs != nil {
		t.Errorf("times served for another file: %+v", segs)
	}

	// AniSkip's times for an episode are never replaced by a scan of the same file
	exec(`UPDATE skip_times SET source = 'aniskip', segments = '[{"type":"op","start":1,"end":2}]' WHERE episode_id = $1`, eps[1])
	if err := s.save(episode{id: eps[1], path: "/tv/introscan/s01e02.mkv"}, nil); err != nil {
		t.Fatal(err)
	}
	var source string
	if err := db.QueryRow(`SELECT source FROM skip_times WHERE episode_id = $1`, eps[1]).Scan(&source); err != nil || source != "aniskip" {
		t.Errorf("AniSkip's row became %q (%v)", source, err)
	}

	// once scanned, nothing of the show is queued again
	requeued := func() bool {
		t.Helper()
		s.queued = map[string]bool{}
		s.order = nil
		if _, err := s.QueueAll(); err != nil {
			t.Fatal(err)
		}
		return s.queued[show]
	}
	if requeued() {
		t.Error("the scanned show was queued again")
	}
	// an episode an older scan looked at (intros only) is scanned again for its credits
	exec(`UPDATE skip_times SET scan_version = 1 WHERE episode_id = $1`, eps[2])
	if !requeued() {
		t.Error("an episode scanned for intros only wasn't queued again")
	}
}
