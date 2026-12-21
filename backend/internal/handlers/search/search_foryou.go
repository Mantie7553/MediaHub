package search

import (
	"database/sql"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"

	"github.com/Mantie7553/MediaHub/backend/internal/clients/anilist"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/arr"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/mangadex"
	"github.com/Mantie7553/MediaHub/backend/internal/clients/tmdb"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/auth"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/cache"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/logger"
	"github.com/Mantie7553/MediaHub/backend/internal/platform/utils"
	"github.com/Mantie7553/MediaHub/backend/internal/recommend"
	"github.com/Mantie7553/MediaHub/backend/internal/stats"
	"github.com/lib/pq"
)

// Recommendation is a title on Discover's For you row: something to find on a source, or a title
// on the server already (with its id), and why it's recommended
type Recommendation struct {
	SearchResult
	// the library title's id, empty for one from a source
	ID      string `json:"id,omitempty"`
	IsAnime bool   `json:"is_anime,omitempty"`
	Reason  string `json:"reason,omitempty"`
}

// how many titles For you shows, and how many of the user's best liked genres it looks in
const (
	forYouLimit  = 30
	forYouGenres = 3
)

// a genre's most popular titles barely change within a day, and every user with that genre in
// their taste shares them: kept for 12 hours, then still shown for a day while fetched again
func newGenreCache() *cache.Memo[[]SearchResult] {
	return cache.NewMemo[[]SearchResult](12*time.Hour, 24*time.Hour, 200)
}

// MangaDex's genre tags hardly ever change
func newTagCache() *cache.Memo[map[string]string] {
	return cache.NewMemo[map[string]string](24*time.Hour, 7*24*time.Hour, 1)
}

/*
Function:	ForYou
Purpose:	Discover's For you row for one type (?type= as Search takes it): popular titles in the
genres the user likes best, and titles on the server they haven't started, ranked by how well
they fit the user's taste. Nothing the user tracks or wishlists is recommended. Empty for a user
with no taste yet, or when TMDB isn't set up for shows
*/
func (h *Handler) ForYou(w http.ResponseWriter, r *http.Request) {
	mediaType := r.URL.Query().Get("type")
	if !slices.Contains(discoverTypes, mediaType) {
		utils.Error(w, http.StatusBadRequest, "type must be anime, tv, movie, manga or light_novel")
		return
	}
	user := auth.GetUser(r)

	var hidden []string
	var animeMoviesAsMovies bool
	err := h.db.QueryRow(`SELECT hidden_types, show_anime_movies FROM users WHERE id = $1`, user.UserID).
		Scan(pq.Array(&hidden), &animeMoviesAsMovies)
	if errors.Is(err, sql.ErrNoRows) {
		utils.Error(w, http.StatusNotFound, "user not found")
		return
	}
	if utils.InternalError(w, err) {
		return
	}

	titles, err := stats.Taste(h.db, stats.Scope{
		UserID: user.UserID, Kinds: tasteKinds(mediaType, hidden), AnimeMoviesAsMovies: animeMoviesAsMovies,
	})
	if utils.InternalError(w, err) {
		return
	}
	profile := recommend.BuildProfile(titles, mediaType)
	if profile.Empty() {
		utils.JSON(w, []Recommendation{})
		return
	}
	aliases, err := stats.GenreAliases(h.db)
	if utils.InternalError(w, err) {
		return
	}
	tasted := make([]string, len(titles))
	for i, t := range titles {
		tasted[i] = t.ID
	}

	library, err := h.unstarted(user.UserID, mediaType, tasted)
	if utils.InternalError(w, err) {
		return
	}
	if utils.InternalError(w, signCovers(library, user.UserID)) {
		return
	}
	skip, err := h.skipKeys(user.UserID, mediaType, tasted)
	if utils.InternalError(w, err) {
		return
	}

	candidates := []recommend.Candidate{}
	for _, l := range library {
		candidates = append(candidates, recommend.Candidate{Item: l, Genres: l.Genres, Popularity: 0.5, InLibrary: true})
	}
	// Fribb's list ties an AniList season to the series the user may have under another season
	var maps arr.AnimeMaps
	if mediaType == "anime" {
		maps = arr.AnimeShows().Maps()
	}
	candidates = append(candidates, sourceCandidates(h.genreLists(mediaType, profile, aliases), aliases, skip, maps)...)

	out := []Recommendation{}
	for _, pick := range profile.Rank(candidates, forYouLimit) {
		rec := pick.Item.(Recommendation)
		rec.Reason = pick.Reason
		out = append(out, rec)
	}
	utils.JSON(w, out)
}

/*
Function:	tasteKinds
Purpose:	the kinds a type's taste is learned from: every kind the user hasn't hidden but music
(its genres aren't a show's or a book's), and the type itself whatever they hide
*/
func tasteKinds(mediaType string, hidden []string) []string {
	kinds := []string{}
	for _, k := range stats.Kinds {
		if k == mediaType || (k != "music" && !slices.Contains(hidden, k)) {
			kinds = append(kinds, k)
		}
	}
	return kinds
}

// available is a condition that a title has files on the server, as /media?available=true has it
const available = `(EXISTS (SELECT 1 FROM sonarr_items WHERE media_item_id = mi.id)
	OR EXISTS (SELECT 1 FROM radarr_items WHERE media_item_id = mi.id)
	OR EXISTS (SELECT 1 FROM manga_chapters WHERE media_item_id = mi.id AND file_path IS NOT NULL)
	OR EXISTS (SELECT 1 FROM light_novel_volumes WHERE media_item_id = mi.id))`

// touched is a condition that the user ($1) has a title on their list or wishlist, or did
// something with it ($3, the titles their taste came from)
const touched = `(mi.id = ANY($3::uuid[])
	OR EXISTS (SELECT 1 FROM user_media_status st WHERE st.user_id = $1 AND st.media_item_id = mi.id)
	OR EXISTS (SELECT 1 FROM user_wishlist uw WHERE uw.user_id = $1 AND uw.media_item_id = mi.id))`

/*
Function:	unstarted
Purpose:	the titles of a type on the server the user hasn't touched, with their genres
*/
func (h *Handler) unstarted(userID, mediaType string, tasted []string) ([]Recommendation, error) {
	rows, err := h.db.Query(`WITH `+stats.GenresCTE+`
		SELECT mi.id, mi.type::text, mi.title, mi.cover_image_url, mi.external_id, mi.external_source,
			mi.is_anime, ARRAY_AGG(g.genre ORDER BY g.genre)
		FROM media_items mi
		JOIN genres g ON g.media_item_id = mi.id
		WHERE mi.type::text = $2 AND `+available+` AND NOT `+touched+`
		GROUP BY mi.id`, userID, mediaType, pq.Array(tasted))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Recommendation{}
	for rows.Next() {
		var rec Recommendation
		var cover, externalID, source sql.NullString
		if err := rows.Scan(&rec.ID, &rec.Type, &rec.Title, &cover, &externalID, &source, &rec.IsAnime, pq.Array(&rec.Genres)); err != nil {
			return nil, err
		}
		rec.CoverImageURL, rec.ExternalID, rec.ExternalSource = cover.String, externalID.String, source.String
		out = append(out, rec)
	}
	return out, rows.Err()
}

// signCovers signs library covers the browser can't load otherwise (see auth.SignCoverURL)
func signCovers(recs []Recommendation, userID string) error {
	for i := range recs {
		if recs[i].CoverImageURL == "" {
			continue
		}
		if err := auth.SignCoverURL(&recs[i].CoverImageURL, userID); err != nil {
			return err
		}
	}
	return nil
}

/*
Function:	skipKeys
Purpose:	the keys (see titleKeys) of every title of a type a source's result must not be: ones
the user has touched, and ones on the server already, which come from the library instead
*/
func (h *Handler) skipKeys(userID, mediaType string, tasted []string) (map[string]bool, error) {
	rows, err := h.db.Query(`
		SELECT mi.external_source, mi.external_id, mi.tmdb_id, mi.tvdb_id, mi.title
		FROM media_items mi
		WHERE mi.type::text = $2 AND (`+available+` OR `+touched+`)`, userID, mediaType, pq.Array(tasted))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	skip := map[string]bool{}
	for rows.Next() {
		var source, externalID sql.NullString
		var tmdbID, tvdbID sql.NullInt64
		var title string
		if err := rows.Scan(&source, &externalID, &tmdbID, &tvdbID, &title); err != nil {
			return nil, err
		}
		if source.Valid && externalID.Valid {
			skip[source.String+":"+externalID.String] = true
		}
		if tmdbID.Valid {
			skip["tmdb:"+tmdbExternalID(mediaType, int(tmdbID.Int64))] = true
		}
		if tvdbID.Valid {
			skip["tvdb:"+strconv.FormatInt(tvdbID.Int64, 10)] = true
		}
		skip[titleKey(title)] = true
	}
	return skip, rows.Err()
}

// titleKey matches a result to a library title by name, for results no id ties to one. Only
// letters and digits count: sources differ on apostrophes, dashes and spacing ("Hell's
// Paradise" and "Hell’s Paradise")
func titleKey(title string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(title) {
		if unicode.IsLetter(r) || unicode.IsDigit(r) {
			b.WriteRune(r)
		}
	}
	return "title:" + b.String()
}

/*
Function:	titleKeys
Purpose:	every key a source's result can be known by: its id at the source, its TVDB series (set
by grouping, or Fribb's for an anime season) and its title
*/
func titleKeys(r SearchResult, maps arr.AnimeMaps) []string {
	keys := []string{r.ExternalSource + ":" + r.ExternalID, titleKey(r.Title)}
	tvdb := r.TvdbID
	if tvdb == 0 && r.ExternalSource == "anilist" && maps.AnilistToShow != nil {
		id, _ := strconv.Atoi(r.ExternalID)
		tvdb = maps.AnilistToShow[id].TvdbID
	}
	if tvdb > 0 {
		keys = append(keys, "tvdb:"+strconv.Itoa(tvdb))
	}
	return keys
}

/*
Function:	sourceCandidates
Purpose:	the results of a type's genre lists as candidates, once each, leaving out any the user
has touched or the server has. A result's popularity is its place in the list it ranked highest
in, and its genres are put under the names stats use
Params:
  - lists: each genre's results, most popular first
  - skip: from skipKeys
*/
func sourceCandidates(lists [][]SearchResult, aliases map[string][]string, skip map[string]bool, maps arr.AnimeMaps) []recommend.Candidate {
	at := map[string]int{}
	out := []recommend.Candidate{}
	for _, list := range lists {
	results:
		for i, r := range list {
			popularity := 1 - float64(i)/float64(len(list))
			// a card needs a name (MangaDex has some with no English or romanized title)
			if strings.TrimSpace(r.Title) == "" {
				continue
			}
			for _, k := range titleKeys(r, maps) {
				if skip[k] {
					continue results
				}
			}
			key := r.ExternalSource + ":" + r.ExternalID
			if n, ok := at[key]; ok {
				out[n].Popularity = max(out[n].Popularity, popularity)
				continue
			}
			at[key] = len(out)
			out = append(out, recommend.Candidate{
				Item:       Recommendation{SearchResult: r},
				Genres:     recommend.Canonical(r.Genres, aliases),
				Popularity: popularity,
			})
		}
	}
	return out
}

// a genre list: the most popular titles of a type in one genre, as a source names it
type genreFetch func(sourceGenre []string) ([]SearchResult, error)

/*
Function:	genreLists
Purpose:	the most popular titles of a type in each of the user's best liked genres the type's
source has. A source failing leaves its lists out
*/
func (h *Handler) genreLists(mediaType string, profile recommend.Profile, aliases map[string][]string) [][]SearchResult {
	genres, fetch, err := h.genreSource(mediaType, aliases)
	if err != nil {
		logger.Warn("For you %s genres: %s", mediaType, err.Error())
		return nil
	}
	if genres == nil {
		return nil
	}
	top := profile.TopGenres(forYouGenres, func(g string) bool { return len(genres[strings.ToLower(g)]) > 0 })
	lists := make([][]SearchResult, len(top))
	var wg sync.WaitGroup
	for i, g := range top {
		wg.Add(1)
		go func() {
			defer wg.Done()
			list, err := h.genres.Get(mediaType+":"+strings.ToLower(g), func() ([]SearchResult, error) {
				return fetch(genres[strings.ToLower(g)])
			})
			if err != nil {
				logger.Warn("For you %s in %s: %s", mediaType, g, err.Error())
				return
			}
			lists[i] = list
		}()
	}
	wg.Wait()
	return lists
}

/*
Function:	sourceGenreNames
Purpose:	a source's genres by the lowercased name stats use for them: each to the source's own
names or ids for it ("Sci-Fi" is TMDB's Science Fiction, "Action" its Action & Adventure)
Params:
  - source: the source's genres, by its name for each to its own name or id
*/
func sourceGenreNames(source map[string]string, aliases map[string][]string) map[string][]string {
	out := map[string][]string{}
	for name, id := range source {
		for _, c := range recommend.Canonical([]string{name}, aliases) {
			key := strings.ToLower(c)
			if !slices.Contains(out[key], id) {
				out[key] = append(out[key], id)
			}
		}
	}
	for _, ids := range out {
		slices.Sort(ids)
	}
	return out
}

/*
Function:	genreSource
Purpose:	where a type's genre lists come from: the genres the source has (see sourceGenreNames)
and how to fetch one. Nil genres when the type's source isn't set up
*/
func (h *Handler) genreSource(mediaType string, aliases map[string][]string) (map[string][]string, genreFetch, error) {
	switch {
	case mediaType == "tv" && !h.tmdb.Configured():
		return nil, nil, nil

	case usesTmdb(mediaType, h.tmdb):
		kind := tmdbKind(mediaType)
		names := map[string]string{}
		for id, name := range tmdb.GenreNames(kind) {
			names[name] = strconv.Itoa(id)
		}
		fetch := func(ids []string) ([]SearchResult, error) {
			genreIDs := make([]int, 0, len(ids))
			for _, id := range ids {
				n, _ := strconv.Atoi(id)
				genreIDs = append(genreIDs, n)
			}
			var items []tmdb.Item
			for page := 1; page <= 2; page++ {
				more, err := h.tmdb.Discover(kind, genreIDs, page)
				if err != nil {
					if page == 1 {
						return nil, err
					}
					break
				}
				items = append(items, more...)
			}
			return fromTmdb(items, mediaType), nil
		}
		return sourceGenreNames(names, aliases), fetch, nil

	case mediaType == "manga":
		tags, err := h.mangaTags.Get("genres", mangadex.NewMangaDexClient("").GenreTags)
		if err != nil {
			return nil, nil, err
		}
		fetch := func(ids []string) ([]SearchResult, error) {
			manga, err := mangadex.NewMangaDexClient("").ByTags(ids, 60)
			return fromMangaDex(manga), err
		}
		return sourceGenreNames(tags, aliases), fetch, nil
	}

	names := map[string]string{}
	for _, g := range anilist.Genres {
		names[g] = g
	}
	fetch := func(genres []string) ([]SearchResult, error) {
		media, err := anilist.NewAnilistClient("").ByGenre(anilistType(mediaType), anilistFormat(mediaType), genres[0], 50)
		if err != nil {
			return nil, err
		}
		out := fromAnilist(media, mediaType)
		if mediaType == "anime" {
			out = groupSeries(arr.AnimeShows(), out)[0]
		}
		return out, nil
	}
	return sourceGenreNames(names, aliases), fetch, nil
}
