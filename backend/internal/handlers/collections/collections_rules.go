package collections

import (
	"errors"
	"strings"

	"github.com/Mantie7553/MediaHub/backend/internal/platform/auth"
)

// the two kinds, as stored
const (
	kindPlaylist   = "playlist"
	kindCollection = "collection"
)

// the playlists every user has, filled from their list statuses rather than stored
const (
	smartListened   = "listened"
	smartUnlistened = "unlistened"
)

// every artist with something downloaded has a playlist of their tracks, filled from the library.
// Its id is this followed by the md5 of the artist's name, which is their folder in the library
const artistPrefix = "artist-"

// how far apart new entries are placed, so one can move between two others without renumbering
const positionStep int64 = 1024

// the most characters a name can have, as the database checks
const maxNameLength = 100

var (
	errWrongItem        = errors.New("that can't go in this")
	errNestedCollection = errors.New("a collection can't go inside another collection")
	errSelf             = errors.New("a collection can't go inside itself")
	errSmartNested      = errors.New("the playlists that fill themselves can't go in a collection")
	errSeasonOfWhat     = errors.New("only an anime's seasons can be added on their own")
	errWholeHeld        = errors.New("the whole anime is already in this collection; take it out to add its seasons one by one")
	errSeasonsHeld      = errors.New("some of this anime's seasons are already in this collection; take them out to add the whole anime")
)

/*
Function:	seasonConflict
Purpose:	A collection holds an anime whole or as some of its seasons, never both, so a watch
order doesn't show the same episodes twice
Params:
  - adding: the season being added, or nil for the whole anime
  - hasWhole: the collection already holds the whole anime
  - hasSeasons: it already holds at least one of its seasons

Returns:	nil, or why not
*/
func seasonConflict(adding *int, hasWhole, hasSeasons bool) error {
	if adding != nil && hasWhole {
		return errWholeHeld
	}
	if adding == nil && hasSeasons {
		return errSeasonsHeld
	}
	return nil
}

/*
Function:	canHold
Purpose:	Whether a collection of one kind may hold an item of another
Params:
  - kind: the collection's kind
  - item: what the item is, as far as the rules care: a media item's type ("music_track",
    "anime", ...), "album", or "playlist" / "collection" for a nested one

Returns:	nil, or why not
*/
func canHold(kind, item string) error {
	switch kind {
	case kindPlaylist:
		// albums are welcome too, but go in as their tracks (see expandsToTracks)
		if item == "music_track" || item == "album" {
			return nil
		}
	case kindCollection:
		switch item {
		case "anime", "tv", "movie", "manga", "light_novel", "music_track", "album", kindPlaylist:
			return nil
		case kindCollection:
			// no collection in a collection, so they can never loop
			return errNestedCollection
		}
	}
	return errWrongItem
}

/*
Function:	expandsToTracks
Purpose:	Whether adding an item to a collection of this kind adds its tracks instead of itself.
A playlist only holds tracks, so an album goes in as its downloaded tracks, a copy at that moment
*/
func expandsToTracks(kind, item string) bool {
	return kind == kindPlaylist && item == "album"
}

/*
Function:	sameEntries
Purpose:	Whether a new order names each of a collection's entries exactly once, so saving it
can't drop, repeat or bring in anything
Params:
  - have: the entry ids the collection holds
  - order: the entry ids asked for, in their new order
*/
func sameEntries(have, order []string) bool {
	if len(have) != len(order) {
		return false
	}
	left := make(map[string]bool, len(have))
	for _, id := range have {
		left[id] = true
	}
	for _, id := range order {
		if !left[id] {
			return false
		}
		delete(left, id)
	}
	return true
}

// whether an id is one of the computed playlists, which can be played but not changed
func isSmart(id string) bool {
	return id == smartListened || id == smartUnlistened || isArtist(id)
}

// whether an id is an artist's playlist: the prefix and the md5 of the artist's name, in hex
func isArtist(id string) bool {
	hash, ok := strings.CutPrefix(id, artistPrefix)
	if !ok || len(hash) != 32 {
		return false
	}
	for _, r := range hash {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f') {
			return false
		}
	}
	return true
}

// why a computed playlist can't be changed
func smartRefusal(id string) string {
	if isArtist(id) {
		return "this playlist fills itself from the library and can't be changed"
	}
	return "this playlist fills itself from your list and can't be changed"
}

/*
access is who may see and change a collection. A private one belongs to its owner alone. A
featured one is a copy an admin approved: everyone can open it and nobody can change it, only an
admin can take it down. Admins can also open a private one while it waits for their review
*/
type access struct {
	ownerID string
	// a featured copy, or a playlist copied along with one
	featured bool
	// copied along with a featured collection: it goes when that does, not on its own
	partOf bool
	// a submission for it is waiting for an admin
	inReview bool
}

// whether the user may open it. Anyone else gets a 404, so ids of other people's don't leak
func (a access) canView(user *auth.UserContext) bool {
	return a.ownerID == user.UserID || a.featured || (a.inReview && user.Role == "admin")
}

// whether the user may rename it or change what's in it
func (a access) canEdit(userID string) bool {
	return !a.featured && a.ownerID == userID
}

// whether the user may delete it: the owner, or an admin taking down a featured one
func (a access) canDelete(user *auth.UserContext) bool {
	if a.featured {
		return !a.partOf && user.Role == "admin"
	}
	return a.ownerID == user.UserID
}

/*
Function:	positionBetween
Purpose:	Where an entry goes to sit between two others
Params:
  - prev: the position before it, or nil at the top
  - next: the position after it, or nil at the end

Returns:	the position, and false when there's no room left between the two and the collection
has to be renumbered first
*/
func positionBetween(prev, next *int64) (int64, bool) {
	switch {
	case prev == nil && next == nil:
		return positionStep, true
	case prev == nil:
		// to the top: half way to zero, so the gap shrinks but positions stay positive
		if *next <= 1 {
			return 0, false
		}
		return *next / 2, true
	case next == nil:
		return *prev + positionStep, true
	}
	if *next-*prev < 2 {
		return 0, false
	}
	return *prev + (*next-*prev)/2, true
}
