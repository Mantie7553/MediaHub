import { describe, expect, it, vi } from "vitest"
import { deviceId, deviceName, pickupResumeAt, shouldPickUp } from "../src/utils/musicSession"

// the tests run without a browser: an in-memory localStorage
function memoryStorage() {
    const data = new Map()
    return {
        getItem: key => data.has(key) ? data.get(key) : null,
        setItem: (key, value) => data.set(key, String(value)),
        clear: () => data.clear(),
    }
}
vi.stubGlobal("localStorage", memoryStorage())

const remote = (overrides = {}) => ({
    device_id: "phone",
    device_name: "iPhone · Safari",
    state: { queue: [{ id: "a" }], order: [0], position: 0 },
    position_secs: 100,
    is_playing: false,
    updated_at: "2026-12-12T10:00:00Z",
    now: "2026-12-12T10:00:10Z",
    ...overrides,
})

describe("device identity", () => {
    it("keeps the same id", () => {
        expect(deviceId()).toBeTruthy()
        expect(deviceId()).toBe(deviceId())
    })

    it("names common devices", () => {
        expect(deviceName("Mozilla/5.0 (iPhone; CPU iPhone OS 18_0 like Mac OS X) AppleWebKit/605.1.15 (KHTML, like Gecko) Version/18.0 Mobile/15E148 Safari/604.1")).toBe("iPhone · Safari")
        expect(deviceName("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36")).toBe("Windows · Chrome")
        expect(deviceName("Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Safari/537.36 Edg/131.0.0.0")).toBe("Windows · Edge")
        expect(deviceName("Mozilla/5.0 (Linux; Android 14; Pixel 8) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0.0.0 Mobile Safari/537.36")).toBe("Android · Chrome")
        expect(deviceName("Mozilla/5.0 (Macintosh; Intel Mac OS X 10.15; rv:133.0) Gecko/20100101 Firefox/133.0")).toBe("Mac · Firefox")
        expect(deviceName("")).toBe("Another device")
    })
})

describe("picking up another device's session", () => {
    it("takes up another device's session when nothing was known here", () => {
        expect(shouldPickUp(remote(), "computer", null)).toBe(true)
    })

    it("leaves its own session, an empty one, and one already seen", () => {
        expect(shouldPickUp(remote(), "phone", null)).toBe(false)
        expect(shouldPickUp(null, "computer", null)).toBe(false)
        expect(shouldPickUp("", "computer", null)).toBe(false)
        expect(shouldPickUp(remote(), "computer", "2026-12-12T10:00:00Z")).toBe(false)
        expect(shouldPickUp(remote(), "computer", "2026-12-12T10:05:00Z")).toBe(false)
    })

    it("takes up one saved since the last it knew", () => {
        expect(shouldPickUp(remote(), "computer", "2026-12-12T09:59:00Z")).toBe(true)
    })
})

describe("where a picked up track starts", () => {
    it("starts where a paused device left it", () => {
        expect(pickupResumeAt(remote())).toBe(100)
    })

    it("adds the time since a playing device last reported", () => {
        expect(pickupResumeAt(remote({ is_playing: true }))).toBe(110)
    })

    it("doesn't guess for a device that stopped reporting", () => {
        expect(pickupResumeAt(remote({ is_playing: true, now: "2026-12-12T11:00:00Z" }))).toBe(100)
    })

    it("stays inside the track", () => {
        expect(pickupResumeAt(remote({ is_playing: true }), 105)).toBe(104)
    })
})
