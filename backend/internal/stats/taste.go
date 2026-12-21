package stats

import "github.com/lib/pq"

// TasteTitle is a title the user spent time on or put on their list as current, completed or
// dropped, whenever they did: what recommendations learn the user's taste from
type TasteTitle struct {
	ID    string
	Title string
	// the title's kind, from Kinds
	Kind   string
	Secs   float64
	Units  int
	Rating *int
	Status *string
	// its genres, one name per genre (see genresCTE)
	Genres []string
}

// GenresCTE is genresCTE for queries outside this package: each title's genres, one row each,
// under one name per genre. It needs no parameters
const GenresCTE = genresCTE

/*
Function:	Taste
Purpose:	every title of the scope the user has done something with, all time, with their
genres, time, parts, rating and status. The scope's Since is ignored: taste is everything.
Titles without genres are left out, there is nothing to learn from them
*/
func Taste(q Querier, s Scope) ([]TasteTitle, error) {
	s.Since = nil
	rows, err := q.Query(ranged(genresCTE)+`
		SELECT t.id, t.title, t.kind, p.secs, p.units, st.rating, st.status::text,
			ARRAY_AGG(g.genre ORDER BY g.genre)
		FROM per_title p
		JOIN titles t ON t.id = p.media_item_id
		JOIN genres g ON g.media_item_id = p.media_item_id
		LEFT JOIN user_media_status st ON st.user_id = $1 AND st.media_item_id = p.media_item_id
		GROUP BY t.id, t.title, t.kind, p.secs, p.units, st.rating, st.status`, s.args()...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	list := []TasteTitle{}
	for rows.Next() {
		var t TasteTitle
		if err := rows.Scan(&t.ID, &t.Title, &t.Kind, &t.Secs, &t.Units, &t.Rating, &t.Status, pq.Array(&t.Genres)); err != nil {
			return nil, err
		}
		list = append(list, t)
	}
	return list, rows.Err()
}

/*
Function:	GenreAliases
Purpose:	genre_aliases as a map: the lowercased name a source gives a genre, to the genres it
stands for (none for a name that only says what the title is)
*/
func GenreAliases(q Querier) (map[string][]string, error) {
	rows, err := q.Query(`SELECT alias, canonical FROM genre_aliases`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	for rows.Next() {
		var alias string
		var canonical []string
		if err := rows.Scan(&alias, pq.Array(&canonical)); err != nil {
			return nil, err
		}
		out[alias] = canonical
	}
	return out, rows.Err()
}
