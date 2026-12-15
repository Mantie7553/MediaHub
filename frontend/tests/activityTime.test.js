import { describe, expect, it } from "vitest"
import {
    IDLE_AFTER_MS, SEND_EVERY_SECS, listenFlush, listenStep, readingInput, readingTick, startReading, takeReading,
} from "../src/utils/activityTime"

// plays a track from `from` to `to` seconds in quarter-second timeupdates
function play(state, trackId, from, to) {
    const sends = []
    for (let t = from; t <= to; t += 0.25) {
        const step = listenStep(state, trackId, t)
        state = step.state
        if (step.send) sends.push(step.send)
    }
    return { state, sends }
}

describe("listenStep", () => {
    it("sends every 30 seconds of listening", () => {
        const { state, sends } = play(null, "t1", 0, 70)
        expect(sends.length).toBe(2)
        expect(sends[0].trackId).toBe("t1")
        expect(sends[0].secs).toBeGreaterThanOrEqual(SEND_EVERY_SECS)
        expect(state.pending).toBeLessThan(SEND_EVERY_SECS)
    })

    it("doesn't count a seek", () => {
        let { state } = play(null, "t1", 0, 10)
        state = listenStep(state, "t1", 150).state
        expect(state.pending).toBeCloseTo(10)
    })

    it("sends what the last track had when the track changes", () => {
        const { state } = play(null, "t1", 0, 12)
        const step = listenStep(state, "t2", 0)
        expect(step.send.trackId).toBe("t1")
        expect(step.send.secs).toBeCloseTo(12)
        expect(step.state.pending).toBe(0)
    })

    it("flushes what's left", () => {
        const { state } = play(null, "t1", 0, 5)
        const flushed = listenFlush(state)
        expect(flushed.send.secs).toBeCloseTo(5)
        expect(listenFlush(flushed.state).send).toBe(null)
        expect(listenFlush(null).send).toBe(null)
    })
})

describe("reading time", () => {
    it("counts time while visible and recently active", () => {
        let state = startReading(0)
        state = readingTick(state, 5000, true)
        state = readingTick(state, 10000, true)
        expect(state.pending).toBe(10)
    })

    it("counts nothing while hidden", () => {
        let state = startReading(0)
        state = readingTick(state, 5000, false)
        expect(state.pending).toBe(0)
    })

    it("stops counting after a while without input, and starts again on input", () => {
        let state = startReading(0)
        let now = 0
        while (now < IDLE_AFTER_MS + 30000) {
            now += 5000
            state = readingTick(state, now, true)
        }
        const counted = state.pending
        expect(counted).toBeLessThanOrEqual(IDLE_AFTER_MS / 1000)
        state = readingInput(state, now)
        state = readingTick(state, now + 5000, true)
        expect(state.pending).toBe(counted + 5)
    })

    it("ignores a long gap, the device asleep", () => {
        let state = startReading(0)
        state = readingTick(state, 10 * 60 * 1000, true)
        expect(state.pending).toBe(0)
    })

    it("sends once there's enough, or when forced", () => {
        let state = { ...startReading(0), pending: 12 }
        expect(takeReading(state).secs).toBe(0)
        expect(takeReading(state, true).secs).toBe(12)
        state = { ...state, pending: 31 }
        const taken = takeReading(state)
        expect(taken.secs).toBe(31)
        expect(taken.state.pending).toBe(0)
    })
})
