// Package tmdb reads The Movie Database (themoviedb.org): Discover's lists, search, and the
// details of regular shows and movies
package tmdb

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
)

// the two kinds TMDB keeps apart; their ids overlap
const (
	TV    = "tv"
	Movie = "movie"
)

// Discover's lists, as TMDB's paths name them
const (
	Trending = "trending"
	Popular  = "popular"
	TopRated = "top_rated"
)

// ErrNotConfigured: TMDB_API_KEY isn't set
var ErrNotConfigured = errors.New("TMDB isn't set up: add TMDB_API_KEY (a free key from themoviedb.org)")

// posters at the width cards and details pages show them
const imageBase = "https://image.tmdb.org/t/p/w500"

const defaultBaseURL = "https://api.themoviedb.org/3"

type Client struct {
	baseURL string
	key     string
	http    *http.Client
}

/*
Function:	NewClient
Purpose:	a TMDB client with the key in TMDB_API_KEY: either the v3 API key or the v4 read access
token, both from the site's API settings
*/
func NewClient() *Client {
	return &Client{
		baseURL: defaultBaseURL,
		key:     strings.TrimSpace(os.Getenv("TMDB_API_KEY")),
		http:    &http.Client{Timeout: 10 * time.Second},
	}
}

// Configured says whether there is a key to ask TMDB with
func (c *Client) Configured() bool {
	return c.key != ""
}

// Item is one show or movie in a list or search
type Item struct {
	ID int `json:"id"`
	// movies have a title and release date, shows a name and first air date
	Title            string `json:"title"`
	Name             string `json:"name"`
	PosterPath       string `json:"poster_path"`
	ReleaseDate      string `json:"release_date"`
	FirstAirDate     string `json:"first_air_date"`
	OriginalLanguage string `json:"original_language"`
	GenreIDs         []int  `json:"genre_ids"`
}

// DisplayTitle is the show's name or the movie's title
func (i Item) DisplayTitle() string {
	if i.Title != "" {
		return i.Title
	}
	return i.Name
}

// PosterURL is the poster's address, "" when TMDB has none
func (i Item) PosterURL() string {
	return PosterURL(i.PosterPath)
}

// animationGenre is TMDB's Animation genre, for both kinds
const animationGenre = 16

// IsAnime guesses whether a result is anime: Japanese animation. Those belong on the Anime tab,
// which finds them on AniList with their seasons
func (i Item) IsAnime() bool {
	if i.OriginalLanguage != "ja" {
		return false
	}
	for _, g := range i.GenreIDs {
		if g == animationGenre {
			return true
		}
	}
	return false
}

// PosterURL turns a TMDB image path into an address, "" for none
func PosterURL(path string) string {
	if path == "" {
		return ""
	}
	return imageBase + path
}

type page struct {
	Results []Item `json:"results"`
}

/*
Function:	List
Purpose:	one of Discover's lists of shows or movies: this week's trending, popular or top rated
Params:
  - kind: TV or Movie
  - list: Trending, Popular or TopRated
  - pageNumber: from 1, 20 results a page
*/
func (c *Client) List(kind, list string, pageNumber int) ([]Item, error) {
	path := "/" + kind + "/" + list
	if list == Trending {
		path = "/trending/" + kind + "/week"
	}
	var p page
	err := c.get(path, url.Values{"page": {strconv.Itoa(pageNumber)}}, &p)
	return p.Results, err
}

/*
Function:	Search
Purpose:	shows or movies whose title matches a query, best match first
Params:
  - kind: TV or Movie
  - query: what the user typed
*/
func (c *Client) Search(kind, query string) ([]Item, error) {
	var p page
	err := c.get("/search/"+kind, url.Values{"query": {query}, "include_adult": {"false"}}, &p)
	return p.Results, err
}

// genreNames are TMDB's genres by id, for each kind (GET /genre/{kind}/list, which rarely changes)
var genreNames = map[string]map[int]string{
	Movie: {
		28: "Action", 12: "Adventure", 16: "Animation", 35: "Comedy", 80: "Crime", 99: "Documentary",
		18: "Drama", 10751: "Family", 14: "Fantasy", 36: "History", 27: "Horror", 10402: "Music",
		9648: "Mystery", 10749: "Romance", 878: "Science Fiction", 10770: "TV Movie", 53: "Thriller",
		10752: "War", 37: "Western",
	},
	TV: {
		10759: "Action & Adventure", 16: "Animation", 35: "Comedy", 80: "Crime", 99: "Documentary",
		18: "Drama", 10751: "Family", 10762: "Kids", 9648: "Mystery", 10763: "News", 10764: "Reality",
		10765: "Sci-Fi & Fantasy", 10766: "Soap", 10767: "Talk", 10768: "War & Politics", 37: "Western",
	},
}

// GenreNames are TMDB's genres of a kind by id
func GenreNames(kind string) map[int]string {
	return genreNames[kind]
}

// Genres names an item's genres, as TMDB calls them for its kind
func (i Item) Genres(kind string) []string {
	names := make([]string, 0, len(i.GenreIDs))
	for _, id := range i.GenreIDs {
		if name, ok := genreNames[kind][id]; ok {
			names = append(names, name)
		}
	}
	return names
}

/*
Function:	Discover
Purpose:	the most popular shows or movies in any of some genres, adult ones left out
Params:
  - kind: TV or Movie
  - genreIDs: TMDB genre ids, any of which a result has
  - pageNumber: from 1, 20 results a page
*/
func (c *Client) Discover(kind string, genreIDs []int, pageNumber int) ([]Item, error) {
	ids := make([]string, len(genreIDs))
	for i, id := range genreIDs {
		ids[i] = strconv.Itoa(id)
	}
	var p page
	err := c.get("/discover/"+kind, url.Values{
		"with_genres":   {strings.Join(ids, "|")},
		"sort_by":       {"popularity.desc"},
		"include_adult": {"false"},
		// a few votes keeps out the obscure titles popularity alone lets through
		"vote_count.gte": {"50"},
		"page":           {strconv.Itoa(pageNumber)},
	}, &p)
	return p.Results, err
}

// Details is what a show or movie page on TMDB says about it
type Details struct {
	ID               int    `json:"id"`
	Title            string `json:"title"`
	Name             string `json:"name"`
	Overview         string `json:"overview"`
	PosterPath       string `json:"poster_path"`
	ReleaseDate      string `json:"release_date"`
	FirstAirDate     string `json:"first_air_date"`
	OriginalLanguage string `json:"original_language"`
	// "Returning Series", "Ended", "Canceled", "In Production", "Planned", "Released", ...
	Status  string `json:"status"`
	Runtime int    `json:"runtime"`
	Genres  []struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	} `json:"genres"`
	Networks []struct {
		Name string `json:"name"`
	} `json:"networks"`
	NumberOfSeasons int `json:"number_of_seasons"`
	ExternalIDs     struct {
		TvdbID int `json:"tvdb_id"`
	} `json:"external_ids"`
	Credits struct {
		Crew []struct {
			Job  string `json:"job"`
			Name string `json:"name"`
		} `json:"crew"`
	} `json:"credits"`
}

// GenreNames lists the genres by name
func (d Details) GenreNames() []string {
	out := make([]string, 0, len(d.Genres))
	for _, g := range d.Genres {
		out = append(out, g.Name)
	}
	return out
}

// Director is a movie's first credited director, "" when none is
func (d Details) Director() string {
	for _, c := range d.Credits.Crew {
		if c.Job == "Director" {
			return c.Name
		}
	}
	return ""
}

// Network is the show's first network, "" when none is listed
func (d Details) Network() string {
	if len(d.Networks) == 0 {
		return ""
	}
	return d.Networks[0].Name
}

// Date is the movie's release or the show's first air date, "" when unknown
func (d Details) Date() string {
	if d.ReleaseDate != "" {
		return d.ReleaseDate
	}
	return d.FirstAirDate
}

// LibraryStatus is the show's status as the library keeps it (airing, finished or upcoming),
// "" for one TMDB doesn't say
func (d Details) LibraryStatus() string {
	switch d.Status {
	case "Returning Series":
		return "airing"
	case "Ended", "Canceled":
		return "finished"
	case "In Production", "Planned", "Pilot":
		return "upcoming"
	}
	return ""
}

/*
Function:	Details
Purpose:	a show's or movie's details, with its TVDB id (shows) and director (movies)
Params:
  - kind: TV or Movie
  - id: its TMDB id
*/
func (c *Client) Details(kind string, id int) (Details, error) {
	var d Details
	extra := "external_ids"
	if kind == Movie {
		extra = "credits"
	}
	err := c.get("/"+kind+"/"+strconv.Itoa(id), url.Values{"append_to_response": {extra}}, &d)
	return d, err
}

// get asks TMDB and decodes its answer into out
func (c *Client) get(path string, query url.Values, out any) error {
	if !c.Configured() {
		return ErrNotConfigured
	}
	query.Set("language", "en-US")
	// a v4 read access token is a JWT; a v3 key is 32 hex characters
	bearer := strings.Count(c.key, ".") == 2
	if !bearer {
		query.Set("api_key", c.key)
	}
	req, err := http.NewRequest(http.MethodGet, c.baseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	if bearer {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("tmdb %s returned %d: %s", path, resp.StatusCode, strings.TrimSpace(string(body)))
	}
	return json.NewDecoder(resp.Body).Decode(out)
}
