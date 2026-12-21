package stats

import "time"

// Report is everything the Stats page shows for one kind (or all of them) over one range
type Report struct {
	Type  string     `json:"type"`
	Range Range      `json:"range"`
	Since *time.Time `json:"since"`
	Kinds []string   `json:"kinds"`
	// the first day each kind of time was counted on the server, null before any was. Time spent
	// before then is unknown, so hours only go back to here
	TimeSince TimeSince `json:"time_since"`

	Totals     Totals          `json:"totals"`
	TopTitles  []TitleStat     `json:"top_titles"`
	TopTracks  []TrackStat     `json:"top_tracks"`
	TopAlbums  []AlbumStat     `json:"top_albums"`
	People     []NamedStat     `json:"people"`
	Genres     []GenreStat     `json:"genres"`
	Ratings    Ratings         `json:"ratings"`
	Statuses   map[string]int  `json:"statuses"`
	InProgress []ProgressTitle `json:"in_progress"`
	// titles watched or read more than once, most times first
	Revisited []RevisitedTitle `json:"revisited"`
	Activity  Activity         `json:"activity"`
	// plays started in each hour of the day (0-23) in the user's time zone, music only
	ListeningHours []int `json:"listening_hours"`
}

// TimeSince holds the first day watch, listen and read time were counted
type TimeSince struct {
	Watch  *time.Time `json:"watch"`
	Listen *time.Time `json:"listen"`
	Read   *time.Time `json:"read"`
}

// Totals are the headline counts for the range
type Totals struct {
	WatchSecs  float64 `json:"watch_secs"`
	ListenSecs float64 `json:"listen_secs"`
	ReadSecs   float64 `json:"read_secs"`
	// titles (not tracks) watched, read or put on the list as current, completed or dropped
	Titles int `json:"titles"`
	// different tracks played
	Tracks int `json:"tracks"`
	// titles finished in the range, a rewatch or reread finished counting again
	Completed int `json:"completed"`
	// of Completed, the rewatches and rereads
	Repeats  int `json:"repeats"`
	Episodes int `json:"episodes"`
	Movies   int `json:"movies"`
	Chapters int `json:"chapters"`
	Pages    int `json:"pages"`
	Volumes  int `json:"volumes"`
	Plays    int `json:"plays"`
}

// TitleStat is one title and how much of it the user got through in the range. Units are
// episodes watched, chapters or volumes finished; movies have none
type TitleStat struct {
	ID      string  `json:"id"`
	Type    string  `json:"type"`
	Title   string  `json:"title"`
	Cover   *string `json:"cover_image_url"`
	IsAnime bool    `json:"is_anime"`
	Secs    float64 `json:"secs"`
	Units   int     `json:"units"`
	Rating  *int    `json:"rating"`
	Status  *string `json:"status"`
}

// TrackStat is a track's plays and listening time in the range
type TrackStat struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Artist  string  `json:"artist"`
	AlbumID *string `json:"album_id"`
	Cover   *string `json:"cover_image_url"`
	Plays   int     `json:"plays"`
	Secs    float64 `json:"secs"`
}

// AlbumStat is an album's plays (of all its tracks) and listening time in the range
type AlbumStat struct {
	ID     string  `json:"id"`
	Title  string  `json:"title"`
	Artist string  `json:"artist"`
	Cover  *string `json:"cover_image_url"`
	Plays  int     `json:"plays"`
	Secs   float64 `json:"secs"`
	Tracks int     `json:"tracks"`
}

// NamedStat is a studio, director, author or artist across the user's titles. Units are as in
// TitleStat, plays for music
type NamedStat struct {
	Name      string   `json:"name"`
	Titles    int      `json:"titles"`
	Secs      float64  `json:"secs"`
	Units     int      `json:"units"`
	AvgRating *float64 `json:"avg_rating"`
}

// GenreStat is one genre across the titles the user spent time on in the range: their taste
type GenreStat struct {
	Genre     string   `json:"genre"`
	Titles    int      `json:"titles"`
	Secs      float64  `json:"secs"`
	Units     int      `json:"units"`
	Completed int      `json:"completed"`
	Rated     int      `json:"rated"`
	AvgRating *float64 `json:"avg_rating"`
}

// Ratings are every score the user has given, whatever the range
type Ratings struct {
	// Counts[i] is how many titles and albums were scored i+1
	Counts  []int        `json:"counts"`
	Count   int          `json:"count"`
	Average *float64     `json:"average"`
	Top     []RatedTitle `json:"top"`
}

// RatedTitle is a title or album with the user's score. Type is "album" for an album
type RatedTitle struct {
	ID      string  `json:"id"`
	Type    string  `json:"type"`
	Title   string  `json:"title"`
	Artist  *string `json:"artist"`
	Cover   *string `json:"cover_image_url"`
	IsAnime bool    `json:"is_anime"`
	Rating  int     `json:"rating"`
}

// ProgressTitle is a title the user is in the middle of. Done and Total count episodes, chapters
// or volumes; Fraction is how far through it they are, from the position for a movie
type ProgressTitle struct {
	ID        string    `json:"id"`
	Type      string    `json:"type"`
	Title     string    `json:"title"`
	Cover     *string   `json:"cover_image_url"`
	IsAnime   bool      `json:"is_anime"`
	Done      int       `json:"done"`
	Total     int       `json:"total"`
	Fraction  float64   `json:"fraction"`
	UpdatedAt time.Time `json:"updated_at"`
}

// RevisitedTitle is a title the user has finished more than once, and how many times
type RevisitedTitle struct {
	ID      string  `json:"id"`
	Type    string  `json:"type"`
	Title   string  `json:"title"`
	Cover   *string `json:"cover_image_url"`
	IsAnime bool    `json:"is_anime"`
	Times   int     `json:"times"`
}

// Activity is time and parts finished per day, week or month over the range
type Activity struct {
	Bucket string          `json:"bucket"`
	Points []ActivityPoint `json:"points"`
}

// ActivityPoint is one day, week or month (from Start). Units are as in TitleStat, with plays
type ActivityPoint struct {
	Start      time.Time `json:"start"`
	WatchSecs  float64   `json:"watch_secs"`
	ListenSecs float64   `json:"listen_secs"`
	ReadSecs   float64   `json:"read_secs"`
	Units      int       `json:"units"`
}
