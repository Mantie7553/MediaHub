import { create } from "zustand"
import { readStored, writeStored } from "../utils/storage"
import { shuffled } from "../utils/collections"
import { deviceId, deviceName, pickupResumeAt, shouldPickUp } from "../utils/musicSession"
import api from "../services/api"
import { getAccessToken, refreshSession } from "../services/session"

const STORAGE_KEY = "mediahub.player"
// the updated_at of the server's session this device last saved or took up, so it doesn't take
// up its own saves, or the same one twice
const SESSION_KEY = "mediahub.player.session"
const SESSION_URL = "/me/music/session"
// fetch's keepalive (finishing a save as the page closes) refuses bodies over 64 KB
const KEEPALIVE_MAX_BYTES = 60 * 1024
const REPEAT_MODES = ["off", "all", "one"]

// what the repeat button does from each mode, for its label
export const REPEAT_LABELS = { off: "Repeat", all: "Repeat all, turn on repeat one", one: "Repeat one, turn repeat off" }

// the queue's indexes in play order: in order, or shuffled with the track at `first` up front
function playOrder(length, shuffle, first) {
    const indexes = [...Array(length).keys()]
    if (!shuffle) return indexes
    return [first, ...shuffled(indexes.filter(i => i !== first))]
}

/**
 * The track Next would play: the one after the current in play order, the first again after
 * the last with repeat all, null when the queue ends there
 * @param {object} state the audio store's state ({ queue, order, position, repeat })
 */
export function upcomingTrack({ queue, order, position, repeat }) {
    if (position < 0 || queue.length < 2) return null
    if (position < order.length - 1) return queue[order[position + 1]] ?? null
    return repeat === "all" ? queue[order[0]] ?? null : null
}

// whether this device has the server's session (the one other devices pick up), and whether the
// next save takes it over: playing was just started here. Not kept over reloads: a reloaded
// device takes it again by playing
const session = { owns: false, claimNext: false }

// a saved queue checked over, as the store's state, paused where it was left. Empty when it's
// not one the player could play
function fromSaved(saved) {
    const { queue, order, position } = saved ?? {}
    if (!Array.isArray(queue) || !Array.isArray(order) || order.length !== queue.length || !queue[order[position]]) return {}
    return {
        queue, order, position,
        currentTrack: queue[order[position]],
        shuffle: saved.shuffle === true,
        repeat: REPEAT_MODES.includes(saved.repeat) ? saved.repeat : "off",
        resumeAt: Number(saved.time) || 0,
        source: typeof saved.source === "string" && saved.source.startsWith("/") ? saved.source : null,
    }
}

// the player as it was before the page was reloaded, paused where it was left
function restore() {
    try {
        return fromSaved(JSON.parse(readStored(STORAGE_KEY, "null")))
    } catch {
        return {}
    }
}

// source is the page the queue was played from (/albums/<id>, /playlists/<id>), which the bar links to
const empty = { currentTrack: null, isPlaying: false, queue: [], order: [], position: -1, resumeAt: 0, source: null, pickedUpFrom: null, handedOffTo: null }

// playing started on this device: its next save takes the session from whichever device had it
const started = { isPlaying: true, pickedUpFrom: null, handedOffTo: null }

const useAudioStore = create((set, get) => ({
    ...empty,
    shuffle: false,
    // off, all (the queue starts over after its last track) or one (the track plays again)
    repeat: "off",
    // where the restored track picks up, in seconds
    ...restore(),

    // play a single track, from the page given when it has one (its album)
    play: (track, source = null) => get().playAlbum([track], 0, source),

    // play from a list of tracks starting at an index, shuffled after it when shuffle is on.
    // source is the page they're played from
    playAlbum: (tracks, index, source = null) => {
        const order = playOrder(tracks.length, get().shuffle, index)
        session.claimNext = true
        set({ queue: tracks, order, position: order.indexOf(index), currentTrack: tracks[index], ...started, resumeAt: 0, source })
    },

    // play a whole album or playlist: from the top, or from a random track when shuffle is on
    playAll: (tracks, source = null) => {
        const first = get().shuffle ? Math.floor(Math.random() * tracks.length) : 0
        get().playAlbum(tracks, first, source)
    },

    pause: () => set({ isPlaying: false }),
    resume: () => {
        session.claimNext = true
        set(started)
    },

    // closing the player puts the queue away on the other devices too, when this one has it
    stop: () => {
        if (session.owns && getAccessToken()) api.delete(SESSION_URL, { params: { device_id: deviceId() } }).catch(() => {})
        session.owns = false
        session.claimNext = false
        set(empty)
        writeStored(STORAGE_KEY, "null")
    },

    // the next track. After the last one the queue starts over: playing on with repeat all,
    // paused on the first track otherwise
    next: () => {
        const { queue, order, position, repeat } = get()
        if (queue.length === 0) return
        const atEnd = position >= order.length - 1
        const nextPosition = atEnd ? 0 : position + 1
        set({
            position: nextPosition,
            currentTrack: queue[order[nextPosition]],
            resumeAt: 0,
            ...(atEnd && repeat !== "all" ? { isPlaying: false } : {}),
        })
    },

    // the previous track, the last one from the first with repeat all, or the first track again
    prev: () => {
        const { queue, order, position, repeat } = get()
        if (queue.length === 0) return
        const prevPosition = position > 0 ? position - 1 : repeat === "all" ? order.length - 1 : 0
        set({ position: prevPosition, currentTrack: queue[order[prevPosition]], resumeAt: 0 })
    },

    // shuffling keeps the current track playing and shuffles the rest after it; turning it off
    // carries on in the queue's own order from the current track
    toggleShuffle: () => {
        const { queue, order, position, shuffle } = get()
        const current = order[position] ?? 0
        const nextOrder = playOrder(queue.length, !shuffle, current)
        set({ shuffle: !shuffle, order: nextOrder, position: queue.length ? nextOrder.indexOf(current) : -1 })
    },

    cycleRepeat: () => {
        const { repeat } = get()
        set({ repeat: REPEAT_MODES[(REPEAT_MODES.indexOf(repeat) + 1) % REPEAT_MODES.length] })
    },

    // remember the queue and how far into the track it is, for the next page load and, on the
    // server, for picking up on another device. keepalive lets the save finish as the page closes
    save: (time, { keepalive = false } = {}) => {
        const { queue, order, position, shuffle, repeat, currentTrack, source } = get()
        if (!currentTrack) return
        writeStored(STORAGE_KEY, JSON.stringify({ queue, order, position, shuffle, repeat, source, time: Math.floor(time) }))
        return get().sync(time, { keepalive })
    },

    // save to the server's session: taking it over when playing was just started here, keeping
    // it up otherwise. Only the device that has it saves; one that another device took it from
    // hears so (409) and pauses, saying where it's playing now
    sync: (time, { keepalive = false } = {}) => {
        const { queue, order, position, shuffle, repeat, currentTrack, source, isPlaying } = get()
        const claim = session.claimNext
        if (!currentTrack || !getAccessToken() || (!claim && !session.owns)) return
        session.claimNext = false
        const body = {
            device_id: deviceId(),
            device_name: deviceName(),
            state: { queue, order, position, shuffle, repeat, source },
            position_secs: Math.max(Math.floor(time) || 0, 0),
            is_playing: isPlaying,
            claim,
        }
        const closing = keepalive && JSON.stringify(body).length < KEEPALIVE_MAX_BYTES
        return api.put(SESSION_URL, body, closing ? { adapter: "fetch", fetchOptions: { keepalive: true } } : undefined)
            .then(res => {
                session.owns = true
                if (res?.data?.updated_at) writeStored(SESSION_KEY, res.data.updated_at)
            })
            .catch(err => {
                if (err?.response?.status === 409) {
                    session.owns = false
                    set({ isPlaying: false, handedOffTo: err.response.data?.device_name || "another device" })
                } else if (claim) {
                    // the claim didn't get there: the next save tries again
                    session.claimNext = true
                }
            })
    },

    // take up the queue another device saved since this one last saved or took one up, paused
    // where it got to. Resolves whether it did
    pickUp: async () => {
        if (get().isPlaying) return false
        const token = getAccessToken() ?? await refreshSession()
        if (!token) return false
        let remote
        try {
            remote = (await api.get(SESSION_URL)).data
        } catch {
            return false
        }
        // playing may have started here while the session was being asked for
        if (get().isPlaying || !shouldPickUp(remote, deviceId(), readStored(SESSION_KEY, null))) return false
        return get().adopt(remote)
    },

    // the player as another device's session left it, paused, this device not owning it until
    // it plays
    adopt: (remote) => {
        const restored = fromSaved({ ...remote?.state, time: 0 })
        if (!restored.currentTrack) return false
        restored.resumeAt = pickupResumeAt(remote, restored.currentTrack.duration_secs)
        session.owns = false
        session.claimNext = false
        writeStored(SESSION_KEY, remote.updated_at)
        set({ ...restored, isPlaying: false, pickedUpFrom: remote.device_name || "another device", handedOffTo: null })
        get().save(restored.resumeAt)
        return true
    },
}))

// for tests: whether this device has the session, and whether its next save takes it
export function sessionStatus() {
    return { ...session }
}

export default useAudioStore
