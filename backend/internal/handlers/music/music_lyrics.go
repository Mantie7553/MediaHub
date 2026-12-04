package music

import (
	"database/sql"
	"errors"
	"net/http"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/lrclib"
	"github.com/Mantie7553/MediaHub/backend/internal/lyrics"
	"github.com/Mantie7553/MediaHub/backend/internal/musicfiles"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/cache"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
)

// how long a track LRCLIB had no lyrics for waits before it's looked up again, in case someone
// has added them since
const lyricsMissRetry = 7 * 24 * time.Hour

// the album downloads without one go into; LRCLIB wouldn't know it
const singlesAlbum = "Singles"

// lyricsFinder looks a track's lyrics up online
type lyricsFinder interface {
	Find(artist, title, album string, durationSecs int) (lrclib.Lyrics, error)
}

// LyricsResponse: a track's lyrics for the player. Lines is set when they are time-synced
type LyricsResponse struct {
	Lines        []lyrics.Line `json:"lines"`
	Plain        *string       `json:"plain"`
	Instrumental bool          `json:"instrumental"`
}

// stored: lyrics as kept in track_lyrics. Synced is LRC text
type stored struct {
	Plain        string
	Synced       string
	Instrumental bool
}

func (s stored) found() bool {
	return s.Plain != "" || s.Synced != "" || s.Instrumental
}

func (s stored) response() LyricsResponse {
	r := LyricsResponse{Instrumental: s.Instrumental}
	if s.Synced != "" {
		if lines := lyrics.ParseLRC(s.Synced); len(lines) > 0 {
			r.Lines = lines
		}
	}
	if s.Plain != "" {
		r.Plain = &s.Plain
	} else if s.Synced != "" {
		plain := lyrics.Plain(s.Synced)
		r.Plain = &plain
	}
	return r
}

// fromTags: lyrics read from a file's tags, which may be LRC saved as plain text
func fromTags(text string) stored {
	if lyrics.IsLRC(text) {
		return stored{Synced: text}
	}
	return stored{Plain: text}
}

/*
Function:	GetLyrics
Purpose:	a track's lyrics: the ones saved in its file, or else LRCLIB's. Either answer is kept, so
each track is looked up once
Params:
  - w: http response writer
  - r: http request, with the track's media item id in the path
*/
func (h *Handler) GetLyrics(w http.ResponseWriter, r *http.Request) {
	id, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}

	var (
		plain, synced sql.NullString
		instrumental  bool
		source        string
		fetchedAt     time.Time
	)
	err := h.db.QueryRow(
		`SELECT plain, synced, instrumental, source, fetched_at FROM track_lyrics WHERE media_item_id = $1`, id,
	).Scan(&plain, &synced, &instrumental, &source, &fetchedAt)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		utils.InternalError(w, err)
		return
	}
	if err == nil && (source != "none" || time.Since(fetchedAt) < lyricsMissRetry) {
		utils.JSON(w, stored{Plain: plain.String, Synced: synced.String, Instrumental: instrumental}.response())
		return
	}

	var (
		filePath, album sql.NullString
		title, artist   string
		duration        sql.NullInt64
	)
	err = h.db.QueryRow(
		`SELECT mm.file_path, mi.title, COALESCE(mm.artist, ''), a.title, mm.duration_secs
		FROM music_metadata mm
		JOIN media_items mi ON mi.id = mm.media_item_id
		LEFT JOIN albums a ON a.id = mm.album_id
		WHERE mm.media_item_id = $1`, id,
	).Scan(&filePath, &title, &artist, &album, &duration)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "track not found")
		return
	}
	if utils.InternalError(w, err) {
		return
	}

	found, source := stored{}, "none"
	if filePath.Valid {
		if text := musicfiles.ReadLyrics(cache.Disk().Local(filePath.String)); text != "" {
			found, source = fromTags(text), "tags"
		}
	}
	if !found.found() {
		albumName := album.String
		if albumName == singlesAlbum {
			albumName = ""
		}
		online, err := h.lyrics.Find(artist, title, albumName, int(duration.Int64))
		if err != nil {
			// not remembered as a miss, so the next look tries again
			logger.Error("looking up lyrics for track %s: %s", id, err.Error())
			utils.Error(w, http.StatusBadGateway, "lyrics are unavailable right now")
			return
		}
		if online.Found() {
			found, source = stored{Plain: online.Plain, Synced: online.Synced, Instrumental: online.Instrumental}, "lrclib"
		}
	}

	_, err = h.db.Exec(
		`INSERT INTO track_lyrics (media_item_id, plain, synced, instrumental, source, fetched_at)
		VALUES ($1, NULLIF($2, ''), NULLIF($3, ''), $4, $5, now())
		ON CONFLICT (media_item_id) DO UPDATE SET plain = EXCLUDED.plain, synced = EXCLUDED.synced,
			instrumental = EXCLUDED.instrumental, source = EXCLUDED.source, fetched_at = EXCLUDED.fetched_at`,
		id, found.Plain, found.Synced, found.Instrumental, source,
	)
	if err != nil {
		// the lyrics are still worth showing, they are just looked up again next time
		logger.Error("saving lyrics for track %s: %s", id, err.Error())
	}
	utils.JSON(w, found.response())
}
