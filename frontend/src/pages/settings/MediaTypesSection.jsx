import { useState } from "react";
import { Shapes } from "lucide-react";
import { Panel } from "../../components/DataTable";
import useTypeVisibility from "../../hooks/useTypeVisibility";
import { homePages } from "../../utils/homePages";
import { toast } from "../../stores/useToastStore";

// every type a user can hide: the home pages other than the overview
const types = homePages.filter(page => page.type);

/**
 * Which types the user sees: someone who never reads manga or watches anime can leave them off
 * their tabs, Discover and overview. Nothing is kept from them, it's only out of the way. Anime
 * films can show on Movies or with the rest of the anime
 */
export default function MediaTypesSection() {
    const { hiddenTypes, showAnimeMovies, loading, save } = useTypeVisibility();
    const [saving, setSaving] = useState(false);

    function change(changes, done) {
        setSaving(true);
        save(changes)
            .then(() => toast.success(done))
            .catch(err => toast.error(err, "Couldn't save what you see"))
            .finally(() => setSaving(false));
    }

    function toggleType(key, shown) {
        const next = shown ? hiddenTypes.filter(k => k !== key) : [...hiddenTypes, key];
        change({ hidden_types: next }, shown ? "Showing it again" : "Hidden");
    }

    const shownCount = types.length - hiddenTypes.length;

    return <Panel title="What you see" icon={Shapes}>
        <p className="text-sm text-base-content/55 mb-4">
            Turn off what you don't use. It leaves your tabs, Discover and overview, and you can turn it back on any time.
        </p>
        {loading ? <span className="skeleton h-40 w-full block rounded-field"></span> : <>
            <div className="grid grid-cols-1 sm:grid-cols-2 gap-x-6 gap-y-3">
                {types.map(({ key, label, icon: Icon }) => {
                    const shown = !hiddenTypes.includes(key);
                    // one type always stays
                    const last = shown && shownCount <= 1;
                    return <label key={key} className="flex items-center justify-between gap-4 cursor-pointer">
                        <span className="flex items-center gap-2 font-medium"><Icon size={16} className="opacity-60"/> {label}</span>
                        <input type="checkbox" className="toggle toggle-primary shrink-0" checked={shown}
                            disabled={saving || last} title={last ? "Keep at least one" : undefined}
                            onChange={e => toggleType(key, e.target.checked)}/>
                    </label>;
                })}
            </div>
            <label className="flex items-start justify-between gap-4 cursor-pointer mt-6 pt-4 border-t border-white/5">
                <span className="min-w-0">
                    <span className="block font-medium">Anime films on the Movies page</span>
                    <span className="block text-sm text-base-content/55">
                        Off, anime films show on the Anime page instead.
                    </span>
                </span>
                <input type="checkbox" className="toggle toggle-primary shrink-0 mt-0.5" checked={showAnimeMovies}
                    disabled={saving} onChange={e => change({ show_anime_movies: e.target.checked },
                        e.target.checked ? "Anime films show on Movies" : "Anime films moved to Anime")}/>
            </label>
        </>}
    </Panel>
}
