package metafill

import "database/sql"

// Coverage is how much of each type has the details stats group by, and what's missing
type Coverage struct {
	Types []TypeCoverage `json:"types"`
}

// TypeCoverage is one type's titles (tracks, for music) and its gaps
type TypeCoverage struct {
	Type  string `json:"type"`
	Total int    `json:"total"`
	Gaps  []Gap  `json:"gaps"`
}

// Gap is one detail and how many titles lack it, with a few of them to look at
type Gap struct {
	Field    string    `json:"field"`
	Missing  int       `json:"missing"`
	Examples []Example `json:"examples"`
}

// Example is a title missing a detail. AlbumID is a track's album, which is where it's edited
type Example struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	AlbumID *string `json:"album_id,omitempty"`
}

// how many titles a gap lists
const examplesPerGap = 20

// gap is a detail to check: which titles lack it, as a condition on mi and the metadata row m
type gap struct {
	field, missing string
}

// coverageChecks are the details each type's stats use, with the metadata table they're in
var coverageChecks = []struct {
	typ, table string
	gaps       []gap
}{
	{"anime", "anime_metadata", []gap{{"genres", noGenres}, {"studio", "m.studio IS NULL"}}},
	{"tv", "anime_metadata", []gap{{"genres", noGenres}, {"network", "m.studio IS NULL"}}},
	{"movie", "movie_metadata", []gap{{"genres", noGenres}, {"director", "m.director IS NULL"}, {"runtime", "m.runtime_mins IS NULL"}}},
	{"manga", "manga_metadata", []gap{{"genres", noGenres}, {"author", "m.author IS NULL"},
		{"page counts", "EXISTS (SELECT 1 FROM manga_chapters c WHERE c.media_item_id = mi.id AND COALESCE(c.page_count, 0) = 0)"}}},
	{"light_novel", "light_novel_metadata", []gap{{"genres", noGenres}, {"author", "m.author IS NULL"}}},
	{"music_track", "music_metadata", []gap{{"genres", noGenres}, {"length", "COALESCE(m.duration_secs, 0) = 0"}}},
}

const noGenres = "COALESCE(cardinality(m.genres), 0) = 0"

/*
Function:	GetCoverage
Purpose:	for each type, how many titles there are and how many lack each detail stats use,
with some of each to look at
*/
func GetCoverage(db *sql.DB) (Coverage, error) {
	cov := Coverage{Types: []TypeCoverage{}}
	for _, check := range coverageChecks {
		tc := TypeCoverage{Type: check.typ, Gaps: []Gap{}}
		from := ` FROM media_items mi LEFT JOIN ` + check.table + ` m ON m.media_item_id = mi.id WHERE mi.type = $1`
		if err := db.QueryRow(`SELECT COUNT(*)`+from, check.typ).Scan(&tc.Total); err != nil {
			return cov, err
		}
		for _, g := range check.gaps {
			gp := Gap{Field: g.field, Examples: []Example{}}
			if err := db.QueryRow(`SELECT COUNT(*)`+from+` AND `+g.missing, check.typ).Scan(&gp.Missing); err != nil {
				return cov, err
			}
			album := "NULL::uuid"
			if check.typ == "music_track" {
				album = "m.album_id"
			}
			rows, err := db.Query(`SELECT mi.id, mi.title, `+album+from+` AND `+g.missing+` ORDER BY mi.title LIMIT $2`,
				check.typ, examplesPerGap)
			if err != nil {
				return cov, err
			}
			for rows.Next() {
				var e Example
				if err := rows.Scan(&e.ID, &e.Title, &e.AlbumID); err != nil {
					rows.Close()
					return cov, err
				}
				gp.Examples = append(gp.Examples, e)
			}
			rows.Close()
			if err := rows.Err(); err != nil {
				return cov, err
			}
			tc.Gaps = append(tc.Gaps, gp)
		}
		cov.Types = append(cov.Types, tc)
	}
	return cov, nil
}
