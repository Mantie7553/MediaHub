import { statsLink } from "./stats"

/** What the coverage report calls each type */
export const coverageTypeLabels = {
    anime: "Anime", tv: "TV Shows", movie: "Movies", manga: "Manga", light_novel: "Light Novels", music_track: "Music tracks",
}

/**
 * How worried to be about a gap: none missing is fine, a few is worth a look, many is a problem
 * @param {number} missing titles without the detail
 * @param {number} total titles of the type
 * @returns a StatusPill tone
 */
export function gapTone(missing, total) {
    if (missing === 0 || total === 0) return "success"
    return missing / total < 0.2 ? "warning" : "error"
}

/**
 * A gap as text -- "genres 12 of 340"
 * @param {object} gap { field, missing }
 * @param {number} total titles of the type
 */
export function gapLabel(gap, total) {
    return gap.missing === 0 ? `${gap.field} ✓` : `${gap.field} ${gap.missing.toLocaleString()} of ${total.toLocaleString()}`
}

/**
 * Where a title missing something is fixed: its page, or for a track its album's
 * @param {string} type the coverage type
 * @param {object} example { id, album_id }
 * @returns a path, null for a track without an album
 */
export function exampleLink(type, example) {
    if (type === "music_track") return example.album_id ? `/albums/${example.album_id}` : null
    return statsLink({ id: example.id, type })
}

/**
 * How many titles of every type are missing something, for the panel's summary
 * @param {object} coverage the report
 */
export function totalMissing(coverage) {
    return (coverage?.types ?? []).reduce((sum, t) => sum + t.gaps.reduce((s, g) => s + g.missing, 0), 0)
}
