/**
 * Where the skip segments sit on the seek bar, as percentages of its width
 * @param {object[]} segments [{ type, start, end }] in seconds
 * @param {number} duration the video's length in seconds
 * @returns [{ type, left, width }], none while the length isn't known
 */
export function segmentMarks(segments, duration) {
    if (!(duration > 0) || !Number.isFinite(duration)) return []
    const clamp = t => Math.min(Math.max(t, 0), duration)
    return segments
        .map(seg => ({ type: seg.type, start: clamp(seg.start), end: clamp(seg.end) }))
        .filter(seg => seg.end > seg.start)
        .map(seg => ({
            type: seg.type,
            left: (seg.start / duration) * 100,
            width: ((seg.end - seg.start) / duration) * 100,
        }))
}

/**
 * Which of hls.js's audio renditions plays an audio track of the file. Each rendition's
 * playlist sits in that track's folder on the server, a<stream index>
 * @param {object[]} renditions hls.audioTracks, each with its playlist url
 * @param {number} audioIndex the file's stream index of the track
 * @returns its place in renditions, -1 when it isn't one
 */
export function renditionFor(renditions, audioIndex) {
    return (renditions ?? []).findIndex(r => {
        const match = /\/a(\d+)\/playlist\.m3u8/.exec(r?.url ?? "")
        return match !== null && Number(match[1]) === audioIndex
    })
}

/**
 * Play one of the file's audio tracks in Safari's own player, which lists them in the order the
 * server does
 * @param {AudioTrackList} native the video's audioTracks
 * @param {object[]} tracks the file's audio tracks, each with its stream index
 * @param {number} audioIndex the stream index of the track to play
 * @returns whether it could, false when the player's list isn't the file's
 */
export function enableNativeAudio(native, tracks, audioIndex) {
    const place = tracks.findIndex(a => a.index === audioIndex)
    if (!native || native.length !== tracks.length || place < 0) return false
    for (let i = 0; i < native.length; i++) {
        // one already right is left alone, so nothing reloads
        if (native[i].enabled !== (i === place)) native[i].enabled = i === place
    }
    return true
}

/**
 * How far ahead the video has loaded from where it's playing
 * @param {TimeRanges} ranges the video's buffered ranges
 * @param {number} t where it's playing, in seconds
 * @returns the end of the loaded range t is in, 0 when t isn't loaded
 */
export function bufferedEnd(ranges, t) {
    // a range starting just ahead still counts, the video sits a moment before it after a seek
    for (let i = 0; i < (ranges?.length ?? 0); i++) {
        if (ranges.start(i) <= t + 0.5 && t <= ranges.end(i)) return ranges.end(i)
    }
    return 0
}

/**
 * How far along the seek bar a pointer is
 * @param {number} clientX the pointer's x
 * @param {{ left: number, width: number }} rect the bar's bounding box
 * @returns 0 to 1
 */
export function seekFraction(clientX, rect) {
    if (!(rect.width > 0)) return 0
    return Math.min(Math.max((clientX - rect.left) / rect.width, 0), 1)
}

/**
 * Whether to play the stream with the browser's own HLS player instead of hls.js: in Safari
 * (iPhone, iPad, Mac), where only its own player can be sent to a TV with AirPlay. hls.js there
 * uses ManagedMediaSource, which turns AirPlay off. Chrome plays HLS itself too nowadays, but
 * stays on hls.js, whose loading and errors the player handles better
 * @param {HTMLVideoElement} video the player's video
 * @param {Window} win the window, given in tests
 */
export function prefersNativeHls(video, win = window) {
    return !!win.WebKitPlaybackTargetAvailabilityEvent && !!video?.canPlayType("application/vnd.apple.mpegurl")
}
