package tracking

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/database"
)

/*
Runs against a real Postgres when MEDIAHUB_TEST_DB is a connection string to a scratch database
(it is migrated and written to), e.g. postgres://postgres:scratch@localhost:55432/mh?sslmode=disable.
Skipped otherwise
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

// catching up on a title completes it only once it has finished coming out
func TestSyncStatusWaitsForFinishedTitles(t *testing.T) {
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
	statusOf := func(userID, mediaItemID string) string {
		t.Helper()
		var s string
		if err := db.QueryRow(`SELECT status FROM user_media_status WHERE user_id = $1 AND media_item_id = $2`,
			userID, mediaItemID).Scan(&s); err != nil {
			t.Fatalf("status of %s: %v", mediaItemID, err)
		}
		return s
	}

	// other packages' tests share the scratch database, so only this test's rows are cleared
	exec(`DELETE FROM media_items WHERE title LIKE 'tracking-test %'`)
	exec(`DELETE FROM users WHERE username = 'tracking1'`)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM media_items WHERE title LIKE 'tracking-test %'`)
		db.Exec(`DELETE FROM users WHERE username = 'tracking1'`)
	})
	user := must(`INSERT INTO users (username, email, password_hash) VALUES ('tracking1', 'tracking1@x', 'x') RETURNING id`)

	// a show for each anime status, every episode watched
	shows := map[string]string{"airing": "current", "finished": "completed", "": "current"}
	for status, want := range shows {
		show := must(`INSERT INTO media_items (type, title) VALUES ('anime', 'tracking-test Show '||$1) RETURNING id`, status)
		exec(`INSERT INTO anime_metadata (media_item_id, status) VALUES ($1, NULLIF($2, '')::anime_status)`, show, status)
		for n := 1; n <= 2; n++ {
			ep := must(`INSERT INTO episodes (media_item_id, season_number, episode_number) VALUES ($1, 1, $2) RETURNING id`, show, n)
			exec(`INSERT INTO user_anime_progress (user_id, episode_id, watched, watched_at) VALUES ($1, $2, true, NOW())`, user, ep)
		}
		if err := SyncStatus(db, user, show); err != nil {
			t.Fatal(err)
		}
		if got := statusOf(user, show); got != want {
			t.Errorf("caught up on a show with status %q: %s, want %s", status, got, want)
		}
	}

	// a light novel still publishing keeps a completed the user picked when caught up again
	novel := must(`INSERT INTO media_items (type, title) VALUES ('light_novel', 'tracking-test Novel') RETURNING id`)
	exec(`INSERT INTO light_novel_metadata (media_item_id, status) VALUES ($1, 'ongoing')`, novel)
	vol := must(`INSERT INTO light_novel_volumes (media_item_id, volume_number) VALUES ($1, 1) RETURNING id`, novel)
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status) VALUES ($1, $2, 'completed')`, user, novel)
	exec(`INSERT INTO light_novel_progress (user_id, volume_id, media_item_id, scroll_position, completed)
		VALUES ($1, $2, $3, 1, true)`, user, vol, novel)
	if err := SyncStatus(db, user, novel); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(user, novel); got != "completed" {
		t.Errorf("caught up on an ongoing novel marked completed: %s, want completed", got)
	}

	// once it finishes, catching up completes it
	exec(`UPDATE user_media_status SET status = 'current' WHERE user_id = $1 AND media_item_id = $2`, user, novel)
	if err := SyncStatus(db, user, novel); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(user, novel); got != "current" {
		t.Errorf("caught up on an ongoing novel: %s, want current", got)
	}
	exec(`UPDATE light_novel_metadata SET status = 'completed' WHERE media_item_id = $1`, novel)
	if err := SyncStatus(db, user, novel); err != nil {
		t.Fatal(err)
	}
	if got := statusOf(user, novel); got != "completed" {
		t.Errorf("caught up on a finished novel: %s, want completed", got)
	}
}
