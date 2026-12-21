import { CircleStop } from "lucide-react"
import api from "../services/api"
import { toast } from "../stores/useToastStore"
import StatusPill from "../components/StatusPill"
import { ActionMenuItem } from "../components/details/Menus"
import { runLabel, timesLabel } from "../utils/revisit"

/**
 * Watching or reading a completed title again from its details page. The title stays completed;
 * the server counts the time through once every part is finished again
 * @param {object} entry the user's list entry for the title, if any
 * @param {string} mediaId the title
 * @param {string} type its media type
 * @param {function} refresh reloads the user's list afterwards
 * @returns {{ runStartedAt, canStart, start, badge, times, menuItem }}: start() begins one (or
 *  carries on the one under way) and resolves to whether there is one now
 */
export default function useRewatch(entry, mediaId, type, refresh) {
    const runStartedAt = entry?.run_started_at ?? null
    const canStart = entry?.status === "completed"
    const name = runLabel(type)

    async function start() {
        if (runStartedAt) return true
        if (!canStart) return false
        try {
            await api.post(`/me/rewatch/${mediaId}`)
            refresh()
            return true
        } catch (err) {
            toast.error(err, `Could not start ${name.toLowerCase()}`)
            return false
        }
    }

    function stop() {
        api.delete(`/me/rewatch/${mediaId}`)
            .then(() => { toast.success(`Stopped ${name.toLowerCase()}`); refresh() })
            .catch(err => toast.error(err, `Could not stop ${name.toLowerCase()}`))
    }

    return {
        runStartedAt,
        canStart,
        start,
        badge: runStartedAt && <StatusPill label={name} tone="primary" pulse/>,
        times: timesLabel(type, entry?.repeat_count),
        menuItem: runStartedAt && <ActionMenuItem icon={CircleStop} label={`Stop ${name.toLowerCase()}`} onClick={stop}/>,
    }
}
