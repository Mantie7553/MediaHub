package sync

import (
	"net/http"

	"github.com/Mantie7553/MediaHub/backend/internal/metafill"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
)

/*
Function:	GetMetadataCoverage
Purpose:	GET /admin/metadata/coverage: for each type, how many titles lack the genres, studios,
directors, authors and lengths stats group by, with some of each
*/
func (h *Handler) GetMetadataCoverage(w http.ResponseWriter, r *http.Request) {
	cov, err := metafill.GetCoverage(h.db)
	if utils.InternalError(w, err) {
		return
	}
	utils.JSON(w, cov)
}

/*
Function:	StartMetadataFill
Purpose:	POST /admin/metadata/fill: fill in what titles are missing now, in the background. Not
while a library sync runs, which fills them as its last step anyway
*/
func (h *Handler) StartMetadataFill(w http.ResponseWriter, r *http.Request) {
	if h.fill == nil {
		utils.Error(w, http.StatusServiceUnavailable, "the metadata fill isn't set up")
		return
	}
	if h.syncRunning() {
		utils.Error(w, http.StatusConflict, "a library sync is running, it fills in missing details when it's done")
		return
	}
	if !h.fill.Start() {
		utils.Error(w, http.StatusConflict, "missing details are already being filled in")
		return
	}
	utils.JSON(w, h.fill.Status(), http.StatusAccepted)
}

/*
Function:	GetMetadataFill
Purpose:	GET /admin/metadata/fill: progress of the current or last fill
*/
func (h *Handler) GetMetadataFill(w http.ResponseWriter, r *http.Request) {
	if h.fill == nil {
		utils.JSON(w, metafill.Status{Filled: map[string]int{}, Checked: map[string]int{}, Errors: []string{}, Stopped: []string{}})
		return
	}
	utils.JSON(w, h.fill.Status())
}
