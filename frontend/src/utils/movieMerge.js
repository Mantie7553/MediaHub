/**
 * A movie as merges list it: "Your Name. (2016)"
 * @param {object} movie from /admin/movies or /admin/movie-merges: title, year
 */
export function movieLabel(movie) {
    return movie.year > 0 ? `${movie.title} (${movie.year})` : movie.title
}

/**
 * What a movie title has that decides whether it's kept: in Radarr, a TMDB id, the file
 * @param {object} movie from /admin/movies: radarr, tmdb_id, has_file
 */
export function movieTags(movie) {
    const tags = []
    if (movie.radarr) tags.push("in Radarr")
    if (movie.tmdb_id > 0) tags.push("TMDB")
    if (movie.has_file) tags.push("file")
    if (movie.anilist_id > 0) tags.push("AniList")
    return tags
}

/**
 * Which of two movies a merge keeps, the way the server picks: the one in Radarr, else one with a
 * TMDB id, else one with the file. null when none of those decide (the older one is kept)
 * @param {object} a a movie
 * @param {object} b another
 */
export function keptOf(a, b) {
    for (const has of [m => m.radarr, m => m.tmdb_id > 0, m => m.has_file]) {
        if (has(a) !== has(b)) return has(a) ? a : b
    }
    return null
}

/**
 * Why two movies can't be merged, the way the server refuses: both in Radarr, or two TMDB ids.
 * "" when they can
 */
export function mergeProblem(a, b) {
    if (a.radarr && b.radarr) return "Both are in Radarr, as two movies."
    if (a.tmdb_id > 0 && b.tmdb_id > 0 && a.tmdb_id !== b.tmdb_id) return "They have different TMDB ids, so they're different films."
    return ""
}

/**
 * The movies a movie can be merged with whose names match what was typed, without itself. With
 * nothing typed, the ones from the same year come first
 * @param {object[]} movies from /admin/movies
 * @param {string} query what was typed
 * @param {object} self the movie being merged: id, year
 */
export function matchMovies(movies, query, self) {
    const q = String(query ?? "").trim().toLowerCase()
    const found = (movies ?? []).filter(m => m.id !== self.id && (!q || m.title.toLowerCase().includes(q)))
    if (q || !(self.year > 0)) return found
    return [...found.filter(m => m.year === self.year), ...found.filter(m => m.year !== self.year)]
}
