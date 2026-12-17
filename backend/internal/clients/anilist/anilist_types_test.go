package anilist

import "testing"

func TestLibraryStatus(t *testing.T) {
	for status, want := range map[string]string{
		"RELEASING": "airing", "FINISHED": "finished", "NOT_YET_RELEASED": "upcoming", "CANCELLED": "",
	} {
		if got := (Media{Status: status}).LibraryStatus(); got != want {
			t.Errorf("LibraryStatus() for %s = %q, want %q", status, got, want)
		}
	}
}

func TestBookStatus(t *testing.T) {
	for status, want := range map[string]string{
		"RELEASING": "ongoing", "FINISHED": "completed", "CANCELLED": "completed", "HIATUS": "hiatus",
		"NOT_YET_RELEASED": "", "": "",
	} {
		if got := (Media{Status: status}).BookStatus(); got != want {
			t.Errorf("BookStatus() for %s = %q, want %q", status, got, want)
		}
	}
}

func TestMediaAuthor(t *testing.T) {
	m := Media{Staff: []StaffCredit{
		{Name: "Ilya Kuvshinov", Role: "Illustration"},
		{Name: "Reki Kawahara", Role: "Story (vol 1-20)"},
		{Name: "Someone Else", Role: "Translator (English)"},
	}}
	if got := m.Author(); got != "Reki Kawahara" {
		t.Errorf("Author() = %q, want the story credit", got)
	}
	m.Staff = append(m.Staff, StaffCredit{Name: "Tsugumi Ohba", Role: "Original Creator"}, StaffCredit{Name: "Hiro Mashima", Role: "Story & Art"})
	if got := m.Author(); got != "Hiro Mashima" {
		t.Errorf("Author() = %q, want Story & Art first", got)
	}
	if got := (Media{Staff: []StaffCredit{{Name: "A", Role: "Illustration"}}}).Author(); got != "" {
		t.Errorf("an illustrator isn't the author, got %q", got)
	}
}
