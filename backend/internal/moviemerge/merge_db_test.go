package moviemerge

import (
	"database/sql"
	"os"
	"testing"

	_ "github.com/lib/pq"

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

func TestMergeOnPostgres(t *testing.T) {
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

	// a scratch database: what an earlier run left goes first
	mustExec(`DELETE FROM download_jobs WHERE media_item_id IN (SELECT id FROM media_items WHERE type = 'movie')`)
	mustExec(`DELETE FROM download_requests WHERE requested_by IN (SELECT id FROM users WHERE username IN ('mm1', 'mm2'))`)
	mustExec(`DELETE FROM media_items WHERE type = 'movie'`)
	mustExec(`DELETE FROM users WHERE username IN ('mm1', 'mm2')`)

	u1 := must(`INSERT INTO users (username, email, password_hash) VALUES ('mm1', 'mm1@x', 'x') RETURNING id`)
	u2 := must(`INSERT INTO users (username, email, password_hash) VALUES ('mm2', 'mm2@x', 'x') RETURNING id`)

	// saved from AniList long ago, followed by both users
	old := must(`INSERT INTO media_items (type, title, release_date, external_id, external_source, description, is_anime)
		VALUES ('movie', 'Kimi no Na wa.', '2016-08-26', '21519', 'anilist', 'from anilist', true) RETURNING id`)
	// Radarr's, with the file
	keep := must(`INSERT INTO media_items (type, title, release_date, tmdb_id) VALUES ('movie', 'Your Name.', '2016-08-26', 372058) RETURNING id`)
	mustExec(`INSERT INTO radarr_items (media_item_id, radarr_movie_id) VALUES ($1, 77)`, keep)
	mustExec(`INSERT INTO movie_metadata (media_item_id, file_path) VALUES ($1, '/m/your-name.mkv')`, keep)
	mustExec(`INSERT INTO movie_metadata (media_item_id, runtime_mins, director) VALUES ($1, 106, 'Makoto Shinkai')`, old)

	// u1 finished the old one and rated it; planned the kept one
	mustExec(`INSERT INTO user_media_status (user_id, media_item_id, status, rating) VALUES ($1, $2, 'completed', 9)`, u1, old)
	mustExec(`INSERT INTO user_media_status (user_id, media_item_id, status) VALUES ($1, $2, 'planned')`, u1, keep)
	// u2 only had the old one, half watched
	mustExec(`INSERT INTO user_media_status (user_id, media_item_id, status) VALUES ($1, $2, 'current')`, u2, old)
	mustExec(`INSERT INTO user_movie_progress (user_id, media_item_id, position_secs, duration_secs) VALUES ($1, $2, 3000, 6360)`, u2, old)
	mustExec(`INSERT INTO watch_time (user_id, media_item_id, day, seconds) VALUES ($1, $2, '2026-12-01', 100)`, u1, old)
	mustExec(`INSERT INTO watch_time (user_id, media_item_id, day, seconds) VALUES ($1, $2, '2026-12-01', 50)`, u1, keep)
	mustExec(`INSERT INTO user_wishlist (user_id, media_item_id) VALUES ($1, $2)`, u2, old)

	// both in one collection, the old one alone in another
	c1 := must(`INSERT INTO collections (owner_id, kind, name) VALUES ($1, 'collection', 'Shinkai') RETURNING id`, u1)
	c2 := must(`INSERT INTO collections (owner_id, kind, name) VALUES ($1, 'collection', 'Favourites') RETURNING id`, u1)
	mustExec(`INSERT INTO collection_items (collection_id, media_item_id, position) VALUES ($1, $2, 1), ($1, $3, 2)`, c1, old, keep)
	mustExec(`INSERT INTO collection_items (collection_id, media_item_id, position) VALUES ($1, $2, 1)`, c2, old)

	// u1 requested both (one stays behind, named), u2 the old one with a job
	mustExec(`INSERT INTO download_requests (requested_by, media_item_id, status) VALUES ($1, $2, 'complete'), ($1, $3, 'complete')`, u1, old, keep)
	r2 := must(`INSERT INTO download_requests (requested_by, media_item_id, status) VALUES ($1, $2, 'complete') RETURNING id`, u2, old)
	mustExec(`INSERT INTO download_jobs (request_id, media_item_id, destination_path, source_url) VALUES ($1, $2, '/d', 'radarr')`, r2, old)
	mustExec(`INSERT INTO notifications (user_id, kind, title, link, dedupe_key) VALUES ($1, 'title_ready', 'ready', $2, $3)`,
		u2, "/movies/"+old, "title:"+old)

	groups, err := Find(db, map[int]int{21519: 372058})
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Keep.ID != keep || groups[0].Drop[0].ID != old || groups[0].Problem != "" {
		t.Fatalf("Find = %+v", groups)
	}

	g, err := Merge(db, []string{old, keep})
	if err != nil {
		t.Fatal(err)
	}
	if g.Keep.ID != keep {
		t.Fatalf("kept %s, want %s", g.Keep.ID, keep)
	}

	var n int
	scanOne := func(dest any, query string, args ...any) {
		t.Helper()
		if err := db.QueryRow(query, args...).Scan(dest); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
	}
	scanOne(&n, `SELECT COUNT(*) FROM media_items WHERE id = $1`, old)
	if n != 0 {
		t.Error("the merged title is still there")
	}
	var status string
	var rating sql.NullInt64
	if err := db.QueryRow(`SELECT status, rating FROM user_media_status WHERE user_id = $1 AND media_item_id = $2`, u1, keep).
		Scan(&status, &rating); err != nil {
		t.Fatal(err)
	}
	if status != "completed" || rating.Int64 != 9 {
		t.Errorf("u1 = %s/%v, want completed/9", status, rating)
	}
	scanOne(&status, `SELECT status FROM user_media_status WHERE user_id = $1 AND media_item_id = $2`, u2, keep)
	if status != "current" {
		t.Errorf("u2 = %s, want current", status)
	}
	var pos float64
	scanOne(&pos, `SELECT position_secs FROM user_movie_progress WHERE user_id = $1 AND media_item_id = $2`, u2, keep)
	if pos != 3000 {
		t.Errorf("u2 position = %v", pos)
	}
	var secs float64
	scanOne(&secs, `SELECT seconds FROM watch_time WHERE user_id = $1 AND media_item_id = $2`, u1, keep)
	if secs != 150 {
		t.Errorf("watch time = %v, want 150", secs)
	}
	scanOne(&n, `SELECT COUNT(*) FROM user_wishlist WHERE user_id = $1 AND media_item_id = $2`, u2, keep)
	if n != 1 {
		t.Error("wishlist not moved")
	}
	scanOne(&n, `SELECT COUNT(*) FROM collection_items WHERE media_item_id = $1`, keep)
	if n != 2 {
		t.Errorf("kept title is in %d collections, want 2", n)
	}
	scanOne(&n, `SELECT COUNT(*) FROM download_jobs WHERE media_item_id = $1`, keep)
	if n != 1 {
		t.Error("job not moved")
	}
	var leftover sql.NullString
	scanOne(&leftover, `SELECT title_override FROM download_requests WHERE requested_by = $1 AND media_item_id IS NULL`, u1)
	if leftover.String != "Kimi no Na wa." {
		t.Errorf("request left behind = %v", leftover)
	}
	var link string
	scanOne(&link, `SELECT link FROM notifications WHERE user_id = $1`, u2)
	if link != "/movies/"+keep {
		t.Errorf("notification link = %q, want the kept title's", link)
	}
	var file, director, extID, desc string
	var anime bool
	if err := db.QueryRow(
		`SELECT mm.file_path, mm.director, mi.external_id, mi.description, mi.is_anime
		FROM media_items mi JOIN movie_metadata mm ON mm.media_item_id = mi.id WHERE mi.id = $1`, keep,
	).Scan(&file, &director, &extID, &desc, &anime); err != nil {
		t.Fatal(err)
	}
	if file != "/m/your-name.mkv" || director != "Makoto Shinkai" || extID != "21519" || desc != "from anilist" || !anime {
		t.Errorf("kept title = %q %q %q %q %v", file, director, extID, desc, anime)
	}

	// two Radarr movies are two films
	a := must(`INSERT INTO media_items (type, title, release_date) VALUES ('movie', 'Dune', '2021-01-01') RETURNING id`)
	b := must(`INSERT INTO media_items (type, title, release_date) VALUES ('movie', 'Dune', '2021-06-01') RETURNING id`)
	mustExec(`INSERT INTO radarr_items (media_item_id, radarr_movie_id) VALUES ($1, 1), ($2, 2)`, a, b)
	if _, err := Merge(db, []string{a, b}); err == nil {
		t.Error("merged two Radarr movies")
	}
}
