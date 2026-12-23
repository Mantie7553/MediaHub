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

// jpn and ja are the same language, Safari may give either
function canonicalLanguage(language) {
    try {
        return new Intl.Locale(language).language
    } catch {
        return ""
    }
}

/**
 * Play one of the file's audio tracks in Safari's own player. Safari lists them in no fixed
 * order, so the track is found by its name in the playlist, or by its language when only one
 * track on each side has it
 * @param {AudioTrackList} native the video's audioTracks
 * @param {object[]} tracks the file's audio tracks: { index, name, language }
 * @param {number} audioIndex the stream index of the track to play
 * @returns whether it could, false when Safari's list doesn't have the track
 */
export function enableNativeAudio(native, tracks, audioIndex) {
    const wanted = tracks.find(a => a.index === audioIndex)
    if (!native || !wanted) return false
    const listed = Array.from({ length: native.length }, (_, i) => native[i])

    let matches = listed.filter(t => t.label && t.label === wanted.name)
    if (matches.length !== 1) {
        const language = canonicalLanguage(wanted.language)
        const sameLanguage = t => language !== "" && language !== "und" && canonicalLanguage(t.language) === language
        matches = tracks.filter(sameLanguage).length === 1 ? listed.filter(sameLanguage) : []
    }
    if (matches.length !== 1) return false

    // turned on before the rest are turned off, and one already right is left alone, so
    // nothing reloads
    if (!matches[0].enabled) matches[0].enabled = true
    for (const track of listed) {
        if (track !== matches[0] && track.enabled) track.enabled = false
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
