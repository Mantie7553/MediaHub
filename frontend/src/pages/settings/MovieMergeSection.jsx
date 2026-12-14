import { useState } from "react";
import api from "../../services/api";
import { errorMessage } from "../../utils/errors";
import { Combine, Film, Search } from "lucide-react";
import { Panel } from "../../components/DataTable";
import StatusPill from "../../components/StatusPill";
import { toast } from "../../stores/useToastStore";
import { movieLabel } from "../../utils/movieMerge";

// the key of a film found twice: its kept title
const keyOf = g => g.keep.id;

/**
 * Admin section that finds movies saved as two titles (one from AniList beside the one Radarr
 * made, matched by TMDB id or by name and year) and folds each into one. Finding is a dry run;
 * only the films ticked merge
 */
export default function MovieMergeSection() {
    const [groups, setGroups] = useState(null);
    const [picked, setPicked] = useState(new Set());
    const [results, setResults] = useState({});
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    function find() {
        setBusy(true);
        setError("");
        setResults({});
        api.get("/admin/movie-merges")
            .then(res => {
                const found = res.data ?? [];
                setGroups(found);
                setPicked(new Set(found.filter(g => !g.problem).map(keyOf)));
            })
            .catch(err => setError(errorMessage(err, "Could not look for duplicate movies")))
            .finally(() => setBusy(false));
    }

    // one film at a time, so one failing leaves the others merged
    async function merge() {
        setBusy(true);
        setError("");
        const done = {};
        for (const g of (groups ?? []).filter(g => picked.has(keyOf(g)))) {
            try {
                await api.post("/admin/movie-merges", { ids: [g.keep.id, ...g.drop.map(d => d.id)] });
                done[keyOf(g)] = { merged: g.drop.length };
            } catch (err) {
                done[keyOf(g)] = { error: errorMessage(err, "Could not merge") };
            }
        }
        setResults(done);
        const failed = Object.values(done).filter(r => r.error).length;
        if (failed) toast.error(null, `${failed} couldn't be merged`);
        else toast.success("Merged");
        setPicked(new Set());
        setBusy(false);
    }

    function toggle(id) {
        const next = new Set(picked);
        next.has(id) ? next.delete(id) : next.add(id);
        setPicked(next);
    }

    const pending = (groups ?? []).filter(g => !g.problem && (!results[keyOf(g)] || results[keyOf(g)].error));

    return (
        <Panel
            title="Duplicate movies"
            icon={Film}
            meta={groups ? groups.length : null}
            description="The same film saved as two titles, like one from AniList beside the one Radarr made. Matched by TMDB id, or by name and year. The one in Radarr is kept, with everyone's status, ratings, progress and collections."
            actions={<>
                <button className="btn btn-sm" onClick={find} disabled={busy}>
                    {busy && !groups ? <span className="loading loading-spinner loading-xs"/> : <Search size={15}/>}
                    {groups ? "Look again" : "Find"}
                </button>
                {pending.length > 0 && <button className="btn btn-sm btn-primary" onClick={merge} disabled={busy || picked.size === 0}>
                    {busy && groups ? <span className="loading loading-spinner loading-xs"/> : <Combine size={15}/>}
                    Merge {picked.size}
                </button>}
            </>}
        >
            {error && <p role="alert" className="text-error text-sm mb-3">{error}</p>}
            {groups && groups.length === 0 && <p className="text-sm text-base-content/55">No movie is in the library twice.</p>}
            {groups?.length > 0 && <ul className="flex flex-col gap-1">
                {groups.map(g => {
                    const result = results[keyOf(g)];
                    const done = result && !result.error;
                    return <li key={keyOf(g)} className="flex items-start gap-3 rounded-field px-3 py-2.5 bg-white/[0.03] ring-1 ring-white/5">
                        <input type="checkbox" className="checkbox checkbox-sm mt-0.5" aria-label={`Merge ${g.keep.title}`}
                            checked={picked.has(keyOf(g))} disabled={done || busy || !!g.problem} onChange={() => toggle(keyOf(g))}/>
                        <div className="flex-1 min-w-0">
                            <p className="text-sm font-medium">{movieLabel(g.keep)}</p>
                            <p className="text-xs text-base-content/55 break-words">
                                Folds in {g.drop.map((d, i) => <span key={d.id}>
                                    {i > 0 && ", "}<span className="text-base-content/80">{movieLabel(d)}</span>
                                </span>)}
                            </p>
                            {g.problem && <p className="text-xs text-warning break-words">Can't merge: {g.problem}</p>}
                            {result?.error && <p className="text-xs text-error break-words">{result.error}</p>}
                        </div>
                        {done && <StatusPill label={`${result.merged} merged`} tone="success"/>}
                    </li>
                })}
            </ul>}
            {groups?.length > 0 && pending.length === 0 && Object.keys(results).length > 0 && <p className="text-xs text-base-content/45 mt-3">All merged.</p>}
        </Panel>
    );
}
