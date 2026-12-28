package downloader

import (
	"database/sql"
	"fmt"
	"os"
	"path/filepath"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/ytdlp"
	"github.com/Mantie7553/MediaHub/backend/internal/notify"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
)

/*
Function:	Dispatch
Purpose:	Handle where and how media will be downloaded
Params:
  - db: a connection to the database
  - requestID: the id from the incoming request
  - mediaItemID: the id of the media to be downloaded
  - sourceURL: the url the media is coming from
  - mediaType: the type of media to download
  - externalID: the id from the external API/database (optional)
*/
func Dispatch(db *sql.DB, requestID string, mediaItemID string,
	sourceURL string, mediaType string, externalID *string) (string, error) {
	// an admin downloads these themselves: nothing to start
	if ByHand(mediaType) {
		logger.Info("Request %s of type %s is downloaded by hand, no job started", requestID, mediaType)
		return "", nil
	}

	mediaRoot := os.Getenv("MEDIA_ROOT")
	var dest string
	var handler string

	// set where to install media to and what will handle the downloading
	switch mediaType {
	case "anime", "tv":
		dest = filepath.Join(mediaRoot, "TV Shows")
		handler = "sonarr"
	case "movie":
		dest = filepath.Join(mediaRoot, "Movies")
		handler = "radarr"
	case "music_track":
		dest = filepath.Join(mediaRoot, "Music")
		handler = "ytdlp"
	case "manga":
		dest = filepath.Join(mediaRoot, "Manga")
		handler = "mangadex"
	default:
		dest = filepath.Join(mediaRoot, "Downloads")
		handler = "ytdlp"
	}

	// yt-dlp only ever gets a link rebuilt from a YouTube video id: whatever reached here (a
	// request saved before this check, an admin creating a job) can't pass it options or
	// point it at another site
	if handler == "ytdlp" {
		canonical, err := ytdlp.CanonicalURL(sourceURL)
		if err != nil {
			return "", err
		}
		sourceURL = canonical
	}

	// add a new download job to the database
	var jobID string
	err := db.QueryRow(
		`INSERT INTO download_jobs (request_id, media_item_id, source_url, destination_path, handler)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING id`,
		requestID, mediaItemID, sourceURL, dest, handler,
	).Scan(&jobID)

	if err != nil {
		return "", fmt.Errorf("insert job failed: %w", err)
	}
	logger.Info("Dispatched %s of type %s. Handled by %s", requestID, mediaType, handler)

	// Sonarr and Radarr couldn't take it: the job is failed with why, so it isn't left queued
	// forever, and the admins are told
	fail := func(reason string, err error) (string, error) {
		markFailed(db, jobID, reason)
		return "", err
	}

	// handle each of the different download clients
	switch handler {
	case "sonarr":
		// needs external ID
		if externalID == nil {
			return fail("the title has no external id to find it in Sonarr", fmt.Errorf("media item has no external_id"))
		}

		// connect to sonarr and start downloading
		sClient := arr.NewArrClient("SONARR_URL", "SONARR_API_KEY")

		var title string
		var knownTvdb sql.NullInt64
		err = db.QueryRow(`SELECT title, tvdb_id FROM media_items WHERE id = $1`, mediaItemID).Scan(&title, &knownTvdb)
		if err != nil {
			return fail(err.Error(), fmt.Errorf("failed to get title: %w", err))
		}

		// the series by its TVDB id when known, so a season's own name ("Nisemonogatari") can't
		// pick the wrong series
		term := title
		if knownTvdb.Valid {
			term = fmt.Sprintf("tvdb:%d", knownTvdb.Int64)
		}
		tvdbID, sonarrID, err := sClient.LookupSeries(term)
		if err != nil {
			return fail("Sonarr lookup failed: "+err.Error(), fmt.Errorf("sonarr lookup failed: %w", err))
		}

		var seriesID int
		if sonarrID > 0 {
			seriesID = sonarrID
		} else {
			profile, seriesType := seriesProfile(mediaType)
			seriesID, err = sClient.AddSeries(tvdbID, qualityProfile(sClient, profile), dest, title, seriesType)
			if err != nil {
				return fail("Sonarr: "+err.Error(), fmt.Errorf("internal server error"))
			}
		}

		// save the new content as a sonarr item in the database
		if _, err := db.Exec(
			`INSERT INTO sonarr_items (media_item_id, sonarr_series_id) 
			VALUES ($1, $2)
			ON CONFLICT (media_item_id) DO NOTHING`,
			mediaItemID, seriesID,
		); err != nil {
			logger.Error("failed to save sonarr_id %s", err.Error())
		}
		notify.JobDownloading(db, jobID)
		if _, err := db.Exec(
			`UPDATE media_items SET tvdb_id = $1 WHERE id = $2 AND tvdb_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM media_items o WHERE o.type IN ('anime', 'tv') AND o.tvdb_id = $1)`,
			tvdbID, mediaItemID,
		); err != nil {
			logger.Error("failed to save the TVDB id of %s: %s", title, err.Error())
		}

	case "radarr":
		var ref movieRef
		var knownTmdb, year sql.NullInt64
		var isAnime bool
		err = db.QueryRow(
			`SELECT title, tmdb_id, COALESCE(external_id, ''), COALESCE(external_source::text, ''),
			EXTRACT(YEAR FROM release_date)::int, is_anime
			FROM media_items WHERE id = $1`, mediaItemID,
		).Scan(&ref.Title, &knownTmdb, &ref.ExternalID, &ref.Source, &year, &isAnime)
		if err != nil {
			return fail(err.Error(), fmt.Errorf("failed to get movie: %w", err))
		}
		ref.TmdbID, ref.Year = int(knownTmdb.Int64), int(year.Int64)

		// a movie saved from search has an AniList id, not a TMDB id: Fribb's list or Radarr's
		// own search finds the TMDB id Radarr adds movies by
		maps, mapsErr := arr.LoadAnimeMaps()
		if mapsErr != nil {
			logger.Warn("anime maps unavailable for %s: %v", ref.Title, mapsErr)
		}
		rClient := arr.NewArrClient("RADARR_URL", "RADARR_API_KEY")
		tmdbID, movieID, err := resolveTmdbID(ref, maps.AnilistToTmdb, rClient.LookupMovies)
		if err != nil {
			return fail("couldn't find this movie's TMDB id: "+err.Error(), fmt.Errorf("radarr lookup failed: %w", err))
		}

		// Radarr may already have it, then it only needs a search; otherwise add it, which
		// searches too
		if movieID == 0 {
			movieID, err = rClient.AddMovie(tmdbID, qualityProfile(rClient, movieProfile(isAnime)), dest)
			if err != nil {
				return fail("Radarr: "+err.Error(), fmt.Errorf("internal server error"))
			}
		} else if err := searchExistingMovie(rClient, movieID); err != nil {
			// the movie is still in Radarr, so the request stands
			logger.Warn("couldn't have Radarr search for %s: %s", ref.Title, err.Error())
		}

		// save the content as a radarr item in the database
		if _, err := db.Exec(
			`INSERT INTO radarr_items (media_item_id, radarr_movie_id)
			VALUES ($1, $2)
			ON CONFLICT (media_item_id) DO NOTHING`,
			mediaItemID, movieID,
		); err != nil {
			logger.Error("failed to save radarr_id %s", err.Error())
		}
		notify.JobDownloading(db, jobID)
		if _, err := db.Exec(
			`UPDATE media_items SET tmdb_id = $1 WHERE id = $2 AND tmdb_id IS NULL
			AND NOT EXISTS (SELECT 1 FROM media_items o WHERE o.type = 'movie' AND o.tmdb_id = $1 AND o.id <> $2)`,
			tmdbID, mediaItemID,
		); err != nil {
			logger.Error("failed to save the TMDB id of %s: %s", ref.Title, err.Error())
		}

	case "mangadex":
		go RunMangaDex(db, jobID, mediaItemID, dest)

	// if it is not any of the above try downloading it with ytdlp
	default:
		go Run(db, jobID, mediaItemID)
	}

	// return the new id and no error
	return jobID, nil
}

/*
Function:	searchExistingMovie
Purpose:	have Radarr search for a movie it already has. One with a file, or one Radarr was told
not to monitor, is left alone
Params:
  - client: the Radarr client
  - movieID: the Radarr movie id
*/
func searchExistingMovie(client *arr.ArrClient, movieID int) error {
	// asked by id: a lookup result isn't sure to carry the file and monitored state
	movie, err := client.GetMovie(movieID)
	if err != nil {
		return err
	}
	if movie.HasFile || !movie.Monitored {
		return nil
	}
	return client.SearchMovie(movieID)
}

// a quality profile setting: the environment variable naming it and the name used when unset.
// An empty fallback means Sonarr's or Radarr's first profile
type profileSetting struct {
	envKey   string
	fallback string
}

// seriesProfile: the quality profile and Sonarr series type a series request is added with.
// Anime keeps the "Anime" profile the Docker bootstrap creates; regular shows use their own
func seriesProfile(mediaType string) (profileSetting, string) {
	if mediaType == "tv" {
		return profileSetting{"SONARR_TV_QUALITY_PROFILE", ""}, arr.SeriesTypeStandard
	}
	return profileSetting{"SONARR_QUALITY_PROFILE", "Anime"}, arr.SeriesTypeAnime
}

// movieProfile: the quality profile an anime or a regular movie is added with
func movieProfile(isAnime bool) profileSetting {
	if isAnime {
		return profileSetting{"RADARR_QUALITY_PROFILE", "Anime"}
	}
	return profileSetting{"RADARR_MOVIE_QUALITY_PROFILE", ""}
}

/*
Function:	qualityProfile
Purpose:	Quality profile id for new series / movies: the profile named in the setting's
environment variable, else its fallback name. Falls back to profile 1 if it doesn't exist
Params:
  - client: the Sonarr or Radarr client
  - setting: which profile to use
*/
func qualityProfile(client *arr.ArrClient, setting profileSetting) int {
	name := os.Getenv(setting.envKey)
	if name == "" {
		name = setting.fallback
	}
	if name == "" {
		return 1
	}
	id, err := client.QualityProfileID(name)
	if err != nil {
		logger.Warn("quality profile %q not usable (%s), using profile 1", name, err.Error())
		return 1
	}
	return id
}

// the message on a job the server was running when it stopped
const interruptedMessage = "interrupted by a server restart, request it again to finish"

/*
Function:	FailInterrupted
Purpose:	at startup, mark yt-dlp and MangaDex jobs still queued or downloading as failed.
They run inside this server, so nothing can still be working on them, and a job left
"downloading" would block deleting its title forever. Sonarr and Radarr jobs carry on in
their own apps and are left alone
Params:
  - db: a pointer to our database
*/
func FailInterrupted(db *sql.DB) (int64, error) {
	rows, err := db.Query(
		`UPDATE download_jobs
		SET status = 'failed', error_message = $1, completed_at = NOW()
		WHERE status IN ('queued', 'downloading') AND handler IN ('ytdlp', 'mangadex')
		RETURNING id`,
		interruptedMessage,
	)
	if err != nil {
		return 0, err
	}
	var ids []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			ids = append(ids, id)
		}
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, err
	}
	// the admins are told, after the rows are read so the lookups don't wait on them
	for _, id := range ids {
		notify.JobFailed(db, id, interruptedMessage)
	}
	return int64(len(ids)), nil
}
