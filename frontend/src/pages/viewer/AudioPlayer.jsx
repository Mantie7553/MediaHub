import { useEffect, useRef, useState } from "react"
import { X, Music, MonitorSmartphone } from "lucide-react"
import useAudioStore, { upcomingTrack } from "../../stores/useAudioStore"
import useSidebarStore from "../../stores/useSidebarStore"
import api from "../../services/api"
import { useLocation } from "react-router-dom"
import { readStored, writeStored } from "../../utils/storage"
import { keyForFocused } from "../../utils/keys"
import { trackListening } from "../../utils/playCount"
import { listenFlush, listenStep } from "../../utils/activityTime"
import { sendTime } from "../../services/timeService"
import Format from "../../utils/format"
import { AudioSeekBar, TransportControls, VolumeControl } from "../../components/player/AudioControls"
import NowPlayingSheet from "../../components/player/NowPlayingSheet"

// how far into a track Previous restarts it instead of going back a track
const RESTART_AFTER_SECS = 3
// how far the arrow keys move the focused progress bar
const KEY_SEEK_SECS = 5
// how often the position is remembered while playing, for picking up after a reload
const SAVE_EVERY_SECS = 5
// how long a signed stream link is reused. Its token lasts at least an hour, so a track started
// with one this old still has half an hour left
const SIGNED_FOR_MS = 30 * 60 * 1000
// the lock screen actions the bar registers, cleared again when it hides
const MEDIA_ACTIONS = ["play", "pause", "previoustrack", "nexttrack", "seekto", "seekbackward", "seekforward"]

export default function AudioPlayer() {
    const { currentTrack, isPlaying, pause, resume, stop, queue, shuffle, repeat, toggleShuffle, cycleRepeat, source, pickedUpFrom, handedOffTo } = useAudioStore()
    // the bar starts where the sidebar ends
    const sidebarCollapsed = useSidebarStore(state => state.collapsed)
    // the video player, readers and login page fill the screen: no tab bar or sidebar to sit beside
    const { pathname } = useLocation()
    const onLogin = pathname === "/login"
    const inLayout = !pathname.startsWith("/watch/") && !pathname.endsWith("/read") && !onLogin
    const audioRef = useRef(null)
    const barRef = useRef(null)
    const sheetRef = useRef(null)
    const visible = currentTrack !== null

    // --player-h is the bar's height (0px when hidden), pages pad their bottoms by it
    useEffect(() => {
        const root = document.documentElement
        const bar = barRef.current
        if (!bar) {
            root.style.setProperty("--player-h", "0px")
            return
        }
        const update = () => root.style.setProperty("--player-h", `${bar.offsetHeight}px`)
        update()
        const observer = new ResizeObserver(update)
        observer.observe(bar)
        return () => {
            observer.disconnect()
            root.style.setProperty("--player-h", "0px")
        }
    }, [visible])
    const [progress, setProgress] = useState(0)
    const [duration, setDuration] = useState(0)
    // where a progress bar is being dragged to (0 to 1), null when it isn't
    const [dragFraction, setDragFraction] = useState(null)
    const [volume, setVolume] = useState(() => {
        const stored = Number(readStored("mediahub.volume", "1"))
        return Number.isFinite(stored) ? Math.min(Math.max(stored, 0), 1) : 1
    })
    const [muted, setMuted] = useState(() => readStored("mediahub.muted", "false") === "true")
    // the cover link signed with each track's stream link, for the track it was signed for.
    // The thumbnail saved with the queue may have expired since
    const [freshCover, setFreshCover] = useState(null)
    // covers that failed to load: the fresh link falls back to the saved one, then to the icon
    const [failedCovers, setFailedCovers] = useState(() => new Set())

    const remintedRef = useRef(false)
    const lastSavedRef = useRef(0)
    // the track the audio element has loaded
    const loadedRef = useRef(null)
    // how long the current track has been listened to, for counting plays
    const listeningRef = useRef(null)
    // seconds listened not yet sent for the user's stats
    const listenTimeRef = useRef(null)

    const baseURL = import.meta.env.VITE_API_URL

    // signed stream links by track, so a track signed ahead (the next in the queue) starts
    // without asking the server first: { url, cover, at }
    const signedRef = useRef(new Map())

    // the audio element can't send the Bearer header, so it plays a signed URL. Signing one
    // also has the server start copying the file off the NAS. fresh skips a reused one
    async function signTrack(trackId, fresh = false) {
        const reused = signedRef.current.get(trackId)
        if (!fresh && reused && Date.now() - reused.at < SIGNED_FOR_MS) return reused
        const res = await api.get(`/stream/music/${trackId}/url`)
        const signed = { url: res.data.url, cover: res.data.cover, at: Date.now() }
        signedRef.current.set(trackId, signed)
        return signed
    }

    // sign the track that plays next while this one plays, so moving on doesn't wait for it
    function signUpcoming() {
        const upcoming = upcomingTrack(useAudioStore.getState())
        if (upcoming) signTrack(upcoming.id).catch(() => {})
    }

    async function loadTrack(trackId, resumeAt = 0, fresh = false) {
        let signed
        try {
            signed = await signTrack(trackId, fresh)
        } catch {
            return
        }

        const audio = audioRef.current
        // the track may have changed while the URL was being fetched
        if (!audio || useAudioStore.getState().currentTrack?.id !== trackId) return

        audio.src = `${baseURL}${signed.url}`
        if (signed.cover) setFreshCover({ id: trackId, url: `${baseURL}${signed.cover}` })
        if (resumeAt > 0) {
            audio.addEventListener("loadedmetadata", () => {
                audio.currentTime = resumeAt
            }, { once: true })
        }
        if (useAudioStore.getState().isPlaying) {
            audio.play().catch(() => {})
        }
    }

    // signed URL expired (or the load failed), get a new one once and resume where we were
    function handleError() {
        if (!audioRef.current || !currentTrack || remintedRef.current) return
        remintedRef.current = true
        loadTrack(currentTrack.id, audioRef.current.currentTime, true)
    }

    // move through the queue. Landing on the same track (a queue of one) loads nothing new, so
    // it starts that track over instead
    function move(step) {
        const before = useAudioStore.getState().currentTrack?.id
        step()
        const audio = audioRef.current
        if (audio && useAudioStore.getState().currentTrack?.id === before) {
            audio.currentTime = 0
            if (useAudioStore.getState().isPlaying) audio.play().catch(() => {})
        }
    }

    function handleNext() {
        move(useAudioStore.getState().next)
    }

    // a few seconds in, Previous starts the track over, like other players
    function handlePrev() {
        const audio = audioRef.current
        if (audio && audio.currentTime > RESTART_AFTER_SECS) {
            audio.currentTime = 0
            return
        }
        move(useAudioStore.getState().prev)
    }

    function handleEnded() {
        const audio = audioRef.current
        if (useAudioStore.getState().repeat === "one" && audio) {
            audio.currentTime = 0
            audio.play().catch(() => {})
            return
        }
        handleNext()
    }

    function togglePlay() {
        if (useAudioStore.getState().isPlaying) pause()
        else resume()
    }

    // play/pause when store state changes, remembering where a pause left off. Playing the
    // loaded track saves straight away too, which takes the session over from another device
    // (a new track saves once it loads)
    useEffect(() => {
        const audio = audioRef.current
        if (!audio) return
        if (isPlaying) {
            audio.play().catch(() => {})
            const { currentTrack: playing, save } = useAudioStore.getState()
            if (audio.currentSrc && loadedRef.current === playing?.id) save(audio.currentTime)
        } else {
            audio.pause()
            // before a track has loaded there is no position yet, saving 0 would lose a restored one
            if (audio.currentSrc) useAudioStore.getState().save(audio.currentTime)
        }
    }, [isPlaying])

    // load new track when currentTrack changes, from where a restored queue left off. Signed out,
    // the stream can't be fetched, so a track waits for the login page to be left
    useEffect(() => {
        const audio = audioRef.current
        if (!audio || !currentTrack || onLogin) return
        if (loadedRef.current === currentTrack.id && audio.currentSrc) return
        loadedRef.current = currentTrack.id
        remintedRef.current = false
        const { resumeAt, save } = useAudioStore.getState()
        lastSavedRef.current = resumeAt
        save(resumeAt)
        loadTrack(currentTrack.id, resumeAt)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only a different track loads, not a new copy of the same one
    }, [currentTrack?.id, onLogin])

    // the now-playing sheet closes when the page changes, like following its album link
    useEffect(() => {
        sheetRef.current?.close()
    }, [pathname])

    // signed out (or the session ran out): the bar hides and the music stops, the queue waits
    // for signing back in
    useEffect(() => {
        if (onLogin) pause()
    }, [onLogin, pause])

    // the saved volume, applied again whenever the bar's audio element is mounted
    useEffect(() => {
        if (!audioRef.current) return
        audioRef.current.volume = volume
        audioRef.current.muted = muted
    }, [volume, muted, visible])

    // the position is saved every few seconds while playing; this catches closing the tab, or
    // leaving it (phones often don't say when a backgrounded tab closes), between
    useEffect(() => {
        function saveNow() {
            if (audioRef.current?.currentSrc) useAudioStore.getState().save(audioRef.current.currentTime, { keepalive: true })
            const { state, send } = listenFlush(listenTimeRef.current)
            listenTimeRef.current = state
            if (send) sendTime("listen", send.trackId, send.secs, true)
        }
        function onHidden() {
            if (document.visibilityState === "hidden") saveNow()
        }
        window.addEventListener("pagehide", saveNow)
        document.addEventListener("visibilitychange", onHidden)
        return () => {
            window.removeEventListener("pagehide", saveNow)
            document.removeEventListener("visibilitychange", onHidden)
        }
    }, [])

    // opening the app, or coming back to it, takes up what another device was playing, paused
    // where it got to. Not while something plays here: that's this device's own
    useEffect(() => {
        if (onLogin) return
        let cancelled = false
        async function check() {
            if (document.visibilityState !== "visible") return
            const pickedUp = await useAudioStore.getState().pickUp()
            const audio = audioRef.current
            if (cancelled || !pickedUp || !audio) return
            // the same track already loaded here doesn't load again, so it moves to the new place
            const { currentTrack: track, resumeAt } = useAudioStore.getState()
            if (loadedRef.current === track?.id && audio.currentSrc) {
                audio.currentTime = resumeAt
                lastSavedRef.current = resumeAt
                setProgress(resumeAt)
            }
        }
        check()
        document.addEventListener("visibilitychange", check)
        return () => {
            cancelled = true
            document.removeEventListener("visibilitychange", check)
        }
    }, [onLogin])

    // Space plays and pauses on library pages; the video player and readers have their own keys
    useEffect(() => {
        if (!visible || !inLayout) return
        function onKeyDown(e) {
            if (e.key !== " " || e.repeat || keyForFocused(e)) return
            e.preventDefault()
            togglePlay()
        }
        document.addEventListener("keydown", onKeyDown)
        return () => document.removeEventListener("keydown", onKeyDown)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- togglePlay reads the store when the key is pressed
    }, [visible, inLayout])

    // the lock screen, notification shade and headphone buttons control the bar too. There are no
    // seek forward/backward actions: iOS (lock screen, Dynamic Island, CarPlay) shows those in place
    // of the previous/next track buttons, so seeking is done by dragging the system progress bar.
    // iOS can lose what a page registered when its now-playing session is rebuilt (a new track, a
    // re-signed stream link, coming back from the background) and falls back to its own ±10 s skip
    // buttons, so this runs again at each of those moments, not just once
    function registerMediaHandlers() {
        if (!("mediaSession" in navigator)) return
        const session = navigator.mediaSession
        const handlers = {
            play: resume,
            pause,
            previoustrack: handlePrev,
            nexttrack: handleNext,
            seekto: e => {
                const audio = audioRef.current
                if (!audio || e.seekTime == null) return
                if (e.fastSeek && typeof audio.fastSeek === "function") audio.fastSeek(e.seekTime)
                else audio.currentTime = e.seekTime
                // move the system bar now, so it doesn't snap back until the next timeupdate
                updatePositionState()
            },
            seekbackward: null,
            seekforward: null,
        }
        for (const [action, handler] of Object.entries(handlers)) {
            try {
                session.setActionHandler(action, handler)
            } catch {
                // a browser without this action just doesn't show its button
            }
        }
    }

    useEffect(() => {
        if (!("mediaSession" in navigator) || !visible) return
        registerMediaHandlers()
        function onVisible() {
            if (document.visibilityState === "visible") registerMediaHandlers()
        }
        document.addEventListener("visibilitychange", onVisible)
        return () => {
            document.removeEventListener("visibilitychange", onVisible)
            for (const action of MEDIA_ACTIONS) {
                try { navigator.mediaSession.setActionHandler(action, null) } catch { /* not supported */ }
            }
        }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- the handlers read the store and audio element when they run
    }, [visible])

    const cover = [freshCover?.id === currentTrack?.id ? freshCover?.url : null, currentTrack?.thumbnail]
        .find(url => url && !failedCovers.has(url)) ?? null

    useEffect(() => {
        if (!("mediaSession" in navigator)) return
        navigator.mediaSession.metadata = currentTrack ? new window.MediaMetadata({
            title: currentTrack.title,
            artist: currentTrack.artist ?? "",
            artwork: cover ? [{ src: new URL(cover, window.location.href).href }] : [],
        }) : null
    }, [currentTrack, cover])

    useEffect(() => {
        if ("mediaSession" in navigator) navigator.mediaSession.playbackState = !visible ? "none" : isPlaying ? "playing" : "paused"
    }, [isPlaying, visible])

    function handleTimeUpdate() {
        const audio = audioRef.current
        if (!audio) return
        setProgress(audio.currentTime)
        setDuration(audio.duration || 0)

        const trackId = useAudioStore.getState().currentTrack?.id
        if (trackId) {
            const listening = trackListening(listeningRef.current, trackId, audio.currentTime, audio.duration || 0)
            listeningRef.current = listening.state
            if (listening.counted) api.post(`/music/${trackId}/plays`).catch(() => {})

            const { state, send } = listenStep(listenTimeRef.current, trackId, audio.currentTime)
            listenTimeRef.current = state
            if (send) sendTime("listen", send.trackId, send.secs)
        }

        if (Math.abs(audio.currentTime - lastSavedRef.current) >= SAVE_EVERY_SECS) {
            lastSavedRef.current = audio.currentTime
            useAudioStore.getState().save(audio.currentTime)
        }
        updatePositionState()
    }

    // the lock screen's progress bar, which is also how it seeks
    function updatePositionState() {
        const audio = audioRef.current
        if (!audio || !("mediaSession" in navigator) || !Number.isFinite(audio.duration) || audio.duration <= 0) return
        try {
            navigator.mediaSession.setPositionState({
                duration: audio.duration,
                position: Math.min(audio.currentTime, audio.duration),
                playbackRate: audio.playbackRate,
            })
        } catch {
            // the lock screen just doesn't show a position
        }
    }

    function seekTo(secs) {
        const audio = audioRef.current
        if (!audio || !duration) return
        audio.currentTime = Math.min(Math.max(secs, 0), duration)
        setProgress(audio.currentTime)
        updatePositionState()
    }

    // where on the bar the pointer is, 0 to 1
    function fractionAt(e) {
        const rect = e.currentTarget.getBoundingClientRect()
        return rect.width ? Math.min(Math.max((e.clientX - rect.left) / rect.width, 0), 1) : 0
    }

    // the progress bars seek by tapping or dragging; while dragging the bar and time follow the
    // finger, and the track jumps there on release
    const seekBarProps = {
        role: "slider",
        tabIndex: 0,
        "aria-label": "Seek",
        "aria-valuemin": 0,
        "aria-valuemax": Math.round(duration),
        "aria-valuenow": Math.round(progress),
        "aria-valuetext": `${Format.duration(progress)} of ${Format.duration(duration)}`,
        onPointerDown: e => {
            if (!duration || (e.pointerType === "mouse" && e.button !== 0)) return
            e.currentTarget.setPointerCapture(e.pointerId)
            setDragFraction(fractionAt(e))
        },
        onPointerMove: e => {
            if (dragFraction !== null) setDragFraction(fractionAt(e))
        },
        onPointerUp: e => {
            if (dragFraction === null) return
            seekTo(fractionAt(e) * duration)
            setDragFraction(null)
        },
        onPointerCancel: () => setDragFraction(null),
        onKeyDown: e => {
            const step = { ArrowLeft: -KEY_SEEK_SECS, ArrowRight: KEY_SEEK_SECS }[e.key]
            if (step === undefined || !audioRef.current) return
            e.preventDefault()
            seekTo(audioRef.current.currentTime + step)
        },
    }

    function changeVolume(value) {
        setVolume(value)
        writeStored("mediahub.volume", String(value))
        if (muted && value > 0) toggleMute()
    }

    function toggleMute() {
        setMuted(!muted)
        writeStored("mediahub.muted", String(!muted))
    }

    if (!currentTrack) return null

    const dragging = dragFraction !== null
    const shownTime = dragging ? dragFraction * duration : progress
    const pct = duration ? (shownTime / duration) * 100 : 0
    const onCoverError = () => setFailedCovers(failed => new Set(failed).add(cover))
    // shared by the bar and the now-playing sheet
    const transport = {
        isPlaying, hasQueue: queue.length > 1, shuffle, repeat,
        onTogglePlay: togglePlay, onPrev: handlePrev, onNext: handleNext, onToggleShuffle: toggleShuffle, onCycleRepeat: cycleRepeat,
    }
    const seek = { seekBarProps, shownTime, duration, dragging }
    const volumeProps = { volume, muted, onChange: changeVolume, onToggleMute: toggleMute }

    return <>
        <audio
            ref={audioRef}
            preload="auto"
            onTimeUpdate={handleTimeUpdate}
            onEnded={handleEnded}
            onError={handleError}
            onLoadedMetadata={registerMediaHandlers}
            onPlaying={() => { remintedRef.current = false; registerMediaHandlers(); signUpcoming() }}
        />
        {/* sits above the mobile tab bar, and beside the sidebar on desktop */}
        <div ref={barRef} className={`fixed right-0 left-0 z-50 transition-[left] duration-200 ${onLogin ? "hidden" : ""}
            ${inLayout ? "bottom-[calc(4rem+env(safe-area-inset-bottom))] lg:bottom-0" : "bottom-0 pb-[env(safe-area-inset-bottom)]"}
            ${!inLayout ? "" : sidebarCollapsed ? "lg:left-[4.5rem]" : "lg:left-60"}
            bg-base-300/90 backdrop-blur-xl border-t border-white/5 shadow-[0_-12px_32px_-12px_rgb(0_0_0/0.6)]`}>
            {/* phones: a thin progress line along the top edge, tap or drag to seek */}
            <div {...seekBarProps} className="sm:hidden absolute inset-x-0 top-0 h-6 -translate-y-1/2 cursor-pointer touch-none outline-none">
                <div className={`${dragging ? "h-1 mt-[10px]" : "h-0.5 mt-[11px]"} bg-white/10 transition-all`}>
                    <div className="relative h-full bg-primary" style={{ width: `${pct}%` }}>
                        {dragging && <div className="absolute right-0 top-1/2 size-3 -translate-y-1/2 translate-x-1/2 rounded-full bg-primary shadow"/>}
                    </div>
                </div>
            </div>

            <div className="flex items-center gap-3 sm:gap-4 px-3 sm:px-4 py-2">
                {/* Track Info: opens the now-playing sheet */}
                <button type="button" onClick={() => sheetRef.current?.showModal()}
                    aria-label={`${currentTrack.title}, open now playing`} aria-haspopup="dialog"
                    className="flex items-center gap-3 min-w-0 flex-1 sm:flex-none sm:w-64 -m-1.5 p-1.5 text-left rounded-field hover:bg-white/5 active:bg-white/10 transition-colors cursor-pointer">
                    {cover ? (
                        <img src={cover} alt="" onError={onCoverError}
                            className="size-11 shrink-0 rounded-lg object-cover shadow-card" />
                    ) : (
                        <div className="size-11 rounded-lg bg-base-200 flex items-center justify-center shrink-0">
                            <Music size={18} />
                        </div>
                    )}
                    <div className="min-w-0">
                        <p className="text-sm font-medium truncate">{currentTrack.title}</p>
                        {/* handing off between devices shows here until playing starts again */}
                        {handedOffTo || pickedUpFrom ? (
                            <p className="flex items-center gap-1 text-xs text-primary truncate" role="status">
                                <MonitorSmartphone size={12} className="shrink-0" aria-hidden="true"/>
                                <span className="truncate">{handedOffTo ? `Playing on ${handedOffTo}` : `Picked up from ${pickedUpFrom}`}</span>
                            </p>
                        ) : (
                            <p className="text-xs text-base-content/60 truncate">{currentTrack.artist}</p>
                        )}
                    </div>
                </button>

                {/* Controls */}
                <div className="sm:flex-1 flex flex-col items-center gap-1">
                    <TransportControls {...transport} />
                    <div className="hidden sm:block w-full max-w-lg">
                        <AudioSeekBar {...seek} />
                    </div>
                </div>

                {/* Volume: phones use their own buttons */}
                <VolumeControl {...volumeProps} className="hidden md:flex w-36" />

                {/* Close */}
                <button className="btn btn-ghost btn-sm btn-circle" onClick={stop} aria-label="Close player">
                    <X size={16} />
                </button>
            </div>
        </div>
        <NowPlayingSheet dialogRef={sheetRef} track={currentTrack} cover={cover} onCoverError={onCoverError}
            source={source} progress={progress} onSeek={seekTo}
            transport={transport} seek={seek} volume={volumeProps} />
    </>
}
