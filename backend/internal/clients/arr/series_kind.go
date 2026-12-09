package arr

// Sonarr's series types MediaHub adds series with
const (
	// searches by absolute episode number, how most anime releases are named
	SeriesTypeAnime = "anime"
	// searches by season and episode, how regular shows are named
	SeriesTypeStandard = "standard"
)

/*
Function:	IsAnimeSeries
Purpose:	whether a Sonarr series is anime: Fribb (or an admin link laid over it) places an AniList
entry in it, or it was added to Sonarr as an anime series. Everything else is a regular show
Params:
  - s: the series from Sonarr
  - maps: Fribb's anime list with the admin links
*/
func IsAnimeSeries(s SonarrSeries, maps AnimeMaps) bool {
	if s.SeriesType == SeriesTypeAnime {
		return true
	}
	if s.TvdbID <= 0 {
		return false
	}
	if id, ok := maps.TvdbToAnilist[s.TvdbID]; ok && id > 0 {
		return true
	}
	return len(maps.ShowSeasons[s.TvdbID]) > 0
}

// Loaded says whether the maps hold Fribb's list. Without it every series not added as anime
// would look like a regular show, so nothing is moved from anime to TV
func (m AnimeMaps) Loaded() bool {
	return len(m.TvdbToAnilist) > 0
}

/*
Function:	LooksAnime
Purpose:	whether a film made in a language with this name and these genres is anime: Japanese
animation. Fribb's list misses many films (no TMDB id, or the id of their TV series), so this
catches those
Params:
  - language: the original language's name ("Japanese") or ISO code ("ja")
  - genres: the film's genre names
*/
func LooksAnime(language string, genres []string) bool {
	if language != "Japanese" && language != "ja" {
		return false
	}
	for _, g := range genres {
		if g == "Animation" {
			return true
		}
	}
	return false
}

// IsAnime says whether a Radarr movie is anime: Fribb's list maps it to AniList, or it is
// Japanese animation
func (m RadarrMovie) IsAnime(maps AnimeMaps) bool {
	if id, ok := maps.TmdbToAnilist[m.TmdbID]; m.TmdbID > 0 && ok && id > 0 {
		return true
	}
	return LooksAnime(m.OriginalLanguage.Name, m.Genres)
}
