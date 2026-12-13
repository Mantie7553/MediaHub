import { beforeEach, describe, expect, it, vi } from "vitest"
import useAudioStore, { sessionStatus, upcomingTrack } from "../src/stores/useAudioStore"
import api from "../src/services/api"

vi.mock("../src/services/api", () => ({ default: { get: vi.fn(), put: vi.fn(), delete: vi.fn(), post: vi.fn() } }))
vi.mock("../src/services/session", () => ({ getAccessToken: () => "token", refreshSession: async () => "token" }))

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

const tracks = ["a", "b", "c", "d", "e"].map(id => ({ id, title: id }))
const current = () => useAudioStore.getState().currentTrack?.id

describe("audio queue", () => {
    beforeEach(() => {
        useAudioStore.getState().stop()
        useAudioStore.setState({ shuffle: false, repeat: "off" })
    })

    it("plays through the queue in order", () => {
        useAudioStore.getState().playAlbum(tracks, 1)
        useAudioStore.getState().next()
        expect(current()).toBe("c")
        useAudioStore.getState().prev()
        useAudioStore.getState().prev()
        expect(current()).toBe("a")
    })

    it("stays on the first track at the start", () => {
        useAudioStore.getState().playAlbum(tracks, 0)
        useAudioStore.getState().prev()
        expect(current()).toBe("a")
    })

    it("pauses on the first track after the last one", () => {
        useAudioStore.getState().playAlbum(tracks, 4)
        useAudioStore.getState().next()
        expect(current()).toBe("a")
        expect(useAudioStore.getState().isPlaying).toBe(false)
    })

    it("keeps playing from the start with repeat all, and goes back to the last track", () => {
        useAudioStore.setState({ repeat: "all" })
        useAudioStore.getState().playAlbum(tracks, 4)
        useAudioStore.getState().next()
        expect(current()).toBe("a")
        expect(useAudioStore.getState().isPlaying).toBe(true)
        useAudioStore.getState().prev()
        expect(current()).toBe("e")
    })

    it("cycles repeat off, all, one", () => {
        const { cycleRepeat } = useAudioStore.getState()
        cycleRepeat()
        expect(useAudioStore.getState().repeat).toBe("all")
        cycleRepeat()
        expect(useAudioStore.getState().repeat).toBe("one")
        cycleRepeat()
        expect(useAudioStore.getState().repeat).toBe("off")
    })

    it("shuffles the rest of the queue after the current track, playing each once", () => {
        useAudioStore.getState().playAlbum(tracks, 2)
        useAudioStore.getState().toggleShuffle()
        expect(current()).toBe("c")

        const played = [current()]
        for (let i = 1; i < tracks.length; i++) {
            useAudioStore.getState().next()
            played.push(current())
        }
        expect(played[0]).toBe("c")
        expect([...played].sort()).toEqual(["a", "b", "c", "d", "e"])
    })

    it("starts a new queue shuffled when shuffle is on, from the track picked", () => {
        useAudioStore.setState({ shuffle: true })
        useAudioStore.getState().playAlbum(tracks, 3)
        expect(current()).toBe("d")
        expect(useAudioStore.getState().order[0]).toBe(3)
    })

    it("carries on in order from the current track when shuffle is turned off", () => {
        useAudioStore.setState({ shuffle: true })
        useAudioStore.getState().playAlbum(tracks, 0)
        useAudioStore.getState().next()
        const at = tracks.findIndex(t => t.id === current())
        useAudioStore.getState().toggleShuffle()
        expect(current()).toBe(tracks[at].id)
        useAudioStore.getState().next()
        // the track after it in the album, or the first one again after the last
        expect(current()).toBe(tracks[(at + 1) % tracks.length].id)
    })

    it("remembers the page the queue was played from, until it's closed", () => {
        useAudioStore.getState().playAlbum(tracks, 0, "/albums/1")
        useAudioStore.getState().next()
        expect(useAudioStore.getState().source).toBe("/albums/1")
        useAudioStore.getState().play(tracks[0])
        expect(useAudioStore.getState().source).toBe(null)
        useAudioStore.getState().playAlbum(tracks, 0, "/playlists/2")
        useAudioStore.getState().stop()
        expect(useAudioStore.getState().source).toBe(null)
    })

    it("plays a whole album from the top, or shuffled through every track", () => {
        useAudioStore.getState().playAll(tracks, "/albums/1")
        expect(current()).toBe("a")

        useAudioStore.setState({ shuffle: true })
        useAudioStore.getState().playAll(tracks, "/albums/1")
        const played = [current()]
        for (let i = 1; i < tracks.length; i++) {
            useAudioStore.getState().next()
            played.push(current())
        }
        expect([...played].sort()).toEqual(["a", "b", "c", "d", "e"])
    })

    it("plays a single track as a queue of one", () => {
        useAudioStore.getState().play(tracks[0])
        useAudioStore.getState().next()
        expect(current()).toBe("a")
        expect(useAudioStore.getState().isPlaying).toBe(false)
    })
})

describe("upcomingTrack", () => {
    beforeEach(() => {
        useAudioStore.getState().stop()
        useAudioStore.setState({ shuffle: false, repeat: "off" })
    })
    const upcoming = () => upcomingTrack(useAudioStore.getState())?.id ?? null

    it("is the next track in play order", () => {
        useAudioStore.getState().playAlbum(tracks, 1)
        expect(upcoming()).toBe("c")
    })

    it("follows the shuffled order", () => {
        useAudioStore.setState({ shuffle: true })
        useAudioStore.getState().playAlbum(tracks, 2)
        const { queue, order } = useAudioStore.getState()
        expect(upcoming()).toBe(queue[order[1]].id)
    })

    it("wraps to the first track only with repeat all", () => {
        useAudioStore.getState().playAlbum(tracks, 4)
        expect(upcoming()).toBe(null)
        useAudioStore.setState({ repeat: "all" })
        expect(upcoming()).toBe("a")
    })

    it("is nothing for a single track or an empty queue", () => {
        expect(upcoming()).toBe(null)
        useAudioStore.getState().play(tracks[0])
        expect(upcoming()).toBe(null)
    })
})

describe("handing off between devices", () => {
    const remote = {
        device_id: "phone",
        device_name: "iPhone · Safari",
        state: { queue: tracks, order: [0, 1, 2, 3, 4], position: 2, shuffle: false, repeat: "all", source: "/albums/x" },
        position_secs: 40,
        is_playing: true,
        updated_at: "2026-12-12T10:00:00Z",
        now: "2026-12-12T10:00:05Z",
    }

    beforeEach(() => {
        api.delete.mockResolvedValue({})
        useAudioStore.getState().stop()
        localStorage.clear()
        vi.clearAllMocks()
        api.put.mockResolvedValue({ data: { updated_at: "2026-12-12T10:00:00Z" } })
        api.delete.mockResolvedValue({})
        useAudioStore.setState({ shuffle: false, repeat: "off" })
    })

    it("takes up another device's queue paused, a little past where it last reported", async () => {
        api.get.mockResolvedValue({ data: remote })
        expect(await useAudioStore.getState().pickUp()).toBe(true)
        const state = useAudioStore.getState()
        expect(current()).toBe("c")
        expect(state.isPlaying).toBe(false)
        expect(state.resumeAt).toBe(45)
        expect(state.repeat).toBe("all")
        expect(state.pickedUpFrom).toBe("iPhone · Safari")
        // not this device's until it plays: nothing is saved to the server
        expect(api.put).not.toHaveBeenCalled()
        // and the same session isn't taken up twice
        expect(await useAudioStore.getState().pickUp()).toBe(false)
    })

    it("leaves the queue alone while playing here", async () => {
        api.get.mockResolvedValue({ data: remote })
        useAudioStore.getState().playAlbum(tracks, 0)
        expect(await useAudioStore.getState().pickUp()).toBe(false)
        expect(current()).toBe("a")
    })

    it("takes the session over when playing starts here, then keeps it up", async () => {
        useAudioStore.getState().playAlbum(tracks, 1)
        expect(sessionStatus().claimNext).toBe(true)
        await useAudioStore.getState().save(3)
        expect(api.put).toHaveBeenCalledTimes(1)
        expect(api.put.mock.calls[0][1]).toMatchObject({ claim: true, is_playing: true, position_secs: 3 })
        expect(sessionStatus().owns).toBe(true)

        await useAudioStore.getState().save(8)
        expect(api.put.mock.calls[1][1]).toMatchObject({ claim: false, position_secs: 8 })
    })

    it("claims again after playing a picked up queue", async () => {
        useAudioStore.getState().adopt(remote)
        await useAudioStore.getState().save(45)
        expect(api.put).not.toHaveBeenCalled()
        useAudioStore.getState().resume()
        expect(useAudioStore.getState().pickedUpFrom).toBe(null)
        await useAudioStore.getState().save(45)
        expect(api.put.mock.calls[0][1]).toMatchObject({ claim: true })
    })

    it("pauses when another device has taken over", async () => {
        useAudioStore.getState().playAlbum(tracks, 0)
        await useAudioStore.getState().save(1)
        api.put.mockRejectedValue({ response: { status: 409, data: { device_name: "Windows · Chrome" } } })
        await useAudioStore.getState().save(6)
        const state = useAudioStore.getState()
        expect(state.isPlaying).toBe(false)
        expect(state.handedOffTo).toBe("Windows · Chrome")
        expect(sessionStatus().owns).toBe(false)
    })

    it("tries the claim again when it didn't get there", async () => {
        api.put.mockRejectedValueOnce(new Error("offline"))
        useAudioStore.getState().playAlbum(tracks, 0)
        await useAudioStore.getState().save(1)
        expect(sessionStatus().claimNext).toBe(true)
        await useAudioStore.getState().save(6)
        expect(api.put.mock.calls[1][1]).toMatchObject({ claim: true })
    })

    it("puts the session away when the player is closed here", async () => {
        useAudioStore.getState().playAlbum(tracks, 0)
        await useAudioStore.getState().save(1)
        useAudioStore.getState().stop()
        expect(api.delete).toHaveBeenCalledTimes(1)
    })
})
