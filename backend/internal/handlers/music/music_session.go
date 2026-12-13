package music

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/auth"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
)

const (
	// the largest player state a device can save: room for a queue of a few thousand tracks
	maxSessionBytes = 2 << 20
	// device ids are UUIDs and names short labels like "iPhone · Safari"; anything longer is cut
	maxDeviceIDLen   = 64
	maxDeviceNameLen = 64
)

// Session is what the user is listening to, as the device playing it last saved it
type Session struct {
	DeviceID     string          `json:"device_id"`
	DeviceName   string          `json:"device_name"`
	State        json.RawMessage `json:"state"`
	PositionSecs int             `json:"position_secs"`
	IsPlaying    bool            `json:"is_playing"`
	UpdatedAt    time.Time       `json:"updated_at"`
	// the server's clock when it answered, so a device can tell how long ago updated_at was
	// without trusting its own clock
	Now time.Time `json:"now"`
}

// SessionUpdate is a device saving where it is. Claim takes the session over (playing started
// on this device); without it only the device that owns the session can save to it
type SessionUpdate struct {
	DeviceID     string          `json:"device_id"`
	DeviceName   string          `json:"device_name"`
	State        json.RawMessage `json:"state"`
	PositionSecs float64         `json:"position_secs"`
	IsPlaying    bool            `json:"is_playing"`
	Claim        bool            `json:"claim"`
}

// normalize checks an update and trims it to what's stored, saying what's wrong when it can't be
func (u *SessionUpdate) normalize() string {
	u.DeviceID = strings.TrimSpace(u.DeviceID)
	if u.DeviceID == "" || len(u.DeviceID) > maxDeviceIDLen {
		return "device_id is required"
	}
	u.DeviceName = strings.TrimSpace(u.DeviceName)
	if r := []rune(u.DeviceName); len(r) > maxDeviceNameLen {
		u.DeviceName = string(r[:maxDeviceNameLen])
	}
	if u.DeviceName == "" {
		u.DeviceName = "Another device"
	}
	var state map[string]json.RawMessage
	if json.Unmarshal(u.State, &state) != nil || state["queue"] == nil {
		return "state must be an object with a queue"
	}
	if u.PositionSecs < 0 {
		u.PositionSecs = 0
	}
	return ""
}

/*
Function:	GetSession
Purpose:	what the current user is listening to on their devices, for another device to pick up.
204 when nothing has been played yet
Params:
  - w: http response writer
  - r: http request
*/
func (h *Handler) GetSession(w http.ResponseWriter, r *http.Request) {
	user := auth.GetUser(r)
	var s Session
	err := h.db.QueryRow(
		`SELECT device_id, device_name, state, position_secs, is_playing, updated_at, now()
		FROM music_sessions WHERE user_id = $1`,
		user.UserID,
	).Scan(&s.DeviceID, &s.DeviceName, &s.State, &s.PositionSecs, &s.IsPlaying, &s.UpdatedAt, &s.Now)
	if errors.Is(err, sql.ErrNoRows) {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if utils.InternalError(w, err) {
		return
	}
	utils.JSON(w, s)
}

/*
Function:	PutSession
Purpose:	save where a device is in its queue. A claim takes the session over; otherwise a device
another one took it from gets 409 with that device's name, and its player pauses
Params:
  - w: http response writer
  - r: http request, a SessionUpdate body
*/
func (h *Handler) PutSession(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxSessionBytes)
	var req SessionUpdate
	if !utils.DecodeJSON(w, r, &req) {
		return
	}
	if msg := req.normalize(); msg != "" {
		utils.Error(w, http.StatusBadRequest, msg)
		return
	}
	user := auth.GetUser(r)

	// a claim always writes; a save only over the device's own session (or the user's first)
	var updatedAt time.Time
	err := h.db.QueryRow(
		`INSERT INTO music_sessions (user_id, device_id, device_name, state, position_secs, is_playing, updated_at)
		VALUES ($1, $2, $3, $4, $5, $6, now())
		ON CONFLICT (user_id) DO UPDATE SET
			device_id = EXCLUDED.device_id, device_name = EXCLUDED.device_name, state = EXCLUDED.state,
			position_secs = EXCLUDED.position_secs, is_playing = EXCLUDED.is_playing, updated_at = now()
		WHERE $7::boolean OR music_sessions.device_id = EXCLUDED.device_id
		RETURNING updated_at`,
		// the state as text: lib/pq sends bytes as bytea, which a JSONB column refuses
		user.UserID, req.DeviceID, req.DeviceName, string(req.State), int(req.PositionSecs), req.IsPlaying, req.Claim,
	).Scan(&updatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		h.sessionTaken(w, user.UserID)
		return
	}
	if utils.InternalError(w, err) {
		return
	}
	utils.JSON(w, map[string]time.Time{"updated_at": updatedAt})
}

// answer a save from a device that no longer owns the session: 409, naming the one that does
func (h *Handler) sessionTaken(w http.ResponseWriter, userID string) {
	var name string
	err := h.db.QueryRow(`SELECT device_name FROM music_sessions WHERE user_id = $1`, userID).Scan(&name)
	if utils.InternalError(w, err) {
		return
	}
	utils.JSON(w, map[string]string{"device_name": name}, http.StatusConflict)
}

/*
Function:	DeleteSession
Purpose:	forget the session when its device closes the player, so no other device picks up a
queue that was put away. A device that doesn't own it changes nothing
Params:
  - w: http response writer
  - r: http request, with ?device_id= the closing device
*/
func (h *Handler) DeleteSession(w http.ResponseWriter, r *http.Request) {
	user := auth.GetUser(r)
	_, err := h.db.Exec(
		`DELETE FROM music_sessions WHERE user_id = $1 AND device_id = $2`,
		user.UserID, r.URL.Query().Get("device_id"),
	)
	if utils.InternalError(w, err) {
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
