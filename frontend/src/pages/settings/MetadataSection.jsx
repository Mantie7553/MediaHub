import { useEffect, useRef, useState } from "react"
import { Link } from "react-router-dom"
import { ChevronDown, Tags, Wand2 } from "lucide-react"
import { Panel } from "../../components/DataTable"
import StatusPill from "../../components/StatusPill"
import ErrorState from "../../components/states/ErrorState"
import { TableSkeleton } from "../../components/states/Skeletons"
import useApi from "../../hooks/useApi"
import api from "../../services/api"
import { toast } from "../../stores/useToastStore"
import Format from "../../utils/format"
import { coverageTypeLabels, exampleLink, gapLabel, gapTone, totalMissing } from "../../utils/metadataCoverage"

const POLL_MS = 3000

/**
 * Admin section showing how much of the library has the genres, studios, directors, authors and
 * lengths the stats group by, and filling in what's missing from TMDB, AniList, MangaDex and
 * MusicBrainz. Every library sync does this too, as its last step
 */
export default function MetadataSection() {
    const coverage = useApi("/admin/metadata/coverage")
    // the status is followed while a fill runs, one started here or by a sync
    const [running, setRunning] = useState(false)
    const fill = useApi("/admin/metadata/fill", { poll: running ? POLL_MS : 0 })
    if (running !== !!fill.data?.running) setRunning(!!fill.data?.running)
    const wasRunning = useRef(false)

    // show the new gaps once a fill is done
    const reloadCoverage = coverage.reload
    useEffect(() => {
        if (wasRunning.current && !running) reloadCoverage(true)
        wasRunning.current = running
    }, [running, reloadCoverage])

    function start() {
        api.post("/admin/metadata/fill")
            .then(() => fill.reload(true))
            .catch(err => {
                if (err.response?.status === 409) fill.reload(true)
                toast.error(err, "Could not start filling in details")
            })
    }

    const status = fill.data
    const missing = totalMissing(coverage.data)

    return <Panel title="Metadata coverage" icon={Tags}
        meta={coverage.data ? (missing === 0 ? "complete" : `${missing.toLocaleString()} gaps`) : null}
        description="The details your stats group by. Library syncs fill in what the sources have; locked fields are left alone."
        actions={<button className="btn btn-sm btn-primary" onClick={start} disabled={running}>
            {running ? <span className="loading loading-spinner loading-xs"/> : <Wand2 size={15}/>}
            {running ? `Filling ${status?.stage ?? ""}…` : "Fill missing now"}
        </button>}>
        {coverage.loading
            ? <TableSkeleton columns={2} rows={4}/>
            : coverage.error
                ? <ErrorState compact error={coverage.error} onRetry={coverage.reload}/>
                : <ul className="flex flex-col gap-2">
                    {coverage.data.types.map(t => <TypeRow key={t.type} coverage={t}/>)}
                </ul>}

        {status?.finished_at && !running && <FillSummary status={status}/>}
    </Panel>
}

/** One type: how many titles, and a pill for each detail that shows how many lack it */
function TypeRow({ coverage }) {
    const [open, setOpen] = useState(false)
    const gaps = coverage.gaps.filter(g => g.missing > 0)
    return <li className="rounded-field bg-white/[0.03] ring-1 ring-white/5">
        <button type="button" className="w-full flex flex-wrap items-center gap-2 px-3 py-2.5 text-left"
            onClick={() => setOpen(o => !o)} aria-expanded={open} disabled={gaps.length === 0}>
            <span className="text-sm font-medium mr-auto">
                {coverageTypeLabels[coverage.type] ?? coverage.type}
                <span className="text-base-content/40 font-normal tabular-nums"> · {coverage.total.toLocaleString()}</span>
            </span>
            {coverage.gaps.map(g => <StatusPill key={g.field} tone={gapTone(g.missing, coverage.total)} label={gapLabel(g, coverage.total)}/>)}
            {gaps.length > 0 && <ChevronDown size={16} className={`text-base-content/45 transition-transform ${open ? "rotate-180" : ""}`}/>}
        </button>
        {open && <div className="px-3 pb-3 flex flex-col gap-3">
            {gaps.map(g => <div key={g.field}>
                <p className="text-xs font-medium uppercase tracking-wider text-base-content/50 mb-1.5">
                    No {g.field}{g.missing > g.examples.length && `, first ${g.examples.length}`}
                </p>
                <ul className="flex flex-wrap gap-1.5">
                    {g.examples.map(e => {
                        const to = exampleLink(coverage.type, e)
                        const cls = "inline-block max-w-[16rem] truncate rounded-full bg-white/6 ring-1 ring-white/10 px-2.5 py-0.5 text-xs"
                        return <li key={e.id}>{to
                            ? <Link to={to} className={`${cls} hover:bg-white/10 transition-colors`}>{e.title}</Link>
                            : <span className={cls}>{e.title}</span>}</li>
                    })}
                </ul>
            </div>)}
        </div>}
    </li>
}

/** What the last fill did */
function FillSummary({ status }) {
    const filled = Object.values(status.filled).reduce((a, b) => a + b, 0)
    const checked = Object.values(status.checked).reduce((a, b) => a + b, 0)
    return <div className="mt-4 text-sm text-base-content/60 flex flex-col gap-1">
        <p>
            Last filled {Format.relativeTime(status.finished_at)}: {filled.toLocaleString()} of {checked.toLocaleString()} checked got something new.
            {checked === 0 && " Nothing was due: titles are asked about again 30 days after the last try."}
        </p>
        {status.stopped.length > 0 && <p className="text-error text-xs break-words">Stopped early: {status.stopped.join("; ")}</p>}
        {status.errors.length > 0 && <details className="text-xs">
            <summary className="cursor-pointer">{status.errors.length} titles the sources couldn't help with</summary>
            <ul className="mt-1 list-disc pl-5 break-words">{status.errors.map((e, i) => <li key={i}>{e}</li>)}</ul>
        </details>}
    </div>
}
