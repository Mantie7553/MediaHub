import { useEffect } from "react";
import { Library, SearchX } from "lucide-react";
import useApi from "../../hooks/useApi";
import useUserContent from "../../hooks/useUserContent";
import useWishlistStore from "../../stores/useWishlistStore";
import useMe from "../../hooks/useMe";
import useSearchParamQuery from "../../hooks/useSearchParamQuery";
import ContentList from "../../components/layout/ContentList";
import AlbumList from "../../components/layout/AlbumList";
import CollectionList from "../../components/layout/CollectionList";
import EmptyState from "../../components/states/EmptyState";
import PageHeader from "../../components/layout/PageHeader";
import HidingSearchBar from "../../components/HidingSearchBar";
import HomeTabs from "../../components/layout/HomeTabs";
import MakeHomeButton from "../../components/layout/MakeHomeButton";
import HomeSection from "./HomeSection";
import { onPage, splitCollections, trackedOfType } from "./rows";
import useTypeVisibility from "../../hooks/useTypeVisibility";
import { isShown } from "../../utils/homePages";
import { filterByQuery } from "../../utils/search";
import { collectionSorts, continueSorts, featuredSorts, trackedAlbumSorts, trackedSorts, wishlistSorts } from "../../utils/sortOptions";
import { onCollectionsChanged } from "../../services/collectionsService";

/**
 * The overview home page: only what the user follows. What they're partway through, what admins
 * featured, everything on their lists and their wishlist. The server's library lives on each type's home page
 * and in Discover
 */
export default function OverviewPage() {
    const { me } = useMe();
    const { userContent, userContentMap, loading: userLoading, error: userError, refresh, retry } = useUserContent();
    // titles started and not finished, newest activity first
    const continuing = useApi("/me/continue", { initial: [] });
    // what they asked to have downloaded, loaded by useUserContent
    const wishlist = useWishlistStore();
    // the user's playlists (the two that fill themselves first) and collections
    const collections = useApi("/me/collections", { initial: [] });
    // playlists and collections admins picked for everyone
    const featured = useApi("/featured", { initial: [] });
    // adding something from a card's picker, or making a new one there, changes the rows
    const reloadCollections = collections.reload;
    useEffect(() => onCollectionsChanged(() => reloadCollections(true)), [reloadCollections]);

    // the types the user hides have no row, and their titles don't show in Continue or Wishlist
    const visibility = useTypeVisibility();
    const { isHidden, showAnimeMovies } = visibility;

    const { query, setQuery, searchText } = useSearchParamQuery();
    const searching = searchText !== "";
    const matching = items => filterByQuery(items, searchText);

    const anime = matching(onPage(userContent, "anime", showAnimeMovies));
    const shows = matching(trackedOfType(userContent, "tv"));
    const movies = matching(onPage(userContent, "movie", showAnimeMovies));
    const manga = matching(trackedOfType(userContent, "manga"));
    const music = matching(trackedOfType(userContent, "music_album"));
    const lightNovels = matching(trackedOfType(userContent, "light_novel"));
    const lists = splitCollections(collections.data);
    const playlists = matching(lists.playlists);
    const userCollections = matching(lists.collections);
    const continueItems = matching(continuing.data.filter(item => isShown(item, visibility)));
    const featuredItems = matching(featured.data);
    const wishlisted = matching(wishlist.entries.filter(item => isShown(item, visibility)));

    // the same hint on every row, so an empty overview explains itself once per row
    const tracked = {
        loading: userLoading,
        userContentMap,
        onListChange: refresh,
        emptyText: searching ? `Nothing you track matches "${searchText}"` : "Nothing tracked yet",
        emptyAction: searching ? undefined : { label: "Find something in Discover", to: "/discover" },
    };

    const rows = [
        { key: "anime", label: "Anime", count: anime.length, render: () => <ContentList expandKey="home:overview:anime" items={anime} heading="Anime" sortOptions={trackedSorts("anime")} {...tracked}/> },
        { key: "tv", label: "TV Shows", count: shows.length, render: () => <ContentList expandKey="home:overview:tv" items={shows} heading="TV Shows" sortOptions={trackedSorts("tv")} {...tracked}/> },
        { key: "movie", label: "Movies", count: movies.length, render: () => <ContentList expandKey="home:overview:movie" items={movies} heading="Movies" sortOptions={trackedSorts("movie")} {...tracked}/> },
        { key: "manga", label: "Manga", count: manga.length, render: () => <ContentList expandKey="home:overview:manga" items={manga} heading="Manga" sortOptions={trackedSorts("manga")} {...tracked}/> },
        { key: "music", label: "Music", count: music.length, render: () => <AlbumList expandKey="home:overview:music" albums={music} heading="Music" sortOptions={trackedAlbumSorts} loading={userLoading} emptyText={searching ? tracked.emptyText : "No albums saved yet"} emptyAction={tracked.emptyAction}/> },
        { key: "wishlist", label: "Wishlist", count: wishlisted.length, error: wishlist.error, reload: wishlist.load,
            render: () => <ContentList expandKey="home:overview:wishlist" items={wishlisted} heading="Wishlist" sortOptions={wishlistSorts} {...tracked}
                loading={wishlist.loading} emptyText={searching ? tracked.emptyText : "Nothing wishlisted yet"}/> },
        { key: "light_novel", label: "Light Novels", count: lightNovels.length, render: () => <ContentList expandKey="home:overview:light_novel" items={lightNovels} heading="Light Novels" sortOptions={trackedSorts("light_novel")} {...tracked}/> },
        // like the other rows these show once they have something. A first one is made from the
        // Music home page or a card's add-to picker
        { key: "playlist", label: "Playlists", count: playlists.length, error: collections.error, reload: collections.reload,
            render: () => <CollectionList expandKey="home:overview:playlist" collections={playlists} kind="playlist" heading="Playlists" sortOptions={collectionSorts} loading={collections.loading}
                emptyText={searching ? tracked.emptyText : undefined}/> },
        { key: "collection", label: "Collections", count: userCollections.length, error: collections.error, reload: collections.reload,
            render: () => <CollectionList expandKey="home:overview:collection" collections={userCollections} kind="collection" heading="Collections" sortOptions={collectionSorts} loading={collections.loading}
                emptyText={searching ? tracked.emptyText : undefined}/> },
    // a hidden type's row goes; Wishlist, Playlists and Collections share no type key
    ].filter(row => !isHidden(row.key));

    return <div className="flex flex-col gap-10 sm:gap-14">
        <div>
            <PageHeader
                title={me?.username ? <>Welcome back, <span className="text-primary">{me.username}</span></> : "Welcome back"}
                subtitle="Pick up where you left off."
                actions={<MakeHomeButton pageKey="overview"/>}
            />
            <HomeTabs current="overview"/>
        </div>

        {/* pulled up toward the tabs, the page's gap is meant for the rows. It has to stay a
            direct child of the page so it can stick for the whole scroll */}
        <HidingSearchBar value={query} onChange={setQuery} placeholder="Search what you follow…" className="-mt-4 sm:-mt-8"/>

        {!continuing.loading && continueItems.length > 0 && (
            <ContentList items={continueItems} heading="Continue" expandKey="home:overview:continue" sortOptions={continueSorts} userContentMap={userContentMap}
                onListChange={() => { refresh(); continuing.reload(true); }}/>
        )}

        {!featured.loading && featuredItems.length > 0 && (
            <CollectionList collections={featuredItems} heading="Featured" expandKey="home:overview:featured" sortOptions={featuredSorts} canCreate={false}/>
        )}

        <HomeSection
            title="My Collection"
            loading={userLoading}
            rows={rows}
            filters={false}
            error={userError}
            onRetry={retry}
            empty={searching
                ? <EmptyState compact icon={SearchX} title={tracked.emptyText} hint="Check the spelling, or search Discover to add it."/>
                : <EmptyState compact icon={Library} title="Nothing tracked yet" hint="Add titles from Discover, or browse what's available now from the tabs above." action={tracked.emptyAction}/>}
        />
    </div>
}
