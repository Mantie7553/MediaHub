// what's been counted is sent once there's this much, so little is lost if the tab closes
export const SEND_EVERY_SECS = 30

// a reader with no page turn, scroll, tap or key for this long has put it down
export const IDLE_AFTER_MS = 2 * 60 * 1000

// a jump forward bigger than this is a seek, not listening (as for play counts)
const MAX_LISTEN_STEP_SECS = 2

// a gap between reading ticks bigger than this is the device sleeping, not reading
const MAX_READ_STEP_SECS = 30

/**
 * Add up how long a track has actually been listened to, to send for personal stats. Seeking
 * adds nothing, and a new track sends what the last one had
 * @param {object|null} state what this returned last time, null to start
 * @param {string} trackId the track playing
 * @param {number} time the player's position in seconds
 * @returns { state, send } where send is { trackId, secs } once there's enough to send, else null
 */
export function listenStep(state, trackId, time) {
    if (!state || state.trackId !== trackId) {
        const send = state?.pending > 0 ? { trackId: state.trackId, secs: state.pending } : null
        return { state: { trackId, last: time, pending: 0 }, send }
    }
    const step = time - state.last
    const pending = state.pending + (step > 0 && step < MAX_LISTEN_STEP_SECS ? step : 0)
    if (pending >= SEND_EVERY_SECS) {
        return { state: { trackId, last: time, pending: 0 }, send: { trackId, secs: pending } }
    }
    return { state: { trackId, last: time, pending }, send: null }
}

/**
 * What's left to send when listening stops (the tab closing)
 * @param {object|null} state listenStep's state
 * @returns { state, send } like listenStep
 */
export function listenFlush(state) {
    if (!state || state.pending <= 0) return { state, send: null }
    return { state: { ...state, pending: 0 }, send: { trackId: state.trackId, secs: state.pending } }
}

/**
 * Start counting reading time
 * @param {number} now the time in milliseconds
 */
export function startReading(now) {
    return { last: now, lastInput: now, pending: 0 }
}

/**
 * The reader did something (turned a page, scrolled, tapped), so they're still reading
 * @param {object} state the reading state
 * @param {number} now the time in milliseconds
 */
export function readingInput(state, now) {
    return { ...state, lastInput: now }
}

/**
 * Count the time since the last tick as reading when the page was visible and the reader did
 * something recently. A long gap (the device asleep) counts for nothing
 * @param {object} state the reading state
 * @param {number} now the time in milliseconds
 * @param {boolean} visible whether the page can be seen
 * @returns the new state
 */
export function readingTick(state, now, visible) {
    const step = (now - state.last) / 1000
    const active = visible && now - state.lastInput <= IDLE_AFTER_MS
    const add = active && step > 0 && step <= MAX_READ_STEP_SECS ? step : 0
    return { ...state, last: now, pending: state.pending + add }
}

/**
 * Take what's been counted to send, once there's enough or when forced (leaving the reader)
 * @param {object} state the reading state
 * @param {boolean} force send whatever there is
 * @returns { state, secs } where secs is 0 when there's nothing to send yet
 */
export function takeReading(state, force = false) {
    if (state.pending <= 0 || (!force && state.pending < SEND_EVERY_SECS)) return { state, secs: 0 }
    return { state: { ...state, pending: 0 }, secs: state.pending }
}
