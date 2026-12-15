import { Star } from "lucide-react"
import { Link } from "react-router-dom"
import { Panel } from "../../../components/DataTable"
import ColumnChart from "../../../components/charts/ColumnChart"
import EmptyState from "../../../components/states/EmptyState"
import { statsLink } from "../../../utils/stats"

/**
 * How the user scores: titles per score from 1 to 10, the average, and their favourites. Scores
 * aren't tied to when something was watched, so this is every score whatever the range
 * @param {object} ratings the report's ratings
 */
export default function RatingChart({ ratings }) {
    return <Panel title="Your scores" icon={Star} description="Every score you've given, whatever the range.">
        {ratings.count === 0
            ? <EmptyState compact title="No scores yet" hint="Rate something from its page and it counts here."/>
            : <div className="flex flex-col gap-5">
                <ColumnChart title="Titles per score" unit="scores"
                    summary={`average ${ratings.average.toFixed(1)} · ${ratings.count.toLocaleString()} rated`}
                    data={ratings.counts.map((value, i) => ({ key: i + 1, label: `${i + 1}`, value }))}/>
                {ratings.top.length > 0 && <div>
                    <p className="text-sm font-medium mb-2">Favourites</p>
                    <ul className="flex flex-wrap gap-2">
                        {ratings.top.map(t => {
                            const to = statsLink(t)
                            const body = <>
                                <span className="truncate max-w-[14rem]">{t.title}</span>
                                <span className="tabular-nums text-primary">{t.rating}</span>
                            </>
                            const cls = "inline-flex items-center gap-2 rounded-full bg-white/6 ring-1 ring-white/10 px-3 py-1 text-xs"
                            return <li key={`${t.type}:${t.id}`}>
                                {to ? <Link to={to} className={`${cls} hover:bg-white/10 transition-colors`}>{body}</Link> : <span className={cls}>{body}</span>}
                            </li>
                        })}
                    </ul>
                </div>}
            </div>}
    </Panel>
}
