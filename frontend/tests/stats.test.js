import { describe, expect, it } from "vitest"
import { bucketLabel, hoursText, pointSecs, statsLink, timeStartedLate, unitName } from "../src/utils/stats"

describe("hoursText", () => {
    it("shows minutes under an hour and hours above", () => {
        expect(hoursText(0)).toBe("0 min")
        expect(hoursText(2700)).toBe("45 min")
        expect(hoursText(3600)).toBe("1 h")
        expect(hoursText(3600 * 3.5)).toBe("3.5 h")
        expect(hoursText(3600 * 120.4)).toBe("120 h")
    })
    it("reads nonsense as nothing", () => {
        expect(hoursText(undefined)).toBe("0 min")
        expect(hoursText(-50)).toBe("0 min")
    })
})

describe("bucketLabel", () => {
    it("labels days, weeks and months", () => {
        expect(bucketLabel("2026-12-03T00:00:00Z", "day")).toBe("Dec 3")
        expect(bucketLabel("2026-11-30T00:00:00Z", "week")).toBe("Week of Nov 30")
        expect(bucketLabel("2026-12-01T00:00:00Z", "month")).toBe("Dec 2026")
    })
})

describe("pointSecs", () => {
    const point = { watch_secs: 1, listen_secs: 10, read_secs: 100 }
    it("counts the time that belongs to the type", () => {
        expect(pointSecs(point, "anime")).toBe(1)
        expect(pointSecs(point, "music")).toBe(10)
        expect(pointSecs(point, "manga")).toBe(100)
        expect(pointSecs(point, "all")).toBe(111)
    })
})

describe("statsLink", () => {
    it("links titles and albums to their pages", () => {
        expect(statsLink({ id: "a", type: "light_novel" })).toBe("/light-novels/a")
        expect(statsLink({ id: "b", type: "album" })).toBe("/albums/b")
        expect(statsLink({ id: "c", type: "music_track" })).toBe(null)
    })
})

describe("unitName", () => {
    it("names what each type counts", () => {
        expect(unitName("tv")).toBe("Episodes")
        expect(unitName("music")).toBe("Plays")
        expect(unitName("movie")).toBe(null)
        expect(unitName("all")).toBe(null)
    })
})

describe("timeStartedLate", () => {
    const timeSince = { watch: "2026-10-24T00:00:00Z", listen: "2026-12-14T00:00:00Z", read: null }
    it("gives the day time counting started inside the range", () => {
        expect(timeStartedLate(timeSince, "anime", null)).toBe("2026-10-24")
        expect(timeStartedLate(timeSince, "music", "2026-01-01T00:00:00Z")).toBe("2026-12-14")
    })
    it("is null when counting covers the whole range", () => {
        expect(timeStartedLate(timeSince, "anime", "2026-11-15T00:00:00Z")).toBe(null)
    })
    it("is null when nothing has been counted yet", () => {
        expect(timeStartedLate(timeSince, "manga", null)).toBe(null)
    })
    it("takes the latest start for everything", () => {
        expect(timeStartedLate(timeSince, "all", null)).toBe("2026-12-14")
    })
})
