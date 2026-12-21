package mangadex

import (
	"slices"
	"strconv"
	"strings"
)

type Manga struct {
	ID            string           `json:"id"`
	Attributes    MangaAttributes  `json:"attributes"`
	Relationships []MangaRelations `json:"relationships"`
}

// LibraryStatus: the manga's status in the library's words (ongoing, completed, hiatus), "" for
// anything else. A cancelled series has stopped coming out, so it's completed
func (m Manga) LibraryStatus() string {
	switch m.Attributes.Status {
	case "ongoing", "completed", "hiatus":
		return m.Attributes.Status
	case "cancelled":
		return "completed"
	}
	return ""
}

// Genres: the names of the manga's genre tags (MangaDex also tags themes and formats)
func (m Manga) Genres() []string {
	var genres []string
	for _, tag := range m.Attributes.Tags {
		if tag.Attributes.Group == "genre" {
			genres = append(genres, tag.Attributes.Name.En)
		}
	}
	return genres
}

// Author: who wrote the manga, the first credited writer ("" when the request didn't include
// authors, or MangaDex has none), joined with any others as "A, B"
func (m Manga) Author() string {
	var names []string
	for _, r := range m.Relationships {
		if r.Type == "author" && r.Attributes.Name != "" && !slices.Contains(names, r.Attributes.Name) {
			names = append(names, r.Attributes.Name)
		}
	}
	return strings.Join(names, ", ")
}

// TotalChapters: the last chapter's number, 0 when MangaDex doesn't know it
func (m Manga) TotalChapters() int {
	n, _ := strconv.Atoi(m.Attributes.LastChapter)
	return n
}

type MangaAttributes struct {
	Title       Title             `json:"title"`
	Status      string            `json:"status"`
	Tags        []Tag             `json:"tags"`
	LastChapter string            `json:"lastChapter"`
	Description map[string]string `json:"description"`
	// the manga's ids on other sites: "al" is AniList's
	Links map[string]string `json:"links"`
}

type Title struct {
	En   string `json:"en"`
	JaRo string `json:"ja-ro"`
	Ja   string `json:"ja"`
}

type MangaRelations struct {
	Type       string             `json:"type"`
	Attributes RelationAttributes `json:"attributes"`
}

type RelationAttributes struct {
	// a cover_art relationship's image
	FileName string `json:"fileName"`
	// an author or artist relationship's name, when the request asked to include them
	Name string `json:"name"`
}

type Tag struct {
	ID         string        `json:"id"`
	Attributes TagAttributes `json:"attributes"`
}

type TagAttributes struct {
	Name  Name   `json:"name"`
	Group string `json:"group"`
}

type Name struct {
	En string `json:"en"`
}

type DiscoveryResult struct {
	Trending []Manga
	Popular  []Manga
	Latest   []Manga
}
