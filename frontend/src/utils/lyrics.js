/**
 * The synced lyric line being sung: the last one that has started
 * @param {{ at: number }[]} lines the lines in time order
 * @param {number} secs how far into the track
 * @returns the line's index, -1 before the first line starts
 */
export function activeLine(lines, secs) {
    let lo = 0
    let hi = lines.length - 1
    let found = -1
    while (lo <= hi) {
        const mid = (lo + hi) >> 1
        if (lines[mid].at <= secs) {
            found = mid
            lo = mid + 1
        } else {
            hi = mid - 1
        }
    }
    return found
}

/**
 * Where to scroll a lyrics box so a line sits in its middle
 * @param {number} lineTop the line's offsetTop within the box
 * @param {number} lineHeight the line's height
 * @param {number} boxHeight the box's visible height
 */
export function centeredScroll(lineTop, lineHeight, boxHeight) {
    return Math.max(0, lineTop + lineHeight / 2 - boxHeight / 2)
}
