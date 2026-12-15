package metafill

import (
	"database/sql"
	"encoding/json"
	"os"
	"slices"
	"strings"
	gosync "sync"
	"testing"

	"github.com/lib/pq"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/anilist"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/mangadex"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/tmdb"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/database"
)

/*
Runs the fill against a real Postgres when MEDIAHUB_TEST_DB is a connection string to a scratch
database (it is migrated and written to), e.g.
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

type fakeTMDB struct{}

func (fakeTMDB) Details(kind string, id int) (tmdb.Details, error) {
	var d tmdb.Details
	body := `{"runtime":101,"genres":[{"name":"Science Fiction"}],"networks":[{"name":"HBO"}],
		"credits":{"crew":[{"job":"Writer","name":"W"},{"job":"Director","name":"D. Irector"}]}}`
	err := json.Unmarshal([]byte(body), &d)
	return d, err
}

type fakeAniList struct{}

func (fakeAniList) GetByID(id int) (*anilist.Media, error) {
	return &anilist.Media{ID: id, Genres: []string{"Fantasy"}, Studios: []string{"Studio A"},
		Staff: []anilist.StaffCredit{{Name: "Writer " + strings.Repeat("I", id%3+1), Role: "Story"}}}, nil
}

type fakeMangaDex struct{}

func (fakeMangaDex) GetByID(id string) (*mangadex.Manga, error) {
	var m mangadex.Manga
	// no author on MangaDex, but linked to AniList 7
	err := json.Unmarshal([]byte(`{"id":"`+id+`","attributes":{"links":{"al":"7"},
		"tags":[{"attributes":{"group":"genre","name":{"en":"Action"}}}]}}`), &m)
	return &m, err
}

type fakeMusicBrainz struct {
	mu    gosync.Mutex
	calls []string
}

func (f *fakeMusicBrainz) ArtistGenres(artist string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "artist:"+artist)
	if artist == "metafill-test Luma" {
		return []string{"Synthpop"}, nil
	}
	return nil, nil
}

func (f *fakeMusicBrainz) AlbumGenres(artist, album string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, "album:"+artist+"/"+album)
	return nil, nil
}

func (f *fakeMusicBrainz) callsFor(prefix string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, c := range f.calls {
		if strings.Contains(c, prefix) {
			n++
		}
	}
	return n
}

func TestFillOnPostgres(t *testing.T) {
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
	clean := func() {
		exec(`DELETE FROM media_items WHERE title LIKE 'metafill-test %'`)
		exec(`DELETE FROM albums WHERE title LIKE 'metafill-test %'`)
		exec(`DELETE FROM musicbrainz_lookups WHERE key_lower LIKE 'metafill-test %'`)
	}
	clean()
	t.Cleanup(clean)

	// a movie with its director locked empty by an admin, and one asked about yesterday
	movie := must(`INSERT INTO media_items (type, title, tmdb_id, locked_fields) VALUES ('movie', 'metafill-test Movie', 990001, '{director}') RETURNING id`)
	exec(`INSERT INTO movie_metadata (media_item_id, genres) VALUES ($1, '{Drama}')`, movie)
	recent := must(`INSERT INTO media_items (type, title, tmdb_id, metadata_filled_at) VALUES ('movie', 'metafill-test Recent', 990002, NOW() - INTERVAL '1 day') RETURNING id`)
	// a show with no network, a light novel and a manga with no author
	show := must(`INSERT INTO media_items (type, title, tmdb_id) VALUES ('tv', 'metafill-test Show', 990003) RETURNING id`)
	novel := must(`INSERT INTO media_items (type, title, external_id, external_source) VALUES ('light_novel', 'metafill-test Novel', '5', 'anilist') RETURNING id`)
	exec(`INSERT INTO light_novel_metadata (media_item_id, genres) VALUES ($1, '{Romance}')`, novel)
	manga := must(`INSERT INTO media_items (type, title, external_id, external_source) VALUES ('manga', 'metafill-test Manga', 'md-1', 'mangadex') RETURNING id`)
	// two tracks on one album with no genres, one with its own
	album := must(`INSERT INTO albums (title, artist) VALUES ('metafill-test Album', 'metafill-test Luma') RETURNING id`)
	var tracks []string
	for i, genres := range []string{"{}", "{}", "{House}"} {
		id := must(`INSERT INTO media_items (type, title) VALUES ('music_track', $1) RETURNING id`, "metafill-test Track "+string(rune('A'+i)))
		exec(`INSERT INTO music_metadata (media_item_id, artist, album_id, genres, duration_secs) VALUES ($1, 'metafill-test Luma', $2, $3, 200)`, id, album, genres)
		tracks = append(tracks, id)
	}

	mb := &fakeMusicBrainz{}
	f := New(db, Sources{TMDB: fakeTMDB{}, AniList: fakeAniList{}, MangaDex: fakeMangaDex{}, MusicBrainz: mb})
	f.pauses = pauses{}
	// other packages' tests share the database
	f.only = "mi.title LIKE 'metafill-test %'"
	if _, ran, err := f.Run(); !ran || err != nil {
		t.Fatalf("Run: ran %v, %v", ran, err)
	}

	var director sql.NullString
	var runtime sql.NullInt64
	var genres []string
	db.QueryRow(`SELECT director, runtime_mins, genres FROM movie_metadata WHERE media_item_id = $1`, movie).Scan(&director, &runtime, pq.Array(&genres))
	if director.Valid {
		t.Errorf("a locked director should stay empty, got %q", director.String)
	}
	if runtime.Int64 != 101 || !slices.Equal(genres, []string{"Drama"}) {
		t.Errorf("movie = %v min, %v; want the runtime filled and its own genres kept", runtime.Int64, genres)
	}
	var n int
	db.QueryRow(`SELECT COUNT(*) FROM movie_metadata WHERE media_item_id = $1`, recent).Scan(&n)
	if n != 0 {
		t.Error("a movie asked about yesterday should wait")
	}

	var studio sql.NullString
	db.QueryRow(`SELECT studio FROM anime_metadata WHERE media_item_id = $1`, show).Scan(&studio)
	if studio.String != "HBO" {
		t.Errorf("show network = %q, want HBO", studio.String)
	}
	var author sql.NullString
	db.QueryRow(`SELECT author, genres FROM light_novel_metadata WHERE media_item_id = $1`, novel).Scan(&author, pq.Array(&genres))
	if author.String != "Writer III" || !slices.Equal(genres, []string{"Romance"}) {
		t.Errorf("novel = %q, %v; want AniList's author and its own genres", author.String, genres)
	}
	db.QueryRow(`SELECT author, genres FROM manga_metadata WHERE media_item_id = $1`, manga).Scan(&author, pq.Array(&genres))
	if author.String != "Writer II" || !slices.Equal(genres, []string{"Action"}) {
		t.Errorf("manga = %q, %v; want the author from the AniList entry MangaDex links to, and MangaDex's genres", author.String, genres)
	}

	for i, want := range [][]string{{"Synthpop"}, {"Synthpop"}, {"House"}} {
		db.QueryRow(`SELECT genres FROM music_metadata WHERE media_item_id = $1`, tracks[i]).Scan(pq.Array(&genres))
		if !slices.Equal(genres, want) {
			t.Errorf("track %d genres = %v, want %v", i, genres, want)
		}
	}
	if calls := mb.callsFor("metafill-test Luma"); calls != 2 {
		t.Errorf("one album and one artist lookup for the two tracks, got %d", calls)
	}

	// a second run asks nobody again: the titles were just asked about, the lookups are remembered
	exec(`UPDATE music_metadata SET genres = '{}' WHERE media_item_id = $1`, tracks[0])
	if _, _, err := f.Run(); err != nil {
		t.Fatal(err)
	}
	db.QueryRow(`SELECT genres FROM music_metadata WHERE media_item_id = $1`, tracks[0]).Scan(pq.Array(&genres))
	if !slices.Equal(genres, []string{"Synthpop"}) {
		t.Errorf("a remembered lookup should fill the track again, got %v", genres)
	}
	// the album that wasn't found waits retryAfter, and the artist's genres are remembered
	if calls := mb.callsFor("metafill-test Luma"); calls != 2 {
		t.Errorf("the second run should ask MusicBrainz nothing, got %d calls in all", calls)
	}

	cov, err := GetCoverage(db)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range cov.Types {
		for _, g := range tc.Gaps {
			for _, e := range g.Examples {
				if e.ID == movie && g.Field != "director" {
					t.Errorf("the movie should only be missing its director, also listed under %s", g.Field)
				}
			}
		}
	}
}
