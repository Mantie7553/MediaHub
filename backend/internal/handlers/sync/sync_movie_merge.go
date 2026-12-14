package sync

import (
	"errors"
	"net/http"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
	"github.com/Mantie7553/MediaHub/backend/internal/moviemerge"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
)

type movieMergeRequest struct {
	// the movie titles to fold into one, two or more
	IDs []string `json:"ids"`
}

/*
Function:	GetMovies
Purpose:	every movie in the library, as the merge sees them, to pick one to merge with
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the front end
*/
func (h *Handler) GetMovies(w http.ResponseWriter, r *http.Request) {
	movies, err := moviemerge.Load(h.db, nil)
	if utils.InternalError(w, err) {
		return
	}
	utils.JSON(w, movies)
}

/*
Function:	GetMovieMerges
Purpose:	the films with more than one movie title (one saved from AniList beside Radarr's, say),
and the title each would keep. A dry run: changes nothing
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the front end
*/
func (h *Handler) GetMovieMerges(w http.ResponseWriter, r *http.Request) {
	groups, err := moviemerge.Find(h.db, arr.AnimeShows().Maps().AnilistToTmdb)
	if utils.InternalError(w, err) {
		return
	}
	if groups == nil {
		groups = []moviemerge.Group{}
	}
	utils.JSON(w, groups)
}

/*
Function:	MergeMovies
Purpose:	fold the movie titles asked for into one, carrying everyone's status, ratings, progress,
wishlist and collections over. Refused while a library sync is running
Params:
  - w: http response writer to respond to the front end
  - r: http request with the movies' ids
*/
func (h *Handler) MergeMovies(w http.ResponseWriter, r *http.Request) {
	var req movieMergeRequest
	if !utils.DecodeJSON(w, r, &req) {
		return
	}
	for _, id := range req.IDs {
		if !utils.IsUUID(id) {
			utils.Error(w, http.StatusBadRequest, "not a movie id: "+id)
			return
		}
	}
	if h.syncRunning() {
		utils.Error(w, http.StatusConflict, "a library sync is running, merge once it's done")
		return
	}
	group, err := moviemerge.Merge(h.db, req.IDs)
	var refused moviemerge.ErrNotMergeable
	if errors.As(err, &refused) {
		utils.Error(w, http.StatusBadRequest, refused.Reason)
		return
	}
	if utils.InternalError(w, err) {
		return
	}
	utils.JSON(w, group)
}
