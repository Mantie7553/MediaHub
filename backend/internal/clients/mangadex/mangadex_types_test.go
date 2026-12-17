package mangadex

import (
	"encoding/json"
	"reflect"
	"testing"
)

func TestMangaGenresKeepsOnlyGenreTags(t *testing.T) {
	tag := func(group, name string) Tag {
		return Tag{Attributes: TagAttributes{Group: group, Name: Name{En: name}}}
	}
	m := Manga{Attributes: MangaAttributes{Tags: []Tag{tag("genre", "Action"), tag("theme", "School"), tag("genre", "Drama")}}}
	if got := m.Genres(); !reflect.DeepEqual(got, []string{"Action", "Drama"}) {
		t.Errorf("Genres() = %v", got)
	}
}

func TestMangaTotalChapters(t *testing.T) {
	for last, want := range map[string]int{"42": 42, "": 0, "12.5": 0} {
		m := Manga{Attributes: MangaAttributes{LastChapter: last}}
		if got := m.TotalChapters(); got != want {
			t.Errorf("TotalChapters() with lastChapter %q = %d, want %d", last, got, want)
		}
	}
}

func TestMangaAuthor(t *testing.T) {
	var m Manga
	body := `{"id":"x","relationships":[
		{"type":"cover_art","attributes":{"fileName":"c.jpg"}},
		{"type":"author","attributes":{"name":"Inoue Takehiko"}},
		{"type":"artist","attributes":{"name":"Inoue Takehiko"}},
		{"type":"author","attributes":{"name":"Yoshikawa Eiji"}},
		{"type":"author","attributes":{"name":"Inoue Takehiko"}}]}`
	if err := json.Unmarshal([]byte(body), &m); err != nil {
		t.Fatal(err)
	}
	if got := m.Author(); got != "Inoue Takehiko, Yoshikawa Eiji" {
		t.Errorf("Author() = %q", got)
	}
	if got := (Manga{}).Author(); got != "" {
		t.Errorf("no authors included should be empty, got %q", got)
	}
}

func TestMangaLibraryStatus(t *testing.T) {
	for status, want := range map[string]string{
		"ongoing": "ongoing", "completed": "completed", "hiatus": "hiatus", "cancelled": "completed", "": "",
	} {
		if got := (Manga{Attributes: MangaAttributes{Status: status}}).LibraryStatus(); got != want {
			t.Errorf("LibraryStatus() for %q = %q, want %q", status, got, want)
		}
	}
}
