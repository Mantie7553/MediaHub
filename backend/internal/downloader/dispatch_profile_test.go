package downloader

import (
	"testing"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
)

func TestSeriesProfile(t *testing.T) {
	profile, seriesType := seriesProfile("anime")
	if profile != (profileSetting{"SONARR_QUALITY_PROFILE", "Anime"}) || seriesType != arr.SeriesTypeAnime {
		t.Errorf("anime = %+v, %s", profile, seriesType)
	}
	profile, seriesType = seriesProfile("tv")
	if profile != (profileSetting{"SONARR_TV_QUALITY_PROFILE", ""}) || seriesType != arr.SeriesTypeStandard {
		t.Errorf("tv = %+v, %s", profile, seriesType)
	}
}

func TestMovieProfile(t *testing.T) {
	if got := movieProfile(true); got != (profileSetting{"RADARR_QUALITY_PROFILE", "Anime"}) {
		t.Errorf("anime movie = %+v", got)
	}
	if got := movieProfile(false); got != (profileSetting{"RADARR_MOVIE_QUALITY_PROFILE", ""}) {
		t.Errorf("regular movie = %+v", got)
	}
}

func TestQualityProfileWithoutNameIsFirst(t *testing.T) {
	t.Setenv("SONARR_TV_QUALITY_PROFILE", "")
	// no name to look up: the client is never asked
	if got := qualityProfile(nil, profileSetting{"SONARR_TV_QUALITY_PROFILE", ""}); got != 1 {
		t.Errorf("qualityProfile = %d, want 1", got)
	}
}
