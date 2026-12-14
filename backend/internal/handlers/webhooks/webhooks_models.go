package webhooks

// the fields MediaHub reads of Sonarr's webhook events (Grab, Download, Rename,
// EpisodeFileDelete, SeriesDelete, Test, ...)
type sonarrPayload struct {
	EventType    string          `json:"eventType"`
	Series       sonarrSeries    `json:"series"`
	Episodes     []sonarrEpisode `json:"episodes"`
	DeleteReason string          `json:"deleteReason"`
	// a Download replacing a file it already had
	IsUpgrade   bool        `json:"isUpgrade"`
	EpisodeFile webhookFile `json:"episodeFile"`
}

// the file a Download brought
type webhookFile struct {
	// its quality's name, "Bluray-1080p"
	Quality string `json:"quality"`
}

type sonarrSeries struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}

type sonarrEpisode struct {
	ID            int `json:"id"`
	SeasonNumber  int `json:"seasonNumber"`
	EpisodeNumber int `json:"episodeNumber"`
}

// the fields MediaHub reads of Radarr's webhook events (Grab, Download, Rename,
// MovieFileDelete, MovieDelete, Test, ...)
type radarrPayload struct {
	EventType    string      `json:"eventType"`
	Movie        radarrMovie `json:"movie"`
	DeleteReason string      `json:"deleteReason"`
	// a Download replacing a file it already had
	IsUpgrade bool        `json:"isUpgrade"`
	MovieFile webhookFile `json:"movieFile"`
}

type radarrMovie struct {
	ID    int    `json:"id"`
	Title string `json:"title"`
}
