import { describe, expect, it } from "vitest"
import { activeLine, centeredScroll } from "../src/utils/lyrics"

const lines = [{ at: 5 }, { at: 10 }, { at: 10 }, { at: 20.5 }]

describe("activeLine", () => {
    it("is -1 before the first line and with no lines", () => {
        expect(activeLine(lines, 0)).toBe(-1)
        expect(activeLine(lines, 4.99)).toBe(-1)
        expect(activeLine([], 30)).toBe(-1)
    })

    it("is the last line that has started", () => {
        expect(activeLine(lines, 5)).toBe(0)
        expect(activeLine(lines, 9)).toBe(0)
        expect(activeLine(lines, 10)).toBe(2)
        expect(activeLine(lines, 20.4)).toBe(2)
        expect(activeLine(lines, 20.5)).toBe(3)
        expect(activeLine(lines, 999)).toBe(3)
    })
})

describe("centeredScroll", () => {
    it("puts the line in the middle of the box", () => {
        expect(centeredScroll(500, 40, 300)).toBe(370)
    })

    it("doesn't scroll above the top", () => {
        expect(centeredScroll(20, 40, 300)).toBe(0)
    })
})
