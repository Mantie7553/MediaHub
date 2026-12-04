import { Play, Pause, SkipBack, SkipForward, Shuffle, Repeat, Repeat1, Volume2, VolumeX } from "lucide-react"
import { REPEAT_LABELS } from "../../stores/useAudioStore"
import Format from "../../utils/format"

/**
 * Shuffle, previous, play/pause, next and repeat, for the audio bar and the now-playing sheet
 * @param {boolean} isPlaying whether the track is playing
 * @param {boolean} hasQueue whether there is more than one track to move between
 * @param {boolean} shuffle whether shuffle is on
 * @param {string} repeat off, all or one
 * @param {function} onTogglePlay, onPrev, onNext, onToggleShuffle, onCycleRepeat the actions
 * @param {boolean} large the sheet's bigger buttons, with every button always shown: the ones
 *  that need a queue are disabled without one. The bar leaves those out, and on phones also
 *  shuffle and repeat
 */
export function TransportControls({ isPlaying, hasQueue, shuffle, repeat, onTogglePlay, onPrev, onNext, onToggleShuffle, onCycleRepeat, large = false }) {
    const RepeatIcon = repeat === "one" ? Repeat1 : Repeat
    const icon = large ? 22 : 16
    const side = large ? "btn btn-ghost btn-circle" : "btn btn-ghost btn-sm btn-circle"
    // the bar hides these on phones; the sheet has room for them
    const roomy = large ? "" : "hidden sm:inline-flex"
    const showQueued = large || hasQueue

    return <div className={`flex items-center ${large ? "justify-between w-full max-w-xs" : "gap-1 sm:gap-3"}`}>
        {showQueued && (
            <button className={`${roomy} ${side} ${shuffle ? "text-primary" : "text-base-content/60"}`}
                onClick={onToggleShuffle} disabled={!hasQueue}
                aria-label={shuffle ? "Turn shuffle off" : "Shuffle"} aria-pressed={shuffle}>
                <Shuffle size={icon} />
            </button>
        )}
        {/* Previous also starts the track over, so the sheet keeps it without a queue */}
        {showQueued && (
            <button className={side} onClick={onPrev} aria-label="Previous track">
                <SkipBack size={icon} fill={large ? "currentColor" : "none"} />
            </button>
        )}
        <button className={`btn btn-circle btn-primary shadow-glow ${large ? "btn-lg" : ""}`}
            onClick={onTogglePlay}
            aria-label={isPlaying ? "Pause" : "Play"}>
            {isPlaying
                ? <Pause size={large ? 26 : 18} fill="currentColor" />
                : <Play size={large ? 26 : 18} fill="currentColor" className="ml-0.5" />}
        </button>
        {showQueued && (
            <button className={side} onClick={onNext} disabled={!hasQueue} aria-label="Next track">
                <SkipForward size={icon} fill={large ? "currentColor" : "none"} />
            </button>
        )}
        <button className={`${roomy} ${side} ${repeat !== "off" ? "text-primary" : "text-base-content/60"}`}
            onClick={onCycleRepeat} aria-label={REPEAT_LABELS[repeat]} aria-pressed={repeat !== "off"}>
            <RepeatIcon size={icon} />
        </button>
    </div>
}

/**
 * The track's progress bar with the time played and its length, tap or drag to seek
 * @param {object} seekBarProps the slider's handlers and aria attributes, from the audio player
 * @param {number} shownTime seconds to show as played (where a drag is, while dragging)
 * @param {number} duration the track's length
 * @param {boolean} dragging whether the bar is being dragged
 * @param {boolean} stacked the times under the bar (the sheet) rather than beside it (the bar)
 */
export function AudioSeekBar({ seekBarProps, shownTime, duration, dragging, stacked = false, className = "" }) {
    const pct = duration ? (shownTime / duration) * 100 : 0
    const bar = <div {...seekBarProps}
        className={`group/seek flex-1 py-1.5 cursor-pointer touch-none outline-none rounded-full focus-visible:ring-2 focus-visible:ring-primary/60 ${stacked ? "w-full" : ""}`}>
        <div className={`${dragging ? "h-1.5" : "h-1"} group-hover/seek:h-1.5 transition-all bg-white/15 rounded-full`}>
            <div className="relative h-full bg-primary rounded-full" style={{ width: `${pct}%` }}>
                <div className={`absolute right-0 top-1/2 size-3 -translate-y-1/2 translate-x-1/2 rounded-full bg-primary shadow transition-opacity
                    ${dragging || stacked ? "opacity-100" : "opacity-0 group-hover/seek:opacity-100 group-focus-visible/seek:opacity-100"}`}/>
            </div>
        </div>
    </div>
    const played = Format.duration(shownTime)
    const length = Format.duration(duration)

    if (stacked) {
        return <div className={`w-full ${className}`}>
            {bar}
            <div className="flex justify-between text-xs text-base-content/50 tabular-nums">
                <span>{played}</span>
                <span>{length}</span>
            </div>
        </div>
    }
    return <div className={`flex items-center gap-2 w-full ${className}`}>
        <span className="text-xs text-base-content/50 w-10 text-right tabular-nums">{played}</span>
        {bar}
        <span className="text-xs text-base-content/50 w-10 tabular-nums">{length}</span>
    </div>
}

/**
 * Mute and the volume slider
 * @param {number} volume 0 to 1
 * @param {boolean} muted whether it's muted
 * @param {function} onChange called with the new volume
 * @param {function} onToggleMute mutes or unmutes
 */
export function VolumeControl({ volume, muted, onChange, onToggleMute, className = "" }) {
    return <div className={`flex items-center gap-1 ${className}`}>
        <button className="btn btn-ghost btn-sm btn-circle text-base-content/60" onClick={onToggleMute} aria-label={muted ? "Unmute" : "Mute"}>
            {muted || volume === 0 ? <VolumeX size={16} /> : <Volume2 size={16} />}
        </button>
        <input type="range" min={0} max={1} step={0.01} value={muted ? 0 : volume}
            onChange={e => onChange(Number(e.target.value))}
            className="range range-primary range-xs flex-1" aria-label="Volume" />
    </div>
}
