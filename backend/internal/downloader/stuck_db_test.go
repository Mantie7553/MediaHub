package downloader

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/database"
)

/*
Runs against a real Postgres when MEDIAHUB_TEST_DB is a connection string to a scratch
database (it is migrated and written to), e.g.
postgres://postgres:scratch@localhost:55432/mh?sslmode=disable. Skipped otherwise
*/
func TestNotifyStuckNamesTheTitle(t *testing.T) {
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
	exec(`DELETE FROM media_items WHERE title = 'stuck-test Show'`)
	exec(`DELETE FROM users WHERE username = 'stuck-admin'`)

	var admin, show string
	if err := db.QueryRow(`INSERT INTO users (username, email, password_hash, role)
		VALUES ('stuck-admin', 'stuck@x', 'x', 'admin') RETURNING id`).Scan(&admin); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO media_items (type, title) VALUES ('tv', 'stuck-test Show') RETURNING id`).Scan(&show); err != nil {
		t.Fatal(err)
	}
	exec(`INSERT INTO sonarr_items (media_item_id, sonarr_series_id) VALUES ($1, 880001)`, show)

	c := &stuckChecker{db: db}
	src := arrSource{name: "sonarr", label: "Sonarr", table: "sonarr_items", column: "sonarr_series_id"}
	c.notifyStuck(src, 880001, stuckGroup{count: 1, reason: "no seeders", release: "Some.Release.S01E01"}, "stuck:sonarr:880001")

	var title, link string
	if err := db.QueryRow(`SELECT title, link FROM notifications WHERE user_id = $1 AND dedupe_key = 'stuck:sonarr:880001'`, admin).
		Scan(&title, &link); err != nil {
		t.Fatal(err)
	}
	if title != "stuck-test Show is stuck downloading" || link != "/tv/"+show {
		t.Errorf("notification = %q -> %q, want the title's name and page", title, link)
	}
}
