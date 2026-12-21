import { useEffect, useState, useRef } from "react";
import useRating from "../../hooks/useRating";
import { useNavigate, useParams } from "react-router-dom";
import { mangaBadge } from "../../utils/status";
import ErrorState from "../../components/states/ErrorState";
import NotFound from "../../components/states/NotFound";
import EmptyState from "../../components/states/EmptyState";
import { DetailsSkeleton } from "../../components/states/Skeletons";
import { toast } from "../../stores/useToastStore";
import { openViewer } from "../../utils/navigation";
import { useMediaItem, useUserContent, useRemoveFromList } from "../../hooks";
import DeleteFromServerButton from "../../components/DeleteFromServerButton";
import api from "../../services/api";
import { BookOpen, CheckCheck, Link2, PencilLine, RefreshCw, Undo2, Upload, ListPlus } from "lucide-react";
import DetailsHero from "../../components/details/DetailsHero";
import StatusPill from "../../components/StatusPill";
import { ActionMenu, ActionMenuItem, ListStatusMenu, SortMenu } from "../../components/details/Menus";
import WishlistButton from "../../components/WishlistButton";
import useWishlistStore from "../../stores/useWishlistStore";
import ItemRow, { ItemList } from "../../components/details/ItemRow";
import UploadChaptersModal from "../../components/modals/UploadChaptersModal";
import EditDetailsModal from "../../components/modals/EditDetailsModal";
import useAdminPieces from "../../hooks/useAdminPieces";
import useCollectionPicker from "../../hooks/useCollectionPicker";
import useLinkSource from "../../hooks/useLinkSource";
import { checkForChapters, getSuwayomiLink, saveListEntry } from "../../services/mediaService";
import { userIsAdmin } from "../../utils/auth";
import useSort from "../../hooks/useSort";
import { sortItems } from "../../utils/sort";
import { partSorts } from "../../utils/sortOptions";
import useRewatch from "../../hooks/useRewatch";
import { doneNow, mangaStartPage } from "../../utils/revisit";

// oldest to newest by number, or the other way, or what's left to do first
const chapterSorts = partSorts("Unread");

export default function MangaDetailsPage() {
    const navigate = useNavigate();
    const { userContentMap, loading: listLoading, refresh } = useUserContent();
    const { id } = useParams();
    const { item: manga, loading, error, notFound, refetch } = useMediaItem(id);
    const userEntry = userContentMap[id];
    const wishlisted = useWishlistStore(state => state.keys.has(id));
    const rating = useRating(userEntry, !listLoading, manga?.title, refresh);
    const rewatch = useRewatch(userEntry, id, manga?.type, refresh);
    const removeEntry = useRemoveFromList(userEntry, refresh);
    const [readChapters, setReadChapters] = useState(new Set());
    const [pageProgress, setPageProgress] = useState({});
    const uploadRef = useRef(null);
    const editRef = useRef(null);
    // a cover just uploaded, with a version so the browser doesn't show the one it cached
    const [newCover, setNewCover] = useState(null);
    const isAdmin = userIsAdmin();
    const pieces = useAdminPieces(() => refetch(false));
    const picker = useCollectionPicker();
    const [chapterSort, setChapterSort] = useSort("details:chapters", chapterSorts);
    // admins: whether Suwayomi is set up, and the source title missing chapters come from
    const [suwayomi, setSuwayomi] = useState({ configured: false, link: null });
    useEffect(() => {
        if (!isAdmin) return;
        getSuwayomiLink(id).then(res => setSuwayomi(res.data)).catch(() => {});
    }, [id, isAdmin]);
    const linkSource = useLinkSource({
        manga: { id, title: manga?.title ?? "" },
        link: suwayomi.link,
        onLinked: link => {
            setSuwayomi(prev => ({ ...prev, link }));
            checkForChapters(id)
                .then(() => toast.success(`Linked to ${link.source_name}. Downloading the chapters you don't have, follow it on the Downloads page`))
                .catch(err => toast.error(err, `Linked to ${link.source_name}, but the download didn't start`));
        },
        onUnlinked: () => setSuwayomi(prev => ({ ...prev, link: null })),
    });


    // read state and pages start from each copy of the title that loads
    const [shownManga, setShownManga] = useState(null);
    if (manga !== shownManga) {
        setShownManga(manga);
        if (manga?.metadata?.chapters) {
            const initial = {};
            manga.metadata.chapters.forEach(c => { initial[c.id] = c.last_page_read ?? 0; });
            setPageProgress(initial);
            setReadChapters(new Set(manga.metadata.chapters.filter(c => c.completed).map(c => c.id)));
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

    function toggleChapter(chapter) {
        const read = !readChapters.has(chapter.id);
        api.put(`/manga/chapters/${chapter.id}/read`, { read })
            .then(() => {
                const next = new Set(readChapters);
                read ? next.add(chapter.id) : next.delete(chapter.id);
                setReadChapters(next);
                // the server moves the list status along with what's read
                refresh();
                // during a reread the chapters' finish times move too
                if (rewatch.runStartedAt) refetch(false);
            })
            .catch(err => toast.error(err, "Could not update the chapter"));
        api.put(`/manga/${id}/chapters/${chapter.id}/progress`,
            { last_page_read: read ? chapter.page_count -1 : 0, completed: read })
        .then(() => setPageProgress(prev => ({ ...prev, [chapter.id]: read ? (chapter.page_count - 1) : 0 })))
        // the read mark above already reports a failure
        .catch(() => {});
    }

    function markAll(read) {
        api.put(`/manga/${id}/read`, { read })
            .then(() => {
                setReadChapters(read ? new Set(manga.metadata.chapters.map(c => c.id)) : new Set());
                refresh();
                if (rewatch.runStartedAt) refetch(false);
                const newPageProgress = {};
                manga.metadata.chapters.forEach(c => { newPageProgress[c.id] = read ? (c.page_count - 1) : 0; });
                setPageProgress(newPageProgress);
                Promise.all(manga.metadata.chapters.map(c =>
                    api.put(`/manga/${id}/chapters/${c.id}/progress`, { last_page_read: read ? (c.page_count - 1) : 0, completed: read })
                )).catch(err => toast.error(err, "Some chapters' page progress didn't save"));
            })
            .catch(err => toast.error(err, "Could not update the chapters"));
    }

    function handleCheck() {
        checkForChapters(id)
            .then(() => toast.success(`Checking ${checkSources} for chapters you don't have yet. Follow it on the Downloads page`))
            .catch(err => toast.error(err, "Could not start the check"));
    }

    const fromMangaDex = manga?.external_source === "mangadex";
    const checkSources = [fromMangaDex && "MangaDex", suwayomi.link?.source_name].filter(Boolean).join(" and ");

    if (loading) return <DetailsSkeleton />
    if (notFound) return <NotFound title="Manga not found" hint="This manga isn't in the library any more. It may have been removed." />
    if (error) return <ErrorState error={error} title="Couldn't load this manga" onRetry={refetch} showBack />
    if (!manga) return null

    const chapters = manga.metadata.chapters ?? [];
    const read = chapter => openViewer(navigate, `/manga/${id}/chapters/${chapter.id}/read`);
    const chapterName = chapter => chapter.title ?? `Chapter ${chapter.chapter_number}`;
    // the first chapter not read yet is where the user is up to; on a reread, the first not
    // read again since it began
    const nextChapter = chapters.find(c => !doneNow(readChapters.has(c.id), c.last_done_at, rewatch.runStartedAt));
    const nextStarted = nextChapter && mangaStartPage({ last_page_read: pageProgress[nextChapter.id], page_count: nextChapter.page_count }) > 0;
    // a completed manga starts a reread, which brings it back to Continue reading and counts
    const readAgain = () => rewatch.start().then(() => read(chapters[0]));

    return (
        <div className="flex flex-col gap-8">
            <DetailsHero
                cover={{ src: newCover ?? manga.cover_image_url, source: manga.external_source }}
                eyebrow="Manga"
                title={manga.title}
                badges={(manga.metadata.status || rewatch.badge) && <>
                    {manga.metadata.status && <StatusPill label={manga.metadata.status} tone={mangaBadge(manga.metadata.status)?.replace("badge-", "")}/>}
                    {rewatch.badge}
                </>}
                meta={[
                    manga.metadata.author && `by ${manga.metadata.author}`,
                    manga.metadata.total_chapters && `${manga.metadata.total_chapters} chapters`,
                    rewatch.times,
                    chapters.length > 0 && `${chapters.length} downloaded`,
                ]}
                genres={manga.metadata.genres ?? []}
                description={manga.description}
                primary={chapters.length > 0 && <button className="btn btn-primary btn-lg shadow-glow px-6" onClick={() => nextChapter ? read(nextChapter) : readAgain()}>
                    <BookOpen size={18}/>
                    {nextChapter
                        ? `${nextStarted ? "Continue" : readChapters.size > 0 ? "Read" : "Start reading"} Ch. ${nextChapter.chapter_number}`
                        : "Read again"}
                </button>}
                actions={<>
                    <ListStatusMenu
                        status={userEntry?.status}
                        type={manga.type}
                        options={["current", "completed", "dropped", "planned"]}
                        onSelect={updateStatus}
                        onRemove={removeEntry}
                    />
                    {/* wishlisting a manga that has no chapters yet downloads it; the status stays */}
                    {(chapters.length === 0 || wishlisted) &&
                        <WishlistButton item={{ id, type: manga.type }}/>}
                    {rating.button}
                    <ActionMenu>
                        <ActionMenuItem icon={ListPlus} label="Add to a collection…" onClick={() => picker.open({ id, type: manga.type, title: manga.title })}/>
                        <ActionMenuItem icon={CheckCheck} label="Mark all read" onClick={() => markAll(true)}/>
                        <ActionMenuItem icon={Undo2} label="Mark all unread" onClick={() => markAll(false)}/>
                        {rewatch.menuItem}
                        {isAdmin && <>
                            <ActionMenuItem icon={PencilLine} label="Edit details…" onClick={() => editRef.current.showModal()}/>
                            {checkSources && <ActionMenuItem icon={RefreshCw} label={`Check ${checkSources} for new chapters`} onClick={handleCheck}/>}
                            {suwayomi.configured && <ActionMenuItem icon={Link2} label={suwayomi.link ? "Change chapter source…" : "Link a chapter source…"} onClick={linkSource.open}/>}
                            <ActionMenuItem icon={Upload} label="Add chapter files…" onClick={() => uploadRef.current.showModal()}/>
                        </>}
                        <DeleteFromServerButton asMenuItem item={{ id, title: manga.title, type: manga.type }} />
                    </ActionMenu>
                </>}
            />

            {chapters.length === 0 ? (
                <EmptyState compact title="No chapters yet" hint="Chapters show up here once they've downloaded."
                    action={isAdmin ? { label: "Add chapter files", onClick: () => uploadRef.current.showModal() } : undefined} />
            ) : (
                <ItemList title="Chapters" actions={chapters.length > 1 &&
                    <SortMenu options={chapterSorts} value={chapterSort} onChange={setChapterSort} label="Sort chapters"/>}>
                    {sortItems(chapters, chapterSort, { numberOf: c => Number(c.chapter_number), isDone: c => readChapters.has(c.id) }).map(chapter => {
                        const done = readChapters.has(chapter.id);
                        const { progress, label } = chapterProgress(pageProgress[chapter.id] ?? 0, chapter.page_count, done);
                        return <ItemRow
                            key={chapter.id}
                            checked={done}
                            onToggle={() => toggleChapter(chapter)}
                            toggleLabel={`Mark ${chapterName(chapter)} ${done ? "unread" : "read"}`}
                            number={chapter.chapter_number}
                            title={chapterName(chapter)}
                            progress={progress}
                            progressLabel={label}
                            current={nextChapter?.id === chapter.id}
                            onOpen={() => read(chapter)}
                            openLabel={`Read ${chapterName(chapter)}`}
                            openIcon={BookOpen}
                            menu={pieces.menu({ kind: "chapter", id: chapter.id, label: chapterName(chapter), chapter_number: chapter.chapter_number, title: chapter.title })}
                        />
                    })}
                </ItemList>
            )}

            {isAdmin && <EditDetailsModal dialogRef={editRef} item={manga} onSaved={({ cover }) => { setNewCover(cover ?? null); refetch(false); }}/>}
            {pieces.modals}
            {picker.modal}
            {isAdmin && linkSource.modal}
            {isAdmin && <UploadChaptersModal
                dialogRef={uploadRef}
                manga={{ id, title: manga.title }}
                haveNumbers={chapters.map(c => c.chapter_number)}
                onUploaded={() => refetch(false)}
            />}
        </div>
    )
}

/**
 * How far into a chapter the user is. Page 0 is saved both for "never opened" and "marked
 * unread" (and for closing the reader on the first page), so a chapter only counts as started
 * past the first page, otherwise it would read 1 / N before it was ever opened
 * @param {number} page the last page read, from 0
 * @param {number} pageCount pages in the chapter
 * @param {boolean} read marked as read
 * @returns progress (0 to 1, null when not started or done) and label
 */
function chapterProgress(page, pageCount, read) {
    if (!pageCount) return { progress: null, label: read ? "Read" : null };
    if (read) return { progress: null, label: "Read" };
    if (page > 0) return { progress: (page + 1) / pageCount, label: `${page + 1} / ${pageCount}` };
    return { progress: null, label: `${pageCount} pages` };
}
