package users

import (
	"net/http"
	"regexp"
	"slices"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/auth"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
	"github.com/lib/pq"
)

// ISO 639-2 codes as ffprobe reports them, e.g. jpn, eng
var languageCodeRe = regexp.MustCompile(`^[a-z]{3}$`)

// the pages "/" can open, matching the users.home_page check
var homePages = []string{"overview", "anime", "tv", "movie", "manga", "music", "light_novel"}

type preferences struct {
	// a language code, or "default" for the track the file marks as default
	AudioLanguage string `json:"audio_language"`
	// a language code, or "off"
	SubtitleLanguage string `json:"subtitle_language"`
	// skip openings and endings without asking; left out of an update keeps it as it is
	AutoSkip *bool `json:"auto_skip,omitempty"`
	// the page "/" opens, one of homePages; left out of an update keeps it as it is
	HomePage *string `json:"home_page,omitempty"`
	// the types (homePages other than the overview) the user doesn't use, hidden from their tabs,
	// Discover and overview; left out of an update keeps them as they are
	HiddenTypes *[]string `json:"hidden_types,omitempty"`
	// whether anime films show on the Movies page; left out of an update keeps it as it is
	ShowAnimeMovies *bool `json:"show_anime_movies,omitempty"`
}

/*
Function:	validHiddenTypes
Purpose:	whether a list of hidden types names each type at most once and leaves at least one
showing. nil is "unchanged"
*/
func validHiddenTypes(types *[]string) bool {
	if types == nil {
		return true
	}
	seen := map[string]bool{}
	for _, t := range *types {
		if t == "overview" || !slices.Contains(homePages, t) || seen[t] {
			return false
		}
		seen[t] = true
	}
	return len(seen) < len(homePages)-1
}

/*
Function:	validPreferences
Purpose:	check both languages are a 3 letter code or the allowed special value, and the home
page, when given, is one of homePages
Params:
  - p: the preferences to check
*/
func validPreferences(p preferences) bool {
	// "off" also looks like a language code, but audio can't be turned off
	return p.AudioLanguage != "off" &&
		(p.AudioLanguage == "default" || languageCodeRe.MatchString(p.AudioLanguage)) &&
		(p.SubtitleLanguage == "off" || languageCodeRe.MatchString(p.SubtitleLanguage)) &&
		(p.HomePage == nil || slices.Contains(homePages, *p.HomePage)) &&
		validHiddenTypes(p.HiddenTypes)
}

/*
Function:	GetPreferences
Purpose:	Get the current user's preferences: languages, auto skip, home page and the types
they hide
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) GetPreferences(w http.ResponseWriter, r *http.Request) {
	p := preferences{AutoSkip: new(bool), HomePage: new(string), HiddenTypes: &[]string{}, ShowAnimeMovies: new(bool)}
	err := h.db.QueryRow(
		`SELECT preferred_audio_language, preferred_subtitle_language, auto_skip, home_page, hidden_types, show_anime_movies
		FROM users WHERE id = $1`,
		auth.GetUser(r).UserID,
	).Scan(&p.AudioLanguage, &p.SubtitleLanguage, p.AutoSkip, p.HomePage, pq.Array(p.HiddenTypes), p.ShowAnimeMovies)
	if utils.InternalError(w, err) {
		return
	}
	utils.JSON(w, p)
}

/*
Function:	UpdatePreferences
Purpose:	Save the current user's preferences; auto skip, the home page, hidden types and anime
films only when they're given
Params:
  - w: http response writer to respond to the front end
  - r: http request coming from the frontend
*/
func (h *Handler) UpdatePreferences(w http.ResponseWriter, r *http.Request) {
	var p preferences
	if !utils.DecodeJSON(w, r, &p) {
		return
	}
	if !validPreferences(p) {
		utils.Error(w, http.StatusBadRequest, `audio_language must be a 3 letter code or "default", subtitle_language a 3 letter code or "off", `+
			`home_page one of overview, anime, tv, movie, manga, music, light_novel, `+
			`hidden_types some of those (not overview, not all of them)`)
		return
	}

	// a nil AutoSkip, HomePage, HiddenTypes or ShowAnimeMovies is NULL, keeping the saved one
	var hidden any
	if p.HiddenTypes != nil {
		hidden = pq.Array(*p.HiddenTypes)
	}
	savedSkip, savedHome, savedHidden, savedAnime := new(bool), new(string), &[]string{}, new(bool)
	err := h.db.QueryRow(
		`UPDATE users SET preferred_audio_language = $1, preferred_subtitle_language = $2,
		auto_skip = COALESCE($3, auto_skip), home_page = COALESCE($4, home_page),
		hidden_types = COALESCE($5::text[], hidden_types), show_anime_movies = COALESCE($6, show_anime_movies),
		updated_at = NOW()
		WHERE id = $7
		RETURNING auto_skip, home_page, hidden_types, show_anime_movies`,
		p.AudioLanguage, p.SubtitleLanguage, p.AutoSkip, p.HomePage, hidden, p.ShowAnimeMovies, auth.GetUser(r).UserID,
	).Scan(savedSkip, savedHome, pq.Array(savedHidden), savedAnime)
	if utils.InternalError(w, err) {
		return
	}
	p.AutoSkip, p.HomePage, p.HiddenTypes, p.ShowAnimeMovies = savedSkip, savedHome, savedHidden, savedAnime
	utils.JSON(w, p)
}
