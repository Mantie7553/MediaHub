package tracking

import (
	"errors"
	"fmt"
	"testing"
)

// a reread goes through every chapter again before it counts, and keeps the title completed
func TestRunCountsOnceEveryPartIsFinishedAgain(t *testing.T) {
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
	type entry struct {
		status  string
		repeats int
		running bool
	}
	entryOf := func(userID, mediaItemID string) entry {
		t.Helper()
		var e entry
		if err := db.QueryRow(`SELECT status, repeat_count, run_started_at IS NOT NULL FROM user_media_status
			WHERE user_id = $1 AND media_item_id = $2`, userID, mediaItemID).Scan(&e.status, &e.repeats, &e.running); err != nil {
			t.Fatalf("entry of %s: %v", mediaItemID, err)
		}
		return e
	}

	exec(`DELETE FROM media_items WHERE title LIKE 'runs-test %'`)
	exec(`DELETE FROM users WHERE username = 'runs1'`)
	t.Cleanup(func() {
		db.Exec(`DELETE FROM media_items WHERE title LIKE 'runs-test %'`)
		db.Exec(`DELETE FROM users WHERE username = 'runs1'`)
	})
	user := must(`INSERT INTO users (username, email, password_hash) VALUES ('runs1', 'runs1@x', 'x') RETURNING id`)

	manga := must(`INSERT INTO media_items (type, title) VALUES ('manga', 'runs-test Manga') RETURNING id`)
	exec(`INSERT INTO manga_metadata (media_item_id, status) VALUES ($1, 'completed')`, manga)
	var chapters []string
	for n := 1; n <= 2; n++ {
		ch := must(`INSERT INTO manga_chapters (media_item_id, chapter_number, file_path, page_count)
			VALUES ($1, $2, $3, 10) RETURNING id`, manga, n, fmt.Sprintf("/x/%d.cbz", n))
		// read a day ago
		exec(`INSERT INTO manga_progress (user_id, chapter_id, media_item_id, last_page_read, completed, last_done_at, updated_at)
			VALUES ($1, $2, $3, 9, true, NOW() - interval '1 day', NOW() - interval '1 day')`, user, ch, manga)
		chapters = append(chapters, ch)
	}
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status) VALUES ($1, $2, 'completed')`, user, manga)

	if _, err := StartRun(db, user, manga); err != nil {
		t.Fatal(err)
	}
	if done, err := FinishRunIfDone(db, user, manga); err != nil || done {
		t.Fatalf("a run just started ended: %v %v", done, err)
	}

	// paging through a chapter again (not finishing it) keeps it read and doesn't count it
	exec(`UPDATE manga_progress SET last_page_read = 2, completed = completed OR false, updated_at = NOW()
		WHERE chapter_id = $1 AND user_id = $2`, chapters[0], user)
	var stillRead bool
	if err := db.QueryRow(`SELECT completed FROM manga_progress WHERE chapter_id = $1 AND user_id = $2`,
		chapters[0], user).Scan(&stillRead); err != nil || !stillRead {
		t.Fatalf("rereading a chapter marked it unread: %v %v", stillRead, err)
	}

	// finishing the first chapter again: still one to go
	exec(`UPDATE manga_progress SET last_done_at = NOW() WHERE chapter_id = $1 AND user_id = $2`, chapters[0], user)
	if err := SyncStatus(db, user, manga); err != nil {
		t.Fatal(err)
	}
	if e := entryOf(user, manga); e != (entry{"completed", 0, true}) {
		t.Fatalf("one of two chapters read again: %+v", e)
	}

	// the second: the reread counts, and the title stays completed
	exec(`UPDATE manga_progress SET last_done_at = NOW() WHERE chapter_id = $1 AND user_id = $2`, chapters[1], user)
	if err := SyncStatus(db, user, manga); err != nil {
		t.Fatal(err)
	}
	if e := entryOf(user, manga); e != (entry{"completed", 1, false}) {
		t.Fatalf("every chapter read again: %+v", e)
	}
	var logged int
	if err := db.QueryRow(`SELECT COUNT(*) FROM title_repeats WHERE user_id = $1 AND media_item_id = $2`,
		user, manga).Scan(&logged); err != nil || logged != 1 {
		t.Fatalf("finished rereads logged: %d %v", logged, err)
	}

	// marking a chapter unread clears when it was finished; marking it read again sets it
	exec(`UPDATE manga_progress SET completed = false WHERE chapter_id = $1 AND user_id = $2`, chapters[0], user)
	var cleared bool
	if err := db.QueryRow(`SELECT last_done_at IS NULL FROM manga_progress WHERE chapter_id = $1 AND user_id = $2`,
		chapters[0], user).Scan(&cleared); err != nil || !cleared {
		t.Fatalf("an unread chapter kept when it was finished: %v %v", cleared, err)
	}
	exec(`UPDATE manga_progress SET completed = true WHERE chapter_id = $1 AND user_id = $2`, chapters[0], user)
	var set bool
	if err := db.QueryRow(`SELECT last_done_at IS NOT NULL FROM manga_progress WHERE chapter_id = $1 AND user_id = $2`,
		chapters[0], user).Scan(&set); err != nil || !set {
		t.Fatalf("a chapter read again has no finish time: %v %v", set, err)
	}

	// only a completed title can be gone through again
	novel := must(`INSERT INTO media_items (type, title) VALUES ('light_novel', 'runs-test Novel') RETURNING id`)
	exec(`INSERT INTO user_media_status (user_id, media_item_id, status) VALUES ($1, $2, 'current')`, user, novel)
	if _, err := StartRun(db, user, novel); !errors.Is(err, ErrNotCompleted) {
		t.Fatalf("starting a run on a title being read: %v", err)
	}
	if _, err := StartRun(db, user, must(`INSERT INTO media_items (type, title) VALUES ('movie', 'runs-test Movie') RETURNING id`)); !errors.Is(err, ErrNotCompleted) {
		t.Fatalf("starting a run on a title not on the list: %v", err)
	}
}

func TestInCredits(t *testing.T) {
	tests := []struct {
		pos, dur float64
		want     bool
	}{
		{0, 0, false},
		{100, 0, false},
		{100, 1400, false},
		{1290, 1400, true},
		{1400, 1400, true},
		{0, 1400, false},
	}
	for _, tt := range tests {
		if got := InCredits(tt.pos, tt.dur); got != tt.want {
			t.Errorf("InCredits(%v, %v) = %v, want %v", tt.pos, tt.dur, got, tt.want)
		}
	}
}
