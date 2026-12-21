package sync

import (
	"database/sql"
	"github.com/Mantie7553/MediaHub/backend/internal/introscan"
	"github.com/Mantie7553/MediaHub/backend/internal/metafill"
	"github.com/Mantie7553/MediaHub/backend/internal/subcache"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/anilist"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/mangadex"
	"github.com/Mantie7553/MediaHub/backend/internal/notify"
)

type Handler struct {
	db       *sql.DB
	sonarr   *arr.ArrClient
	radarr   *arr.ArrClient
	mangadex *mangadex.MangaDexClient
	anilist  *anilist.AnilistClient
	runner   runner
	items    keyedLocks // one sync of a series or movie at a time, webhook or full sync
	// tells users a title got parts that never had a file before
	arrived func(mediaItemID string, added int)
	// finds TV intros once a series' episodes are in, nil for none
	intros *introscan.Scanner
	// fills in details titles are missing after a full sync, nil for none
	fill *metafill.Filler
	// pulls a new movie's text subtitles out of the file, nil for none
	subs *subcache.Cache
}

/*
Function:	UseSubtitleCache
Purpose:	extract a movie's text subtitles when its file first arrives, so its first play
doesn't wait minutes for libass to read the whole file
*/
func (h *Handler) UseSubtitleCache(c *subcache.Cache) { h.subs = c }

/*
Function:	UseIntroScanner
Purpose:	queue intro scans after syncs: a series' after its webhook sync, and every title still
needing one after a full sync
*/
func (h *Handler) UseIntroScanner(s *introscan.Scanner) { h.intros = s }

/*
Function:	UseMetadataFill
Purpose:	fill in what titles are missing (genres, studios, directors, authors) as the last step of
a full sync, and from the admin's button
*/
func (h *Handler) UseMetadataFill(f *metafill.Filler) { h.fill = f }

func NewHandler(db *sql.DB) *Handler {
	return &Handler{
		db:       db,
		sonarr:   arr.NewArrClient("SONARR_URL", "SONARR_API_KEY"),
		radarr:   arr.NewArrClient("RADARR_URL", "RADARR_API_KEY"),
		mangadex: mangadex.NewMangaDexClient("MANGADEX_URL"),
		anilist:  anilist.NewAnilistClient(""),
		arrived:  func(id string, added int) { notify.TitleArrived(db, id, added) },
	}
}

/*
Function:	notifyAdded
Purpose:	tell users a title got new parts, when a sync found any. Parts whose file only came back
(downloaded again, a share mounted again, a rename) aren't counted: see first_file_at
Params:
  - mediaItemID: the title
  - added: how many of its parts had a file for the first time
*/
func (h *Handler) notifyAdded(mediaItemID string, added int) {
	if added > 0 && h.arrived != nil {
		h.arrived(mediaItemID, added)
	}
}
