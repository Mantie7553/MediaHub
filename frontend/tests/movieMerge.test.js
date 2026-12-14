import { describe, expect, it } from "vitest"
import { keptOf, matchMovies, mergeProblem, movieLabel, movieTags } from "../src/utils/movieMerge"

const radarr = { id: "r", title: "Your Name.", year: 2016, radarr: true, tmdb_id: 372058, has_file: true }
const anilist = { id: "a", title: "Kimi no Na wa.", year: 2016, anilist_id: 21519 }
const other = { id: "o", title: "Weathering with You", year: 2019, tmdb_id: 568160 }

describe("movie merge", () => {
    it("labels a movie with its year when it has one", () => {
        expect(movieLabel(radarr)).toBe("Your Name. (2016)")
        expect(movieLabel({ title: "Untitled", year: 0 })).toBe("Untitled")
    })

    it("tags what decides which is kept", () => {
        expect(movieTags(radarr)).toEqual(["in Radarr", "TMDB", "file"])
        expect(movieTags(anilist)).toEqual(["AniList"])
    })

    it("keeps the one in Radarr, then with a TMDB id, then with the file", () => {
        expect(keptOf(anilist, radarr)).toBe(radarr)
        expect(keptOf({ id: 1, has_file: true }, { id: 2, tmdb_id: 5 }).id).toBe(2)
        expect(keptOf({ id: 1 }, { id: 2, has_file: true }).id).toBe(2)
        expect(keptOf({ id: 1 }, { id: 2 })).toBeNull()
    })

    it("refuses two Radarr movies or two TMDB ids", () => {
        expect(mergeProblem(radarr, { radarr: true })).not.toBe("")
        expect(mergeProblem(radarr, other)).not.toBe("")
        expect(mergeProblem(radarr, anilist)).toBe("")
    })

    it("lists the others, same year first until something is typed", () => {
        const movies = [other, radarr, anilist]
        expect(matchMovies(movies, "", anilist).map(m => m.id)).toEqual(["r", "o"])
        expect(matchMovies(movies, "weather", anilist).map(m => m.id)).toEqual(["o"])
        expect(matchMovies(null, "", anilist)).toEqual([])
    })
})
