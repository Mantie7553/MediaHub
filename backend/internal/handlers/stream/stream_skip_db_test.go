package stream

import (
	"database/sql"
	"os"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/aniskip"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/database"
)

/*
Runs against a real Postgres when MEDIAHUB_TEST_DB is a connection string to a scratch
database (it is migrated and written to), e.g.
postgres://postgres:scratch@localhost:55432/mh?sslmode=disable. Skipped otherwise.
An anime season scanned before it had a MyAnimeList id, that AniSkip then has nothing for
*/
func TestAniSkipNoneKeepsTheScannedIntro(t *testing.T) {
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
	exec(`DELETE FROM media_items WHERE title = 'skip-test Anime'`)
	var show, ep, other string
	if err := db.QueryRow(`INSERT INTO media_items (type, title) VALUES ('anime', 'skip-test Anime') RETURNING id`).Scan(&show); err != nil {
		t.Fatal(err)
	}
	const file = "/anime/skip-test/1.mkv"
	if err := db.QueryRow(`INSERT INTO episodes (media_item_id, season_number, episode_number, file_path)
		VALUES ($1, 1, 1, $2) RETURNING id`, show, file).Scan(&ep); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO episodes (media_item_id, season_number, episode_number, file_path)
		VALUES ($1, 1, 2, '/anime/skip-test/2.mkv') RETURNING id`, show).Scan(&other); err != nil {
		t.Fatal(err)
	}
	scanned := `[{"type":"op","start":30,"end":120}]`
	exec(`INSERT INTO skip_times (episode_id, file_path, segments, fetched_at, source)
		VALUES ($1, $2, $3, NOW() - INTERVAL '30 days', 'fingerprint')`, ep, file, scanned)
	exec(`INSERT INTO skip_times (episode_id, file_path, segments, fetched_at, source)
		VALUES ($1, '/anime/skip-test/2.mkv', '[]', NOW() - INTERVAL '30 days', 'fingerprint')`, other)

	// a scan a month old: AniSkip is asked
	if _, fresh, err := cachedSkipTimes(db, ep, file, time.Now()); err != nil || fresh {
		t.Fatalf("an old scan counted as fresh (%v)", err)
	}
	if err := saveAniSkipTimes(db, ep, file, nil); err != nil {
		t.Fatal(err)
	}
	var source, segments string
	var fetched time.Time
	if err := db.QueryRow(`SELECT source, segments::text, fetched_at FROM skip_times WHERE episode_id = $1`, ep).
		Scan(&source, &segments, &fetched); err != nil {
		t.Fatal(err)
	}
	if source != "fingerprint" || segments != `[{"end": 120, "type": "op", "start": 30}]` {
		t.Errorf("AniSkip's none replaced the scanned intro: %s %s", source, segments)
	}
	if time.Since(fetched) > time.Hour {
		t.Error("the row wasn't marked asked")
	}
	// asked just now: not asked again, the scan's intro plays
	if cached, fresh, err := cachedSkipTimes(db, ep, file, time.Now()); err != nil || !fresh || cached != nil {
		t.Errorf("after asking: %v fresh=%v (%v)", cached, fresh, err)
	}

	// a scan that found nothing gives way to AniSkip's answer, even none
	if err := saveAniSkipTimes(db, other, "/anime/skip-test/2.mkv", []aniskip.Segment{}); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`SELECT source FROM skip_times WHERE episode_id = $1`, other).Scan(&source); err != nil || source != "aniskip" {
		t.Errorf("empty scan row = %s (%v), want aniskip", source, err)
	}
	// AniSkip having times replaces the scan's
	if err := saveAniSkipTimes(db, ep, file, []aniskip.Segment{{Type: "op", Start: 31, End: 121}}); err != nil {
		t.Fatal(err)
	}
	if cached, fresh, err := cachedSkipTimes(db, ep, file, time.Now()); err != nil || !fresh || len(cached) != 1 || cached[0].Start != 31 {
		t.Errorf("AniSkip's times = %v fresh=%v (%v)", cached, fresh, err)
	}
}
