import { useState, useRef } from "react";
import useRating from "../../hooks/useRating";
import { useNavigate, useParams } from "react-router-dom";
import ErrorState from "../../components/states/ErrorState";
import NotFound from "../../components/states/NotFound";
import EmptyState from "../../components/states/EmptyState";
import { DetailsSkeleton } from "../../components/states/Skeletons";
import { toast } from "../../stores/useToastStore";
import { openViewer } from "../../utils/navigation";
import { useMediaItem, useUserContent, useRemoveFromList } from "../../hooks";
import DeleteFromServerButton from "../../components/DeleteFromServerButton";
import api from "../../services/api";
import { forgetCached, getCached } from "../../services/apiCache";
import { savedPositionKey } from "../../utils/readerAnchor";
import { BookOpen, CheckCheck, PencilLine, Undo2, Upload, ListPlus } from "lucide-react";
import Format from "../../utils/format";
import DetailsHero from "../../components/details/DetailsHero";
import { ActionMenu, ActionMenuItem, ListStatusMenu, SortMenu } from "../../components/details/Menus";
import ItemRow, { ItemList } from "../../components/details/ItemRow";
import EditDetailsModal from "../../components/modals/EditDetailsModal";
import UploadFilesModal from "../../components/modals/UploadFilesModal";
import NovelSiteButton from "../../components/NovelSiteButton";
import WishlistButton from "../../components/WishlistButton";
import useAdminPieces from "../../hooks/useAdminPieces";
import useCollectionPicker from "../../hooks/useCollectionPicker";
import { saveListEntry } from "../../services/mediaService";
import { userIsAdmin } from "../../utils/auth";
import useSort from "../../hooks/useSort";
import { sortItems } from "../../utils/sort";
import { partSorts } from "../../utils/sortOptions";
import useRewatch from "../../hooks/useRewatch";
import { doneNow, novelStart } from "../../utils/revisit";

// oldest to newest by number, or the other way, or what's left to do first
const volumeSorts = partSorts("Unread");

export default function LightNovelDetailsPage() {
    const navigate = useNavigate();
    const { userContentMap, loading: listLoading, refresh } = useUserContent();
    const { id } = useParams();
    const { item: ln, loading, error, notFound, refetch } = useMediaItem(id);
    const userEntry = userContentMap[id];
    const rating = useRating(userEntry, !listLoading, ln?.title, refresh);
    const rewatch = useRewatch(userEntry, id, ln?.type, refresh);
    const removeEntry = useRemoveFromList(userEntry, refresh);
    const [readVolumes, setReadVolumes] = useState(new Set());
    const [scrollPosition, setScrollPosition] = useState({});
    const editRef = useRef(null);
    const uploadRef = useRef(null);
    // a cover just uploaded, with a version so the browser doesn't show the one it cached
    const [newCover, setNewCover] = useState(null);
    const isAdmin = userIsAdmin();
    const pieces = useAdminPieces(() => refetch(false));
    const picker = useCollectionPicker();
    const [volumeSort, setVolumeSort] = useSort("details:volumes", volumeSorts);

    // read state and positions start from each copy of the title that loads
    const [shownLn, setShownLn] = useState(null);
    if (ln !== shownLn) {
        setShownLn(ln);
        if (ln?.metadata?.volumes) {
            setReadVolumes(new Set(ln.metadata.volumes.filter(v => v.completed).map(v => v.id)));
            const initial = {};
            // the reader's last save in this tab can be newer than this copy of the title
            ln.metadata.volumes.forEach(v => { initial[v.id] = getCached(savedPositionKey(v.id))?.pct ?? v.scroll_position ?? 0; });
            setScrollPosition(initial);
        }
    }

    // completing a title on the server completes every part of it too, so show those
    function updateStatus(status) {
        saveListEntry(userEntry, { media_item_id: id }, { status })
            .then(() => {
                refresh();
                if (status === "completed") refetch(false);
            })
            .catch(err => toast.error(err, "Could not update your list"));
    }

    function toggleVolume(volume) {
        const read = !readVolumes.has(volume.id);
        api.put(`/light-novels/volumes/${volume.id}/read`, { read })
            .then(() => {
                const next = new Set(readVolumes);
                read ? next.add(volume.id) : next.delete(volume.id);
                setReadVolumes(next);
                // the server moves the list status along with what's read
                refresh();
                // during a reread the volumes' finish times move too
                if (rewatch.runStartedAt) refetch(false);
            })
            .catch(err => toast.error(err, "Could not update the volume"));
        // a position with no anchor clears the old one and the bookmark, the reader opens from this
        forgetCached(savedPositionKey(volume.id));
        api.put(`/light-novels/volumes/${volume.id}/progress`, { scroll_position: read ? 1 : 0 })
            .then(() => setScrollPosition(prev => ({ ...prev, [volume.id]: read ? 1 : 0 })))
            // the read mark above already reports a failure
            .catch(() => {});
    }

    function markAll(read) {
        api.put(`/light-novels/${id}/read`, { read })
            .then(() => {
                setReadVolumes(read ? new Set(ln.metadata.volumes.map(v => v.id)) : new Set());
                refresh();
                if (rewatch.runStartedAt) refetch(false);
                const newScrollPositions = {};
                ln.metadata.volumes.forEach(v => {
                    newScrollPositions[v.id] = read ? 1 : 0;
                    forgetCached(savedPositionKey(v.id));
                });
                setScrollPosition(newScrollPositions);
                Promise.all(ln.metadata.volumes.map(v =>
                    api.put(`/light-novels/volumes/${v.id}/progress`, { scroll_position: read ? 1 : 0 })
                )).catch(err => toast.error(err, "Some volumes' reading progress didn't save"));
            })
            .catch(err => toast.error(err, "Could not update the volumes"));
    }

    if (loading) return <DetailsSkeleton />
    if (notFound) return <NotFound title="Light novel not found" hint="This light novel isn't in the library any more. It may have been removed." />
    if (error) return <ErrorState error={error} title="Couldn't load this light novel" onRetry={refetch} showBack />
    if (!ln) return null

    const volumes = ln.metadata.volumes ?? [];
    const read = volume => openViewer(navigate, `/light-novels/${id}/volumes/${volume.id}/read`);
    const volumeName = volume => volume.title ?? `Volume ${volume.volume_number}`;
    // the first volume not read yet is where the user is up to; on a reread, the first not read
    // again since it began
    const nextVolume = volumes.find(v => !doneNow(readVolumes.has(v.id), v.last_done_at, rewatch.runStartedAt));
    const nextStarted = nextVolume && novelStart({ pct: scrollPosition[nextVolume.id] ?? 0, bookmark: nextVolume.bookmark_block }).pct > 0;
    // a completed light novel starts a reread, which brings it back to Continue reading and counts
    const readAgain = () => rewatch.start().then(() => read(volumes[0]));

    return (
        <div className="flex flex-col gap-8">
            <DetailsHero
                cover={{ src: newCover ?? ln.cover_image_url }}
                eyebrow="Light Novel"
                title={ln.title}
                meta={[
                    ln.metadata.author && `by ${ln.metadata.author}`,
                    ln.release_date && Format.year(ln.release_date),
                    volumes.length > 0 && `${volumes.length} ${volumes.length === 1 ? "volume" : "volumes"}`,
                    rewatch.times,
                ]}
                badges={rewatch.badge}
                genres={ln.metadata.genres ?? []}
                description={ln.description}
                html
                primary={volumes.length === 0 ? isAdmin && <NovelSiteButton title={ln.title} className="btn btn-primary btn-lg shadow-glow px-6 gap-2"/>
                    : <button className="btn btn-primary btn-lg shadow-glow px-6" onClick={() => nextVolume ? read(nextVolume) : readAgain()}>
                    <BookOpen size={18}/>
                    {nextVolume
                        ? `${nextStarted ? "Continue" : readVolumes.size > 0 ? "Read" : "Start reading"} Vol. ${nextVolume.volume_number}`
                        : "Read again"}
                </button>}
                actions={<>
                    <ListStatusMenu
                        status={userEntry?.status}
                        type={ln.type}
                        options={["current", "completed", "dropped", "planned"]}
                        onSelect={updateStatus}
                        onRemove={removeEntry}
                    />
                    {rating.button}
                    {volumes.length === 0 && <WishlistButton item={{ id, type: ln.type, title: ln.title }}/>}
                    {isAdmin && volumes.length > 0 && <NovelSiteButton title={ln.title}/>}
                    <ActionMenu>
                        <ActionMenuItem icon={ListPlus} label="Add to a collection…" onClick={() => picker.open({ id, type: ln.type, title: ln.title })}/>
                        <ActionMenuItem icon={CheckCheck} label="Mark all read" onClick={() => markAll(true)}/>
                        <ActionMenuItem icon={Undo2} label="Mark all unread" onClick={() => markAll(false)}/>
                        {rewatch.menuItem}
                        {isAdmin && <>
                            <ActionMenuItem icon={PencilLine} label="Edit details…" onClick={() => editRef.current.showModal()}/>
                            <ActionMenuItem icon={Upload} label="Add volume files…" onClick={() => uploadRef.current.showModal()}/>
                        </>}
                        <DeleteFromServerButton asMenuItem item={{ id, title: ln.title, type: ln.type }} />
                    </ActionMenu>
                </>}
            />

            {volumes.length === 0 ? (
                <EmptyState compact title="No volumes yet" hint={isAdmin
                    ? "Download its EPUBs from elscione, then add them to its Light Novels folder or upload them here."
                    : "Wishlist it to ask an admin to add it."}
                    action={isAdmin ? { label: "Add volume files", onClick: () => uploadRef.current.showModal() } : undefined} />
            ) : (
                <ItemList title="Volumes" actions={volumes.length > 1 &&
                    <SortMenu options={volumeSorts} value={volumeSort} onChange={setVolumeSort} label="Sort volumes"/>}>
                    {sortItems(volumes, volumeSort, { numberOf: v => Number(v.volume_number), isDone: v => readVolumes.has(v.id) }).map(volume => {
                        const done = readVolumes.has(volume.id);
                        const pct = scrollPosition[volume.id] ?? 0;
                        const started = !done && pct > 0;
                        return <ItemRow
                            key={volume.id}
                            checked={done}
                            onToggle={() => toggleVolume(volume)}
                            toggleLabel={`Mark ${volumeName(volume)} ${done ? "unread" : "read"}`}
                            number={volume.volume_number}
                            title={volumeName(volume)}
                            progress={started ? pct : null}
                            progressLabel={done ? "Read" : started ? `${Math.round(pct * 100)}%` : null}
                            current={nextVolume?.id === volume.id}
                            onOpen={() => read(volume)}
                            openLabel={`Read ${volumeName(volume)}`}
                            openIcon={BookOpen}
                            menu={pieces.menu({ kind: "volume", id: volume.id, label: volumeName(volume), volume_number: volume.volume_number, title: volume.title })}
                        />
                    })}
                </ItemList>
            )}

            {isAdmin && <>
                <EditDetailsModal dialogRef={editRef} item={ln} html onSaved={({ cover }) => { setNewCover(cover ?? null); refetch(false); }}/>
                <UploadFilesModal
                    dialogRef={uploadRef}
                    kind="volumes"
                    target={{ id, title: ln.title }}
                    have={volumes.map(v => String(v.volume_number))}
                    onAdded={() => refetch(false)}
                />
            </>}
            {pieces.modals}
            {picker.modal}
        </div>
    )
}
