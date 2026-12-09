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
