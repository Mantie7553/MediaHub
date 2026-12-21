package lists

import (
	"database/sql"
	"fmt"
	"os"
	"testing"

	_ "github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/database"
)

/*
Runs against a real Postgres when MEDIAHUB_TEST_DB is a connection string to a scratch database
(it is migrated and written to). Skipped otherwise
*/
func testDB(t *testing.T) *sql.DB {
	dsn := os.Getenv("MEDIAHUB_TEST_DB")
	if dsn == "" {
		t.Skip("MEDIAHUB_TEST_DB not set")
	}
	db, err := sql.Open("postgres", dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

// a completed show is off the Continue row until it's being watched again, then it starts over
func TestContinueRewatchStartsOver(t *testing.T) {
	db := testDB(t)
	must := func(query string, args ...any) string {
		t.Helper()
		var id string
		if err := db.QueryRow(query, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return id
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	find := func(userID, mediaItemID string) *ContinueEntry {
		t.Helper()
		items, err := loadContinue(db, userID, nil)
		if err != nil {
			t.Fatal(err)
		}
		for i := range items {
			if items[i].MediaItemID == mediaItemID {
				return &items[i]
			}
		}
		return nil
	}

	exec(`DELETE FROM media_items WHERE title LIKE 'continue-run-test %'`)
	exec(`DELETE FROM users WHERE username = 'continuerun1'`)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM media_items WHERE title LIKE 'continue-run-test %'`)
		db.Exec(`DELETE FROM users WHERE username = 'continuerun1'`)
	})
	user := must(`INSERT INTO users (username, email, password_hash) VALUES ('continuerun1', 'continuerun1@x', 'x') RETURNING id`)
	show := must(`INSERT INTO media_items (type, title) VALUES ('anime', 'continue-run-test Show') RETURNING id`)
	var eps []string
	for n := 1; n <= 3; n++ {
		ep := must(`INSERT INTO episodes (media_item_id, season_number, episode_number, file_path)
			VALUES ($1, 1, $2, $3) RETURNING id`, show, n, fmt.Sprintf("/x/%d.mkv", n))
		exec(`INSERT INTO user_anime_progress (user_id, episode_id, watched, watched_at, last_done_at)
			VALUES ($1, $2, true, NOW() - interval '1 day', NOW() - interval '1 day')`, user, ep)
		eps = append(eps, ep)
	}
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status) VALUES ($1, $2, 'completed')`, user, show)

	if find(user, show) != nil {
		t.Fatal("a completed show is on the Continue row")
	}

	exec(`UPDATE user_media_status SET run_started_at = NOW() WHERE user_id = $1 AND media_item_id = $2`, user, show)
	got := find(user, show)
	if got == nil || got.ProgressLabel == nil || *got.ProgressLabel != "E1 / 3" {
		t.Fatalf("a rewatch just started: %+v", got)
	}
	if got.ProgressPct == nil || *got.ProgressPct != 0 {
		t.Fatalf("a rewatch just started is %v%% through", got.ProgressPct)
	}

	// the first episode watched again moves it on
	exec(`UPDATE user_anime_progress SET last_done_at = NOW() WHERE episode_id = $1 AND user_id = $2`, eps[0], user)
	got = find(user, show)
	if got == nil || got.ProgressLabel == nil || *got.ProgressLabel != "E2 / 3" {
		t.Fatalf("one episode into a rewatch: %+v", got)
	}
}
