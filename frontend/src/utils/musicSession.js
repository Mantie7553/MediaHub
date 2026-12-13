import { readStored, writeStored } from "./storage"

const DEVICE_KEY = "mediahub.device"
// a device's last heartbeat (every few seconds while playing) older than this means it stopped
// reporting, its tab asleep in the background: where it got to since can't be guessed
const LIVE_FOR_MS = 30 * 1000

/**
 * This browser's own id, made up once and kept, so the server can tell which device owns
 * what's playing
 */
export function deviceId() {
    let id = readStored(DEVICE_KEY, "")
    if (!id) {
        id = crypto.randomUUID?.() ?? `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`
        writeStored(DEVICE_KEY, id)
    }
    return id
}

/**
 * A short label for a device, shown on the others: "iPhone · Safari", "Windows · Chrome"
 * @param {string} ua the user agent
 */
export function deviceName(ua = navigator.userAgent) {
    const os = /iPhone/.test(ua) ? "iPhone"
        : /iPad/.test(ua) || (/Macintosh/.test(ua) && /Mobile/.test(ua)) ? "iPad"
        : /Android/.test(ua) ? "Android"
        : /Windows/.test(ua) ? "Windows"
        : /Mac OS X|Macintosh/.test(ua) ? "Mac"
        : /CrOS/.test(ua) ? "Chromebook"
        : /Linux/.test(ua) ? "Linux"
        : null
    const browser = /Edg\//.test(ua) ? "Edge"
        : /OPR\/|Opera/.test(ua) ? "Opera"
        : /Firefox\/|FxiOS/.test(ua) ? "Firefox"
        : /Chrome\/|CriOS/.test(ua) ? "Chrome"
        : /Safari\//.test(ua) ? "Safari"
        : null
    return [os, browser].filter(Boolean).join(" · ") || "Another device"
}

/**
 * Whether a device should take up the session the server has: another device's, saved since
 * the last one this device saved or took up
 * @param {object|null} remote the session from GET /me/music/session
 * @param {string} myDevice this device's id
 * @param {string|null} lastKnownAt the updated_at of the session this device last saved or took up
 */
export function shouldPickUp(remote, myDevice, lastKnownAt) {
    if (!remote?.state || remote.device_id === myDevice) return false
    if (!lastKnownAt) return true
    return Date.parse(remote.updated_at) > Date.parse(lastKnownAt)
}

/**
 * Where to start a picked up track: where the other device last said, plus the time since when
 * it's still playing and reporting. Measured on the server's clock, so this device's doesn't matter
 * @param {object} remote the session, with position_secs, is_playing, updated_at and now
 * @param {number} duration the track's length in seconds, when known
 */
export function pickupResumeAt(remote, duration = 0) {
    let at = Number(remote.position_secs) || 0
    const since = Date.parse(remote.now) - Date.parse(remote.updated_at)
    if (remote.is_playing && since > 0 && since < LIVE_FOR_MS) at += since / 1000
    if (duration > 0) at = Math.min(at, Math.max(duration - 1, 0))
    return Math.floor(at)
}
