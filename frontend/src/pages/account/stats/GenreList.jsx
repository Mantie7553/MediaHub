import { Tags } from "lucide-react"
import { Panel } from "../../../components/DataTable"
import EmptyState from "../../../components/states/EmptyState"
import { hoursText } from "../../../utils/stats"

/**
 * The genres of what the user spent time on in the range, most titles first, each with a bar
 * against the top genre and how they rated it
 * @param {object[]} genres the report's genres
 * @param {boolean} tracks whether the titles are tracks (music)
 */
export default function GenreList({ genres, tracks = false }) {
    const most = Math.max(1, ...genres.map(g => g.titles))
    const noun = n => tracks ? (n === 1 ? "track" : "tracks") : (n === 1 ? "title" : "titles")

    return <Panel title="Genres" icon={Tags} description="What you spent time on, by how many titles.">
        {genres.length === 0
            ? <EmptyState compact title="No genres yet" hint="Titles with genres show up here once you've started them."/>
            : <ul className="flex flex-col gap-3.5">
                {genres.map(g => {
                    const details = [
                        g.secs > 0 && hoursText(g.secs),
                        g.completed > 0 && `${g.completed} completed`,
                        g.avg_rating != null && `scored ${g.avg_rating.toFixed(1)}`,
                    ].filter(Boolean)
                    return <li key={g.genre} className="min-w-0">
                        <div className="flex items-baseline justify-between gap-3 text-sm">
                            <span className="truncate font-medium">{g.genre}</span>
                            <span className="shrink-0 tabular-nums text-base-content/70">{g.titles} {noun(g.titles)}</span>
                        </div>
                        <div className="mt-1.5 h-2 rounded-full bg-white/6 overflow-hidden" aria-hidden="true">
                            <div className="h-full rounded-full bg-primary" style={{ width: `${(g.titles / most) * 100}%` }}></div>
                        </div>
                        {details.length > 0 && <p className="mt-1 text-xs text-base-content/50 tabular-nums">{details.join(" · ")}</p>}
                    </li>
                })}
            </ul>}
    </Panel>
}
