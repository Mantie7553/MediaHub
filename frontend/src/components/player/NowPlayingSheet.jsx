import { useEffect, useRef, useState } from "react"
import { createPortal } from "react-dom"
import { Link } from "react-router-dom"
import { ChevronDown, Music, Disc3, Image as ImageIcon } from "lucide-react"
import api from "../../services/api"
import { activeLine, centeredScroll } from "../../utils/lyrics"
import { AudioSeekBar, TransportControls, VolumeControl } from "./AudioControls"

// how long after scrolling the lyrics by hand they stop following the song
const MANUAL_SCROLL_MS = 3000

/**
 * The now-playing sheet: a big cover that flips over to the lyrics, the track's progress and
 * every control. Opened from the audio bar
 * @param {object} dialogRef ref for the <dialog>
 * @param {object} track the playing track, { id, title, artist }
 * @param {string} cover the cover's URL, null for none
 * @param {function} onCoverError called when the cover fails to load
 * @param {string} source the page the music is playing from, null when there is none
 * @param {number} progress seconds played
 * @param {function} onSeek called with the seconds to go to
 * @param {object} transport props for TransportControls
 * @param {object} seek props for AudioSeekBar
 * @param {object} volume props for VolumeControl
 */
export default function NowPlayingSheet({ dialogRef, track, cover, onCoverError, source, progress, onSeek, transport, seek, volume }) {
    const [flipped, setFlipped] = useState(false)
    const lyrics = useLyrics(track.id, flipped)

    function close() {
        dialogRef.current?.close()
    }

    return createPortal(
        <dialog className="modal modal-bottom" ref={dialogRef} onClose={() => setFlipped(false)}
            aria-label={`Now playing: ${track.title}`}>
            <div className="modal-box w-full sm:max-w-lg sm:mx-auto sm:rounded-b-none flex flex-col items-center gap-5 pt-8 sm:pt-5">
                <button className="hidden sm:inline-flex btn btn-ghost btn-sm btn-circle self-start -mb-3 text-base-content/60"
                    onClick={close} aria-label="Close now playing">
                    <ChevronDown size={20} />
                </button>

                <FlipCard flipped={flipped} onFlip={setFlipped} cover={cover} onCoverError={onCoverError}
                    title={track.title} lyrics={lyrics} progress={progress} onSeek={onSeek} />

                <div className="w-full text-center min-w-0">
                    <h2 className="text-xl font-semibold truncate">{track.title}</h2>
                    <p className="text-base-content/60 truncate">{track.artist}</p>
                    {source && (
                        <Link to={source} onClick={close}
                            className="inline-flex items-center gap-1.5 mt-1 text-sm text-primary hover:underline">
                            <Disc3 size={14} /> Go to album
                        </Link>
                    )}
                </div>

                <AudioSeekBar {...seek} stacked className="max-w-sm" />
                <TransportControls {...transport} large />
                <VolumeControl {...volume} className="hidden sm:flex w-full max-w-56" />
            </div>
            <form method="dialog" className="modal-backdrop"><button>close</button></form>
        </dialog>,
        document.body
    )
}

/**
 * A track's lyrics, fetched the first time they're shown and kept for the session
 * @param {string} trackId the track
 * @param {boolean} wanted whether they're being shown
 * @returns {{ status: "loading" | "error" | "ready", data?: object, retry: function }}
 */
function useLyrics(trackId, wanted) {
    // { [trackId]: { data } or { error: true } }
    const [loaded, setLoaded] = useState({})
    const pendingRef = useRef(new Set())
    const entry = loaded[trackId]

    useEffect(() => {
        if (!wanted || entry || pendingRef.current.has(trackId)) return
        pendingRef.current.add(trackId)
        api.get(`/music/${trackId}/lyrics`)
            .then(res => setLoaded(all => ({ ...all, [trackId]: { data: res.data } })))
            .catch(() => setLoaded(all => ({ ...all, [trackId]: { error: true } })))
            .finally(() => pendingRef.current.delete(trackId))
    }, [trackId, wanted, entry])

    // a failed look is tried again the next time the lyrics are shown
    function retry() {
        if (!entry?.error) return
        setLoaded(all => {
            const rest = { ...all }
            delete rest[trackId]
            return rest
        })
    }

    if (!entry) return { status: "loading", retry }
    if (entry.error) return { status: "error", retry }
    return { status: "ready", data: entry.data, retry }
}

// the cover on the front, the lyrics on the back; tapping turns it over
function FlipCard({ flipped, onFlip, cover, onCoverError, title, lyrics, progress, onSeek }) {
    function showLyrics() {
        lyrics.retry()
        onFlip(true)
    }

    return <div className="w-[min(80vw,22rem)] aspect-square shrink-0 perspective-[1200px]">
        <div className={`relative size-full transform-3d transition-transform duration-500 ease-in-out ${flipped ? "rotate-y-180" : ""}`}>
            {/* front: the cover */}
            <button className="absolute inset-0 backface-hidden rounded-box overflow-hidden shadow-raised bg-base-200 cursor-pointer"
                onClick={showLyrics} inert={flipped} aria-label={`${title}, show lyrics`}>
                {cover
                    ? <img src={cover} alt="" onError={onCoverError} className="size-full object-cover" />
                    : <span className="size-full flex items-center justify-center text-base-content/40"><Music size={64} /></span>}
            </button>

            {/* back: the lyrics over a blurred cover */}
            <div className="absolute inset-0 backface-hidden rotate-y-180 rounded-box overflow-hidden shadow-raised bg-base-200 cursor-pointer"
                onClick={() => onFlip(false)} inert={!flipped}>
                {cover && <img src={cover} alt="" aria-hidden className="absolute inset-0 size-full object-cover scale-125 blur-2xl opacity-40" />}
                <div className="absolute inset-0 bg-base-300/60" />
                <button className="absolute top-2 right-2 z-10 btn btn-ghost btn-xs btn-circle text-base-content/60"
                    onClick={e => { e.stopPropagation(); onFlip(false) }} aria-label="Show cover">
                    <ImageIcon size={14} />
                </button>
                <Lyrics lyrics={lyrics} progress={progress} onSeek={onSeek} shown={flipped} />
            </div>
        </div>
    </div>
}

function Lyrics({ lyrics, progress, onSeek, shown }) {
    if (lyrics.status === "loading") {
        return <Centered><span className="loading loading-spinner" aria-label="Loading lyrics" /></Centered>
    }
    if (lyrics.status === "error") return <Centered>Couldn't load the lyrics right now</Centered>
    const { lines, plain, instrumental } = lyrics.data
    if (lines?.length) return <SyncedLyrics lines={lines} progress={progress} onSeek={onSeek} shown={shown} />
    if (plain) {
        return <div className="relative h-full overflow-y-auto px-6 py-8 text-center text-lg font-medium leading-relaxed whitespace-pre-line">
            {plain}
        </div>
    }
    return <Centered>{instrumental ? "Instrumental" : "No lyrics found"}</Centered>
}

function Centered({ children }) {
    return <div className="relative h-full flex items-center justify-center px-6 text-center text-base-content/60">{children}</div>
}

// time-synced lyrics: the line being sung is lit and kept in the middle, tapping a line goes to it
function SyncedLyrics({ lines, progress, onSeek, shown }) {
    const boxRef = useRef(null)
    const lineRefs = useRef([])
    const touchedAtRef = useRef(0)
    const current = activeLine(lines, progress)

    // follow the song, unless the lyrics were just scrolled by hand. Turning the card over jumps
    // straight to the line instead of scrolling there
    const wasShownRef = useRef(false)
    useEffect(() => {
        const box = boxRef.current
        const line = lineRefs.current[Math.max(current, 0)]
        const justShown = shown && !wasShownRef.current
        wasShownRef.current = shown
        if (!shown || !box || !line) return
        if (!justShown && Date.now() - touchedAtRef.current < MANUAL_SCROLL_MS) return
        box.scrollTo({ top: centeredScroll(line.offsetTop, line.offsetHeight, box.clientHeight), behavior: justShown ? "instant" : "smooth" })
    }, [current, shown])

    function touched() {
        touchedAtRef.current = Date.now()
    }

    return <div ref={boxRef} onWheel={touched} onTouchMove={touched}
        className="relative h-full overflow-y-auto px-5 py-[45%] flex flex-col items-center gap-3 text-center">
        {lines.map((line, i) => (
            <button key={i} ref={el => { lineRefs.current[i] = el }}
                onClick={e => { e.stopPropagation(); touchedAtRef.current = 0; onSeek(line.at) }}
                aria-current={i === current ? "true" : undefined}
                className={`text-lg font-semibold leading-snug transition-all duration-300 cursor-pointer hover:text-base-content
                    ${i === current ? "text-base-content scale-105" : "text-base-content/40"}`}>
                {line.text || "♪"}
            </button>
        ))}
    </div>
}
