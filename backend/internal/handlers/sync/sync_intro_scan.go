package sync

import (
	"net/http"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
)

/*
Function:	GetIntroScan
Purpose:	how finding TV intros is going: whether ffmpeg can, what's queued, what was found
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the front end
*/
func (h *Handler) GetIntroScan(w http.ResponseWriter, r *http.Request) {
	utils.JSON(w, h.intros.Status())
}

/*
Function:	StartIntroScan
Purpose:	queue every title with an episode whose intro wasn't looked for with its current file
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the front end
*/
func (h *Handler) StartIntroScan(w http.ResponseWriter, r *http.Request) {
	if !h.intros.Status().Available {
		utils.Error(w, http.StatusServiceUnavailable, "this server's ffmpeg can't fingerprint audio (it needs Chromaprint)")
		return
	}
	n, err := h.intros.QueueAll()
	if utils.InternalError(w, err) {
		return
	}
	utils.JSON(w, map[string]int{"queued": n})
}
