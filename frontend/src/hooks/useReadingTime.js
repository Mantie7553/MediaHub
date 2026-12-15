import { useEffect } from "react"
import { readingInput, readingTick, startReading, takeReading } from "../utils/activityTime"
import { sendTime } from "../services/timeService"

const TICK_MS = 5000
const INPUT_EVENTS = ["pointerdown", "keydown", "wheel", "scroll", "touchstart"]

/**
 * Count the time spent reading a manga or light novel while its reader is open, for the user's
 * stats: only while the page is visible and they've turned a page, scrolled or tapped in the last
 * couple of minutes. Sent every 30 seconds or so, and when the reader closes
 * @param {string} mediaItemId the manga or light novel
 */
export default function useReadingTime(mediaItemId) {
    useEffect(() => {
        if (!mediaItemId) return
        let state = startReading(Date.now())
        const visible = () => document.visibilityState === "visible"

        function send(force, keepalive = false) {
            state = readingTick(state, Date.now(), visible())
            const taken = takeReading(state, force)
            state = taken.state
            if (taken.secs > 0) sendTime("read", mediaItemId, taken.secs, keepalive)
        }
        const onInput = () => { state = readingInput(state, Date.now()) }
        const onVisibility = () => { if (!visible()) send(true, true) }
        const onPageHide = () => send(true, true)

        const timer = setInterval(() => send(false), TICK_MS)
        // capture, so a scroll inside the reader's own scrolling box counts too
        INPUT_EVENTS.forEach(e => window.addEventListener(e, onInput, { capture: true, passive: true }))
        document.addEventListener("visibilitychange", onVisibility)
        window.addEventListener("pagehide", onPageHide)
        return () => {
            clearInterval(timer)
            INPUT_EVENTS.forEach(e => window.removeEventListener(e, onInput, { capture: true }))
            document.removeEventListener("visibilitychange", onVisibility)
            window.removeEventListener("pagehide", onPageHide)
            send(true, true)
        }
    }, [mediaItemId])
}
