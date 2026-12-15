import { ListChecks } from "lucide-react"
import { Link } from "react-router-dom"
import { Panel } from "../../../components/DataTable"
import Cover from "../../../components/Cover"
import StatusPill from "../../../components/StatusPill"
import EmptyState from "../../../components/states/EmptyState"
import { statsLink } from "../../../utils/stats"

const statuses = [
    { key: "current", label: "In progress", tone: "info" },
    { key: "completed", label: "Completed", tone: "success" },
    { key: "planned", label: "Planned", tone: "secondary" },
    { key: "dropped", label: "Dropped", tone: "error" },
    { key: "wishlist", label: "Wishlist", tone: "warning" },
]

const partNames = { anime: "episodes", tv: "episodes", manga: "chapters", light_novel: "volumes" }

/**
 * The user's lists as they are now: how many titles are on each, and how far through the ones
 * in progress they are
 * @param {object} statusCounts the report's statuses
 * @param {object[]} inProgress the report's in_progress
 */
export default function ProgressPanel({ statusCounts, inProgress }) {
    const total = statuses.reduce((sum, s) => sum + (statusCounts[s.key] ?? 0), 0)
    const done = statusCounts.completed ?? 0
    const dropped = statusCounts.dropped ?? 0
    const finishRate = done + dropped > 0 ? Math.round((done / (done + dropped)) * 100) : null

    return <Panel title="Your lists" icon={ListChecks} meta={total.toLocaleString()}
        description={finishRate != null ? `As they are now. You finish ${finishRate}% of what you don't drop.` : "As they are now."}>
        {total === 0
            ? <EmptyState compact title="Nothing on your lists" hint="Add titles to your lists and they're counted here."/>
            : <div className="flex flex-col gap-5">
                <div className="flex flex-wrap gap-2">
                    {statuses.filter(s => statusCounts[s.key] > 0).map(s => (
                        <StatusPill key={s.key} tone={s.tone} label={`${s.label} · ${statusCounts[s.key].toLocaleString()}`}/>
                    ))}
                </div>
                {inProgress.length > 0 && <ul className="flex flex-col gap-3">
                    {inProgress.map(p => {
                        const to = statsLink(p)
                        const pct = Math.round(p.fraction * 100)
                        const parts = partNames[p.type]
                        return <li key={p.id} className="flex items-center gap-3 min-w-0">
                            <Cover src={p.cover_image_url} alt="" className="w-9 aspect-[2/3] shrink-0 rounded-md object-cover"/>
                            <div className="min-w-0 flex-1">
                                <div className="flex items-baseline justify-between gap-3 text-sm">
                                    {to
                                        ? <Link to={to} className="truncate font-medium hover:text-primary transition-colors">{p.title}</Link>
                                        : <span className="truncate font-medium">{p.title}</span>}
                                    <span className="shrink-0 text-xs tabular-nums text-base-content/60">
                                        {parts && p.total > 0 ? `${p.done} / ${p.total} ${parts}` : `${pct}%`}
                                    </span>
                                </div>
                                <div className="mt-1.5 h-1.5 rounded-full bg-white/6 overflow-hidden" role="progressbar"
                                    aria-valuemin={0} aria-valuemax={100} aria-valuenow={pct} aria-label={`${p.title}, ${pct}% done`}>
                                    <div className="h-full rounded-full bg-primary" style={{ width: `${pct}%` }}></div>
                                </div>
                            </div>
                        </li>
                    })}
                </ul>}
            </div>}
    </Panel>
}
