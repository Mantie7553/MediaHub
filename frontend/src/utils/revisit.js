/*
Going back to something already finished: an episode, chapter or volume opens from the start
instead of at the end it was left at, and a whole title can be watched or read again (a run, see
backend/internal/tracking/runs.go) while it stays completed
*/

// how close to the end of a video counts as finished: the credits. Matches the server
export const CREDITS_SECS = 120

/**
 * Where to play a video from: the saved position, or the start when it was watched into the
 * credits (or barely started)
 * @param {number} position the saved position in seconds
 * @param {number} duration the video's length in seconds, 0 when not known
 */
export function videoStartAt(position, duration) {
    if (!(position > 30)) return 0
    if (duration > 0 && position >= duration - CREDITS_SECS) return 0
    return position
}

/**
 * The page to open a chapter on: where it was left, or the first page when it was read to the
 * end, so reading it again starts at the beginning. Partway through a reread resumes as usual
 * @param {object} chapter last_page_read and page_count
 */
export function mangaStartPage(chapter) {
    const page = chapter?.last_page_read ?? 0
    const pages = chapter?.page_count ?? 0
    return pages > 0 && page >= pages - 1 ? 0 : page
}

// how far down a volume counts as read to the end
const VOLUME_END = 0.99

/**
 * Where to open a volume: the saved spot, or the top when it was read to the end. A bookmark
 * the reader set always wins
 * @param {object} start { pct, anchor, bookmark } as the reader saved it
 */
export function novelStart(start) {
    if (start.bookmark != null || !(start.pct >= VOLUME_END)) return start
    return { pct: 0, anchor: null, bookmark: null }
}

/**
 * Whether a part counts as done right now: watched or read, and during a rewatch or reread,
 * finished again since it began
 * @param {boolean} done whether it was ever finished
 * @param {string|null} lastDoneAt when it was last finished
 * @param {string|null} runStartedAt when the rewatch or reread began, null when there isn't one
 */
export function doneNow(done, lastDoneAt, runStartedAt) {
    if (!done) return false
    if (!runStartedAt) return true
    return !!lastDoneAt && new Date(lastDoneAt) >= new Date(runStartedAt)
}

const VERBS = { anime: "Watched", tv: "Watched", movie: "Watched", manga: "Read", light_novel: "Read" }

/**
 * How many times a title was finished, like "Watched 3×"; null for once or never
 * @param {string} type the media type
 * @param {number} repeatCount times finished after the first
 */
export function timesLabel(type, repeatCount) {
    if (!(repeatCount > 0) || !VERBS[type]) return null
    return `${VERBS[type]} ${repeatCount + 1}×`
}

/** "Times watched" or "Times read" for the list dialog; null for types that aren't counted */
export function timesHeading(type) {
    return VERBS[type] ? `Times ${VERBS[type].toLowerCase()}` : null
}

/** "Rewatching" or "Rereading" for a title being gone through again */
export function runLabel(type) {
    return VERBS[type] === "Read" ? "Rereading" : "Rewatching"
}
