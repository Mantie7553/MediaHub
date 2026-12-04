import { useCallback, useEffect, useState } from "react"

/**
 * AirPlay for the player's video, in Safari: whether a TV or speaker can be picked, whether the
 * video is playing on one, and the picker. Elsewhere nothing is ever available
 * @param {object} videoRef ref to the <video>, which stays mounted
 * @returns {{ available: boolean, casting: boolean, pick: () => void }}
 */
export default function useAirPlay(videoRef) {
    const [available, setAvailable] = useState(false)
    const [casting, setCasting] = useState(false)

    useEffect(() => {
        const video = videoRef.current
        if (!video || typeof window === "undefined" || !window.WebKitPlaybackTargetAvailabilityEvent) return
        const onAvailability = e => setAvailable(e.availability === "available")
        const onTarget = () => setCasting(!!video.webkitCurrentPlaybackTargetIsWireless)
        video.addEventListener("webkitplaybacktargetavailabilitychanged", onAvailability)
        video.addEventListener("webkitcurrentplaybacktargetiswirelesschanged", onTarget)
        return () => {
            video.removeEventListener("webkitplaybacktargetavailabilitychanged", onAvailability)
            video.removeEventListener("webkitcurrentplaybacktargetiswirelesschanged", onTarget)
        }
    }, [videoRef])

    const pick = useCallback(() => {
        videoRef.current?.webkitShowPlaybackTargetPicker?.()
    }, [videoRef])

    return { available, casting, pick }
}
