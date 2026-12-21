import { Clapperboard, Disc3, Headphones, Mic2, Clock3, Repeat, Trophy } from "lucide-react"
import { useSearchParams } from "react-router-dom"
import SegmentedTabs from "../../components/SegmentedTabs"
import SectionHeader from "../../components/layout/SectionHeader"
import ColumnChart from "../../components/charts/ColumnChart"
import { Panel } from "../../components/DataTable"
import EmptyState from "../../components/states/EmptyState"
import ErrorState from "../../components/states/ErrorState"
import useApi from "../../hooks/useApi"
import useTypeVisibility from "../../hooks/useTypeVisibility"
import { hoursText, statsKinds, statsLink, statsRanges, unitName } from "../../utils/stats"
import TotalsRow from "./stats/TotalsRow"
import ActivityChart from "./stats/ActivityChart"
import RankedList from "./stats/RankedList"
import GenreList from "./stats/GenreList"
import RatingChart from "./stats/RatingChart"
import ProgressPanel from "./stats/ProgressPanel"

const typeLabels = { anime: "Anime", tv: "TV show", movie: "Movie", manga: "Manga", light_novel: "Light novel" }
const topTitles = { all: "Top titles", anime: "Most watched", tv: "Most watched", movie: "Most watched", manga: "Most read", light_novel: "Most read" }
const peopleTitles = { anime: "Studios", tv: "Studios", movie: "Directors", light_novel: "Authors", music: "Artists" }

// the user's time zone, so "when you listen" is in their hours
const timeZone = Intl.DateTimeFormat().resolvedOptions().timeZone ?? ""

/**
 * The user's own stats: a tab per type they use plus everything, over all time, this year or
 * the last 30 days. Both choices are kept in the address (?type=, ?range=) so a view can be
 * linked to and survives a refresh
 */
export default function StatsView() {
    const [params, setParams] = useSearchParams()
    const { isHidden } = useTypeVisibility()
    const kinds = statsKinds.filter(k => k.key === "all" || !isHidden(k.key))
    const kind = kinds.some(k => k.key === params.get("type")) ? params.get("type") : "all"
    const range = statsRanges.find(r => r.key === params.get("range")) ?? statsRanges[0]

    const { data, loading, error, reload } = useApi(
        `/me/stats?type=${kind}&range=${range.key}&tz=${encodeURIComponent(timeZone)}`)

    function choose(key, value) {
        const next = new URLSearchParams(window.location.search)
        if (value === "all") next.delete(key)
        else next.set(key, value)
        setParams(next, { replace: true })
    }

    return <section className="flex flex-col gap-6">
        <SectionHeader title="Your stats"/>
        <div className="flex flex-col gap-3">
            <SegmentedTabs label="Type" options={kinds} value={kind} onChange={v => choose("type", v)}/>
            <SegmentedTabs label="Range" options={statsRanges} value={range.key} onChange={v => choose("range", v)}/>
        </div>

        {loading
            ? <StatsSkeleton/>
            : error || !data
                ? <ErrorState error={error} onRetry={reload}/>
                : <Report report={data} kind={kind} rangeLabel={range.label}/>}
    </section>
}

function StatsSkeleton() {
    return <div className="flex flex-col gap-6" aria-busy="true">
        <div className="grid grid-cols-2 lg:grid-cols-4 gap-3 sm:gap-4">
            {Array.from({ length: 4 }, (_, i) => <div key={i} className="skeleton h-24"></div>)}
        </div>
        <div className="skeleton h-64"></div>
        <div className="grid gap-6 xl:grid-cols-2">
            <div className="skeleton h-72"></div>
            <div className="skeleton h-72"></div>
        </div>
    </div>
}

// nothing to show at all: no time, nothing finished, nothing listed or scored
function isEmpty(report) {
    const t = report.totals
    return t.titles + t.tracks + t.plays === 0 && report.ratings.count === 0 &&
        Object.values(report.statuses).every(n => n === 0)
}

/** a figure for a title, studio or genre: time when it has any, else what was finished */
function figure(secs, units, kind) {
    if (secs > 0) return hoursText(secs)
    const name = unitName(kind)
    return units > 0 && name ? `${units.toLocaleString()} ${name.toLowerCase()}` : "—"
}

function Report({ report, kind, rangeLabel }) {
    if (isEmpty(report)) {
        return <EmptyState title="No stats yet" hint={`Nothing ${kind === "all" ? "" : "of this type "}watched, listened to or read ${rangeLabel === "All time" ? "yet" : `in the ${rangeLabel.toLowerCase()}`}.`}/>
    }
    const music = kind === "music"
    const showTracks = report.top_tracks.length > 0 && (music || kind === "all")

    return <div className="flex flex-col gap-6">
        <TotalsRow report={report} kind={kind}/>
        <ActivityChart report={report} kind={kind} rangeLabel={rangeLabel}/>

        <div className="grid gap-6 xl:grid-cols-2 items-start">
            {!music && <RankedList title={topTitles[kind]} icon={Trophy} covers
                description="Most time spent, then most finished."
                empty={`Nothing ${rangeLabel === "All time" ? "yet" : `in the ${rangeLabel.toLowerCase()}`}`}
                rows={report.top_titles.map(t => ({
                    key: t.id, title: t.title, to: statsLink(t), cover: t.cover_image_url,
                    subtitle: [kind === "all" && typeLabels[t.type], t.units > 0 && unitName(t.type) && `${t.units} ${unitName(t.type).toLowerCase()}`, t.rating && `scored ${t.rating}`].filter(Boolean).join(" · "),
                    value: t.secs > 0 ? hoursText(t.secs) : "—",
                }))}/>}

            {showTracks && <RankedList title="Top tracks" icon={Headphones} covers
                description="Most plays. A play counts after 30 seconds."
                empty="Nothing played"
                rows={report.top_tracks.map(t => ({
                    key: t.id, title: t.title, to: t.album_id ? `/albums/${t.album_id}` : null, cover: t.cover_image_url,
                    subtitle: [t.artist, t.secs > 0 && hoursText(t.secs)].filter(Boolean).join(" · "),
                    value: `${t.plays.toLocaleString()} ${t.plays === 1 ? "play" : "plays"}`,
                }))}/>}

            <GenreList genres={report.genres} tracks={music}/>

            {music && <RankedList title="Top albums" icon={Disc3} covers
                description="Plays of all their tracks."
                empty="Nothing played"
                rows={report.top_albums.map(a => ({
                    key: a.id, title: a.title, to: `/albums/${a.id}`, cover: a.cover_image_url,
                    subtitle: [a.artist, `${a.tracks} ${a.tracks === 1 ? "track" : "tracks"}`].join(" · "),
                    value: `${a.plays.toLocaleString()} ${a.plays === 1 ? "play" : "plays"}`,
                }))}/>}

            {peopleTitles[kind] && <RankedList title={peopleTitles[kind]} icon={music ? Mic2 : Clapperboard}
                description={music ? "Most plays." : "Most time spent, then most finished."}
                empty="Nobody yet"
                rows={report.people.map(p => ({
                    key: p.name, title: p.name,
                    subtitle: [`${p.titles} ${music ? (p.titles === 1 ? "track" : "tracks") : (p.titles === 1 ? "title" : "titles")}`,
                        p.avg_rating != null && `scored ${p.avg_rating.toFixed(1)}`].filter(Boolean).join(" · "),
                    value: music ? `${p.units.toLocaleString()} plays` : figure(p.secs, p.units, kind),
                }))}/>}

            {music && report.listening_hours.some(n => n > 0) && <Panel title="When you listen" icon={Clock3}
                description="Plays by the hour they started, in your time zone.">
                <ColumnChart title="Plays" unit="hours" color="bg-secondary"
                    data={report.listening_hours.map((value, hour) => ({ key: hour, label: `${hour}:00`, value }))}/>
            </Panel>}

            {!music && report.revisited?.length > 0 && <RankedList title="Most revisited" icon={Repeat} covers
                description="Times finished, all time. Set past rewatches from a title's list entry."
                empty="Nothing finished twice yet"
                rows={report.revisited.map(t => ({
                    key: t.id, title: t.title, to: statsLink(t), cover: t.cover_image_url,
                    subtitle: kind === "all" ? typeLabels[t.type] : undefined,
                    value: `${t.times.toLocaleString()}×`,
                }))}/>}

            <RatingChart ratings={report.ratings}/>
            <ProgressPanel statusCounts={report.statuses} inProgress={report.in_progress}/>
        </div>
    </div>
}
