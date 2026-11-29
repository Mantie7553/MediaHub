/**
 * How the chosen subtitle track is shown: "burn" when the server draws it into the video,
 * "ass" when its ASS file is rendered over the video with its styling, otherwise "vtt" as text
 * (drawn by the player, or by the browser while the video element itself is fullscreen). ASS
 * falls back to WebVTT until its file has downloaded, when the renderer failed, and while the
 * video element itself is fullscreen (iPhones) or in picture in picture, as nothing can be
 * drawn over it then
 * @param {object|null} track the chosen track ({ url, assUrl, burn }), null for off
 * @param {object} options
 * @param {boolean} options.assReady the track's ASS file has downloaded
 * @param {boolean} options.assFailed the ASS renderer couldn't start for it
 * @param {boolean} options.videoFullscreen the video element (not the player) is fullscreen
 * @returns {"off"|"burn"|"ass"|"vtt"}
 */
export function subtitleMode(track, { assReady = false, assFailed = false, videoFullscreen = false } = {}) {
    if (!track) return "off"
    if (track.burn) return "burn"
    if (track.assUrl && assReady && !assFailed && !videoFullscreen && canRenderAss()) return "ass"
    return "vtt"
}

/**
 * Whether this browser has what the ASS renderer needs
 */
function canRenderAss() {
    return typeof Worker !== "undefined" && typeof WebAssembly !== "undefined" &&
        typeof OffscreenCanvas !== "undefined"
}

/**
 * Whether the chosen subtitle track can be shown yet: nothing to download for none or a
 * burned in one, otherwise its WebVTT or ASS file has downloaded
 * @param {object|null} track the chosen track ({ url, assUrl, burn }), null for off
 * @param {object} vttFiles downloaded WebVTT files by track url
 * @param {object} assFiles downloaded ASS files by track ass url
 */
export function subtitleReady(track, vttFiles, assFiles) {
    if (!track || track.burn) return true
    return !!(track.url && vttFiles[track.url]) || !!(track.assUrl && assFiles[track.assUrl])
}
