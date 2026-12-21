import { useState } from "react"
import { Link, useSearchParams } from "react-router-dom";
import { ArrowRight, BookOpen, BookText, Film, MonitorPlay, Music, Tv } from "lucide-react";
import ErrorState from "../../components/states/ErrorState";
import { CardGridSkeleton } from "../../components/states/Skeletons";
import api from "../../services/api";
import useApi from "../../hooks/useApi";
import ContentList from "../../components/layout/ContentList";
import ContentGrid from "../../components/layout/ContentGrid";
import useUserContent from "../../hooks/useUserContent";
import MusicDiscover from "./MusicDiscover";
import PageHeader from "../../components/layout/PageHeader";
import SegmentedTabs from "../../components/SegmentedTabs";
import SearchField from "../../components/SearchField";
import SectionHeader from "../../components/layout/SectionHeader";
import { readStored, writeStored } from "../../utils/storage";
import { homePageForDiscover } from "../../utils/homePages";
import useTypeVisibility from "../../hooks/useTypeVisibility";
import { librarySorts, resultSorts } from "../../utils/sortOptions";

const emptySections = { trending: [], popular: [], top_rated: [] };

// key is what the URL shows (?type=music), type is what the API calls it
const tabs = [
    { key: "anime", type: "anime", label: "Anime", icon: Tv, noun: "anime" },
    // shows and movies come from TMDB
    { key: "tv", type: "tv", label: "TV Shows", icon: MonitorPlay, noun: "TV shows" },
    { key: "manga", type: "manga", label: "Manga", icon: BookOpen, noun: "manga" },
    { key: "movie", type: "movie", label: "Movies", icon: Film, noun: "movies" },
    { key: "music", type: "music_track", label: "Music", icon: Music, noun: "music" },
    // found on AniList; their files are downloaded by hand (see utils/novelSource)
    { key: "light_novel", type: "light_novel", label: "Light Novels", icon: BookText, noun: "light novels" },
];
const TAB_STORAGE_KEY = "discover_tab";

export default function Discover() {
    const { userContentMap, refresh } = useUserContent();
    // the tab lives in the URL so a reload or Back keeps it, and is remembered for the next
    // visit from the sidebar, which links to plain /discover
    const [searchParams, setSearchParams] = useSearchParams();
    // the tabs of types the user hides are left out (each tab's key is its home page's)
    const { isHidden } = useTypeVisibility();
    const shownTabs = tabs.filter(t => !isHidden(t.key));
    const tabKeys = shownTabs.map(t => t.key);
    const pickedKey = tabKeys.includes(searchParams.get("type"))
        ? searchParams.get("type")
        : readStored(TAB_STORAGE_KEY, tabKeys[0], tabKeys);
    const tab = shownTabs.find(t => t.key === pickedKey) ?? shownTabs[0];
    const tabKey = tab.key;
    const activeTab = tab.type;
    const [query, setQuery] = useState("");
    const isMusic = activeTab === "music_track";
    const sections = useApi(isMusic ? null : `/search?type=${activeTab}`, { initial: emptySections });
    const library = useApi(isMusic ? null : `/media?available=true&type=${activeTab}`, { initial: [] });
    // picked from the user's taste (the genres they like best); hidden when empty or failed
    const forYou = useApi(isMusic ? null : `/recommendations?type=${activeTab}`, { initial: [] });
    // the finished search: its query, results and error. null when not searching
    const [search, setSearch] = useState(null);
    const [searching, setSearching] = useState(false);

    function handleSearch() {
        const q = query.trim();
        if (!q) {
            setSearch(null);
            return;
        }
        setSearching(true);
        api.get(`/search?type=${activeTab}&q=${encodeURIComponent(q)}`)
            .then(resp => setSearch({ query: q, results: resp.data ?? [], error: null }))
            .catch(err => setSearch({ query: q, results: [], error: err }))
            .finally(() => setSearching(false))
    }

    function handleTabChange(key) {
        writeStored(TAB_STORAGE_KEY, key);
        setSearchParams({ type: key }, { replace: true });
        setSearch(null);
        setQuery("");
    }

    const listProps = { userContentMap, onListChange: refresh, loading: sections.loading };
    const topRatedHeading = activeTab === "manga" ? "Latest Updates" : "Top Rated";
    // the user's own side of this type, so Discover and the type's home page link to each other
    const home = homePageForDiscover(tabKey);
    const homeLink = home && <Link to={home.path} className="btn btn-sm btn-ghost rounded-full bg-white/5 gap-1.5">
        My {home.label} <ArrowRight size={14}/>
    </Link>;

    // what the server already has comes first, ahead of anything new to request
    const availableNow = library.error ? (
        <section>
            <SectionHeader title="Available Now"/>
            <ErrorState compact error={library.error} onRetry={library.reload} />
        </section>
    ) : (
        <ContentList items={library.data} heading="Available Now" userContentMap={userContentMap} onListChange={refresh}
            loading={library.loading} expandKey={`discover:${tabKey}:available`} sortOptions={librarySorts(activeTab)} emptyText="Nothing downloaded yet" />
    );

    return <div className="flex flex-col gap-10">
        <div>
            <PageHeader title="Discover" subtitle="Find something new to watch, read or listen to." actions={homeLink}/>
            <SegmentedTabs options={shownTabs} value={tabKey} onChange={handleTabChange} label="Media type" size="lg"/>
        </div>

        {activeTab === "music_track" ? (
            <MusicDiscover onListChange={refresh}/>
        ) : (
            <>
                {forYou.data.length > 0 && <ContentList items={forYou.data} heading="For you" userContentMap={userContentMap}
                    onListChange={refresh} expandKey={`discover:${tabKey}:for_you`} sortOptions={resultSorts("Best fit")}/>}

                {availableNow}

                <SearchField
                    value={query}
                    onChange={setQuery}
                    onSubmit={handleSearch}
                    onClear={() => { setSearch(null); setQuery(""); }}
                    searching={searching}
                    placeholder={`Search ${tab.noun}…`}
                />


                {/* Search Results */}
                {searching ? (
                    <section>
                        <SectionHeader title="Search Results"/>
                        <CardGridSkeleton count={6} />
                    </section>
                ) : search ? (
                    search.error
                        ? <ErrorState compact error={search.error} onRetry={handleSearch} />
                        : <ContentGrid items={search.results} heading={`Results for "${search.query}"`} userContentMap={userContentMap} onListChange={refresh}
                            sortOptions={resultSorts("Best match")} sortKey={`discover:${tabKey}:results`}
                            emptyText={`No results for "${search.query}"`} emptyHint="Check the spelling or try the title in another language." />
                ) : sections.error ? (
                    <ErrorState compact error={sections.error} onRetry={sections.reload} />
                ) : (
                    <>
                        <ContentList items={sections.data.trending ?? []} heading="Trending" {...listProps}
                            expandKey={`discover:${tabKey}:trending`} sortOptions={resultSorts("Trending")} />
                        <ContentList items={sections.data.popular ?? []} heading="Popular" {...listProps}
                            expandKey={`discover:${tabKey}:popular`} sortOptions={resultSorts("Most popular")} />
                        <ContentList items={sections.data.top_rated ?? []} heading={topRatedHeading} {...listProps}
                            expandKey={`discover:${tabKey}:top_rated`} sortOptions={resultSorts(topRatedHeading)} />
                    </>
                )}
            </>
        )}
    </div>
}
