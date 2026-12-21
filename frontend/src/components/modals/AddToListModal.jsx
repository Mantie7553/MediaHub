import { useEffect, useState } from "react";
import api from "../../services/api";
import WheelPicker from "../WheelPicker";
import Format from "../../utils/format";
import { hasParts, partsLabel, progressRange } from "../../utils/progress";
import { WISHLIST_TYPES } from "../../utils/wishlist";
import WishlistButton from "../WishlistButton";
import NovelSiteButton from "../NovelSiteButton";
import { userIsAdmin } from "../../utils/auth";
import { timesHeading } from "../../utils/revisit";

// the most times the dialog lets a title be counted as finished
const MAX_TIMES = 100;

/**
 * Add a title to the user's list or edit its entry
 * @param {function} onConfirm called with { status, score, progress, repeat_count }; progress and
 *  repeat_count are undefined unless changed, so chapters read out of order aren't redone
 * @param {object} initialValues the user's list entry, when the title is already on their list
 * @param {function} onRemove takes the title off the user's list, shown for titles on it
 * @param {function} onDelete admins: opens the permanent delete confirmation
 * @param {function} onAddToCollection opens the playlist / collection picker, for titles in the library
 * @param {string} mediaId the title's id in the library, to load the user's progress through it
 * @param {number} openCount goes up each time the dialog opens, which reloads that progress
 * @param {function} onWishlistChange called after the title was put on or taken off the wishlist
 */
export default function AddToListModal({item, onConfirm, dialogRef, initialValues, onRemove, onDelete, onAddToCollection, mediaId, openCount = 0, onWishlistChange}) {
    const type = item.type || item.media_type;
    const [status, setStatus] = useState(initialValues?.status ?? 'planned');
    const [score, setScore] = useState(initialValues?.rating ?? 0);
    // null until the user moves the wheel, so it follows the numbers as they load
    const [progress, setProgress] = useState(null);
    // times finished, from 1; null until the user moves the wheel
    const [times, setTimes] = useState(null);
    // how far through the title the server says the user is, fetched each time the dialog opens
    const [fetched, setFetched] = useState(null);

    // start over from the entry whenever a different one comes in
    const [shownValues, setShownValues] = useState(initialValues);
    if (initialValues !== shownValues) {
        setShownValues(initialValues);
        setStatus(initialValues?.status ?? 'planned');
        setScore(initialValues?.rating ?? 0);
        setProgress(null);
        setTimes(null);
    }

    // titles in the library, on the user's list or not (Continue and library rows don't carry
    // the numbers), get their progress and length from the server
    const loadsProgress = !!mediaId && hasParts(type);
    useEffect(() => {
        if (!loadsProgress || openCount === 0) return;
        let current = true;
        api.get(`/me/progress/${mediaId}`)
            .then(res => { if (current) { setFetched(res.data); setProgress(null); } })
            .catch(() => {});
        return () => { current = false; };
    }, [loadsProgress, mediaId, openCount]);

    // episodes, chapters or volumes, up to as many as the title's source says it has, or the
    // files when nobody knows
    const info = fetched ?? initialValues;
    const range = progressRange(info, item);
    const showProgress = hasParts(type) && range.max > 0;
    const startProgress = info?.progress_count ?? 0;
    const shownProgress = progress ?? startProgress;
    const progressChanged = progress !== null && progress !== startProgress;

    // how many times a completed title on the list was finished, for ones before they were counted
    const timesLabel = timesHeading(type);
    const startTimes = (initialValues?.repeat_count ?? 0) + 1;
    const showTimes = !!initialValues && !!timesLabel && status === "completed";
    const timesChanged = times !== null && times !== startTimes;

    // the status only tracks a title; the wishlist button beside it is what asks for it to be
    // downloaded, and never changes the status
    function statusOptions(type) {
        switch(type) {
            case "music_album": return ["completed", "planned"]
            case "movie": return ["completed", "current"]
            default: return ["completed", "current", "dropped", "planned"]
        }
    }

    return <dialog className="modal modal-bottom sm:modal-middle" ref={dialogRef} onClick={e => { e.stopPropagation(); e.preventDefault(); }}>
        <div className="modal-box flex flex-col gap-4">
            <h2 className="text-xl font-semibold">{item.title || item.media_title}</h2>
            <section>
                <h4 className="text-xs font-medium text-base-content/80 uppercase tracking-wide mb-1">Status</h4>
                <div className="flex flex-wrap gap-2">
                    {statusOptions(type).map(option => (
                        <button
                            key={option}
                            type="button"
                            className={`btn btn-sm ${option === status ? "btn-primary" : "btn-ghost bg-white/5 hover:bg-white/10"}`}
                            onClick={() => setStatus(option)}
                        >
                            {Format.statusLabel(option, type)}
                        </button>
                    ))}
                </div>
            </section>
            {WISHLIST_TYPES.includes(type) && (
                <section>
                    <h4 className="text-xs font-medium text-base-content/80 uppercase tracking-wide mb-1">Download</h4>
                    {/* acts straight away, apart from Confirm; the server does nothing for a title
                        already downloaded or requested */}
                    <div className="flex flex-wrap gap-2">
                        <WishlistButton item={item} onChange={onWishlistChange}
                            className="btn btn-sm btn-ghost bg-white/5 hover:bg-white/10 gap-2"/>
                        {/* admins download light novels by hand from there */}
                        {type === "light_novel" && userIsAdmin() && <NovelSiteButton title={item.title || item.media_title}
                            className="btn btn-sm btn-ghost bg-white/5 hover:bg-white/10 gap-2"/>}
                    </div>
                </section>
            )}
            {showProgress && status !== "completed" && (
                <section>
                    <h4 className="text-xs font-medium text-base-content/80 uppercase tracking-wide mb-1">
                        {partsLabel(type)}
                        {range.known && <span className="normal-case tracking-normal text-base-content/50"> · of {range.max}</span>}
                    </h4>
                    <WheelPicker value={shownProgress} onChange={setProgress} max={range.max} label={partsLabel(type)}/>
                </section>
            )}
            {showTimes && (
                <section>
                    <h4 className="text-xs font-medium text-base-content/80 uppercase tracking-wide mb-1">{timesLabel}</h4>
                    <WheelPicker value={times ?? startTimes} onChange={setTimes} min={1} max={Math.max(MAX_TIMES, startTimes)} label={timesLabel}/>
                </section>
            )}
            <section>
                <h4 className="text-xs font-medium text-base-content/80 uppercase tracking-wide mb-1">Score</h4>
                <WheelPicker value={score} onChange={setScore} max={10} unsetValue={0} label="Score out of 10"/>
            </section>
            <section className="flex flex-wrap gap-2 pt-2">
                <button className="btn btn-primary" onClick={() => {
                    onConfirm({
                        status, score,
                        progress: showProgress && progressChanged ? progress : undefined,
                        repeat_count: showTimes && timesChanged ? times - 1 : undefined,
                    });
                    dialogRef.current.close();
                }}>Confirm</button>
                <button className="btn btn-ghost" onClick={() => dialogRef.current.close()}>Cancel</button>
                {initialValues && onRemove && (
                    <button className="btn btn-ghost text-error ml-auto" onClick={() => { dialogRef.current.close(); onRemove(); }}>
                        Remove from list
                    </button>
                )}
            </section>
            {(onAddToCollection || onDelete) && (
                <section className="flex flex-wrap gap-x-6 gap-y-2 border-t border-white/5 pt-3">
                    {onAddToCollection && <button className="link link-hover text-sm text-primary" onClick={() => { dialogRef.current.close(); onAddToCollection(); }}>
                        Add to a playlist or collection…
                    </button>}
                    {onDelete && <button className="link link-error text-sm" onClick={() => { dialogRef.current.close(); onDelete(); }}>
                        Delete from server…
                    </button>}
                </section>
            )}
        </div>
    </dialog>
}
