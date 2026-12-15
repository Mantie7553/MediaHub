/*
Package musicbrainz looks up the genres MusicBrainz's community gives artists and albums, for
tracks whose files carry none. MusicBrainz asks for at most one request a second, so the client
spaces its requests out itself
*/
package musicbrainz

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strings"
	gosync "sync"
	"time"
)

const (
	defaultBaseURL = "https://musicbrainz.org/ws/2"
	// MusicBrainz's limit for anonymous clients
	minGap = 1100 * time.Millisecond
	// a search hit below this score is a different artist or album
	minScore = 90
	// at most this many genres are kept, the most voted first
	maxGenres = 5
)

type Client struct {
	baseURL string
	http    *http.Client
	gap     time.Duration

	mu   gosync.Mutex
	last time.Time
}

func NewClient() *Client {
	return &Client{baseURL: defaultBaseURL, http: &http.Client{Timeout: 15 * time.Second}, gap: minGap}
}

// newTestClient talks to a test server without waiting between requests
func newTestClient(baseURL string) *Client {
	return &Client{baseURL: baseURL, http: &http.Client{Timeout: 5 * time.Second}}
}

// Genre is a genre and how many people voted for it on an entry
type Genre struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

/*
Function:	ArtistGenres
Purpose:	the genres of the artist with this name, best voted first, none when MusicBrainz doesn't
know them well enough to say
*/
func (c *Client) ArtistGenres(artist string) ([]string, error) {
	var found struct {
		Artists []struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			Score int    `json:"score"`
		} `json:"artists"`
	}
	if err := c.get("/artist", url.Values{"query": {`artist:"` + escape(artist) + `"`}, "limit": {"3"}}, &found); err != nil {
		return nil, err
	}
	for _, a := range found.Artists {
		if a.Score >= minScore && strings.EqualFold(a.Name, artist) {
			return c.genresOf("/artist/" + a.ID)
		}
	}
	return nil, nil
}

/*
Function:	AlbumGenres
Purpose:	the genres of an artist's album (a release group, in MusicBrainz's words), best voted
first, none when it isn't found
*/
func (c *Client) AlbumGenres(artist, album string) ([]string, error) {
	var found struct {
		ReleaseGroups []struct {
			ID           string `json:"id"`
			Title        string `json:"title"`
			Score        int    `json:"score"`
			ArtistCredit []struct {
				Name string `json:"name"`
			} `json:"artist-credit"`
		} `json:"release-groups"`
	}
	query := `releasegroup:"` + escape(album) + `" AND artist:"` + escape(artist) + `"`
	if err := c.get("/release-group", url.Values{"query": {query}, "limit": {"3"}}, &found); err != nil {
		return nil, err
	}
	for _, rg := range found.ReleaseGroups {
		if rg.Score >= minScore && strings.EqualFold(rg.Title, album) && creditedTo(rg.ArtistCredit, artist) {
			return c.genresOf("/release-group/" + rg.ID)
		}
	}
	return nil, nil
}

func creditedTo(credits []struct {
	Name string `json:"name"`
}, artist string) bool {
	for _, c := range credits {
		if strings.EqualFold(c.Name, artist) {
			return true
		}
	}
	return false
}

// genresOf looks an artist or release group up with its genres
func (c *Client) genresOf(path string) ([]string, error) {
	var entry struct {
		Genres []Genre `json:"genres"`
	}
	if err := c.get(path, url.Values{"inc": {"genres"}}, &entry); err != nil {
		return nil, err
	}
	return PickGenres(entry.Genres), nil
}

/*
Function:	PickGenres
Purpose:	the genres worth keeping: the most voted first, dropping ones with under a third of the
top genre's votes (one person's opinion next to many), at most maxGenres. Names are title cased
the way MusicBrainz lowercases them ("synth-pop" becomes "Synth-Pop")
*/
func PickGenres(genres []Genre) []string {
	sorted := append([]Genre{}, genres...)
	sort.SliceStable(sorted, func(i, j int) bool { return sorted[i].Count > sorted[j].Count })
	out := []string{}
	for _, g := range sorted {
		if len(out) == maxGenres || g.Count <= 0 || g.Count*3 < sorted[0].Count {
			break
		}
		out = append(out, titleCase(g.Name))
	}
	return out
}

// titleCase capitalises each word and each part of a hyphenated one; an initialism like "r&b"
// is all capitals
func titleCase(s string) string {
	words := strings.Fields(s)
	for i, w := range words {
		if strings.Contains(w, "&") {
			words[i] = strings.ToUpper(w)
			continue
		}
		parts := strings.Split(w, "-")
		for j, p := range parts {
			if p != "" {
				parts[j] = strings.ToUpper(p[:1]) + p[1:]
			}
		}
		words[i] = strings.Join(parts, "-")
	}
	return strings.Join(words, " ")
}

// escape keeps a name from breaking out of a quoted Lucene search term
func escape(s string) string {
	return strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(s)
}

func (c *Client) get(path string, query url.Values, out any) error {
	c.wait()
	query.Set("fmt", "json")
	req, err := http.NewRequest("GET", c.baseURL+path+"?"+query.Encode(), nil)
	if err != nil {
		return err
	}
	req.Header.Set("Accept", "application/json")
	// MusicBrainz asks clients to name themselves
	req.Header.Set("User-Agent", "MediaHub")

	resp, err := c.http.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		return fmt.Errorf("musicbrainz returned %d", resp.StatusCode)
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// wait holds a request until a second has passed since the last one
func (c *Client) wait() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if since := time.Since(c.last); since < c.gap {
		time.Sleep(c.gap - since)
	}
	c.last = time.Now()
}
