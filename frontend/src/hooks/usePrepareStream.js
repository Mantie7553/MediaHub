import { useEffect } from "react"
import { prepareStream } from "../services/mediaService"

/**
 * Start the transcode of what a page's Play button plays, once per title, so pressing it
 * doesn't wait for the server. The start position is the one when the title is first known
 * @param {string} type "episode" or "movie"
 * @param {string|null} id the episode or movie to warm up, null while there is none to play
 * @param {number} [start] where Play starts it, in seconds
 */
export default function usePrepareStream(type, id, start = 0) {
    useEffect(() => {
        if (id) prepareStream(type, id, start)
    // eslint-disable-next-line react-hooks/exhaustive-deps -- once per title, a progress save moving the position shouldn't start another
    }, [type, id])
}
