import { describe, expect, it } from "vitest"
import { exampleLink, gapLabel, gapTone, totalMissing } from "../src/utils/metadataCoverage"

describe("gapTone", () => {
    it("is fine with nothing missing or nothing there", () => {
        expect(gapTone(0, 100)).toBe("success")
        expect(gapTone(0, 0)).toBe("success")
    })
    it("warns about a few and flags many", () => {
        expect(gapTone(5, 100)).toBe("warning")
        expect(gapTone(20, 100)).toBe("error")
    })
})

describe("gapLabel", () => {
    it("ticks a complete detail and counts a missing one", () => {
        expect(gapLabel({ field: "genres", missing: 0 }, 10)).toBe("genres ✓")
        expect(gapLabel({ field: "author", missing: 3 }, 1200)).toBe(`author 3 of ${(1200).toLocaleString()}`)
    })
})

describe("exampleLink", () => {
    it("links a title to its page and a track to its album", () => {
        expect(exampleLink("movie", { id: "m1" })).toBe("/movies/m1")
        expect(exampleLink("light_novel", { id: "n1" })).toBe("/light-novels/n1")
        expect(exampleLink("music_track", { id: "t1", album_id: "a1" })).toBe("/albums/a1")
        expect(exampleLink("music_track", { id: "t1" })).toBeNull()
    })
})

describe("totalMissing", () => {
    it("adds every type's gaps", () => {
        expect(totalMissing({ types: [
            { gaps: [{ missing: 2 }, { missing: 0 }] },
            { gaps: [{ missing: 5 }] },
        ] })).toBe(7)
        expect(totalMissing(null)).toBe(0)
    })
})
