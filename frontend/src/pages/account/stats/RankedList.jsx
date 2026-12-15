import { Link } from "react-router-dom"
import Cover from "../../../components/Cover"
import EmptyState from "../../../components/states/EmptyState"
import { Panel } from "../../../components/DataTable"

/**
 * A numbered list of the user's top things (titles, tracks, studios), each with an optional
 * cover, a line under it and a figure on the right. Rows stack the figure under the title on
 * narrow panels rather than squeezing it
 * @param {string} title the panel's title
 * @param {any} icon a lucide icon
 * @param {string} description a line under the title
 * @param {object[]} rows { key, title, to?, cover?, subtitle?, value }
 * @param {boolean} covers whether rows have covers (a placeholder shows for a missing one)
 * @param {string} empty what to say when there are none
 */
export default function RankedList({ title, icon, description, rows, covers = false, empty }) {
    return <Panel title={title} icon={icon} description={description}>
        {rows.length === 0
            ? <EmptyState compact title={empty}/>
            : <ol className="@container flex flex-col">
                {rows.map((row, i) => (
                    <li key={row.key} className="flex items-center gap-3 py-2.5 border-t border-white/5 first:border-t-0 first:pt-0 last:pb-0 min-w-0">
                        <span className="w-5 shrink-0 text-right text-sm tabular-nums text-base-content/40">{i + 1}</span>
                        {covers && <Cover src={row.cover} alt="" className="w-9 aspect-[2/3] shrink-0 rounded-md object-cover"/>}
                        <div className="min-w-0 flex-1">
                            {row.to
                                ? <Link to={row.to} className="block truncate font-medium hover:text-primary transition-colors">{row.title}</Link>
                                : <p className="truncate font-medium">{row.title}</p>}
                            {row.subtitle && <p className="truncate text-xs text-base-content/50">{row.subtitle}</p>}
                        </div>
                        <span className="shrink-0 text-sm tabular-nums text-base-content/75 text-right">{row.value}</span>
                    </li>
                ))}
            </ol>}
    </Panel>
}
