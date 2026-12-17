package anilist

import (
	"slices"
	"strings"
)

// Media is the public, domain-shaped representation of an Anilist entry.
// JSON tags use snake_case to stay consistent with the rest of the API surface.
// Format-specific fields (Episodes, Chapters, Volumes) are nil when not applicable.
type Media struct {
	ID          int        `json:"id"`
	Type        string     `json:"type"`
	Format      string     `json:"format"`
	Status      string     `json:"status"`
	Title       Title      `json:"title"`
	Description *string    `json:"description"`
	Episodes    *int       `json:"episodes"`
	Chapters    *int       `json:"chapters"`
	Volumes     *int       `json:"volumes"`
	CoverImage  CoverImage `json:"cover_image"`
	Genres      []string   `json:"genres"`
	Studios     []string   `json:"studios"`
	StartDate   FuzzyDate  `json:"start_date"`
	// people credited and their roles, only from GetByID
	Staff []StaffCredit `json:"staff,omitempty"`
}

// StaffCredit is a person credited on an entry and what they did ("Story & Art", "Illustration")
type StaffCredit struct {
	Name string `json:"name"`
	Role string `json:"role"`
}

// writerRoles are the credits that make someone the author, best first. Roles can carry a note
// ("Story (vol 1-3)"), so they're matched by how they start
var writerRoles = []string{"Story & Art", "Original Creator", "Original Story", "Story"}

/*
Function:	Author
Purpose:	who wrote the book: everyone with the best writer credit there is, as "A, B", or "" for
none (illustrators and translators aren't authors)
*/
func (m Media) Author() string {
	for _, role := range writerRoles {
		var names []string
		for _, c := range m.Staff {
			if strings.HasPrefix(c.Role, role) && c.Name != "" && !slices.Contains(names, c.Name) {
				names = append(names, c.Name)
			}
		}
		if len(names) > 0 {
			return strings.Join(names, ", ")
		}
	}
	return ""
}

// LibraryStatus: the status in the library's words (airing, finished, upcoming), "" for anything else
func (m Media) LibraryStatus() string {
	switch m.Status {
	case "RELEASING":
		return "airing"
	case "FINISHED":
		return "finished"
	case "NOT_YET_RELEASED":
		return "upcoming"
	}
	return ""
}

// BookStatus: a book's (manga or light novel) status in the library's words (ongoing, completed,
// hiatus), "" for one not out yet. A cancelled series has stopped coming out, so it's completed
func (m Media) BookStatus() string {
	switch m.Status {
	case "RELEASING":
		return "ongoing"
	case "FINISHED", "CANCELLED":
		return "completed"
	case "HIATUS":
		return "hiatus"
	}
	return ""
}

// Title carries Anilist's three localised title variants. Any may be empty.
// Field names already match Anilist's JSON keys, so the same struct serves both
// inbound decoding and outbound encoding.
type Title struct {
	Romaji  string `json:"romaji"`
	English string `json:"english"`
	Native  string `json:"native"`
}

type CoverImage struct {
	Large  string `json:"large"`
	Medium string `json:"medium"`
}

// FuzzyDate maps Anilist's partial-date type; any field may be nil when unknown.
type FuzzyDate struct {
	Year  *int `json:"year"`
	Month *int `json:"month"`
	Day   *int `json:"day"`
}

// wireMedia mirrors Anilist's GraphQL response field-for-field, including camelCase
// keys and the nested studios.nodes shape. Unexported because callers should only
// ever see the cleaned-up Media type, never the raw form.
type wireMedia struct {
	ID          int     `json:"id"`
	Type        string  `json:"type"`
	Format      string  `json:"format"`
	Status      string  `json:"status"`
	Title       Title   `json:"title"`
	Description *string `json:"description"`
	Episodes    *int    `json:"episodes"`
	Chapters    *int    `json:"chapters"`
	Volumes     *int    `json:"volumes"`
	CoverImage  struct {
		Large  string `json:"large"`
		Medium string `json:"medium"`
	} `json:"coverImage"`
	Genres  []string `json:"genres"`
	Studios struct {
		Nodes []struct {
			Name string `json:"name"`
		} `json:"nodes"`
	} `json:"studios"`
	StartDate FuzzyDate `json:"startDate"`
	Staff     struct {
		Edges []struct {
			Role string `json:"role"`
			Node struct {
				Name struct {
					Full string `json:"full"`
				} `json:"name"`
			} `json:"node"`
		} `json:"edges"`
	} `json:"staff"`
}

/*
Function:	toDomain
Purpose:	Flatten a raw Anilist response entry into the public Media shape,
collapsing studios.nodes[].name into a flat []string and renaming
camelCase fields.
*/
func (w wireMedia) toDomain() Media {
	studios := make([]string, 0, len(w.Studios.Nodes))
	for _, s := range w.Studios.Nodes {
		studios = append(studios, s.Name)
	}
	var staff []StaffCredit
	for _, e := range w.Staff.Edges {
		staff = append(staff, StaffCredit{Name: e.Node.Name.Full, Role: e.Role})
	}
	return Media{
		ID:          w.ID,
		Type:        w.Type,
		Format:      w.Format,
		Status:      w.Status,
		Title:       w.Title,
		Description: w.Description,
		Episodes:    w.Episodes,
		Chapters:    w.Chapters,
		Volumes:     w.Volumes,
		CoverImage:  CoverImage{Large: w.CoverImage.Large, Medium: w.CoverImage.Medium},
		Genres:      w.Genres,
		Studios:     studios,
		StartDate:   w.StartDate,
		Staff:       staff,
	}
}
