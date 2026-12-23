import { describe, expect, it } from "vitest"
import { bufferedEnd, enableNativeAudio, prefersNativeHls, renditionFor, seekFraction, segmentMarks } from "../src/utils/player"

function ranges(...pairs) {
    return { length: pairs.length, start: i => pairs[i][0], end: i => pairs[i][1] }
}

describe("segment marks", () => {
    it("places segments as percentages", () => {
        expect(segmentMarks([{ type: "op", start: 60, end: 150 }], 1200)).toEqual([{ type: "op", left: 5, width: 7.5 }])
    })
    it("clamps to the video and drops empty ones", () => {
        expect(segmentMarks([
            { type: "ed", start: 1100, end: 1300 },
            { type: "recap", start: 50, end: 50 },
            { type: "preview", start: 1250, end: 1300 },
        ], 1200)).toEqual([{ type: "ed", left: (1100 / 1200) * 100, width: (100 / 1200) * 100 }])
    })
    it("has none before the length is known", () => {
        expect(segmentMarks([{ type: "op", start: 0, end: 90 }], 0)).toEqual([])
        expect(segmentMarks([{ type: "op", start: 0, end: 90 }], NaN)).toEqual([])
        expect(segmentMarks([{ type: "op", start: 0, end: 90 }], Infinity)).toEqual([])
    })
})

describe("buffered end", () => {
    it("finds the range playing", () => {
        expect(bufferedEnd(ranges([0, 30], [100, 160]), 120)).toBe(160)
    })
    it("counts a range starting just ahead", () => {
        expect(bufferedEnd(ranges([100.3, 160]), 100)).toBe(160)
    })
    it("is 0 when nothing is loaded there", () => {
        expect(bufferedEnd(ranges([0, 30]), 60)).toBe(0)
        expect(bufferedEnd(undefined, 10)).toBe(0)
    })
})

describe("seek fraction", () => {
    const rect = { left: 100, width: 400 }
    it("is how far along the bar", () => {
        expect(seekFraction(200, rect)).toBe(0.25)
    })
    it("clamps to the bar", () => {
        expect(seekFraction(0, rect)).toBe(0)
        expect(seekFraction(900, rect)).toBe(1)
    })
    it("is 0 for a bar with no width", () => {
        expect(seekFraction(50, { left: 0, width: 0 })).toBe(0)
    })
})

describe("prefers native HLS", () => {
    const video = hls => ({ canPlayType: type => (type === "application/vnd.apple.mpegurl" ? hls : "") })
    const safari = { WebKitPlaybackTargetAvailabilityEvent: class {} }

    it("uses Safari's own player where AirPlay is offered", () => {
        expect(prefersNativeHls(video("maybe"), safari)).toBe(true)
    })
    it("leaves browsers without AirPlay on hls.js, even when they play HLS themselves", () => {
        expect(prefersNativeHls(video("maybe"), {})).toBe(false)
    })
    it("needs the browser to play HLS", () => {
        expect(prefersNativeHls(video(""), safari)).toBe(false)
        expect(prefersNativeHls(null, safari)).toBe(false)
    })
})

describe("enable native audio", () => {
    const tracks = [
        { index: 1, name: "Japanese", language: "jpn" },
        { index: 2, name: "English", language: "eng" },
        { index: 5, name: "English (2)", language: "eng" },
    ]
    const track = (label, language, enabled = false) => ({ label, language, enabled })
    const playing = native => native.filter(t => t.enabled).map(t => t.label || t.language)

    it("finds the track by name, whatever order Safari lists them in", () => {
        const native = [track("English (2)", "en"), track("English", "en", true), track("Japanese", "ja")]
        expect(enableNativeAudio(native, tracks, 1)).toBe(true)
        expect(playing(native)).toEqual(["Japanese"])
        expect(enableNativeAudio(native, tracks, 5)).toBe(true)
        expect(playing(native)).toEqual(["English (2)"])
    })
    it("goes by language when there are no names", () => {
        const native = [track("", "en", true), track("", "en"), track("", "ja")]
        expect(enableNativeAudio(native, tracks, 1)).toBe(true)
        expect(playing(native)).toEqual(["ja"])
    })
    it("changes nothing when it can't tell which track it is", () => {
        const native = [track("", "en"), track("", "en"), track("", "ja", true)]
        expect(enableNativeAudio(native, tracks, 2)).toBe(false)
        expect(playing(native)).toEqual(["ja"])
    })
    it("changes nothing without the track or Safari's list", () => {
        const native = [track("English", "en", true)]
        expect(enableNativeAudio(native, tracks, 1)).toBe(false)
        expect(enableNativeAudio(native, tracks, 9)).toBe(false)
        expect(enableNativeAudio(native, tracks, null)).toBe(false)
        expect(enableNativeAudio(undefined, tracks, 1)).toBe(false)
        expect(playing(native)).toEqual(["English"])
    })
})

describe("rendition for", () => {
    const renditions = [
        { url: "https://x/stream/segments/movie/1/a1/playlist.m3u8?t=abc" },
        { url: "https://x/stream/segments/movie/1/a12/playlist.m3u8?t=abc" },
    ]

    it("finds the rendition playing a track", () => {
        expect(renditionFor(renditions, 12)).toBe(1)
        expect(renditionFor(renditions, 1)).toBe(0)
    })

    it("is -1 for a track that isn't one", () => {
        expect(renditionFor(renditions, 2)).toBe(-1)
        expect(renditionFor(undefined, 1)).toBe(-1)
        expect(renditionFor([{}], 1)).toBe(-1)
    })
})
