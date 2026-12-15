import Format from "./format"

/** The stats page's type tabs: everything, or one home page type */
export const statsKinds = [
    { key: "all", label: "Everything" },
    { key: "anime", label: "Anime" },
    { key: "tv", label: "TV Shows" },
    { key: "movie", label: "Movies" },
    { key: "music", label: "Music" },
    { key: "manga", label: "Manga" },
    { key: "light_novel", label: "Light Novels" },
]

/** How far back the numbers go */
export const statsRanges = [
    { key: "all", label: "All time" },
    { key: "year", label: "This year" },
    { key: "30d", label: "Last 30 days" },
]

const detailsPaths = { anime: "/anime/", tv: "/tv/", movie: "/movies/", manga: "/manga/", light_novel: "/light-novels/", album: "/albums/" }

/**
 * Where a title from the stats links to
 * @param {object} item { id, type }, type "album" for an album
 * @returns the details page's path, null for a type without one
 */
export function statsLink(item) {
    const base = detailsPaths[item.type]
    return base ? `${base}${item.id}` : null
}

/**
 * Time spent, as -- 0 min, 45 min, 3.5 h, 120 h
 * @param {number} secs seconds
 */
export function hoursText(secs) {
    const s = Math.max(0, Number(secs) || 0)
    if (s < 3600) return `${Math.round(s / 60)} min`
    const h = s / 3600
    return `${h < 10 ? h.toFixed(1).replace(/\.0$/, "") : Math.round(h).toLocaleString()} h`
}

/**
 * A chart column's date, by how activity is grouped: Dec 3 for a day, the week's Monday for a
 * week, Dec 2026 for a month
 * @param {string} start the bucket's first day, an ISO date or time
 * @param {string} bucket day, week or month
 */
export function bucketLabel(start, bucket) {
    const day = String(start).slice(0, 10)
    if (bucket === "month") {
        const [y, m] = day.split("-").map(Number)
        return new Intl.DateTimeFormat("en-US", { month: "short", year: "numeric" }).format(new Date(y, m - 1, 1))
    }
    return bucket === "week" ? `Week of ${Format.day(day)}` : Format.day(day)
}

/**
 * The seconds of a chart point that count for a type: watching for video, listening for music,
 * reading for books, all three for everything
 * @param {object} point an activity point
 * @param {string} kind a statsKinds key
 */
export function pointSecs(point, kind) {
    switch (kind) {
        case "music": return point.listen_secs
        case "manga": case "light_novel": return point.read_secs
        case "anime": case "tv": case "movie": return point.watch_secs
        default: return point.watch_secs + point.listen_secs + point.read_secs
    }
}

/**
 * What a type's units are called: what the stats count one of for each episode watched,
 * chapter or volume finished, or track played. Null for movies and everything, which have none
 * that add up
 * @param {string} kind a statsKinds key
 */
export function unitName(kind) {
    return { anime: "Episodes", tv: "Episodes", manga: "Chapters", light_novel: "Volumes", music: "Plays" }[kind] ?? null
}

/**
 * Whether time counted for a kind only started inside the range, so its hours undercount: the
 * day it started from, or null when it covers the whole range
 * @param {object} timeSince the report's time_since
 * @param {string} kind a statsKinds key
 * @param {string|null} since the report's range start, null for all time
 */
export function timeStartedLate(timeSince, kind, since) {
    const field = kind === "all" ? null : ({ music: "listen", manga: "read", light_novel: "read" }[kind] ?? "watch")
    const starts = field ? [timeSince?.[field]] : [timeSince?.watch, timeSince?.listen, timeSince?.read]
    const known = starts.filter(Boolean).map(d => String(d).slice(0, 10)).sort()
    // nothing counted yet: there's no start to show
    if (known.length === 0) return null
    const latest = known[known.length - 1]
    if (since && latest <= String(since).slice(0, 10)) return null
    return latest
}
