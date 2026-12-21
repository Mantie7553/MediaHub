import { useEffect, useRef, useState } from "react";
import useRating from "../../hooks/useRating";
import { useParams, useNavigate, useSearchParams } from "react-router-dom";
import api from "../../services/api";
import ErrorState from "../../components/states/ErrorState";
import NotFound from "../../components/states/NotFound";
import EmptyState from "../../components/states/EmptyState";
import { DetailsSkeleton, ListSkeleton } from "../../components/states/Skeletons";
import { toast } from "../../stores/useToastStore";
import { openViewer } from "../../utils/navigation";
import { useMediaItem, useUserContent, useRemoveFromList, usePrepareStream } from "../../hooks";
import DeleteFromServerButton from "../../components/DeleteFromServerButton";
import { animeBadge } from "../../utils/status";
import Format from "../../utils/format";
import { CheckCheck, Link2, PencilLine, Play, RotateCcw, Undo2, Upload, ListPlus, Star } from "lucide-react";
import DetailsHero from "../../components/details/DetailsHero";
import StatusPill from "../../components/StatusPill";
import { ActionMenu, ActionMenuItem, ListStatusMenu, SortMenu } from "../../components/details/Menus";
import WishlistButton from "../../components/WishlistButton";
import useWishlistStore from "../../stores/useWishlistStore";
import ItemRow, { ItemList } from "../../components/details/ItemRow";
import SegmentedTabs from "../../components/SegmentedTabs";
import EditDetailsModal from "../../components/modals/EditDetailsModal";
import UploadFilesModal from "../../components/modals/UploadFilesModal";
import AttachSeriesModal from "../../components/modals/AttachSeriesModal";
import useAdminPieces from "../../hooks/useAdminPieces";
import useCollectionPicker from "../../hooks/useCollectionPicker";
import { saveListEntry } from "../../services/mediaService";
import { userIsAdmin } from "../../utils/auth";
import useSort from "../../hooks/useSort";
import { sortItems } from "../../utils/sort";
import { partSorts } from "../../utils/sortOptions";
import { rateTitle } from "../../stores/useRatingStore";
import { readStored, writeStored } from "../../utils/storage";
import { seasonDismissKey, shouldPromptSeasonRating } from "../../utils/ratingPrompt";
import useRewatch from "../../hooks/useRewatch";
import { doneNow, videoStartAt } from "../../utils/revisit";

// oldest to newest by number, or the other way, or what's left to do first
const episodeSorts = partSorts("Unwatched");

export default function AnimeDetailsPage() {
    const { id } = useParams();
    // a collection's season entry links here with the season to open on
    const [searchParams] = useSearchParams();
    const navigate = useNavigate();
    const { userContentMap, loading: listLoading, refresh } = useUserContent();
    const userEntry = userContentMap[id];
    const wishlisted = useWishlistStore(state => state.keys.has(id));
    const removeEntry = useRemoveFromList(userEntry, refresh);
    const { item: anime, loading, error, notFound, refetch } = useMediaItem(id);
    const rating = useRating(userEntry, !listLoading, anime?.title, refresh);
    const rewatch = useRewatch(userEntry, id, anime?.type, refresh);
    const [episodes, setEpisodes] = useState([]);
    const [watchedEpisodes, setWatchedEpisodes] = useState(new Set());
    const [episodeProgress, setEpisodeProgress] = useState({});
    const [episodesLoaded, setEpisodesLoaded] = useState(false);
    const [episodesError, setEpisodesError] = useState(null);
    const [episodesAttempt, setEpisodesAttempt] = useState(0);
    // the season tab picked, null until the user picks one (then the next episode's season shows)
    const [pickedSeason, setPickedSeason] = useState(null);
    const [episodeSort, setEpisodeSort] = useSort("details:episodes", episodeSorts);
    const editRef = useRef(null);
    const uploadRef = useRef(null);
    const [attaching, setAttaching] = useState(false);
    // a cover just uploaded, with a version so the browser doesn't show the one it cached
    const [newCover, setNewCover] = useState(null);
    const isAdmin = userIsAdmin();
    const reloadEpisodes = () => setEpisodesAttempt(a => a + 1);
    const pieces = useAdminPieces(reloadEpisodes);
    const picker = useCollectionPicker();
    // the user's rating of each season, by season number
    const [seasonRatings, setSeasonRatings] = useState({});
    const [seasonRatingsAttempt, setSeasonRatingsAttempt] = useState(0);
    const reloadSeasonRatings = () => setSeasonRatingsAttempt(a => a + 1);

    useEffect(() => {
        api.get(`/anime/${id}/season-ratings`)
            .then(res => setSeasonRatings(Object.fromEntries((res.data ?? []).map(s => [String(s.season_number), s]))))
            .catch(() => {})
    }, [id, seasonRatingsAttempt])

    useEffect(() => {
        // background: the refresh when the tab regains focus, which fails quietly
        function fetchEpisodes(background) {
            api.get(`/media/${id}/episodes`)
                .then(res => {
                    const data = res.data ?? [];
                    setEpisodes(data);
                    setWatchedEpisodes(new Set(data.filter(ep => ep.watched).map(ep => ep.id)));
                    const initial = {};
                    data.forEach(ep => { initial[ep.id] = { position: ep.position_secs, duration: ep.duration_secs }; });
                    setEpisodeProgress(initial);
                    setEpisodesLoaded(true);
                    setEpisodesError(null);
                })
                .catch(err => { if (!background) setEpisodesError(err) })
        }

        fetchEpisodes(false);
        const onFocus = () => fetchEpisodes(true);
        window.addEventListener("focus", onFocus);
        return () => window.removeEventListener("focus", onFocus);
    }, [id, episodesAttempt])

    function retryEpisodes() {
        setEpisodesError(null);
        setEpisodesAttempt(a => a + 1);
    }

    // completing a title on the server completes every part of it too, so show those
    function updateStatus(status) {
        saveListEntry(userEntry, { media_item_id: id }, { status })
            .then(() => {
                refresh();
                if (status === "completed") reloadEpisodes();
            })
            .catch(err => toast.error(err, "Could not update your list"));
    }

    // a season's rating, from its tab's menu or asked for when the season is finished
    function rateSeason(seasonNum, prompt = false) {
        rateTitle({
            title: `${anime.title} · Season ${seasonNum}`,
            rating: seasonRatings[seasonNum]?.rating ?? null,
            prompt,
            save: rating => api.put(`/anime/${id}/seasons/${seasonNum}/rating`, { rating }),
            onSaved: () => { reloadSeasonRatings(); refresh(); },
            onDismiss: prompt ? () => writeStored(seasonDismissKey(id, seasonNum), "1") : undefined,
        });
    }

    // after episodes are marked watched: ask for the rating of a season that just got finished
    function askSeasonRating(before, after) {
        const seasonNums = [...new Set(episodes.map(ep => String(ep.season_number)))];
        if (seasonNums.length < 2) return;
        const showDone = episodes.every(ep => after.has(ep.id));
        for (const n of seasonNums) {
            const eps = episodes.filter(ep => String(ep.season_number) === n);
            if (shouldPromptSeasonRating({
                wasDone: eps.every(ep => before.has(ep.id)),
                isDone: eps.every(ep => after.has(ep.id)),
                showDone,
                rated: !!seasonRatings[n],
                dismissed: readStored(seasonDismissKey(id, n), "") === "1",
            })) {
                rateSeason(n, true);
                return;
            }
        }
    }

    function toggleEpisode(ep) {
        const watched = !watchedEpisodes.has(ep.id);
        api.put(`/episodes/${ep.id}/watched`, { watched })
            .then(() => {
                const next = new Set(watchedEpisodes);
                watched ? next.add(ep.id) : next.delete(ep.id);
                setWatchedEpisodes(next);
                askSeasonRating(watchedEpisodes, next);
                // the server moves the list status along with what's watched
                refresh();
                if (rewatch.runStartedAt) reloadEpisodes();
            })
            .catch(err => toast.error(err, "Could not update the episode"))
    }

    function markSeason(seasonNum, eps, watched) {
        api.put(`/anime/${id}/seasons/${seasonNum}/watched`, { watched })
            .then(() => {
                const next = new Set(watchedEpisodes);
                eps.forEach(ep => watched ? next.add(ep.id) : next.delete(ep.id));
                setWatchedEpisodes(next);
                askSeasonRating(watchedEpisodes, next);
                refresh();
                if (rewatch.runStartedAt) reloadEpisodes();
            })
            .catch(err => toast.error(err, `Could not update season ${seasonNum}`))
    }

    function markShow(watched) {
        api.put(`/anime/${id}/watched`, { watched })
            .then(() => {
                setWatchedEpisodes(watched ? new Set(episodes.map(ep => ep.id)) : new Set());
                refresh();
                if (rewatch.runStartedAt) reloadEpisodes();
            })
            .catch(err => toast.error(err, "Could not update the show"));
    }

    const positionOf = ep => episodeProgress[ep.id]?.position ?? ep.position_secs ?? 0
    const durationOf = ep => episodeProgress[ep.id]?.duration ?? ep.duration_secs ?? 0
    // an episode whose file was deleted keeps its place in the list, but can't be played
    const playable = episodes.filter(ep => ep.available !== false)
    // where to play an episode from: where it was left, or the start once it was watched into the credits
    const startOf = ep => videoStartAt(positionOf(ep), durationOf(ep))
    // the first episode not watched yet that can be played is where the user is up to; on a
    // rewatch, the first not watched again since it began
    const nextEpisode = playable.find(ep => !doneNow(watchedEpisodes.has(ep.id), ep.last_done_at, rewatch.runStartedAt))
    // the episode Play plays, transcoding before it's pressed
    const playTarget = episodesLoaded ? nextEpisode ?? playable[0] ?? null : null
    usePrepareStream("episode", playTarget?.id ?? null, nextEpisode ? startOf(nextEpisode) : 0)

    if (loading) return <DetailsSkeleton />
    if (notFound) return <NotFound title="Show not found" hint="This show isn't in the library any more. It may have been removed." />
    if (error) return <ErrorState error={error} title="Couldn't load this show" onRetry={refetch} showBack />
    if (!anime) return null

    const seasons = episodes.reduce((acc, ep) => {
        const s = ep.season_number
        if (!acc[s]) acc[s] = []
        acc[s].push(ep)
        return acc
    }, {})
    const seasonNumbers = Object.keys(seasons)
    const multiSeason = seasonNumbers.length > 1

    const seriesPath = `${anime.type === "tv" ? "/tv" : "/anime"}/${id}`
    const watch = (ep, position) => openViewer(navigate, `/watch/episode/${ep.id}`, { position, animeId: id, seriesPath, episodes: playable })

    const episodeLabel = ep => multiSeason ? `S${ep.season_number} · E${ep.episode_number}` : `Episode ${ep.episode_number}`
    const primary = nextEpisode
        ? { label: `${startOf(nextEpisode) > 0 ? "Resume" : "Play"} ${episodeLabel(nextEpisode)}`, run: () => watch(nextEpisode, startOf(nextEpisode)) }
        : playable.length > 0
            // a completed show starts a rewatch, which brings it back to Continue watching and counts
            ? { label: "Watch again", run: () => rewatch.start().then(() => watch(playable[0], 0)) }
            : null

    const linkedSeason = searchParams.get("season")
    const season = pickedSeason ?? (seasons[linkedSeason] ? linkedSeason : String(nextEpisode?.season_number ?? seasonNumbers[0]))
    const seasonEpisodes = seasons[season] ?? []
    // sorted within the season; the next episode above still goes by the list's own order
    const shownEpisodes = sortItems(seasonEpisodes, episodeSort,
        { numberOf: ep => ep.episode_number, isDone: ep => watchedEpisodes.has(ep.id) })
    const episodeSortMenu = seasonEpisodes.length > 1 &&
        <SortMenu options={episodeSorts} value={episodeSort} onChange={setEpisodeSort} label="Sort episodes"/>

    return (
        <div className="flex flex-col gap-8">
            <DetailsHero
                cover={{ src: newCover ?? anime.cover_image_url }}
                eyebrow={anime.type === "tv" ? "TV Show" : "Anime"}
                title={anime.title}
                badges={(anime.metadata.status || rewatch.badge) && <>
                    {anime.metadata.status && <StatusPill label={anime.metadata.status} tone={animeBadge(anime.metadata.status)?.replace("badge-", "")}/>}
                    {rewatch.badge}
                </>}
                meta={[
                    anime.release_date && Format.year(anime.release_date),
                    episodes.length > 0 && `${episodes.length} episodes`,
                    multiSeason && `${seasonNumbers.length} seasons`,
                    rewatch.times,
                ]}
                genres={anime.metadata.genres ?? []}
                description={anime.description}
                html
                primary={primary && <button className="btn btn-primary btn-lg shadow-glow px-6" onClick={primary.run}>
                    <Play size={18} fill="currentColor"/> {primary.label}
                </button>}
                actions={<>
                    <ListStatusMenu
                        status={userEntry?.status}
                        type={anime.type}
                        options={["current", "completed", "dropped", "planned"]}
                        onSelect={updateStatus}
                        onRemove={removeEntry}
                    />
                    {/* wishlisting a title that has no episodes yet downloads it; the status stays */}
                    {((episodesLoaded && episodes.length === 0) || wishlisted) &&
                        <WishlistButton item={{ id, type: anime.type }}/>}
                    {rating.button}
                    <ActionMenu>
                        <ActionMenuItem icon={ListPlus} label="Add to a collection…" onClick={() => picker.open({ id, type: anime.type, title: anime.title })}/>
                        <ActionMenuItem icon={CheckCheck} label="Mark all watched" onClick={() => markShow(true)}/>
                        <ActionMenuItem icon={Undo2} label="Mark all unwatched" onClick={() => markShow(false)}/>
                        {rewatch.menuItem}
                        {isAdmin && <>
                            <ActionMenuItem icon={PencilLine} label="Edit details…" onClick={() => editRef.current.showModal()}/>
                            <ActionMenuItem icon={Upload} label="Add episode files…" onClick={() => uploadRef.current.showModal()}/>
                            {/* a title saved from AniList the anime list leaves out of its series */}
                            {anime.external_source === "anilist" && anime.metadata && !anime.metadata.in_series &&
                                <ActionMenuItem icon={Link2} label="Attach to a series…" onClick={() => setAttaching(true)}/>}
                        </>}
                        <DeleteFromServerButton asMenuItem item={{ id, title: anime.title, type: anime.type }} />
                    </ActionMenu>
                </>}
            />

            {episodesError ? (
                <ErrorState compact error={episodesError} onRetry={retryEpisodes} />
            ) : !episodesLoaded ? (
                <ListSkeleton />
            ) : episodes.length === 0 ? (
                <EmptyState compact title="No episodes yet" hint="Episodes show up here once they've downloaded."
                    action={isAdmin ? { label: "Add episode files", onClick: () => uploadRef.current.showModal() } : undefined} />
            ) : (
                <ItemList
                    title={multiSeason
                        ? <SegmentedTabs
                            label="Season"
                            bleed={false}
                            value={season}
                            onChange={setPickedSeason}
                            options={seasonNumbers.map(n => ({ key: n, label: <SeasonLabel season={n} rating={seasonRatings[n]?.rating}/> }))}
                        />
                        : "Episodes"}
                    actions={<>{episodeSortMenu}{multiSeason && <ActionMenu label={`Season ${season} actions`} size="sm">
                        <ActionMenuItem icon={CheckCheck} label={`Mark season ${season} watched`} onClick={() => markSeason(season, seasonEpisodes, true)}/>
                        <ActionMenuItem icon={RotateCcw} label={`Mark season ${season} unwatched`} onClick={() => markSeason(season, seasonEpisodes, false)}/>
                        <ActionMenuItem icon={Star} label={seasonRatings[season] ? `Change season ${season}'s rating…` : `Rate season ${season}…`}
                            onClick={() => rateSeason(season)}/>
                        <ActionMenuItem icon={ListPlus} label={`Add season ${season} to a collection…`}
                            onClick={() => picker.open({ id, type: anime.type, title: anime.title, season_number: Number(season) })}/>
                    </ActionMenu>}</>}
                >
                    {shownEpisodes.map(ep => {
                        const watched = watchedEpisodes.has(ep.id)
                        const position = positionOf(ep)
                        const duration = durationOf(ep)
                        const started = duration > 0 && position > 0 && !watched
                        const unavailable = ep.available === false
                        return <ItemRow
                            key={ep.id}
                            checked={watched}
                            onToggle={() => toggleEpisode(ep)}
                            toggleLabel={`Mark episode ${ep.episode_number} ${watched ? "unwatched" : "watched"}`}
                            number={String(ep.episode_number).padStart(2, "0")}
                            title={ep.title ?? `Episode ${ep.episode_number}`}
                            progress={started && !unavailable ? Math.min(position / duration, 1) : null}
                            progressLabel={unavailable ? "Not available" : started
                                ? `${Math.max(1, Math.ceil((duration - position) / 60))} min left`
                                : watched ? "Watched" : duration > 0 ? `${Math.round(duration / 60)} min` : null}
                            current={nextEpisode?.id === ep.id}
                            onOpen={() => watch(ep, startOf(ep))}
                            openLabel={`Watch episode ${ep.episode_number}`}
                            unavailable={unavailable}
                            menu={pieces.menu({ kind: "episode", id: ep.id, label: ep.title ?? episodeLabel(ep), title: ep.title })}
                        />
                    })}
                </ItemList>
            )}

            {isAdmin && <>
                <EditDetailsModal dialogRef={editRef} item={anime} html onSaved={({ cover }) => { setNewCover(cover ?? null); refetch(false); }}/>
                <UploadFilesModal
                    dialogRef={uploadRef}
                    kind="episodes"
                    target={{ id, title: anime.title }}
                    have={episodes.map(ep => `${ep.season_number}x${ep.episode_number}`)}
                    defaultSeason={season === "undefined" ? "1" : season}
                    onAdded={reloadEpisodes}
                />
                <AttachSeriesModal
                    open={attaching}
                    onClose={() => setAttaching(false)}
                    item={{ id, title: anime.title }}
                    onAttached={keepId => navigate(`/anime/${keepId}`, { replace: true })}
                />
            </>}
            {pieces.modals}
            {picker.modal}
        </div>
    )
}

/** A season tab's label, with the user's rating of it when they have one */
function SeasonLabel({ season, rating }) {
    return <span className="flex items-center gap-1.5">
        Season {season}
        {rating != null && <span className="flex items-center gap-0.5 text-xs tabular-nums opacity-75" aria-label={`rated ${rating} out of 10`}>
            <Star size={11} fill="currentColor"/>{rating}
        </span>}
    </span>
}
