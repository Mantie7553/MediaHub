package animemerge

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/database"
)

/*
Runs the merge against a real Postgres when MEDIAHUB_TEST_DB is a connection string to a
scratch database (it is migrated and written to), e.g.
postgres://postgres:scratch@localhost:55432/mh?sslmode=disable. Skipped otherwise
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

func TestMergeGroupOnPostgres(t *testing.T) {
	db := testDB(t)
	must := func(query string, args ...any) string {
		t.Helper()
		var id sql.NullString
		if err := db.QueryRow(query, args...).Scan(&id); err != nil && err != sql.ErrNoRows {
			t.Fatalf("%s: %v", query, err)
		}
		return id.String
	}
	mustExec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(query, args...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	scanOne := func(dest any, query string, args ...any) {
		t.Helper()
		if err := db.QueryRow(query, args...).Scan(dest); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}

	// a scratch database: what an earlier run left goes first
	mustExec(`DELETE FROM download_jobs WHERE media_item_id IN (SELECT id FROM media_items WHERE title LIKE 'animemerge-test %')`)
	mustExec(`DELETE FROM download_requests WHERE requested_by IN (SELECT id FROM users WHERE username IN ('am1', 'am2'))`)
	mustExec(`DELETE FROM media_items WHERE title LIKE 'animemerge-test %'`)
	mustExec(`DELETE FROM users WHERE username IN ('am1', 'am2')`)

	u1 := must(`INSERT INTO users (username, email, password_hash) VALUES ('am1', 'am1@x', 'x') RETURNING id`)
	u2 := must(`INSERT INTO users (username, email, password_hash) VALUES ('am2', 'am2@x', 'x') RETURNING id`)

	keep := must(`INSERT INTO media_items (type, title, tvdb_id) VALUES ('anime', 'animemerge-test Series', 990001) RETURNING id`)
	mustExec(`INSERT INTO sonarr_items (media_item_id, sonarr_series_id) VALUES ($1, 990001)`, keep)
	drop := must(`INSERT INTO media_items (type, title, external_id, external_source)
		VALUES ('anime', 'animemerge-test Season 2', '990002', 'anilist') RETURNING id`)

	// u1 requested both seasons: the one on the dropped title stays behind. u2 only the second, with a job
	mustExec(`INSERT INTO download_requests (requested_by, media_item_id, status) VALUES ($1, $2, 'complete'), ($1, $3, 'complete')`, u1, keep, drop)
	r2 := must(`INSERT INTO download_requests (requested_by, media_item_id, status) VALUES ($1, $2, 'complete') RETURNING id`, u2, drop)
	mustExec(`INSERT INTO download_jobs (request_id, media_item_id, destination_path, source_url) VALUES ($1, $2, '/d', 'sonarr')`, r2, drop)
	mustExec(`INSERT INTO notifications (user_id, kind, title, link, dedupe_key) VALUES ($1, 'title_ready', 'ready', $2, $3)`,
		u2, "/anime/"+drop, "title:"+drop)

	g := Group{
		TvdbID: 990001,
		Keep:   Title{ID: keep, Title: "animemerge-test Series", Season: -1, Sonarr: true, HasTvdb: true},
		Drop:   []Title{{ID: drop, Title: "animemerge-test Season 2", AnilistID: 990002, Season: 2}},
	}
	if err := mergeGroup(db, g, arr.Show{TvdbID: 990001}); err != nil {
		t.Fatal(err)
	}

	var n int
	scanOne(&n, `SELECT COUNT(*) FROM media_items WHERE id = $1`, drop)
	if n != 0 {
		t.Error("the merged title is still there")
	}
	var leftover sql.NullString
	scanOne(&leftover, `SELECT title_override FROM download_requests WHERE requested_by = $1 AND media_item_id IS NULL`, u1)
	if leftover.String != "animemerge-test Season 2" {
		t.Errorf("request left behind = %v", leftover)
	}
	scanOne(&n, `SELECT COUNT(*) FROM download_requests WHERE requested_by = $1 AND media_item_id = $2`, u2, keep)
	if n != 1 {
		t.Error("u2's request not moved")
	}
	scanOne(&n, `SELECT COUNT(*) FROM download_jobs WHERE media_item_id = $1`, keep)
	if n != 1 {
		t.Error("job not moved")
	}
	var link string
	scanOne(&link, `SELECT link FROM notifications WHERE user_id = $1`, u2)
	if link != "/anime/"+keep {
		t.Errorf("notification link = %q, want the kept title's", link)
	}
}
