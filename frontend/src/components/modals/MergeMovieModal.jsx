import { useEffect, useRef, useState } from "react";
import { createPortal } from "react-dom";
import { Check, Combine, Search } from "lucide-react";
import TextField from "../TextField";
import api from "../../services/api";
import { toast } from "../../stores/useToastStore";
import { errorMessage } from "../../utils/errors";
import { keptOf, matchMovies, mergeProblem, movieLabel, movieTags } from "../../utils/movieMerge";

/**
 * Admin: merge a movie with another title of the same film (one saved from AniList beside the one
 * Radarr made). The one in Radarr, else with a TMDB id, else with the file is kept; everyone's
 * status, rating, progress, wishlist and collections carry over
 * @param {boolean} open whether it shows; the movies are only loaded while it does
 * @param {function} onClose called when it closes
 * @param {object} item the movie: id, title
 * @param {function} onMerged called with the id of the title kept
 */
export default function MergeMovieModal({ open, onClose, item, onMerged }) {
    const dialogRef = useRef(null);

    useEffect(() => {
        const dialog = dialogRef.current;
        if (open && dialog && !dialog.open) dialog.showModal();
    }, [open]);

    return createPortal(
        <dialog className="modal modal-bottom sm:modal-middle" ref={dialogRef} onClose={onClose}>
            {open && <MergeForm dialogRef={dialogRef} item={item} onMerged={onMerged}/>}
            <form method="dialog" className="modal-backdrop"><button aria-label="Close">close</button></form>
        </dialog>,
        document.body
    );
}

function MergeForm({ dialogRef, item, onMerged }) {
    const [movies, setMovies] = useState(null);
    const [loadError, setLoadError] = useState(null);
    const [query, setQuery] = useState("");
    const [picked, setPicked] = useState(null);
    const [busy, setBusy] = useState(false);
    const [error, setError] = useState("");

    useEffect(() => {
        api.get("/admin/movies")
            .then(res => setMovies(res.data ?? []))
            .catch(err => setLoadError(err));
    }, []);

    // this movie as the merge sees it, once loaded
    const self = movies?.find(m => m.id === item.id) ?? { id: item.id, title: item.title };
    const shown = matchMovies(movies, query, self).slice(0, 50);
    const problem = picked ? mergeProblem(self, picked) : "";
    const kept = picked ? keptOf(self, picked) : null;

    function merge(e) {
        e.preventDefault();
        if (!picked || problem) return;
        setBusy(true);
        setError("");
        api.post("/admin/movie-merges", { ids: [item.id, picked.id] })
            .then(res => {
                toast.success("Merged");
                dialogRef.current?.close();
                onMerged?.(res.data?.keep?.id ?? picked.id);
            })
            .catch(err => setError(errorMessage(err, "Could not merge them")))
            .finally(() => setBusy(false));
    }

    return <form onSubmit={merge} className="modal-box flex flex-col gap-4 max-h-[85dvh]">
        <h2 className="text-xl font-semibold min-w-0 break-words">Merge “{item.title}” with another movie</h2>
        <p className="text-sm text-base-content/60">
            For the same film saved twice. The one in Radarr (else with a TMDB id, else with the file) is kept,
            with everyone's status, rating, progress, wishlist and collections from both.
        </p>

        <TextField label="Movie" icon={Search} value={query} onChange={e => setQuery(e.target.value)}
            placeholder="Search the library's movies" autoComplete="off"/>

        {loadError ? (
            <p className="text-sm text-error" role="alert">{errorMessage(loadError, "Could not load the movies")}</p>
        ) : movies === null ? (
            <div className="flex flex-col gap-2" aria-busy="true">
                {[0, 1, 2].map(i => <div key={i} className="skeleton h-10 w-full"/>)}
            </div>
        ) : shown.length === 0 ? (
            <p className="text-sm text-base-content/60">No other movies match.</p>
        ) : (
            <ul className="flex flex-col gap-1 overflow-y-auto -mx-2 px-2 min-h-0" role="radiogroup" aria-label="Movies">
                {shown.map(m => {
                    const on = picked?.id === m.id;
                    const tags = movieTags(m);
                    return <li key={m.id}>
                        <button type="button" role="radio" aria-checked={on} onClick={() => setPicked(m)}
                            className={`w-full flex items-center gap-3 rounded-field px-3 py-2 text-left text-sm transition-colors ${on ? "bg-primary/15" : "hover:bg-white/5"}`}>
                            <span className="flex-1 min-w-0 truncate">{movieLabel(m)}</span>
                            {tags.length > 0 && <span className="text-xs text-base-content/45 shrink-0">{tags.join(" · ")}</span>}
                            {on && <Check size={16} className="text-primary shrink-0"/>}
                        </button>
                    </li>
                })}
            </ul>
        )}

        {problem && <p role="alert" className="text-sm text-warning break-words">{problem}</p>}
        {picked && !problem && <p className="text-sm text-base-content/60 break-words">
            Keeps <span className="text-base-content/85">{kept ? movieLabel(kept) : "the older of the two"}</span>.
        </p>}
        {error && <p role="alert" className="text-sm text-error break-words">{error}</p>}

        <div className="flex justify-end gap-2">
            <button type="button" className="btn btn-ghost" onClick={() => dialogRef.current?.close()}>Cancel</button>
            <button type="submit" className="btn btn-primary" disabled={busy || !picked || !!problem}>
                {busy ? <span className="loading loading-spinner loading-xs"/> : <Combine size={16}/>}
                Merge
            </button>
        </div>
    </form>;
}
