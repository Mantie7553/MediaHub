package media

import (
	"archive/zip"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/activity"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/mangadex"
	"github.com/Mantie7553/MediaHub/backend/internal/covers"
	"github.com/Mantie7553/MediaHub/backend/internal/mangafiles"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/auth"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/cache"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
	"github.com/Mantie7553/MediaHub/backend/internal/tracking"
	"github.com/go-chi/chi/v5"
	"github.com/lib/pq"
)

type Handler struct {
	db *sql.DB
}

func NewHandler(db *sql.DB) *Handler {
	return &Handler{db: db}
}

/*
Function:	Upload
Purpose:	add a new media item
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) Upload(w http.ResponseWriter, r *http.Request) {
	var req uploadRequest
	if !utils.DecodeJSON(w, r, &req) {
		return
	}

	// check that the type and title were actually provided
	if req.Type == "" || req.Title == "" {
		utils.Error(w, http.StatusBadRequest, "type and title are required")
		return
	}

	// if adding music make sure an artist name was provided
	if req.Type == "music_track" && req.Artist == "" {
		utils.Error(w, http.StatusBadRequest, "artist is required for music_track")
		return
	}

	// confirm the release date is valid
	var releaseDate *time.Time
	if req.ReleaseDate != "" {
		t, err := time.Parse("2006-01-02", req.ReleaseDate)
		if err != nil {
			utils.Error(w, http.StatusBadRequest, "invalid release_date format, use YYYY-MM-DD")
			return
		}
		releaseDate = &t
	}

	tx, err := h.db.Begin()
	if utils.InternalError(w, err) {
		return
	}
	defer tx.Rollback()

	// add the new item to the database
	var mediaID string
	err = tx.QueryRow(
		`INSERT INTO media_items (type, title, description, cover_image_url, release_date, external_id, external_source)
		 VALUES ($1, $2, $3, $4, $5, $6, $7)
		 RETURNING id`,
		req.Type,
		req.Title,
		utils.NullString(req.Description),
		utils.NullString(req.CoverImageURL),
		releaseDate,
		utils.NullString(req.ExternalID),
		utils.NullString(req.ExternalSource),
	).Scan(&mediaID)
	if err != nil {
		if utils.IsUniqueViolation(err) {
			utils.Error(w, http.StatusConflict, "media item already exists")
			return
		}
		utils.Error(w, http.StatusInternalServerError, "internal server error")
		return
	}

	// add in the specific types metadata
	switch req.Type {
	case "anime", "tv":
		_, err = tx.Exec(
			`INSERT INTO anime_metadata (media_item_id, studio, status, genres)
			 VALUES ($1, $2, $3, $4)`,
			mediaID,
			utils.NullString(req.Studio),
			utils.NullString(req.Status),
			pq.Array(req.Genres),
		)
	case "movie":
		_, err = tx.Exec(
			`INSERT INTO movie_metadata (media_item_id, runtime_mins, director, genres)
			 VALUES ($1, $2, $3, $4)`,
			mediaID,
			utils.NullInt(req.RuntimeMins),
			utils.NullString(req.Director),
			pq.Array(req.Genres),
		)
	case "music_track":
		_, err = tx.Exec(
			`INSERT INTO music_metadata (media_item_id, artist, track_number, duration_secs, genres)
			 VALUES ($1, $2, $3, $4, $5)`,
			mediaID,
			req.Artist,
			utils.NullInt(req.TrackNumber),
			utils.NullInt(req.DurationSec),
			pq.Array(req.Genres),
		)
	case "manga":
		var (
			status        string
			genres        []string
			totalChapters int
		)

		if req.ExternalID != "" {
			client := mangadex.NewMangaDexClient("")
			manga, err := client.GetByID(req.ExternalID)
			if err != nil {
				logger.Warn("failed to fetch mangadex metadata for %s: %v", req.ExternalID, err)
			} else {
				status = manga.LibraryStatus()
				genres = manga.Genres()
				totalChapters = manga.TotalChapters()
			}
		}

		_, err = tx.Exec(
			`INSERT INTO manga_metadata (media_item_id, total_chapters, genres, status)
			VALUES ($1, $2, $3, $4)`,
			mediaID,
			utils.NullInt(&totalChapters),
			pq.Array(genres),
			utils.NullString(status),
		)

	default:
		utils.Error(w, http.StatusBadRequest, "invalid media type, must be one of: anime, tv, movie, music_track, manga")
		return
	}

	if utils.InternalError(w, err) {
		return
	}

	if utils.InternalError(w, tx.Commit()) {
		return
	}
	covers.LocalizeLater(h.db, mediaID, req.CoverImageURL)

	// return the id of the new item
	utils.JSON(w, map[string]string{"id": mediaID}, http.StatusCreated)
}

/*
Function:	GetAll
Purpose:	Get all media items from the database
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) GetAll(w http.ResponseWriter, r *http.Request) {
	// get the medias type from the URL
	mediaType := r.URL.Query().Get("type")
	available := r.URL.Query().Get("available")
	// anime=false leaves anime films off the Movies page, anime=true keeps only them
	anime := r.URL.Query().Get("anime")

	conditions := []string{}
	args := []any{}
	items := []MediaItem{}

	if mediaType != "" {
		conditions = append(conditions, fmt.Sprintf("mi.type = $%d", len(args)+1))
		args = append(args, mediaType)
	}

	if anime == "true" || anime == "false" {
		conditions = append(conditions, fmt.Sprintf("mi.is_anime = $%d", len(args)+1))
		args = append(args, anime == "true")
	}

	if available == "true" {
		conditions = append(conditions, `(EXISTS (SELECT 1 FROM sonarr_items WHERE media_item_id = mi.id)
		OR EXISTS (SELECT 1 FROM radarr_items WHERE media_item_id = mi.id)
		OR EXISTS (SELECT 1 FROM manga_chapters WHERE media_item_id = mi.id AND file_path IS NOT NULL)
		OR EXISTS (SELECT 1 FROM light_novel_volumes WHERE media_item_id = mi.id)
		OR EXISTS (SELECT 1 FROM music_metadata WHERE media_item_id = mi.id AND file_path IS NOT NULL))`)
	}

	queryString := `SELECT mi.id, mi.type, mi.title, mi.description, mi.cover_image_url, mi.release_date, mi.external_id, mi.external_source, mi.created_at, mm.artist, mi.is_anime
	FROM media_items mi
	LEFT JOIN music_metadata mm ON mm.media_item_id = mi.id`

	if len(conditions) > 0 {
		queryString += " WHERE " + strings.Join(conditions, " AND ")
	}

	rows, err := h.db.Query(queryString, args...)

	if utils.InternalError(w, err) {
		return
	}
	defer rows.Close()

	// map the rows to useable structs
	for rows.Next() {
		var item MediaItem
		err := rows.Scan(
			&item.ID, &item.Type, &item.Title, &item.Description,
			&item.CoverImageURL, &item.ReleaseDate, &item.ExternalID,
			&item.ExternalSource, &item.CreatedAt, &item.Artist, &item.IsAnime,
		)

		if utils.InternalError(w, err) {
			return
		}
		if utils.InternalError(w, auth.SignCoverURL(item.CoverImageURL, auth.GetUser(r).UserID)) {
			return
		}
		items = append(items, item)
	}

	if utils.InternalError(w, rows.Err()) {
		return
	}

	// return the items
	utils.JSON(w, items)
}

/*
Function:	GetSpecific
Purpose:	Get a specific media item from the database
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) GetSpecific(w http.ResponseWriter, r *http.Request) {
	user := auth.GetUser(r)
	// get the id from the URL
	mediaId, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	item := MediaItem{}
	lockedFields := []string{}

	queryString := `SELECT id, type, title, description, 
		cover_image_url, release_date, external_id, 
		external_source, created_at, locked_fields, is_anime
		FROM media_items WHERE id = $1`

	// look for the media item
	err := h.db.QueryRow(queryString, mediaId).Scan(
		&item.ID, &item.Type, &item.Title, &item.Description,
		&item.CoverImageURL, &item.ReleaseDate, &item.ExternalID,
		&item.ExternalSource, &item.CreatedAt, pq.Array(&lockedFields), &item.IsAnime,
	)

	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "not found")
		return
	}

	if utils.InternalError(w, err) {
		return
	}
	if utils.InternalError(w, auth.SignCoverURL(item.CoverImageURL, user.UserID)) {
		return
	}

	var metadata any

	// get the appropriate metadata for the media type
	switch item.Type {
	case "anime", "tv":
		var meta AnimeMetadata
		err := h.db.QueryRow(
			`SELECT am.studio, am.status, am.genres,
			mi.tvdb_id IS NOT NULL OR EXISTS (SELECT 1 FROM sonarr_items si WHERE si.media_item_id = mi.id)
			FROM media_items mi LEFT JOIN anime_metadata am ON am.media_item_id = mi.id
			WHERE mi.id = $1`,
			item.ID,
		).Scan(&meta.Studio, &meta.Status, pq.Array(&meta.Genres), &meta.InSeries)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		metadata = meta
	case "movie":
		var meta MovieMetadata
		err := h.db.QueryRow(
			`SELECT mm.runtime_mins, mm.director, mm.genres, mm.file_path,
			COALESCE(ump.position_secs, 0), COALESCE(ump.duration_secs, 0)
			FROM movie_metadata mm
			LEFT JOIN user_movie_progress ump ON ump.media_item_id = mm.media_item_id AND ump.user_id = $2
			WHERE mm.media_item_id = $1`,
			item.ID, user.UserID,
		).Scan(&meta.RuntimeMins, &meta.Director, pq.Array(&meta.Genres), &meta.FilePath,
			&meta.PositionSecs, &meta.DurationSecs)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		metadata = meta

	case "music_track":
		var meta MusicMetadata
		err := h.db.QueryRow(
			`SELECT artist, track_number, duration_secs, genres FROM music_metadata WHERE media_item_id = $1`,
			item.ID,
		).Scan(&meta.Artist, &meta.TrackNumber, &meta.DurationSecs, pq.Array(&meta.Genres))
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}
		metadata = meta
	case "manga":
		var meta MangaMetadata
		var chapters []MangaChapter
		err := h.db.QueryRow(
			`SELECT total_chapters, genres, status, author FROM manga_metadata WHERE media_item_id = $1`,
			item.ID,
		).Scan(&meta.TotalChapters, pq.Array(&meta.Genres), &meta.Status, &meta.Author)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}

		// also get the chapters for the manga
		rows, err := h.db.Query(
			`SELECT mc.id, mc.chapter_number, mc.title, mc.file_path, mc.page_count, mc.created_at,
			COALESCE(mp.completed, false),
			mp.last_page_read, mp.last_done_at
			FROM manga_chapters mc
			LEFT JOIN manga_progress mp ON mp.chapter_id = mc.id AND mp.user_id = $2
			WHERE mc.media_item_id = $1 ORDER BY mc.chapter_number`,
			item.ID, user.UserID,
		)
		if utils.InternalError(w, err) {
			return
		}
		defer rows.Close()

		// map those chapters to useable structs
		for rows.Next() {
			var chapter MangaChapter
			err := rows.Scan(
				&chapter.ID, &chapter.ChapterNumber, &chapter.Title,
				&chapter.FilePath, &chapter.PageCount, &chapter.CreatedAt,
				&chapter.Completed, &chapter.LastPageRead, &chapter.LastDoneAt,
			)

			if utils.InternalError(w, err) {
				return
			}
			chapters = append(chapters, chapter)
		}
		metadata = MangaDetail{MangaMetadata: meta, Chapters: chapters}

	case "light_novel":
		var meta LightNovelMetadata
		var volumes []LightNovelVolume

		err := h.db.QueryRow(
			`SELECT author, total_volumes, genres, status FROM light_novel_metadata WHERE media_item_id = $1`,
			item.ID,
		).Scan(&meta.Author, &meta.TotalVolumes, pq.Array(&meta.Genres), &meta.Status)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			utils.Error(w, http.StatusInternalServerError, "internal server error")
			return
		}

		volumeRows, err := h.db.Query(
			`SELECT lnv.id, lnv.volume_number, lnv.title,
			COALESCE(lnp.completed, false),
			COALESCE(lnp.scroll_position, 0),
			lnp.anchor_block, lnp.anchor_char, lnp.bookmark_block, lnp.last_done_at
			FROM light_novel_volumes lnv
			LEFT JOIN light_novel_progress lnp ON lnp.volume_id = lnv.id AND lnp.user_id = $2
			WHERE lnv.media_item_id = $1 ORDER BY lnv.volume_number`,
			item.ID, user.UserID,
		)
		if utils.InternalError(w, err) {
			return
		}
		defer volumeRows.Close()

		for volumeRows.Next() {
			var volume LightNovelVolume
			if err := volumeRows.Scan(&volume.ID, &volume.VolumeNumber, &volume.Title, &volume.Completed, &volume.ScrollPosition,
				&volume.AnchorBlock, &volume.AnchorChar, &volume.BookmarkBlock, &volume.LastDoneAt); utils.InternalError(w, err) {
				return
			}
			volumes = append(volumes, volume)
		}

		metadata = LightNovelDetail{LightNovelMetadata: meta, Volumes: volumes}
	}

	// return the item and its metadata
	utils.JSON(w, MediaItemDetail{MediaItem: item, LockedFields: lockedFields, Metadata: metadata})
}

/*
Function:	MangaProgress
Purpose:	Add progress tracking for specific manga chapters
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) MangaProgress(w http.ResponseWriter, r *http.Request) {
	var req progressRequest
	// get the chapter id from the URL parameters
	chapterId, ok := utils.UUIDParam(w, r, "chapterId")
	if !ok {
		return
	}
	// get the user info from the request
	user := auth.GetUser(r)

	// decode the incoming request, check that the structure is correct
	if !utils.DecodeJSON(w, r, &req) {
		return
	}

	auth.MarkActiveToday(h.db, user.UserID)

	// insert the progress
	_, err := h.db.Exec(
		`INSERT INTO manga_progress (user_id, chapter_id, media_item_id, last_page_read, completed, updated_at)
		VALUES ($1, $2, (SELECT media_item_id FROM manga_chapters WHERE id = $2), $3, $4, NOW())
		ON CONFLICT (user_id, chapter_id) DO UPDATE SET
		last_page_read = EXCLUDED.last_page_read,
		completed = manga_progress.completed OR EXCLUDED.completed,
		last_done_at = CASE WHEN EXCLUDED.completed THEN NOW() ELSE manga_progress.last_done_at END,
		updated_at = NOW()`,
		user.UserID, chapterId, req.LastPageRead, req.Completed,
	)

	if utils.InternalError(w, err) {
		return
	}

	// the reader saves every few pages, the status only moves when a chapter is finished. A chapter
	// already read stays read while it's read again from the start; only marking it unread clears it
	if req.Completed && utils.InternalError(w, tracking.SyncStatusOf(h.db, user.UserID, tracking.ChapterTitle, chapterId)) {
		return
	}

	// return no content
	w.WriteHeader(http.StatusNoContent)
}

/*
Function:	UpdateLightNovelProgress
Purpose:	Save how far a user is through a volume. The reader sends the paragraph and character
at the top of the screen with the percentage; a save without them (marking a volume read or
unread) jumps the position, so the old anchor and bookmark are cleared
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) UpdateLightNovelProgress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		ScrollPosition float64 `json:"scroll_position"`
		AnchorBlock    *int    `json:"anchor_block"`
		AnchorChar     *int    `json:"anchor_char"`
	}
	user := auth.GetUser(r)
	volumeId, ok := utils.UUIDParam(w, r, "volumeId")
	if !ok {
		return
	}

	if !utils.DecodeJSON(w, r, &req) {
		return
	}

	auth.MarkActiveToday(h.db, user.UserID)
	_, err := h.db.Exec(
		`INSERT INTO light_novel_progress (user_id, volume_id, media_item_id, scroll_position, anchor_block, anchor_char, updated_at)
        VALUES ($1, $2, (SELECT media_item_id FROM light_novel_volumes WHERE id = $2), $3, $4, $5, NOW())
        ON CONFLICT (user_id, volume_id) DO UPDATE SET
        scroll_position = $3, anchor_block = $4, anchor_char = $5,
        bookmark_block = CASE WHEN $4::int IS NULL THEN NULL ELSE light_novel_progress.bookmark_block END,
        updated_at = NOW()`,
		user.UserID, volumeId, req.ScrollPosition, req.AnchorBlock, req.AnchorChar,
	)

	if utils.InternalError(w, err) {
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

/*
Function:	UpdateLightNovelBookmark
Purpose:	Set or clear the paragraph a user's bookmark sits above in a volume, a null block clears it
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) UpdateLightNovelBookmark(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Block *int `json:"block"`
	}
	user := auth.GetUser(r)
	volumeId, ok := utils.UUIDParam(w, r, "volumeId")
	if !ok {
		return
	}

	if !utils.DecodeJSON(w, r, &req) {
		return
	}
	if req.Block != nil && *req.Block < 0 {
		utils.Error(w, http.StatusBadRequest, "block must not be negative")
		return
	}

	_, err := h.db.Exec(
		`INSERT INTO light_novel_progress (user_id, volume_id, media_item_id, bookmark_block, updated_at)
        VALUES ($1, $2, (SELECT media_item_id FROM light_novel_volumes WHERE id = $2), $3, NOW())
        ON CONFLICT (user_id, volume_id) DO UPDATE SET bookmark_block = $3, updated_at = NOW()`,
		user.UserID, volumeId, req.Block,
	)

	if utils.InternalError(w, err) {
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

/*
Function:	ServePage
Purpose:	Get a specific page for a manga chapter
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) ServePage(w http.ResponseWriter, r *http.Request) {
	var fPath string
	// get the chapters id from the URL parameters
	chapterId, ok := utils.UUIDParam(w, r, "chapterId")
	if !ok {
		return
	}
	// get the page number from the URL parameters
	pageNum, err := strconv.Atoi(chi.URLParam(r, "pageNum"))

	if utils.InternalError(w, err) {
		return
	}

	// find the file path for the page
	err = h.db.QueryRow(
		`SELECT file_path FROM manga_chapters WHERE id = $1`,
		chapterId,
	).Scan(&fPath)

	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "chapter not found")
		return
	}
	if utils.InternalError(w, err) {
		return
	}

	// open the file for reading, from the local copy once there is one
	reader, err := zip.OpenReader(cache.Disk().Local(fPath))
	if utils.InternalError(w, err) {
		return
	}
	defer reader.Close()

	// only the images count as pages: imported archives can hold ComicInfo.xml and folders
	pages := mangafiles.Pages(&reader.Reader)

	// check that the page number is in bounds
	if pageNum < 0 || pageNum >= len(pages) {
		utils.Error(w, http.StatusNotFound, "page not found")
		return
	}

	// read the page
	entry := pages[pageNum]
	ct := mangafiles.ImageType(entry.Name)

	f, err := entry.Open()
	if utils.InternalError(w, err) {
		return
	}
	defer f.Close()

	w.Header().Set("Content-Type", ct)
	// a chapter's pages don't change, so turning back to one doesn't fetch it again
	w.Header().Set("Cache-Control", "private, max-age=86400")
	io.Copy(w, f)
}

func (h *Handler) ServeVolume(w http.ResponseWriter, r *http.Request) {
	volumeId, ok := utils.UUIDParam(w, r, "volumeId")
	if !ok {
		return
	}
	id, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}

	var filePath string
	err := h.db.QueryRow(
		`SELECT file_path FROM light_novel_volumes WHERE id = $1`,
		volumeId,
	).Scan(&filePath)

	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "volume not found")
		return
	}
	if utils.InternalError(w, err) {
		return
	}

	zr, err := zip.OpenReader(cache.Disk().Local(filePath))
	if utils.InternalError(w, err) {
		return
	}
	defer zr.Close()

	// find OPF path from container.xml
	opfPath := ""
	for _, f := range zr.File {
		if f.Name != "META-INF/container.xml" {
			continue
		}
		rc, err := f.Open()
		if utils.InternalError(w, err) {
			return
		}
		containerContent, err := io.ReadAll(rc)
		rc.Close()
		if utils.InternalError(w, err) {
			return
		}
		pathRe := regexp.MustCompile(`full-path="([^"]+)"`)
		if m := pathRe.FindSubmatch(containerContent); m != nil {
			opfPath = string(m[1])
		}
		break
	}
	if opfPath == "" {
		utils.Error(w, http.StatusInternalServerError, "could not locate OPF in epub")
		return
	}

	var opfContent []byte
	for _, f := range zr.File {
		if f.Name == opfPath {
			rc, err := f.Open()
			if utils.InternalError(w, err) {
				return
			}
			opfContent, err = io.ReadAll(rc)
			rc.Close()
			if utils.InternalError(w, err) {
				return
			}
			break
		}
	}

	if opfContent == nil {
		utils.Error(w, http.StatusInternalServerError, "content.opf not found in epub")
		return
	}

	// extract href values from manifest by id
	manifestHrefs := map[string]string{}
	opfStr := string(opfContent)
	itemRe := regexp.MustCompile(`<item\s[^>]*\bid="([^"]+)"[^>]*\bhref="([^"]+)"`)
	altItemRe := regexp.MustCompile(`<item\s[^>]*\bhref="([^"]+)"[^>]*\bid="([^"]+)"`)

	for _, match := range itemRe.FindAllStringSubmatch(opfStr, -1) {
		manifestHrefs[match[1]] = match[2]
	}
	for _, match := range altItemRe.FindAllStringSubmatch(opfStr, -1) {
		manifestHrefs[match[2]] = match[1]
	}

	// extract spine order
	spineRe := regexp.MustCompile(`<itemref\s+idref="([^"]+)"`)
	var spineIDs []string
	for _, match := range spineRe.FindAllStringSubmatch(opfStr, -1) {
		spineIDs = append(spineIDs, match[1])
	}

	// entries to skip
	skip := map[string]bool{
		"cover": true, "toc": true, "copyright": true, "signup": true,
	}

	// build a lookup from filename to zip entry
	zipEntries := map[string]*zip.File{}
	for _, f := range zr.File {
		zipEntries[f.Name] = f
	}

	// images are loaded by <img> tags without the Bearer header, so sign them for this volume
	imageToken, err := auth.GenerateMediaToken(auth.GetUser(r).UserID, auth.MediaScope{
		MediaType: "light_novel",
		MediaID:   id,
		VolumeID:  volumeId,
	})
	if utils.InternalError(w, err) {
		return
	}
	imageQuery := "?" + auth.MediaTokenParam + "=" + url.QueryEscape(imageToken)
	imgSrcRe := regexp.MustCompile(`src="(?:\.\./)?[Ii]mages/([^"]+)"`)
	imgSrc := fmt.Sprintf(`src="/api/light-novels/%s/volumes/%s/images/${1}%s"`, id, volumeId, imageQuery)

	var body strings.Builder
	body.WriteString(`<!DOCTYPE html><html><body style="max-width:720px;margin:0 auto;padding:1rem;font-family:serif;line-height:1.8;">`)

	for _, spineID := range spineIDs {
		href, ok := manifestHrefs[spineID]
		if !ok {
			continue
		}

		base := strings.TrimSuffix(filepath.Base(href), filepath.Ext(href))
		if skip[base] {
			continue
		}

		entryPath := "OEBPS/" + href
		f, ok := zipEntries[entryPath]
		if !ok {
			continue
		}

		rc, err := f.Open()
		if err != nil {
			continue
		}
		content, err := io.ReadAll(rc)
		rc.Close()
		if err != nil {
			continue
		}

		// extract just the body content
		html := string(content)
		bodyStart := strings.Index(html, "<body")
		bodyEnd := strings.LastIndex(html, "</body>")
		if bodyStart != -1 && bodyEnd != -1 {
			// find the end of the opening body tag
			tagEnd := strings.Index(html[bodyStart:], ">")
			html = html[bodyStart+tagEnd+1 : bodyEnd]
		}

		// rewrite image paths
		html = imgSrcRe.ReplaceAllString(html, imgSrc)

		body.WriteString(html)
		body.WriteString(`<div style="height:1px;background:#333;margin:2rem 0;"></div>`)
	}

	body.WriteString(`</body></html>`)

	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Write([]byte(body.String()))
}

func (h *Handler) ServeVolumeImage(w http.ResponseWriter, r *http.Request) {
	volumeId, ok := utils.UUIDParam(w, r, "volumeId")
	if !ok {
		return
	}
	imageName := chi.URLParam(r, "imageName")

	if !utils.SafeFileName(imageName) {
		utils.Error(w, http.StatusBadRequest, "invalid image name")
		return
	}

	var filePath string
	err := h.db.QueryRow(
		`SELECT file_path FROM light_novel_volumes WHERE id = $1`,
		volumeId,
	).Scan(&filePath)

	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "volume not found")
		return
	}
	if utils.InternalError(w, err) {
		return
	}

	zr, err := zip.OpenReader(cache.Disk().Local(filePath))
	if utils.InternalError(w, err) {
		return
	}
	defer zr.Close()

	for _, f := range zr.File {
		if filepath.Base(f.Name) != imageName {
			continue
		}

		rc, err := f.Open()
		if utils.InternalError(w, err) {
			return
		}
		defer rc.Close()

		contentTypes := map[string]string{
			".jpg":  "image/jpeg",
			".jpeg": "image/jpeg",
			".png":  "image/png",
			".webp": "image/webp",
			".gif":  "image/gif",
		}
		ct, ok := contentTypes[strings.ToLower(filepath.Ext(imageName))]
		if !ok {
			ct = "application/octet-stream"
		}

		w.Header().Set("Content-Type", ct)
		w.Header().Set("Cache-Control", "private, max-age=86400")
		io.Copy(w, rc)
		return
	}

	utils.Error(w, http.StatusNotFound, "image not found in archive")
}

func (h *Handler) GetEpisodes(w http.ResponseWriter, r *http.Request) {
	user := auth.GetUser(r)
	mediaID, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}
	episodes := []Episode{}

	rows, err := h.db.Query(
		`SELECT e.id, e.season_number, e.episode_number, e.title, e.title_locked,
		COALESCE(uap.watched, false),
		COALESCE(uep.position_secs, 0),
		COALESCE(uep.duration_secs, 0),
		COALESCE(e.file_path, '') <> '',
		uap.last_done_at
		FROM episodes e
		LEFT JOIN user_anime_progress uap ON uap.episode_id = e.id AND uap.user_id = $2
		LEFT JOIN user_episode_progress uep ON uep.episode_id = e.id AND uep.user_id = $2
		WHERE e.media_item_id = $1
		ORDER BY e.season_number, e.episode_number`,
		mediaID, user.UserID,
	)
	if utils.InternalError(w, err) {
		return
	}
	defer rows.Close()

	for rows.Next() {
		var ep Episode
		if err := rows.Scan(&ep.ID, &ep.SeasonNumber, &ep.EpisodeNumber, &ep.Title, &ep.TitleLocked, &ep.Watched, &ep.PositionSecs, &ep.DurationSecs, &ep.Available, &ep.LastDoneAt); err != nil {
			utils.InternalError(w, err)
			return
		}
		episodes = append(episodes, ep)
	}

	if utils.InternalError(w, rows.Err()) {
		return
	}

	utils.JSON(w, episodes)
}

/*
Function:	UpdateEpisodeProgress
Purpose:	Save the current user's playback position in an episode, and how long they watched
since the last save. Reaching the end marks the episode watched
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) UpdateEpisodeProgress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PositionSecs float64 `json:"position_secs"`
		DurationSecs float64 `json:"duration_secs"`
		WatchedSecs  float64 `json:"watched_secs"`
	}
	user := auth.GetUser(r)
	episodeId, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}

	if !utils.DecodeJSON(w, r, &req) {
		return
	}

	_, err := h.db.Exec(
		`INSERT INTO user_episode_progress (user_id, episode_id, position_secs, duration_secs, updated_at)
        VALUES ($1, $2, $3, $4, NOW())
        ON CONFLICT (user_id, episode_id) DO UPDATE SET
        position_secs = $3, duration_secs = $4, updated_at = NOW()`,
		user.UserID, episodeId, req.PositionSecs, req.DurationSecs,
	)

	if utils.InternalError(w, err) {
		return
	}

	// as if the box was ticked; one already ticked keeps when it was first watched, and counts as
	// watched again for a rewatch
	switch {
	case reachedEnd(req.PositionSecs, req.DurationSecs):
		_, err = h.db.Exec(
			`INSERT INTO user_anime_progress (user_id, episode_id, watched, watched_at)
			VALUES ($1, $2, true, NOW())
			ON CONFLICT (user_id, episode_id) DO UPDATE SET watched = true,
			watched_at = CASE WHEN user_anime_progress.watched THEN user_anime_progress.watched_at ELSE NOW() END,
			last_done_at = NOW()`,
			user.UserID, episodeId,
		)
		if utils.InternalError(w, err) {
			return
		}
		if utils.InternalError(w, tracking.SyncStatusOf(h.db, user.UserID, tracking.EpisodeTitle, episodeId)) {
			return
		}
	case tracking.InCredits(req.PositionSecs, req.DurationSecs):
		// stopping in the credits finishes the episode for a rewatch, as on the Continue row
		if utils.InternalError(w, tracking.FinishRunOf(h.db, user.UserID, tracking.EpisodeTitle, episodeId)) {
			return
		}
	}

	err = h.recordWatching(user.UserID, `SELECT media_item_id FROM episodes WHERE id = $2`, episodeId, req.WatchedSecs)
	if utils.InternalError(w, err) {
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

/*
Function:	UpdateMovieProgress
Purpose:	Save the current user's playback position in a movie, and how long they watched
since the last save
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) UpdateMovieProgress(w http.ResponseWriter, r *http.Request) {
	var req struct {
		PositionSecs float64 `json:"position_secs"`
		DurationSecs float64 `json:"duration_secs"`
		WatchedSecs  float64 `json:"watched_secs"`
	}
	user := auth.GetUser(r)
	movieId, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}

	if !utils.DecodeJSON(w, r, &req) {
		return
	}

	res, err := h.db.Exec(
		`INSERT INTO user_movie_progress (user_id, media_item_id, position_secs, duration_secs, updated_at)
		SELECT $1, media_item_id, $3, $4, NOW() FROM movie_metadata WHERE media_item_id = $2
		ON CONFLICT (user_id, media_item_id) DO UPDATE SET
		position_secs = $3, duration_secs = $4, updated_at = NOW()`,
		user.UserID, movieId, req.PositionSecs, req.DurationSecs,
	)
	if utils.InternalError(w, err) {
		return
	}
	if n, _ := res.RowsAffected(); n == 0 {
		utils.Error(w, http.StatusNotFound, "movie not found")
		return
	}
	// into the credits of a movie being watched again counts the rewatch
	if tracking.InCredits(req.PositionSecs, req.DurationSecs) {
		if _, err := tracking.FinishRun(h.db, user.UserID, movieId); utils.InternalError(w, err) {
			return
		}
	}

	err = h.recordWatching(user.UserID, `SELECT media_item_id FROM movie_metadata WHERE media_item_id = $2`, movieId, req.WatchedSecs)
	if utils.InternalError(w, err) {
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

// how close to the end of an episode counts as having watched it
const endedWithinSecs = 10

/*
Function:	reachedEnd
Purpose:	whether a saved position is in the last few seconds of the video
Params:
  - position: the playback position in seconds
  - duration: the video's length in seconds, 0 when the player didn't know it
*/
func reachedEnd(position, duration float64) bool {
	return duration > 0 && position > 0 && position >= duration-endedWithinSecs
}

// the most watching one progress save can add. The player saves every few seconds, so more
// is a client counting wrong (or lying) rather than watching
const maxWatchedPerSave = 30

/*
Function:	watchedSeconds
Purpose:	how much of a progress save's watched_secs to count: nothing for a bad value, and no
more than maxWatchedPerSave
Params:
  - secs: the seconds the player says were watched since its last save
*/
func watchedSeconds(secs float64) float64 {
	return activity.Counted(secs, maxWatchedPerSave)
}

/*
Function:	recordWatching
Purpose:	add time watched to the title's total for today, for Insights and personal stats, and mark the user active
Params:
  - userID: the user watching
  - titleQuery: SQL selecting the media_item_id of what's watched, from its id as $2
  - id: the episode or movie id
  - watched: seconds watched since the last save
*/
func (h *Handler) recordWatching(userID, titleQuery, id string, watched float64) error {
	auth.MarkActiveToday(h.db, userID)
	return activity.Add(h.db, activity.Watch, userID, titleQuery, id, watchedSeconds(watched))
}

func (h *Handler) MarkChapterRead(w http.ResponseWriter, r *http.Request) {
	var req markReadRequest
	user := auth.GetUser(r)
	chapterId, ok := utils.UUIDParam(w, r, "chapterId")
	if !ok {
		return
	}

	if !utils.DecodeJSON(w, r, &req) {
		return
	}

	_, err := h.db.Exec(
		`INSERT INTO manga_progress (user_id, chapter_id, media_item_id, completed, updated_at)
		VALUES ($1, $2, (SELECT media_item_id FROM manga_chapters WHERE id = $2), $3, NOW())
		ON CONFLICT (user_id, chapter_id) DO UPDATE SET completed = $3,
		last_done_at = CASE WHEN $3 THEN NOW() END, updated_at = NOW()`,
		user.UserID, chapterId, req.Read,
	)

	if utils.InternalError(w, err) {
		return
	}

	if utils.InternalError(w, tracking.SyncStatusOf(h.db, user.UserID, tracking.ChapterTitle, chapterId)) {
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) MarkMangaRead(w http.ResponseWriter, r *http.Request) {
	var req markReadRequest
	user := auth.GetUser(r)
	mediaId, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}

	if !utils.DecodeJSON(w, r, &req) {
		return
	}

	_, err := h.db.Exec(
		`INSERT INTO manga_progress (user_id, chapter_id, media_item_id, completed, updated_at)
		SELECT $1, id, media_item_id, $2, NOW() FROM manga_chapters WHERE media_item_id = $3
		ON CONFLICT (user_id, chapter_id) DO UPDATE SET completed = $2,
		last_done_at = CASE WHEN $2 THEN NOW() END, updated_at = NOW()`,
		user.UserID, req.Read, mediaId,
	)

	if utils.InternalError(w, err) {
		return
	}

	if utils.InternalError(w, tracking.SyncStatus(h.db, user.UserID, mediaId)) {
		return
	}

	w.WriteHeader(http.StatusNoContent)

}

func (h *Handler) MarkVolumeRead(w http.ResponseWriter, r *http.Request) {
	var req markReadRequest
	user := auth.GetUser(r)
	volumeId, ok := utils.UUIDParam(w, r, "volumeId")
	if !ok {
		return
	}

	if !utils.DecodeJSON(w, r, &req) {
		return
	}

	_, err := h.db.Exec(
		`INSERT INTO light_novel_progress (user_id, volume_id, media_item_id, completed, updated_at)
		VALUES ($1, $2, (SELECT media_item_id FROM light_novel_volumes WHERE id = $2), $3, NOW())
		ON CONFLICT (user_id, volume_id) DO UPDATE SET completed = $3,
		last_done_at = CASE WHEN $3 THEN NOW() END, updated_at = NOW()`,
		user.UserID, volumeId, req.Read,
	)

	if utils.InternalError(w, err) {
		return
	}

	if utils.InternalError(w, tracking.SyncStatusOf(h.db, user.UserID, tracking.VolumeTitle, volumeId)) {
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) MarkLightNovelRead(w http.ResponseWriter, r *http.Request) {
	var req markReadRequest
	user := auth.GetUser(r)
	mediaId, ok := utils.UUIDParam(w, r, "id")
	if !ok {
		return
	}

	if !utils.DecodeJSON(w, r, &req) {
		return
	}

	_, err := h.db.Exec(
		`INSERT INTO light_novel_progress (user_id, volume_id, media_item_id, completed, updated_at)
		SELECT $1, id, media_item_id, $2, NOW() FROM light_novel_volumes WHERE media_item_id = $3
		ON CONFLICT (user_id, volume_id) DO UPDATE SET completed = $2,
		last_done_at = CASE WHEN $2 THEN NOW() END, updated_at = NOW()`,
		user.UserID, req.Read, mediaId,
	)

	if utils.InternalError(w, err) {
		return
	}

	if utils.InternalError(w, tracking.SyncStatus(h.db, user.UserID, mediaId)) {
		return
	}

	w.WriteHeader(http.StatusNoContent)

}

func (h *Handler) ProxyCover(w http.ResponseWriter, r *http.Request) {
	rawURL := r.URL.Query().Get("url")
	if rawURL == "" {
		utils.Error(w, http.StatusBadRequest, "url parameter required")
		return
	}

	coverURL, ok := parseCoverURL(rawURL)
	if !ok {
		utils.Error(w, http.StatusBadRequest, "invalid url")
		return
	}

	// kept on disk after the first fetch: Discover shows the same covers to everyone
	data, err := cache.Disk().Remote(coverURL.String(), func() ([]byte, error) {
		return fetchCover(coverURL.String())
	})
	if err != nil {
		utils.Error(w, http.StatusBadGateway, "failed to fetch image")
		return
	}

	w.Header().Set("Content-Type", http.DetectContentType(data))
	w.Header().Set("Cache-Control", "public, max-age=604800")
	w.Write(data)
}

/*
Function:	fetchCover
Purpose:	download a cover image, refusing anything that isn't an image or is too large
Params:
  - coverURL: an allowed MangaDex uploads URL
*/
func fetchCover(coverURL string) ([]byte, error) {
	resp, err := coverClient.Get(coverURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	return covers.ReadImage(resp)
}

const coverHost = "uploads.mangadex.org"

var coverClient = &http.Client{
	Timeout:       15 * time.Second,
	CheckRedirect: sameHostRedirects,
}

/*
Function:	parseCoverURL
Purpose:	only allow https URLs on the exact MangaDex uploads host
Params:
  - raw: the url from the query string
*/
func parseCoverURL(raw string) (*url.URL, bool) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != coverHost || u.User != nil {
		return nil, false
	}
	return u, true
}

/*
Function:	sameHostRedirects
Purpose:	http.Client redirect policy that never leaves the original scheme and host
Params:
  - req: the redirect about to be followed
  - via: the requests made so far, oldest first
*/
func sameHostRedirects(req *http.Request, via []*http.Request) error {
	if len(via) >= 3 {
		return fmt.Errorf("too many redirects")
	}
	if req.URL.Scheme != via[0].URL.Scheme || req.URL.Host != via[0].URL.Host {
		return fmt.Errorf("redirect to %s not allowed", req.URL.Host)
	}
	return nil
}
