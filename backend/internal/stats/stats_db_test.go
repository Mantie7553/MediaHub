package stats

import (
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/database"
)

/*
Runs the stats queries against a real Postgres when MEDIAHUB_TEST_DB is a connection string to a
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

func TestStatsOnPostgres(t *testing.T) {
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

	// other packages' tests share the scratch database, so only this test's rows are cleared
	exec(`DELETE FROM media_items WHERE title LIKE 'stats-test %'`)
	exec(`DELETE FROM albums WHERE title LIKE 'stats-test %'`)
	exec(`DELETE FROM users WHERE username IN ('stats1', 'stats2')`)

	u1 := must(`INSERT INTO users (username, email, password_hash) VALUES ('stats1', 'stats1@x', 'x') RETURNING id`)
	u2 := must(`INSERT INTO users (username, email, password_hash) VALUES ('stats2', 'stats2@x', 'x') RETURNING id`)

	// a show with two episodes, both watched by user 1, an hour of it this month
	show := must(`INSERT INTO media_items (type, title) VALUES ('anime', 'stats-test Show') RETURNING id`)
	exec(`INSERT INTO anime_metadata (media_item_id, studio, genres) VALUES ($1, 'Bones', ARRAY['Action', 'Drama', 'Sci-Fi', 'Anime', 'action'])`, show)
	ep1 := must(`INSERT INTO episodes (media_item_id, season_number, episode_number) VALUES ($1, 1, 1) RETURNING id`, show)
	ep2 := must(`INSERT INTO episodes (media_item_id, season_number, episode_number) VALUES ($1, 1, 2) RETURNING id`, show)
	exec(`INSERT INTO user_anime_progress (user_id, episode_id, watched, watched_at) VALUES ($1, $2, true, NOW()), ($1, $3, true, NOW())`, u1, ep1, ep2)
	exec(`INSERT INTO watch_time (user_id, media_item_id, day, seconds) VALUES ($1, $2, CURRENT_DATE, 3600)`, u1, show)
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status, rating) VALUES ($1, $2, 'completed', 9)`, u1, show)

	// an anime film, watched long ago, which belongs with anime only for users who say so
	film := must(`INSERT INTO media_items (type, title, is_anime) VALUES ('movie', 'stats-test Film', true) RETURNING id`)
	exec(`INSERT INTO movie_metadata (media_item_id, director, genres) VALUES ($1, 'Shinkai', ARRAY['action', 'Science Fiction'])`, film)
	exec(`INSERT INTO user_movie_progress (user_id, media_item_id, position_secs, duration_secs, updated_at) VALUES ($1, $2, 600, 6000, '2020-05-01')`, u1, film)
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status, rating, updated_at) VALUES ($1, $2, 'current', 7, '2020-05-01')`, u1, film)

	// a manga with one of three chapters read
	manga := must(`INSERT INTO media_items (type, title) VALUES ('manga', 'stats-test Manga') RETURNING id`)
	exec(`INSERT INTO manga_metadata (media_item_id, genres) VALUES ($1, ARRAY['Romance'])`, manga)
	ch1 := must(`INSERT INTO manga_chapters (media_item_id, chapter_number, page_count) VALUES ($1, 1, 20) RETURNING id`, manga)
	must(`INSERT INTO manga_chapters (media_item_id, chapter_number, page_count) VALUES ($1, 2, 20) RETURNING id`, manga)
	must(`INSERT INTO manga_chapters (media_item_id, chapter_number, page_count) VALUES ($1, 3, 20) RETURNING id`, manga)
	exec(`INSERT INTO manga_progress (user_id, chapter_id, media_item_id, last_page_read, completed, updated_at) VALUES ($1, $2, $3, 19, true, NOW())`, u1, ch1, manga)
	exec(`INSERT INTO reading_time (user_id, media_item_id, day, seconds) VALUES ($1, $2, CURRENT_DATE, 900)`, u1, manga)
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status) VALUES ($1, $2, 'current')`, u1, manga)

	// a track played three times, on a rated album
	album := must(`INSERT INTO albums (title, artist) VALUES ('stats-test Album', 'Artist A') RETURNING id`)
	track := must(`INSERT INTO media_items (type, title) VALUES ('music_track', 'stats-test Track') RETURNING id`)
	exec(`INSERT INTO music_metadata (media_item_id, artist, album_id, duration_secs, genres) VALUES ($1, 'Artist A', $2, 200, ARRAY['Pop'])`, track, album)
	exec(`INSERT INTO music_plays (user_id, media_item_id) VALUES ($1, $2), ($1, $2), ($1, $2)`, u1, track)
	exec(`INSERT INTO listen_time (user_id, media_item_id, day, seconds) VALUES ($1, $2, CURRENT_DATE, 500)`, u1, track)
	exec(`INSERT INTO user_media_status (user_id, album_id, status, rating) VALUES ($1, $2, 'completed', 8)`, u1, album)

	// user 2 watched the show too, and must never show up in user 1's numbers
	exec(`INSERT INTO watch_time (user_id, media_item_id, day, seconds) VALUES ($1, $2, CURRENT_DATE, 99999)`, u2, show)
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status, rating) VALUES ($1, $2, 'dropped', 2)`, u2, show)

	now := time.Now()
	build := func(kind string, r Range, animeMoviesAsMovies bool) Report {
		t.Helper()
		kinds, err := KindsFor(kind, nil)
		if err != nil {
			t.Fatal(err)
		}
		s := Scope{UserID: u1, Kinds: kinds, Since: r.Since(now), AnimeMoviesAsMovies: animeMoviesAsMovies}
		rep, err := Build(db, s, kind, r, now, "America/New_York")
		if err != nil {
			t.Fatalf("Build(%s, %s): %v", kind, r, err)
		}
		return rep
	}

	all := build(All, AllTime, true)
	if all.Totals.WatchSecs != 3600 || all.Totals.ListenSecs != 500 || all.Totals.ReadSecs != 900 {
		t.Errorf("time = %v/%v/%v, want 3600/500/900 (and none of user 2's)", all.Totals.WatchSecs, all.Totals.ListenSecs, all.Totals.ReadSecs)
	}
	if all.Totals.Episodes != 2 || all.Totals.Chapters != 1 || all.Totals.Pages != 20 || all.Totals.Plays != 3 {
		t.Errorf("parts = %+v, want 2 episodes, 1 chapter of 20 pages, 3 plays", all.Totals)
	}
	if all.Totals.Titles != 3 || all.Totals.Tracks != 1 {
		t.Errorf("titles = %d, tracks = %d, want 3 and 1", all.Totals.Titles, all.Totals.Tracks)
	}
	if len(all.TopTitles) == 0 || all.TopTitles[0].ID != show {
		t.Errorf("top title should be the show, the most time spent, got %+v", all.TopTitles)
	}
	if all.Ratings.Count != 3 || all.Ratings.Counts[8] != 1 || all.Ratings.Counts[7] != 1 || all.Ratings.Counts[6] != 1 {
		t.Errorf("ratings = %+v, want one each of 9, 8 (the album) and 7, none of user 2's", all.Ratings)
	}
	if all.Statuses["dropped"] != 0 || all.Statuses["current"] != 2 {
		t.Errorf("statuses = %v", all.Statuses)
	}
	// genres differing only in case are one: the show's Action and the film's action
	var action *GenreStat
	for i := range all.Genres {
		if all.Genres[i].Genre == "Action" || all.Genres[i].Genre == "action" {
			action = &all.Genres[i]
		}
	}
	if action == nil || action.Titles != 2 || action.Completed != 1 || action.AvgRating == nil || *action.AvgRating != 8 {
		t.Errorf("action genre = %+v, want 2 titles, 1 completed, average 8", action)
	}
	// the sources' names for the same genre are one, and "Anime" says the type, not a genre
	byName := map[string]GenreStat{}
	for _, g := range all.Genres {
		byName[strings.ToLower(g.Genre)] = g
	}
	if g := byName["sci-fi"]; g.Titles != 2 || g.Genre != "Sci-Fi" {
		t.Errorf("Sci-Fi = %+v, want the show's Sci-Fi and the film's Science Fiction as one", g)
	}
	if _, ok := byName["science fiction"]; ok {
		t.Error("Science Fiction should count as Sci-Fi")
	}
	if _, ok := byName["anime"]; ok {
		t.Error("Anime isn't a genre")
	}
	// the show has Action twice, in two cases: it's still one title with one hour
	if g := byName["action"]; g.Secs != 3600 {
		t.Errorf("action time = %v, want the show's hour counted once", g.Secs)
	}
	if len(all.People) != 0 {
		t.Error("people aren't grouped across types")
	}
	if len(all.TopTracks) != 1 || all.TopTracks[0].Plays != 3 || len(all.TopAlbums) != 1 || all.TopAlbums[0].Plays != 3 {
		t.Errorf("music = %+v %+v", all.TopTracks, all.TopAlbums)
	}
	if hours := sum(all.ListeningHours); hours != 3 {
		t.Errorf("listening hours add up to %d plays, want 3", hours)
	}

	// the last 30 days leave out the film from 2020, and chart a point for each day
	recent := build(All, Last30, true)
	for _, title := range recent.TopTitles {
		if title.ID == film {
			t.Error("the film was last watched in 2020, not in the last 30 days")
		}
	}
	// 31 when the database's day is already tomorrow here: today's rows go on a day of their own
	if n := len(recent.Activity.Points); n != 30 && n != 31 {
		t.Errorf("30 days should chart 30 points, got %d", n)
	}

	// with anime films kept off Movies, the film is anime
	anime := build("anime", AllTime, false)
	found := false
	for _, title := range anime.TopTitles {
		found = found || title.ID == film
	}
	if !found {
		t.Error("the anime film should count as anime for a user who keeps it off Movies")
	}
	if len(anime.People) == 0 || anime.People[0].Name != "Bones" {
		t.Errorf("anime people = %+v, want the show's studio first", anime.People)
	}
	if movies := build("movie", AllTime, false); len(movies.TopTitles) != 0 {
		t.Errorf("movies should be empty when the only film is anime, got %+v", movies.TopTitles)
	}

	// in progress: a third of the manga, a tenth of the film
	for _, p := range build(All, AllTime, true).InProgress {
		switch p.ID {
		case manga:
			if p.Done != 1 || p.Total != 3 {
				t.Errorf("manga progress = %d/%d, want 1/3", p.Done, p.Total)
			}
		case film:
			if p.Fraction != 0.1 {
				t.Errorf("film progress = %v, want 0.1", p.Fraction)
			}
		}
	}

	// finishing a chapter is dated once: saving it again keeps the time, unreading clears it
	var first, again time.Time
	db.QueryRow(`SELECT completed_at FROM manga_progress WHERE user_id = $1 AND chapter_id = $2`, u1, ch1).Scan(&first)
	exec(`UPDATE manga_progress SET last_page_read = 19, completed = true, updated_at = NOW() + INTERVAL '1 hour' WHERE user_id = $1 AND chapter_id = $2`, u1, ch1)
	db.QueryRow(`SELECT completed_at FROM manga_progress WHERE user_id = $1 AND chapter_id = $2`, u1, ch1).Scan(&again)
	if first.IsZero() || !first.Equal(again) {
		t.Errorf("completed_at moved from %v to %v on a later save", first, again)
	}
	exec(`UPDATE manga_progress SET completed = false WHERE user_id = $1 AND chapter_id = $2`, u1, ch1)
	var cleared sql.NullTime
	db.QueryRow(`SELECT completed_at FROM manga_progress WHERE user_id = $1 AND chapter_id = $2`, u1, ch1).Scan(&cleared)
	if cleared.Valid {
		t.Error("marking a chapter unread should clear when it was finished")
	}

	exec(`DELETE FROM media_items WHERE title LIKE 'stats-test %'`)
	exec(`DELETE FROM albums WHERE title LIKE 'stats-test %'`)
	exec(`DELETE FROM users WHERE username IN ('stats1', 'stats2')`)
}

func sum(xs []int) int {
	total := 0
	for _, x := range xs {
		total += x
	}
	return total
}
