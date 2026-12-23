import { useState, useEffect, useRef } from "react"
import { useParams, useLocation, useNavigate } from "react-router-dom"
import Hls from "hls.js"
import api from "../../services/api"
import ErrorState from "../../components/states/ErrorState"
import { toast } from "../../stores/useToastStore"
import { exitViewer, switchViewer } from "../../utils/navigation"
import { keyForFocused } from "../../utils/keys"
import useDocumentTitle from "../../hooks/useDocumentTitle"
import usePreferences, { savePreferences } from "../../hooks/usePreferences"
import { prepareStream } from "../../services/mediaService"
import { watchedBetween } from "../../utils/watchTime"
import { enableNativeAudio, prefersNativeHls, renditionFor } from "../../utils/player"
import useVideoState from "../../hooks/useVideoState"
import usePlayerChrome from "../../hooks/usePlayerChrome"
import useAirPlay from "../../hooks/useAirPlay"
import SeekBar from "../../components/player/SeekBar"
import PlayerControls, { CenterControls } from "../../components/player/PlayerControls"
import { Airplay, ArrowLeft, FastForward, Settings, X } from "lucide-react"

// how long the next episode waits after one ends, and how far the arrow keys and skip buttons go
const UP_NEXT_SECS = 5
const SKIP_SECS = 10
const SPEEDS = [0.5, 0.75, 1, 1.25, 1.5, 1.75, 2]
// a skipped part ending this close to the end of the video skips to the end, so up next starts
const SKIP_TO_END_SECS = 2
// what the skip button calls each part
const SKIP_NAMES = { op: "opening", ed: "ending", recap: "recap", preview: "preview" }
const NO_SEGMENTS = []
// how close to the end the next episode starts transcoding, so it starts straight away
const PREPARE_NEXT_SECS = 120

export default function PlayerPage() {
    const location = useLocation();
    const navigate = useNavigate();
    const { type, id } = useParams();
    const videoRef = useRef(null);
    const playerRef = useRef(null);
    const [playlistUrl, setPlaylistUrl] = useState(null);
    // [{ index, label, language, selected }]
    const [audioTracks, setAudioTracks] = useState([]);
    // [{ index, label, language }], each burned into the video by the server when chosen, so
    // they show wherever the video goes: fullscreen on an iPhone, picture in picture, a TV
    const [subtitles, setSubtitles] = useState([]);
    // the <video> itself is fullscreen (iPhones, which can't fullscreen anything else)
    const [videoFullscreen, setVideoFullscreen] = useState(false);
    // the whole player is fullscreen, with its controls and everything over the video
    const [playerFullscreen, setPlayerFullscreen] = useState(false);
    // index into subtitles, -1 for off
    const [selectedSubtitle, setSelectedSubtitle] = useState(-1);
    // stream index of the subtitle burned into the current stream, -1 for none
    const [burned, setBurned] = useState(-1);
    // a subtitle the server is still pulling out of the file, burned in once it's ready; -1 for none
    const [pendingSubtitle, setPendingSubtitle] = useState(-1);
    // the server's name for the picture playing (v, v-b5), stopped there when a switch leaves it
    const variantRef = useRef(null);
    // hls.js while it plays, to change audio renditions
    const hlsRef = useRef(null);
    // what's being switched while a new stream starts, e.g. "Switching audio…"
    const [switching, setSwitching] = useState("");
    const [prefsMessage, setPrefsMessage] = useState("");
    const [loading, setLoading] = useState(true);
    const [error, setError] = useState(null);
    // bumped by Try again after the stream failed to start
    const [attempt, setAttempt] = useState(0);
    // the video is waiting for data mid-playback (seeking ahead, slow network)
    const [buffering, setBuffering] = useState(false);
    // which load has taken long enough to explain the wait, see the effect below
    const [slowLoad, setSlowLoad] = useState(null);
    // the audio/subtitle panel. Opened by click rather than focus, because opening a
    // select's native picker takes focus away and would close a focus-based dropdown
    const [languagesOpen, setLanguagesOpen] = useState(false);
    const languagesRef = useRef(null);

    // a tap outside the panel or Escape closes it
    useEffect(() => {
        if (!languagesOpen) return
        function onPointerDown(e) {
            if (!languagesRef.current?.contains(e.target)) setLanguagesOpen(false)
        }
        function onKeyDown(e) {
            if (e.key === "Escape") setLanguagesOpen(false)
        }
        document.addEventListener("pointerdown", onPointerDown)
        document.addEventListener("keydown", onKeyDown)
        return () => {
            document.removeEventListener("pointerdown", onPointerDown)
            document.removeEventListener("keydown", onKeyDown)
        }
    }, [languagesOpen])
    // openings, endings, recaps and previews: [{ type, start, end }], for the video they're of
    const [skipTimes, setSkipTimes] = useState({ for: null, segments: NO_SEGMENTS });
    const skipSegments = skipTimes.for === id ? skipTimes.segments : NO_SEGMENTS;
    // the one playing now, as an index into the segments it was found in
    const [activeSkip, setActiveSkip] = useState({ segments: null, index: -1 });
    const skippable = activeSkip.segments === skipSegments ? skipSegments[activeSkip.index] ?? null : null;
    // the user's preference to skip them without asking
    const { data: prefs } = usePreferences();
    const autoSkip = !!prefs?.auto_skip;
    const [savingSkip, setSavingSkip] = useState(false);

    function toggleAutoSkip(on) {
        setSavingSkip(true)
        savePreferences({ auto_skip: on })
            .catch(err => toast.error(err, "Couldn't save auto skip"))
            .finally(() => setSavingSkip(false))
    }

    const initialPosition = location.state?.position ?? 0;
    const animeId = location.state?.animeId ?? null;
    // the series' page: /anime/ or /tv/
    const seriesPath = location.state?.seriesPath ?? (animeId ? `/anime/${animeId}` : null);
    const episodeList = location.state?.episodes ?? [];
    const currentIndex = episodeList.findIndex(ep => ep.id === id);
    const nextEpisode = episodeList[currentIndex + 1] ?? null;
    const prevEpisode = episodeList[currentIndex - 1] ?? null;
    const saveIntervalRef = useRef(null);
    const positionRef = useRef(0);
    const durationRef = useRef(0);
    // where and whether to play when a (new) playlist is attached
    const startAtRef = useRef(initialPosition);
    const autoplayRef = useRef(true);

    const baseURL = import.meta.env.VITE_API_URL

    // returns the signed playlist URL. Its media token expires after ~2 hours for hls.js, which
    // remints it, and lasts the whole video for Safari's own player (and AirPlay), which can't.
    // start makes the server wait until the transcode reaches that point, audio picks the
    // track (otherwise the user's preferred language). keepSubtitle keeps the current choice.
    // burn is the subtitle to burn into the video (-1 none), otherwise the server burns in the
    // one the user's preferences pick. replaces is the picture being left, which the server stops
    // encoding
    function fetchStream(start = 0, audio = null, keepSubtitle = undefined, burn = undefined, replaces = undefined) {
        const params = {}
        if (start > 0) params.start = Math.floor(start)
        if (audio !== null) params.audio = audio
        if (burn !== undefined) params.burn = burn
        if (replaces) params.replaces = replaces
        if (prefersNativeHls(videoRef.current)) params.native = 1

        return api.get(`/stream/media/${type}/${id}`, { params })
            .then(res => {
                const tracks = (res.data.subtitles ?? []).map(t => ({
                    index: t.index,
                    label: t.label,
                    language: t.language,
                }))
                setAudioTracks(res.data.audio ?? [])
                setSubtitles(tracks)
                setBurned(res.data.burned ?? -1)
                setPendingSubtitle(res.data.subtitle_pending ?? -1)
                variantRef.current = res.data.variant ?? null

                if (keepSubtitle === undefined) {
                    setSelectedSubtitle((res.data.subtitles ?? []).findIndex(t => t.default))
                } else {
                    setSelectedSubtitle(keepSubtitle === null ? -1 : tracks.findIndex(t => t.label === keepSubtitle))
                }
                return `${baseURL}${res.data.playlist}`
            })
    }

    function currentSubtitleLabel() {
        return selectedSubtitle >= 0 ? subtitles[selectedSubtitle]?.label ?? null : null
    }

    // the current choices, for the token remint handler which is set up once per playlist
    const choicesRef = useRef({ audio: null, audioTracks: [], subtitle: null, burn: -1 })
    useEffect(() => {
        choicesRef.current = {
            audio: audioTracks.find(a => a.selected)?.index ?? null,
            audioTracks,
            subtitle: selectedSubtitle >= 0 ? subtitles[selectedSubtitle]?.label ?? null : null,
            // one still loading is asked for again, not dropped
            burn: pendingSubtitle >= 0 ? pendingSubtitle : burned,
        }
    }, [audioTracks, subtitles, selectedSubtitle, burned, pendingSubtitle])

    useEffect(() => {
        fetchStream(initialPosition)
            .then(setPlaylistUrl)
            .catch(err => setError(err))
            .finally(() => setLoading(false))
    // eslint-disable-next-line react-hooks/exhaustive-deps -- fetches once per title and retry, the start position is only for the first load
    }, [id, attempt])

    // the parts to offer to skip. A video without any (or the request failing) just has no button
    useEffect(() => {
        let cancelled = false
        api.get(`/stream/skip/${type}/${id}`)
            .then(res => { if (!cancelled) setSkipTimes({ for: id, segments: res.data.segments ?? [] }) })
            .catch(() => {})
        return () => { cancelled = true }
    }, [type, id])

    // the video stays mounted under the error, it shouldn't keep playing there
    useEffect(() => {
        if (error) videoRef.current?.pause()
    }, [error])

    // a movie's subtitle can take minutes to pull out of the file the first time. It plays
    // without it meanwhile; once it's out, the stream restarts with it burned in
    useEffect(() => {
        if (pendingSubtitle < 0) return
        toast.warning("Subtitles are loading, they'll show in a moment")
        let cancelled = false
        let timer = null
        const check = () => {
            api.get(`/stream/media/${type}/${id}/subtitles`)
                .then(res => {
                    if (cancelled) return
                    if (!res.data.ready) {
                        timer = setTimeout(check, 5000)
                        return
                    }
                    const { audio, subtitle } = choicesRef.current
                    restartStream(audio, pendingSubtitle, subtitle, "Adding subtitles…")
                })
                .catch(() => { if (!cancelled) timer = setTimeout(check, 15000) })
        }
        timer = setTimeout(check, 5000)
        return () => {
            cancelled = true
            clearTimeout(timer)
        }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- polls once per subtitle waited for; the choices are read when it's ready
    }, [pendingSubtitle, type, id])

    function retry() {
        setError(null)
        setLoading(true)
        setAttempt(a => a + 1)
    }

    // a first play waits for the server to start transcoding, which can take a while:
    // after a few seconds say so, so the spinner doesn't look stuck
    const loadKey = `${id}:${attempt}`
    useEffect(() => {
        if (!loading) return
        const timer = setTimeout(() => setSlowLoad(loadKey), 6000)
        return () => clearTimeout(timer)
    }, [loading, loadKey])

    useEffect(() => {
        const video = videoRef.current
        if (!video) return
        const waiting = () => setBuffering(true)
        const ready = () => setBuffering(false)
        video.addEventListener("waiting", waiting)
        for (const event of ["playing", "canplay", "pause", "emptied"]) video.addEventListener(event, ready)
        return () => {
            video.removeEventListener("waiting", waiting)
            for (const event of ["playing", "canplay", "pause", "emptied"]) video.removeEventListener(event, ready)
        }
    }, [])

    // a stream is ready to play: put playback back where it was after a remint, otherwise
    // play it when it should
    function onStreamReady(video, resume) {
        setSwitching("")
        if (resume) {
            video.currentTime = resume.position
            if (resume.playing) video.play().catch(() => {})
            return
        }
        if (autoplayRef.current) video.play().catch(() => {})
    }

    // set up video after playlist loads
    useEffect(() => {
        if (!playlistUrl || !videoRef.current) return;

        const video = videoRef.current;
        // one remint per expiry, cleared once the stream loads again with the new token
        let reminted = false
        let resume = null
        let destroyed = false

        function remint(failed) {
            if (reminted) {
                setError(failed)
                return
            }
            reminted = true
            resume = { position: video.currentTime, playing: !video.paused }
            const { audio, subtitle, burn } = choicesRef.current
            return fetchStream(video.currentTime, audio, subtitle, burn)
                .catch(err => { setError(err); return null })
        }

        // Safari's own player, the only one it can send to a TV with AirPlay. Its token lasts the
        // whole video, so a failure is more likely a dropped connection: load it again, once
        if (prefersNativeHls(video)) {
            // Safari starts on a track in the device's language instead of the chosen one. It can
            // list the tracks after the video loads, so this runs again as they're added and when
            // it first plays, but not after: the viewer can change it in Safari's own controls
            const nativeTracks = video.audioTracks
            let started = false
            const playChosenAudio = () => {
                if (started) return
                const { audio, audioTracks: tracks } = choicesRef.current
                enableNativeAudio(nativeTracks, tracks, audio)
            }
            const onLoaded = () => {
                started = false
                playChosenAudio()
                if (!resume && startAtRef.current > 0) video.currentTime = startAtRef.current
                onStreamReady(video, resume)
                resume = null
            }
            const onPlaying = () => {
                reminted = false
                playChosenAudio()
                started = true
            }
            const onError = () => {
                const code = video.error?.code
                if (!code || code === MediaError.MEDIA_ERR_ABORTED) return
                remint("The video stopped playing")?.then(url => {
                    if (url && !destroyed) video.src = url
                })
            }
            video.addEventListener("loadedmetadata", onLoaded)
            video.addEventListener("playing", onPlaying)
            video.addEventListener("error", onError)
            nativeTracks?.addEventListener?.("addtrack", playChosenAudio)
            video.src = playlistUrl
            return () => {
                destroyed = true
                video.removeEventListener("loadedmetadata", onLoaded)
                video.removeEventListener("playing", onPlaying)
                video.removeEventListener("error", onError)
                nativeTracks?.removeEventListener?.("addtrack", playChosenAudio)
                video.removeAttribute("src")
                video.load()
            }
        }

        if (Hls.isSupported()) {
            // the playlist lists every segment before ffmpeg writes them. Asking for one it
            // hasn't reached (a seek ahead) makes the server restart it there and hold the
            // request open for up to 30s, so wait longer than the default 10s for a first byte
            const start = startAtRef.current
            const hls = new Hls({
                startPosition: start > 0 ? start : 0,
                fragLoadPolicy: {
                    default: {
                        maxTimeToFirstByteMs: 40000,
                        maxLoadTimeMs: 120000,
                        timeoutRetry: { maxNumRetry: 2, retryDelayMs: 0, maxRetryDelayMs: 0 },
                        errorRetry: { maxNumRetry: 6, retryDelayMs: 1000, maxRetryDelayMs: 8000 },
                    },
                },
            })

            hlsRef.current = hls
            hls.loadSource(playlistUrl)
            hls.attachMedia(video)
            hls.on(Hls.Events.MANIFEST_PARSED, () => {
                onStreamReady(video, resume)
                resume = null
            })
            hls.on(Hls.Events.FRAG_LOADED, () => {
                reminted = false
            })
            hls.on(Hls.Events.AUDIO_TRACK_SWITCHED, () => setSwitching(""))
            hls.on(Hls.Events.ERROR, (_, data) => {
                if (data.details === Hls.ErrorDetails.AUDIO_TRACK_LOAD_ERROR ||
                    data.details === Hls.ErrorDetails.AUDIO_TRACK_LOAD_TIMEOUT) {
                    setSwitching("")
                    toast.error(null, "Could not switch the audio track")
                }
                const status = data.response?.code ?? data.networkDetails?.status
                if (status !== 401) return
                remint("Playback session expired")?.then(url => {
                    if (url && !destroyed) hls.loadSource(url)
                })
            })
            return () => {
                destroyed = true
                if (hlsRef.current === hls) hlsRef.current = null
                hls.destroy()
                video.src = ""
            }
        }
    // eslint-disable-next-line react-hooks/exhaustive-deps -- the remint handler is set up once per playlist, fetchStream reads type and id only
    }, [playlistUrl])

    /**
     * Restart playback from the current position with another burned in subtitle (or audio
     * track, on a player that can't change renditions). Each picture is its own transcode on
     * the server, which stops the one being left. Returns whether it worked
     */
    function restartStream(audio, burn, keepSubtitle, message) {
        const video = videoRef.current
        if (!video) return Promise.resolve(false)
        startAtRef.current = video.currentTime
        autoplayRef.current = !video.paused
        setSwitching(message)
        setPrefsMessage("")
        // play what's loaded meanwhile, without asking for more of the picture being left: that
        // would start its encoding again on the server
        const leaving = hlsRef.current
        const replaces = burn !== burned ? variantRef.current : undefined
        if (replaces) leaving?.stopLoad()

        return fetchStream(video.currentTime, audio, keepSubtitle, burn, replaces)
            .then(url => {
                setPlaylistUrl(url)
                return true
            })
            .catch(err => {
                // the current stream keeps playing, so this doesn't need to stop playback
                if (replaces && hlsRef.current === leaving) leaving?.startLoad()
                setSwitching("")
                toast.error(err, message === "Switching audio…" ? "Could not switch the audio track" : "Could not change the subtitles")
                return false
            })
    }

    /**
     * Play another audio track. Each is a rendition beside the picture, so the player changes to
     * it without restarting; only a player without renditions restarts the stream
     */
    function switchAudio(index) {
        const select = () => setAudioTracks(tracks => tracks.map(a => ({ ...a, selected: a.index === index })))
        const hls = hlsRef.current
        if (hls) {
            const rendition = renditionFor(hls.audioTracks, index)
            if (rendition >= 0) {
                if (rendition !== hls.audioTrack) {
                    setSwitching("Switching audio…")
                    hls.audioTrack = rendition
                }
                select()
                return
            }
        }
        if (!hls && enableNativeAudio(videoRef.current?.audioTracks, audioTracks, index)) {
            select()
            return
        }
        restartStream(index, burned, currentSubtitleLabel(), "Switching audio…")
    }

    /**
     * Show a subtitle track (-1 for off). Subtitles are burned into the video, so this
     * restarts the stream with the new one
     */
    function chooseSubtitle(i) {
        const previous = selectedSubtitle
        const track = subtitles[i]
        const burn = track ? track.index : -1
        setSelectedSubtitle(i)
        setPrefsMessage("")
        // another choice replaces the one still loading
        setPendingSubtitle(-1)
        if (burn === burned) return

        const audio = audioTracks.find(a => a.selected)?.index ?? null
        restartStream(audio, burn, track?.label ?? null, "Switching subtitles…")
            .then(ok => { if (!ok) setSelectedSubtitle(previous) })
    }

    /**
     * Save the languages of the current audio and subtitle tracks as the user's defaults
     */
    function saveAsDefault() {
        const audioLanguage = audioTracks.find(a => a.selected)?.language
        const subtitle = selectedSubtitle >= 0 ? subtitles[selectedSubtitle] : null
        const isCode = lang => /^[a-z]{3}$/.test(lang ?? "") && lang !== "und"

        if (subtitle && !isCode(subtitle.language)) {
            setPrefsMessage("This subtitle track has no language set")
            return
        }

        savePreferences({
            audio_language: isCode(audioLanguage) ? audioLanguage : "default",
            subtitle_language: subtitle ? subtitle.language : "off",
        })
            .then(() => setPrefsMessage("Saved as your default"))
            .catch(err => setPrefsMessage(typeof err.response?.data === "string" ? err.response.data : "Could not save"))
    }

    useEffect(() => {
        const video = videoRef.current
        const onChange = () => setPlayerFullscreen(!!playerRef.current && document.fullscreenElement === playerRef.current)
        const onBegin = () => setVideoFullscreen(true)
        const onEnd = () => setVideoFullscreen(false)
        document.addEventListener("fullscreenchange", onChange)
        video?.addEventListener("webkitbeginfullscreen", onBegin)
        video?.addEventListener("webkitendfullscreen", onEnd)
        return () => {
            document.removeEventListener("fullscreenchange", onChange)
            video?.removeEventListener("webkitbeginfullscreen", onBegin)
            video?.removeEventListener("webkitendfullscreen", onEnd)
        }
    }, [])

    // fullscreen the whole player so the controls, skip and up next stay. iPhones
    // can only fullscreen the video, which hands it to their own player
    function toggleFullscreen() {
        const video = videoRef.current
        if (document.fullscreenElement) document.exitFullscreen().catch(() => {})
        else if (playerRef.current?.requestFullscreen) playerRef.current.requestFullscreen().catch(() => {})
        else video?.webkitEnterFullscreen?.()
    }

    // save progress every 5 seconds, on pause, when the page is hidden or closed, and on
    // unmount, with the seconds actually watched since the last save (for Insights)
    useEffect(() => {
        const video = videoRef.current
        let last = null
        let watched = 0

        function onTimeUpdate() {
            if (!video.paused && !video.seeking) watched += watchedBetween(last, video.currentTime)
            last = video.currentTime
        }

        function updateRefs() {
            if (video) {
                positionRef.current = video.currentTime
                durationRef.current = video.duration || durationRef.current
            }
        }

        // keepalive lets the request finish while the page is closing
        function saveProgress(keepalive = false) {
            updateRefs()
            if (positionRef.current <= 0) return
            const endpoint = type === "movie" ? `/movies/${id}/progress` : `/episodes/${id}/progress`
            const sent = watched
            watched = 0
            api.put(endpoint, {
                position_secs: positionRef.current,
                duration_secs: durationRef.current,
                watched_secs: sent,
            }, keepalive ? { adapter: "fetch", fetchOptions: { keepalive: true } } : undefined)
                .catch(() => { watched += sent })
        }

        const onPause = () => saveProgress()
        const onVisibility = () => { if (document.visibilityState === "hidden") saveProgress(true) }
        const onPageHide = () => saveProgress(true)
        video?.addEventListener("timeupdate", onTimeUpdate)
        video?.addEventListener("pause", onPause)
        document.addEventListener("visibilitychange", onVisibility)
        window.addEventListener("pagehide", onPageHide)
        saveIntervalRef.current = setInterval(saveProgress, 5000)

        return () => {
            clearInterval(saveIntervalRef.current)
            video?.removeEventListener("timeupdate", onTimeUpdate)
            video?.removeEventListener("pause", onPause)
            document.removeEventListener("visibilitychange", onVisibility)
            window.removeEventListener("pagehide", onPageHide)
            saveProgress(true)
        }
    }, [type, id])

    function goToEpisode(ep) {
        setLoading(true)
        switchViewer(navigate, location, `/watch/episode/${ep.id}`, { position: 0 });
    }

    function exit() {
        exitViewer(navigate, location, type === "movie" ? `/movies/${id}` : seriesPath)
    }

    // when an episode ends the next one starts after a countdown, unless it's cancelled or the
    // episode is played again. Tied to the episode that ended, so moving on clears it
    const [upNext, setUpNext] = useState(null)
    const countdown = upNext?.from === id ? upNext.secs : null

    // near the end (or once the ending starts) the next episode starts transcoding, once
    useEffect(() => {
        const video = videoRef.current
        if (!video || !nextEpisode) return
        const ending = skipSegments.find(seg => seg.type === "ed")
        let prepared = false
        function onTimeUpdate() {
            const t = video.currentTime
            const nearEnd = video.duration > 0 && video.duration - t < PREPARE_NEXT_SECS
            if (prepared || !(nearEnd || (ending && t >= ending.start))) return
            prepared = true
            prepareStream("episode", nextEpisode.id)
        }
        video.addEventListener("timeupdate", onTimeUpdate)
        return () => video.removeEventListener("timeupdate", onTimeUpdate)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- nextEpisode is a new object each render, its id is what matters
    }, [id, nextEpisode?.id, skipSegments])
    useEffect(() => {
        const video = videoRef.current
        if (!video || !nextEpisode) return
        const start = () => setUpNext({ from: id, secs: UP_NEXT_SECS })
        const cancel = () => setUpNext(null)
        video.addEventListener("ended", start)
        video.addEventListener("play", cancel)
        video.addEventListener("seeking", cancel)
        return () => {
            video.removeEventListener("ended", start)
            video.removeEventListener("play", cancel)
            video.removeEventListener("seeking", cancel)
        }
    }, [id, nextEpisode])
    useEffect(() => {
        if (countdown === null) return
        const timer = setTimeout(() => {
            if (countdown <= 1) goToEpisode(nextEpisode)
            else setUpNext({ from: id, secs: countdown - 1 })
        }, 1000)
        return () => clearTimeout(timer)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- each second of the countdown sets the next one going
    }, [countdown])

    // jump past a part of the video, to the very end when only a moment would be left
    function skipPast(segment) {
        const video = videoRef.current
        if (!video) return
        const duration = video.duration
        video.currentTime = duration && segment.end >= duration - SKIP_TO_END_SECS ? duration : segment.end
    }

    // follow which part is playing for the skip button. With auto skip on each part is skipped
    // once per video, so going back into one on purpose plays it
    useEffect(() => {
        const video = videoRef.current
        if (!video || skipSegments.length === 0) return
        const skipped = new Set()
        let current = -1
        function onTimeUpdate() {
            const t = video.currentTime
            // nothing is worth skipping in the last second of a part
            const i = skipSegments.findIndex(seg => t >= seg.start && t < seg.end - 1)
            if (i >= 0 && autoSkip && !skipped.has(i) && !video.paused) {
                skipped.add(i)
                skipPast(skipSegments[i])
                return
            }
            if (i !== current) {
                current = i
                setActiveSkip({ segments: skipSegments, index: i })
            }
        }
        video.addEventListener("timeupdate", onTimeUpdate)
        return () => video.removeEventListener("timeupdate", onTimeUpdate)
    }, [skipSegments, autoSkip])

    // for the S key, whose handler is set up once per episode
    const skippableRef = useRef(null)
    useEffect(() => { skippableRef.current = skippable }, [skippable])

    const playingEpisode = episodeList[currentIndex]
    useDocumentTitle(playingEpisode ? playingEpisode.title ?? `Episode ${playingEpisode.episode_number}` : null)

    const videoState = useVideoState(videoRef)
    // the seek bar is being dragged, or a mouse is over the controls: they stay up meanwhile
    const [scrubbing, setScrubbing] = useState(false)
    const [overControls, setOverControls] = useState(false)
    const chrome = usePlayerChrome(loading || videoState.paused || languagesOpen || scrubbing || overControls)
    const { show: showChrome, hide: hideChrome } = chrome

    // pausing brings the controls back
    useEffect(() => {
        const video = videoRef.current
        video?.addEventListener("pause", showChrome)
        return () => video?.removeEventListener("pause", showChrome)
    }, [showChrome])

    function togglePlay() {
        const video = videoRef.current
        if (!video) return
        if (video.paused) video.play().catch(() => {})
        else video.pause()
    }

    function seekBy(secs) {
        const video = videoRef.current
        if (!video) return
        const to = video.currentTime + secs
        video.currentTime = Math.min(Math.max(to, 0), video.duration || to)
    }

    // Space or K plays and pauses, the arrows skip, F is fullscreen, M mutes, S skips the opening
    // or ending playing now, Shift+N is the next episode. Each brings the controls up
    useEffect(() => {
        function onKeyDown(e) {
            const video = videoRef.current
            if (!video || keyForFocused(e)) return
            const key = e.key.length === 1 ? e.key.toLowerCase() : e.key
            if (key === " " || key === "k") {
                togglePlay()
            } else if (key === "ArrowLeft" || key === "ArrowRight") {
                seekBy(key === "ArrowLeft" ? -SKIP_SECS : SKIP_SECS)
            } else if (key === "f") {
                toggleFullscreen()
            } else if (key === "m") {
                video.muted = !video.muted
            } else if (key === "s" && !e.shiftKey && skippableRef.current) {
                skipPast(skippableRef.current)
            } else if (key === "n" && e.shiftKey && nextEpisode) {
                goToEpisode(nextEpisode)
            } else {
                return
            }
            e.preventDefault()
            showChrome()
        }
        document.addEventListener("keydown", onKeyDown)
        return () => document.removeEventListener("keydown", onKeyDown)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- goToEpisode only needs the episode it's given, the others read refs
    }, [nextEpisode, showChrome])

    // the bottom controls' height, to keep skip and up next clear of them
    const bottomBarRef = useRef(null)
    const [barHeight, setBarHeight] = useState(0)
    useEffect(() => {
        const bar = bottomBarRef.current
        if (!bar) return
        const observer = new ResizeObserver(() => setBarHeight(bar.offsetHeight))
        observer.observe(bar)
        return () => observer.disconnect()
    }, [])

    const airPlay = useAirPlay(videoRef)

    // a tap on the video shows the controls or, when they're up, hides them. A mouse click plays
    // and pauses instead, as moving the mouse already shows them. Taps on the controls are theirs,
    // and a tap that closes the settings menu does only that
    const menuOpenAtPressRef = useRef(false)
    function onPlayerPointerDown(e) {
        menuOpenAtPressRef.current = languagesOpen
        if (e.target.closest("[data-controls]")) showChrome()
    }
    function onPlayerPointerUp(e) {
        if (e.target.closest("[data-controls]") || menuOpenAtPressRef.current || e.button !== 0) return
        if (e.pointerType === "mouse") {
            if (!loading) togglePlay()
        } else if (chrome.visible) hideChrome()
        else showChrome()
    }
    function onPlayerPointerMove(e) {
        if (e.pointerType === "mouse") showChrome()
    }
    function onPlayerDoubleClick(e) {
        if (!e.target.closest("[data-controls]")) toggleFullscreen()
    }
    // a mouse over the controls keeps them up
    const controlsHover = {
        onPointerEnter: e => { if (e.pointerType === "mouse") setOverControls(true) },
        onPointerLeave: e => { if (e.pointerType === "mouse") setOverControls(false) },
    }

    const selectedAudio = audioTracks.find(a => a.selected)
    const currentEpisode = episodeList[currentIndex]
    const fullscreen = playerFullscreen || videoFullscreen
    // while loading only the top bar shows, so Back can always be reached
    const controlsUp = chrome.visible && !loading && !error
    // skip and up next sit just above the bottom controls while they're up
    const overlayBottom = controlsUp ? barHeight + 12 : 24

    const actions = {
        togglePlay,
        skip: seekBy,
        prev: prevEpisode ? () => goToEpisode(prevEpisode) : null,
        next: nextEpisode ? () => goToEpisode(nextEpisode) : null,
        toggleMute() {
            const video = videoRef.current
            if (!video) return
            if (video.muted && video.volume === 0) video.volume = 0.5
            video.muted = !video.muted
        },
        setVolume(volume) {
            const video = videoRef.current
            if (!video) return
            video.volume = volume
            video.muted = volume === 0
        },
        toggleFullscreen,
        togglePictureInPicture() {
            if (document.pictureInPictureElement) document.exitPictureInPicture().catch(() => {})
            else videoRef.current?.requestPictureInPicture?.().catch(() => {})
        },
        airPlay: airPlay.pick,
    }

    // the default rate too, so a new stream (another audio track) keeps the speed
    function setSpeed(rate) {
        const video = videoRef.current
        if (!video) return
        video.defaultPlaybackRate = rate
        video.playbackRate = rate
    }

    return (
    <div
        ref={playerRef}
        className={`relative h-dvh overflow-hidden bg-black text-white select-none ${!chrome.visible && !loading ? "cursor-none" : ""}`}
        onPointerDown={onPlayerPointerDown}
        onPointerUp={onPlayerPointerUp}
        onPointerMove={onPlayerPointerMove}
        onDoubleClick={onPlayerDoubleClick}
    >
        {/* the video element stays mounted while loading and on an error, so hls.js and the
            listeners always have it */}
        <video
            ref={videoRef}
            playsInline
            x-webkit-airplay="allow"
            crossOrigin="anonymous"
            className={`absolute inset-0 w-full h-full object-contain ${loading ? "invisible" : ""}`}
        />
        {airPlay.casting && !loading && (
            <div className="absolute inset-0 flex flex-col items-center justify-center gap-3 text-center px-6 pointer-events-none" role="status">
                <Airplay size={48} className="text-primary"/>
                <p className="font-medium">Playing on your TV</p>
                <p className="text-sm text-white/60">Use the controls here to pause, seek or change subtitles</p>
            </div>
        )}
        {loading && (
            <div className="absolute inset-0 z-10 flex flex-col items-center justify-center gap-4 text-center px-6" role="status">
                <span className="loading loading-ring loading-lg text-primary"></span>
                <p className="font-medium">Preparing the video…</p>
                {slowLoad === loadKey && (
                    <p className="text-sm text-white/60 max-w-sm animate-fade-in">
                        The first play of a video takes a little longer while the server gets it ready.
                    </p>
                )}
            </div>
        )}
        {!loading && buffering && (
            <div className="absolute inset-0 z-10 flex items-center justify-center pointer-events-none" role="status" aria-label="Buffering">
                <span className="grid size-20 place-items-center rounded-full bg-black/50 backdrop-blur">
                    <span className="loading loading-spinner loading-lg"></span>
                </span>
            </div>
        )}
        {/* phones get the play and skip buttons in the middle, where a thumb reaches them */}
        <div className="sm:hidden absolute inset-0 z-10 flex items-center justify-center pointer-events-none">
            <div
                data-controls
                className={`transition-opacity duration-200 ${controlsUp && !buffering ? "opacity-100 pointer-events-auto" : "opacity-0"}`}
                aria-hidden={!controlsUp}
            >
                <CenterControls video={videoState} skipSecs={SKIP_SECS} actions={actions} hasEpisodes={episodeList.length > 0}/>
            </div>
        </div>
        <header className={`absolute inset-x-0 top-0 z-20 pointer-events-none bg-linear-to-b from-black/80 via-black/40 to-transparent pb-8 pt-[env(safe-area-inset-top)] transition-all duration-200 ease-out ${chrome.visible || loading ? "opacity-100 translate-y-0" : "opacity-0 -translate-y-2"}`}>
            <div data-controls {...controlsHover} className={`flex items-center gap-2 h-14 px-2 sm:px-4 ${chrome.visible || loading ? "pointer-events-auto" : ""}`}>
                <button className="btn btn-ghost btn-sm gap-1.5 text-white hover:bg-white/10 border-0 shrink-0" onClick={exit} aria-label="Back">
                    <ArrowLeft size={18}/> <span className="hidden sm:inline">Back</span>
                </button>
                <div className="flex-1 min-w-0 text-center [text-shadow:0_1px_3px_rgb(0_0_0/0.6)]">
                    {currentEpisode && <>
                        <p className="text-sm font-medium truncate">{currentEpisode.title ?? `Episode ${currentEpisode.episode_number}`}</p>
                        <p className="text-xs text-white/60 tabular-nums">
                            {currentEpisode.season_number ? `Season ${currentEpisode.season_number} · ` : ""}Episode {currentEpisode.episode_number}
                        </p>
                    </>}
                </div>
                {/* as wide as Back, so the title stays centred */}
                <div className="w-8 sm:w-20 shrink-0"></div>
            </div>
        </header>
        {skippable && !loading && countdown === null && (
            <button
                data-controls
                className="absolute z-20 right-3 sm:right-6 btn border-white/20 bg-black/60 hover:bg-black/80 text-white backdrop-blur gap-2 animate-fade-up transition-[bottom] duration-200 ease-out"
                style={{ bottom: overlayBottom }}
                onClick={() => skipPast(skippable)}
            >
                <FastForward size={16}/> Skip {SKIP_NAMES[skippable.type]}
            </button>
        )}
        {countdown !== null && nextEpisode && (
            <div
                data-controls
                className="absolute z-20 right-3 sm:right-6 left-3 sm:left-auto sm:w-80 surface-raised text-base-content p-4 flex items-center gap-4 animate-fade-up transition-[bottom] duration-200 ease-out"
                style={{ bottom: overlayBottom }}
                role="status"
            >
                <div className="radial-progress text-primary shrink-0 text-sm font-semibold tabular-nums"
                    style={{ "--value": (countdown / UP_NEXT_SECS) * 100, "--size": "3rem", "--thickness": "3px" }}
                    aria-label={`Next episode in ${countdown} seconds`}>
                    {countdown}
                </div>
                <div className="min-w-0 flex-1">
                    <p className="text-xs font-medium uppercase tracking-wider text-primary">Up next</p>
                    <p className="text-sm font-medium truncate">
                        Episode {nextEpisode.episode_number}{nextEpisode.title ? ` · ${nextEpisode.title}` : ""}
                    </p>
                    <button className="btn btn-primary btn-sm mt-2" onClick={() => goToEpisode(nextEpisode)}>Play now</button>
                </div>
                <button className="btn btn-ghost btn-sm btn-circle self-start" onClick={() => setUpNext(null)} aria-label="Cancel next episode">
                    <X size={16}/>
                </button>
            </div>
        )}
        {/* burned in subtitles are part of the picture and can't move, so the shade is lighter over them */}
        <div className={`absolute inset-x-0 bottom-0 z-20 pointer-events-none bg-linear-to-t ${burned >= 0 ? "from-black/55 via-black/20" : "from-black/85 via-black/45"} to-transparent pt-12 transition-all duration-200 ease-out ${controlsUp ? "opacity-100 translate-y-0" : "opacity-0 translate-y-2"}`}>
            <div
                ref={bottomBarRef}
                data-controls
                {...controlsHover}
                className={`flex flex-col px-3 sm:px-5 pb-[max(0.5rem,env(safe-area-inset-bottom))] ${controlsUp ? "pointer-events-auto" : ""}`}
            >
                <SeekBar
                    currentTime={videoState.currentTime}
                    duration={videoState.duration}
                    buffered={videoState.buffered}
                    segments={skipSegments}
                    onSeek={t => { if (videoRef.current) videoRef.current.currentTime = t }}
                    onScrubbing={setScrubbing}
                />
                <PlayerControls video={videoState} skipSecs={SKIP_SECS} actions={actions} hasEpisodes={episodeList.length > 0} fullscreen={fullscreen} airPlay={airPlay}>
                    <div className="relative" ref={languagesRef}>
                        <button
                            className={`btn btn-ghost btn-sm btn-square text-white hover:bg-white/10 border-0 ${languagesOpen ? "bg-white/10" : ""}`}
                            aria-label="Audio, subtitles and speed"
                            aria-expanded={languagesOpen}
                            onClick={() => setLanguagesOpen(!languagesOpen)}
                        >
                            <Settings size={18} className={`transition-transform duration-300 ${languagesOpen ? "rotate-45" : ""}`}/>
                        </button>
                        {languagesOpen && <div className="absolute right-0 bottom-full mb-3 surface-raised text-base-content z-30 w-[min(20rem,calc(100vw-1.5rem))] max-h-[calc(100dvh-8rem)] overflow-y-auto p-4 flex flex-col gap-4 animate-fade-in select-text">
                            <label className="flex flex-col gap-1.5">
                                <span className="text-xs font-medium uppercase tracking-wider text-base-content/50">Audio</span>
                                <select
                                    className="select select-sm w-full"
                                    value={selectedAudio?.index ?? ""}
                                    disabled={audioTracks.length < 2 || switching !== ""}
                                    onChange={e => switchAudio(Number(e.target.value))}
                                >
                                    {audioTracks.length === 0 && <option value="">No audio</option>}
                                    {audioTracks.map(a => (
                                        <option key={a.index} value={a.index}>{a.label}</option>
                                    ))}
                                </select>
                            </label>
                            <label className="flex flex-col gap-1.5">
                                <span className="text-xs font-medium uppercase tracking-wider text-base-content/50">Subtitles</span>
                                <select
                                    className="select select-sm w-full"
                                    value={selectedSubtitle}
                                    disabled={switching !== ""}
                                    onChange={e => chooseSubtitle(Number(e.target.value))}
                                >
                                    <option value={-1}>Off</option>
                                    {subtitles.map((t, i) => (
                                        <option key={t.index} value={i}>{t.label}</option>
                                    ))}
                                </select>
                                {subtitles.length === 0 && (
                                    <span className="text-xs text-base-content/60">This video has no subtitles</span>
                                )}
                            </label>
                            {switching && <span className="text-xs text-base-content/60 flex items-center gap-2">
                                <span className="loading loading-spinner loading-xs"></span> {switching}
                            </span>}
                            {!switching && pendingSubtitle >= 0 && <span className="text-xs text-base-content/60 flex items-center gap-2">
                                <span className="loading loading-spinner loading-xs"></span> Subtitles are loading…
                            </span>}
                            <button className="btn btn-sm btn-primary" onClick={saveAsDefault}>
                                Use these languages by default
                            </button>
                            {prefsMessage && <span className="text-xs text-base-content/70">{prefsMessage}</span>}
                            <label className="flex flex-col gap-1.5 border-t border-white/5 pt-4">
                                <span className="text-xs font-medium uppercase tracking-wider text-base-content/50">Speed</span>
                                <select
                                    className="select select-sm w-full"
                                    value={videoState.rate}
                                    onChange={e => setSpeed(Number(e.target.value))}
                                >
                                    {!SPEEDS.includes(videoState.rate) && <option value={videoState.rate}>{videoState.rate}×</option>}
                                    {SPEEDS.map(s => <option key={s} value={s}>{s === 1 ? "Normal" : `${s}×`}</option>)}
                                </select>
                            </label>
                            <label className="flex items-center justify-between gap-3 border-t border-white/5 pt-4 cursor-pointer">
                                <span className="text-sm">Skip openings and endings</span>
                                <input type="checkbox" className="toggle toggle-primary toggle-sm shrink-0"
                                    checked={autoSkip} disabled={!prefs || savingSkip}
                                    onChange={e => toggleAutoSkip(e.target.checked)}/>
                            </label>
                        </div>}
                    </div>
                </PlayerControls>
            </div>
        </div>
        {error && (
            <div data-controls className="absolute inset-0 z-40 overflow-y-auto bg-base-100 text-base-content select-text">
                <ErrorState error={error} title="Couldn't play this video" onRetry={retry} showBack />
            </div>
        )}
    </div>
)
}
