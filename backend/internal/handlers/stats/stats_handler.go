/*
Package stats answers a user's own Stats page, and takes the listening and reading time the
music player and readers count as they go
*/
package stats

import (
	"database/sql"
	"errors"
	"net/http"
	"time"
	// the server's image may have no zone files, and the user's zone comes from their browser
	_ "time/tzdata"

	"github.com/Mantie7553/MediaHub/backend/internal/activity"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/auth"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
	"github.com/Mantie7553/MediaHub/backend/internal/stats"
	"github.com/lib/pq"
)

type Handler struct {
	db *sql.DB
}

func NewHandler(db *sql.DB) *Handler {
	return &Handler{db: db}
}

/*
Function:	Get
Purpose:	the current user's stats. ?type= is all (the default: every type they haven't hidden)
or one home page type, ?range= is all (the default), 30d or year, and ?tz= is their time zone
for when in the day they listen, UTC when missing or unknown
*/
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	user := auth.GetUser(r)
	query := r.URL.Query()

	rng, err := stats.ParseRange(query.Get("range"))
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	var hidden []string
	var animeMoviesAsMovies bool
	err = h.db.QueryRow(`SELECT hidden_types, show_anime_movies FROM users WHERE id = $1`, user.UserID).
		Scan(pq.Array(&hidden), &animeMoviesAsMovies)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "user not found")
		return
	}
	if utils.InternalError(w, err) {
		return
	}

	kind := query.Get("type")
	if kind == "" {
		kind = stats.All
	}
	kinds, err := stats.KindsFor(kind, hidden)
	if err != nil {
		utils.Error(w, http.StatusBadRequest, err.Error())
		return
	}

	zone := userZone(query.Get("tz"))
	now := time.Now().In(zone)
	scope := stats.Scope{
		UserID: user.UserID, Kinds: kinds, Since: rng.Since(now), AnimeMoviesAsMovies: animeMoviesAsMovies,
	}
	report, err := stats.Build(h.db, scope, kind, rng, now, zone.String())
	if utils.InternalError(w, err) {
		return
	}
	utils.JSON(w, report)
}

/*
Function:	userZone
Purpose:	the time zone a request names, UTC for none or one Go doesn't know. Only real zone names
get through, so the name is safe to hand to Postgres
*/
func userZone(name string) *time.Location {
	if name == "" || name == "Local" {
		return time.UTC
	}
	loc, err := time.LoadLocation(name)
	if err != nil {
		return time.UTC
	}
	return loc
}

// titleQueries select the title time is added to, from the id sent, for each kind a client may
// send: listening is to a track, reading to a manga or light novel
var titleQueries = map[activity.Kind]string{
	activity.Listen: `SELECT media_item_id FROM music_metadata WHERE media_item_id = $2`,
	activity.Read:   `SELECT id AS media_item_id FROM media_items WHERE id = $2 AND type IN ('manga', 'light_novel')`,
}

/*
Function:	RecordTime
Purpose:	add listening or reading time to the current user's total for a title today. The player
and readers send what they've counted every 30 seconds or so; more than a minute at once is cut
down, and an id of the wrong type adds nothing
*/
func (h *Handler) RecordTime(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Kind        activity.Kind `json:"kind"`
		MediaItemID string        `json:"media_item_id"`
		Secs        float64       `json:"secs"`
	}
	if !utils.DecodeJSON(w, r, &req) {
		return
	}
	titleQuery, ok := titleQueries[req.Kind]
	if !ok {
		utils.Error(w, http.StatusBadRequest, "kind must be listen or read")
		return
	}
	if !utils.IsUUID(req.MediaItemID) {
		utils.Error(w, http.StatusBadRequest, "media_item_id must be a title's id")
		return
	}

	user := auth.GetUser(r)
	auth.MarkActiveToday(h.db, user.UserID)
	err := activity.Add(h.db, req.Kind, user.UserID, titleQuery, req.MediaItemID, activity.Counted(req.Secs, activity.MaxPerSave))
	if utils.InternalError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
