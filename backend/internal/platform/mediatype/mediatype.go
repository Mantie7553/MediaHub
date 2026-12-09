// Package mediatype holds what the media_items types have in common across handlers
package mediatype

// the two kinds of series: both come from Sonarr, live under TV Shows and have seasons of episodes.
// Anime also has AniList data, AniSkip times and season merging; regular shows don't
const (
	Anime = "anime"
	TV    = "tv"
)

// SeriesSQL lists the series types for a query: type IN (`+SeriesSQL+`)
const SeriesSQL = "'anime', 'tv'"

// IsSeries says whether a title of this type is a series of episodes
func IsSeries(mediaType string) bool {
	return mediaType == Anime || mediaType == TV
}
