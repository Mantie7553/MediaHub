package lrclib

import (
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

/*
BaseURL: LRCLIB's API
*/
type LRCLibConfig struct {
	BaseURL string
}

/*
config: BaseURL for the LRCLIB API
http: pointer to the http client
*/
type LRCLibClient struct {
	config LRCLibConfig
	http   *http.Client
}

// Lyrics: what LRCLIB has for a track. Synced is LRC text. All empty when it has nothing
type Lyrics struct {
	Plain        string
	Synced       string
	Instrumental bool
}

// Found: whether there is anything to show, lyrics or knowing the track has none
func (l Lyrics) Found() bool {
	return l.Plain != "" || l.Synced != "" || l.Instrumental
}

type record struct {
	Duration     float64 `json:"duration"`
	Instrumental bool    `json:"instrumental"`
	PlainLyrics  *string `json:"plainLyrics"`
	SyncedLyrics *string `json:"syncedLyrics"`
}

func (r record) lyrics() Lyrics {
	l := Lyrics{Instrumental: r.Instrumental}
	if r.PlainLyrics != nil {
		l.Plain = strings.TrimSpace(*r.PlainLyrics)
	}
	if r.SyncedLyrics != nil {
		l.Synced = strings.TrimSpace(*r.SyncedLyrics)
	}
	return l
}

// how far a search hit's length may be from the track's and still be the same recording
const durationSlackSecs = 3

/*
Function:	NewLRCLibClient
Purpose:	Connect with LRCLIB, a free database of song lyrics, many of them time-synced
*/
func NewLRCLibClient() *LRCLibClient {
	return &LRCLibClient{
		config: LRCLibConfig{BaseURL: "https://lrclib.net"},
		http:   &http.Client{Timeout: 10 * time.Second},
	}
}

/*
Function:	Find
Purpose:	a track's lyrics: an exact lookup first, then a search when that has nothing. Empty
Lyrics when LRCLIB doesn't know the track
Params:
  - artist, title: the track's
  - album: its album, "" to leave it out of the lookup
  - durationSecs: its length, 0 when unknown
*/
func (c *LRCLibClient) Find(artist, title, album string, durationSecs int) (Lyrics, error) {
	found, err := c.get(artist, title, album, durationSecs)
	if err != nil || found.Found() {
		return found, err
	}
	return c.search(artist, title, durationSecs)
}

func (c *LRCLibClient) get(artist, title, album string, durationSecs int) (Lyrics, error) {
	query := url.Values{}
	query.Set("artist_name", artist)
	query.Set("track_name", title)
	if album != "" {
		query.Set("album_name", album)
	}
	if durationSecs > 0 {
		query.Set("duration", strconv.Itoa(durationSecs))
	}
	var r record
	found, err := c.fetch("/api/get?"+query.Encode(), &r)
	if err != nil || !found {
		return Lyrics{}, err
	}
	return r.lyrics(), nil
}

func (c *LRCLibClient) search(artist, title string, durationSecs int) (Lyrics, error) {
	query := url.Values{}
	query.Set("artist_name", artist)
	query.Set("track_name", title)
	var hits []record
	if _, err := c.fetch("/api/search?"+query.Encode(), &hits); err != nil {
		return Lyrics{}, err
	}
	for _, h := range hits {
		if durationSecs > 0 && math.Abs(h.Duration-float64(durationSecs)) > durationSlackSecs {
			continue
		}
		if l := h.lyrics(); l.Found() {
			return l, nil
		}
	}
	return Lyrics{}, nil
}

// fetch decodes a JSON answer into out. False without an error when LRCLIB has no such track
func (c *LRCLibClient) fetch(path string, out any) (bool, error) {
	req, err := http.NewRequest(http.MethodGet, c.config.BaseURL+path, nil)
	if err != nil {
		return false, err
	}
	// LRCLIB asks clients to say what they are
	req.Header.Set("User-Agent", "MediaHub")
	resp, err := c.http.Do(req)
	if err != nil {
		return false, err
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusNotFound {
		return false, nil
	}
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("lrclib returned %d", resp.StatusCode)
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return false, err
	}
	return true, nil
}
