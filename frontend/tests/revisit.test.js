import { describe, expect, it } from "vitest"
import { doneNow, mangaStartPage, novelStart, runLabel, timesLabel, videoStartAt } from "../src/utils/revisit"

describe("where a video starts", () => {
    it("resumes partway through", () => expect(videoStartAt(600, 1400)).toBe(600))
    it("starts over once watched into the credits", () => expect(videoStartAt(1300, 1400)).toBe(0))
    it("starts over at the very end", () => expect(videoStartAt(1400, 1400)).toBe(0))
    it("starts over when barely started", () => expect(videoStartAt(12, 1400)).toBe(0))
    it("resumes when the length isn't known", () => expect(videoStartAt(600, 0)).toBe(600))
})

describe("the page a chapter opens on", () => {
    it("resumes where it was left", () => expect(mangaStartPage({ last_page_read: 5, page_count: 20 })).toBe(5))
    it("starts over once read to the end", () => expect(mangaStartPage({ last_page_read: 19, page_count: 20 })).toBe(0))
    it("starts over past the end", () => expect(mangaStartPage({ last_page_read: 25, page_count: 20 })).toBe(0))
    it("starts a chapter never opened at the beginning", () => expect(mangaStartPage({ last_page_read: null, page_count: 20 })).toBe(0))
    it("keeps the page when the length isn't known", () => expect(mangaStartPage({ last_page_read: 3, page_count: null })).toBe(3))
})

describe("where a volume opens", () => {
    const anchor = { block: 40, char: 3 }
    it("resumes partway through", () => {
        const start = { pct: 0.4, anchor, bookmark: null }
        expect(novelStart(start)).toBe(start)
    })
    it("starts over once read to the end", () =>
        expect(novelStart({ pct: 1, anchor, bookmark: null })).toEqual({ pct: 0, anchor: null, bookmark: null }))
    it("goes to a bookmark even at the end", () => {
        const start = { pct: 1, anchor, bookmark: 12 }
        expect(novelStart(start)).toBe(start)
    })
})

describe("whether a part is done right now", () => {
    const run = "2026-12-01T10:00:00Z"
    it("is the done mark without a run", () => {
        expect(doneNow(true, "2025-01-01T00:00:00Z", null)).toBe(true)
        expect(doneNow(false, null, null)).toBe(false)
    })
    it("needs finishing again since a run began", () => {
        expect(doneNow(true, "2026-11-30T10:00:00Z", run)).toBe(false)
        expect(doneNow(true, "2026-12-02T10:00:00Z", run)).toBe(true)
        expect(doneNow(true, null, run)).toBe(false)
    })
})

describe("times finished", () => {
    it("says nothing for once", () => expect(timesLabel("anime", 0)).toBeNull())
    it("counts the first time too", () => expect(timesLabel("anime", 2)).toBe("Watched 3×"))
    it("reads for books", () => expect(timesLabel("manga", 1)).toBe("Read 2×"))
    it("says nothing for music", () => expect(timesLabel("music_album", 3)).toBeNull())
    it("names the run", () => {
        expect(runLabel("light_novel")).toBe("Rereading")
        expect(runLabel("tv")).toBe("Rewatching")
    })
})
