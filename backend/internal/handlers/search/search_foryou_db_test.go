package search

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	_ "github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/tmdb"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/auth"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/database"
)

/*
Runs For you against a real Postgres when MEDIAHUB_TEST_DB is a connection string to a scratch
database (it is migrated and written to). TMDB is a stand-in. Skipped otherwise
*/
func TestForYouOnPostgres(t *testing.T) {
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

	exec(`DELETE FROM media_items WHERE title LIKE 'foryou-test %'`)
	exec(`DELETE FROM users WHERE username IN ('foryou1', 'foryou2')`)
	user := must(`INSERT INTO users (username, email, password_hash) VALUES ('foryou1', 'foryou1@x', 'x') RETURNING id`)
	fresh := must(`INSERT INTO users (username, email, password_hash) VALUES ('foryou2', 'foryou2@x', 'x') RETURNING id`)

	show := func(title string, genres ...string) string {
		id := must(`INSERT INTO media_items (type, title) VALUES ('tv', $1) RETURNING id`, title)
		exec(`INSERT INTO anime_metadata (media_item_id, genres) VALUES ($1, $2)`, id, "{"+join(genres)+"}")
		return id
	}
	onServer := func(id string) {
		exec(`INSERT INTO sonarr_items (media_item_id, sonarr_series_id) VALUES ($1, 1)`, id)
	}

	// loved a crime drama for ten hours, hated a reality show
	loved := show("foryou-test Loved", "Drama", "Crime")
	onServer(loved)
	exec(`INSERT INTO watch_time (user_id, media_item_id, day, seconds) VALUES ($1, $2, CURRENT_DATE, 36000)`, user, loved)
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status, rating) VALUES ($1, $2, 'completed', 9)`, user, loved)
	hated := show("foryou-test Hated", "Reality")
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status, rating) VALUES ($1, $2, 'dropped', 2)`, user, hated)

	// on the server: one to recommend, one already planned, one wishlisted, one only in hated genres
	unseen := show("foryou-test Unseen", "Crime", "Drama")
	onServer(unseen)
	planned := show("foryou-test Planned", "Drama")
	onServer(planned)
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status) VALUES ($1, $2, 'planned')`, user, planned)
	wished := show("foryou-test Wished", "Drama")
	onServer(wished)
	exec(`INSERT INTO user_wishlist (user_id, media_item_id) VALUES ($1, $2)`, user, wished)
	reality := show("foryou-test More Reality", "Reality")
	onServer(reality)

	h := NewHandler(db)
	h.tmdb = fakeTmdb{configured: true, lists: map[string][]tmdb.Item{"tv/discover": {
		{ID: 100, Name: "foryou-test New", OriginalLanguage: "en", GenreIDs: []int{18, 80}},
		// the library title again, found by name
		{ID: 101, Name: "foryou-test Unseen", OriginalLanguage: "en", GenreIDs: []int{18, 80}},
		// anime belongs on the Anime tab
		{ID: 102, Name: "foryou-test Anime", OriginalLanguage: "ja", GenreIDs: []int{16, 18}},
		{ID: 103, Name: "foryou-test Reality", OriginalLanguage: "en", GenreIDs: []int{10764}},
	}}}

	ask := func(userID string) []Recommendation {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, "/api/recommendations?type=tv", nil)
		req = req.WithContext(context.WithValue(req.Context(), auth.UserContextKey, &auth.UserContext{UserID: userID}))
		rec := httptest.NewRecorder()
		h.ForYou(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
		}
		var out []Recommendation
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatal(err)
		}
		return out
	}

	got := ask(user)
	titles := []string{}
	for _, r := range got {
		titles = append(titles, r.Title)
	}
	if len(got) != 2 || got[0].Title != "foryou-test Unseen" || got[1].Title != "foryou-test New" {
		t.Fatalf("recommended %v, want the unseen library show then the new one", titles)
	}
	if got[0].ID != unseen || got[1].ID != "" || got[1].ExternalID != "tv:100" {
		t.Errorf("library and source ids = %+v", got)
	}
	if got[0].Reason != "Because you liked foryou-test Loved" {
		t.Errorf("reason = %q", got[0].Reason)
	}

	if len(ask(fresh)) != 0 {
		t.Error("a user with no taste yet should get nothing")
	}
}

func join(parts []string) string {
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += ","
		}
		out += `"` + p + `"`
	}
	return out
}
