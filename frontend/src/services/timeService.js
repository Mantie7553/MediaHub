import api from "./api"

/**
 * Add listening or reading time to the user's stats. Best effort: a failed send is dropped rather
 * than retried, it's a few seconds of a total
 * @param {"listen"|"read"} kind what the time was spent doing
 * @param {string} mediaItemId the track, manga or light novel
 * @param {number} secs the seconds since the last send
 * @param {boolean} keepalive let the request finish while the page is closing
 */
export function sendTime(kind, mediaItemId, secs, keepalive = false) {
    if (!mediaItemId || !(secs > 0)) return
    api.post("/me/time", { kind, media_item_id: mediaItemId, secs },
        keepalive ? { adapter: "fetch", fetchOptions: { keepalive: true } } : undefined)
        .catch(() => {})
}
