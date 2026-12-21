package media

import (
	"time"
)

// GENERAL
type uploadRequest struct {
	Type           string `json:"type"`
	Title          string `json:"title"`
	Description    string `json:"description"`
	CoverImageURL  string `json:"cover_image_url"`
	ReleaseDate    string `json:"release_date"`
	ExternalID     string `json:"external_id"`
	ExternalSource string `json:"external_source"`

	// anime
	Studio string   `json:"studio"`
	Status string   `json:"status"`
	Genres []string `json:"genres"`

	// movie
	RuntimeMins *int   `json:"runtime_mins"`
	Director    string `json:"director"`

	// music_track
	Artist      string `json:"artist"`
	TrackNumber *int   `json:"track_number"`
	DurationSec *int   `json:"duration_secs"`

	// manga
	TotalChapters *int `json:"total_chapters"`
}

type progressRequest struct {
	LastPageRead int  `json:"last_page_read"`
	Completed    bool `json:"completed"`
}

type markReadRequest struct {
	Read bool `json:"read"`
}

type MediaItem struct {
	ID             string     `json:"id"`
	Type           string     `json:"type"`
	Title          string     `json:"title"`
	Description    *string    `json:"description"`
	CoverImageURL  *string    `json:"cover_image_url"`
	ReleaseDate    *time.Time `json:"release_date"`
	ExternalID     *string    `json:"external_id"`
	ExternalSource *string    `json:"external_source"`
	CreatedAt      time.Time  `json:"created_at"`
	Artist         *string    `json:"artist"`
	// an anime series or film, so the Movies page can leave anime out
	IsAnime bool `json:"is_anime"`
}

type MediaItemDetail struct {
	MediaItem
	// the fields an admin set by hand, which library syncs leave alone
	LockedFields []string `json:"locked_fields"`
	Metadata     any      `json:"metadata"`
}

// ANIME
type AnimeMetadata struct {
	Studio *string  `json:"studio"`
	Status *string  `json:"status"`
	Genres []string `json:"genres"`
	// whether the title stands for a TVDB series (has its TVDB id or a Sonarr link); one that
	// doesn't can be attached to a series by hand
	InSeries bool `json:"in_series"`
}

type Episode struct {
	ID            string  `json:"id"`
	SeasonNumber  int     `json:"season_number"`
	EpisodeNumber int     `json:"episode_number"`
	Title         *string `json:"title"`
	TitleLocked   bool    `json:"title_locked"`
	Watched       bool    `json:"watched"`
	PositionSecs  float64 `json:"position_secs"`
	DurationSecs  float64 `json:"duration_secs"`
	// false when its file was deleted (in Sonarr or from disk): it keeps its place and progress
	Available bool `json:"available"`
	// when it was last watched to the end, for telling what a rewatch has got through
	LastDoneAt *time.Time `json:"last_done_at"`
}

// LIGHT NOVEL
type LightNovelMetadata struct {
	Author       *string  `json:"author"`
	TotalVolumes *int     `json:"total_volumes"`
	Genres       []string `json:"genres"`
	Status       *string  `json:"status"`
}

type LightNovelVolume struct {
	ID             string   `json:"id"`
	VolumeNumber   int      `json:"volume_number"`
	Title          *string  `json:"title"`
	Completed      bool     `json:"completed"`
	ScrollPosition *float64 `json:"scroll_position"`
	AnchorBlock    *int     `json:"anchor_block"`
	AnchorChar     *int     `json:"anchor_char"`
	BookmarkBlock  *int     `json:"bookmark_block"`
	// when it was last read to the end, for telling what a reread has got through
	LastDoneAt *time.Time `json:"last_done_at"`
}

type LightNovelDetail struct {
	LightNovelMetadata
	Volumes []LightNovelVolume `json:"volumes"`
}

// MANGA
type MangaMetadata struct {
	MediaItemID   string   `json:"media_item_id"`
	TotalChapters *int     `json:"total_chapters"`
	Genres        []string `json:"genres"`
	Status        *string  `json:"status"`
	Author        *string  `json:"author"`
}

type MangaChapter struct {
	ID            string     `json:"id"`
	MediaItemID   string     `json:"media_item_id"`
	ChapterNumber float64    `json:"chapter_number"`
	Title         *string    `json:"title"`
	FilePath      *string    `json:"file_path"`
	PageCount     *int       `json:"page_count"`
	CreatedAt     *time.Time `json:"created_at"`
	Completed     bool       `json:"completed"`
	LastPageRead  *int       `json:"last_page_read"`
	// when it was last read to the end, for telling what a reread has got through
	LastDoneAt *time.Time `json:"last_done_at"`
}

type MangaProgress struct {
	UserID       string    `json:"user_id"`
	ChapterID    string    `json:"chapter_id"`
	MediaItemID  string    `json:"media_item_id"`
	LastPageRead *string   `json:"last_page_read"`
	Completed    bool      `json:"completed"`
	UpdatedAt    time.Time `json:"updated_at"`
}

type MangaDetail struct {
	MangaMetadata
	Chapters []MangaChapter `json:"chapters"`
}

// MOVIE
type MovieMetadata struct {
	RuntimeMins *int     `json:"runtime_mins"`
	Director    *string  `json:"director"`
	Genres      []string `json:"genres"`
	FilePath    *string  `json:"file_path"`
	// the current user's saved playback position
	PositionSecs float64 `json:"position_secs"`
	DurationSecs float64 `json:"duration_secs"`
}

// MUSIC
type MusicMetadata struct {
	Artist       string   `json:"artist"`
	TrackNumber  *int     `json:"track_number"`
	DurationSecs *int     `json:"duration_secs"`
	Genres       []string `json:"genres"`
}
