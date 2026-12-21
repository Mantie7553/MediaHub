import { BookOpen, CheckCircle2, Clapperboard, Clock, Headphones, Layers, ListMusic, Star } from "lucide-react"
import StatTile from "../../../components/StatTile"
import Format from "../../../utils/format"
import { hoursText, timeStartedLate } from "../../../utils/stats"

/**
 * The headline figures for a type: time spent, what was finished and how the user scores. Time
 * counted only from partway through the range says from when
 * @param {object} report the stats report
 * @param {string} kind the type tab
 */
export default function TotalsRow({ report, kind }) {
    const { totals, ratings } = report
    // on Everything each tile is one kind of time, so each says from when its own was counted
    const sinceHint = k => {
        const late = timeStartedLate(report.time_since, k, report.since)
        return late ? `counted since ${Format.day(late)}` : undefined
    }
    const timeHint = sinceHint(kind)
    const n = v => v.toLocaleString()

    const score = <StatTile key="score" icon={Star} label="Average score"
        value={ratings.average != null ? ratings.average.toFixed(1) : "—"}
        hint={`${n(ratings.count)} rated, all time`}/>
    // finishing a title again counts as completing it, and the hint says how many were
    const again = totals.repeats > 0 ? `, ${n(totals.repeats)} again` : ""
    const titles = <StatTile key="titles" icon={Layers} label="Titles" value={n(totals.titles)}
        hint={`${n(totals.completed)} completed${again}`}/>

    const tiles = {
        all: [
            <StatTile key="w" icon={Clapperboard} label="Watching" value={hoursText(totals.watch_secs)} hint={sinceHint("movie")}/>,
            <StatTile key="l" icon={Headphones} label="Listening" value={hoursText(totals.listen_secs)} hint={`${n(totals.plays)} plays`}/>,
            <StatTile key="r" icon={BookOpen} label="Reading" value={hoursText(totals.read_secs)} hint={`${n(totals.chapters + totals.volumes)} chapters and volumes`}/>,
            titles,
        ],
        anime: [
            <StatTile key="w" icon={Clock} label="Time watched" value={hoursText(totals.watch_secs)} hint={timeHint}/>,
            <StatTile key="e" icon={Clapperboard} label="Episodes" value={n(totals.episodes)}/>,
            titles, score,
        ],
        movie: [
            <StatTile key="w" icon={Clock} label="Time watched" value={hoursText(totals.watch_secs)} hint={timeHint}/>,
            <StatTile key="m" icon={CheckCircle2} label="Movies finished" value={n(totals.movies)}/>,
            titles, score,
        ],
        music: [
            <StatTile key="l" icon={Clock} label="Time listening" value={hoursText(totals.listen_secs)} hint={timeHint}/>,
            <StatTile key="p" icon={Headphones} label="Plays" value={n(totals.plays)}/>,
            <StatTile key="t" icon={ListMusic} label="Tracks" value={n(totals.tracks)} hint="different tracks played"/>,
            score,
        ],
        manga: [
            <StatTile key="r" icon={Clock} label="Time reading" value={hoursText(totals.read_secs)} hint={timeHint}/>,
            <StatTile key="c" icon={BookOpen} label="Chapters" value={n(totals.chapters)} hint={`${n(totals.pages)} pages`}/>,
            titles, score,
        ],
        light_novel: [
            <StatTile key="r" icon={Clock} label="Time reading" value={hoursText(totals.read_secs)} hint={timeHint}/>,
            <StatTile key="v" icon={BookOpen} label="Volumes" value={n(totals.volumes)}/>,
            titles, score,
        ],
    }
    tiles.tv = tiles.anime

    return <div className="grid grid-cols-2 lg:grid-cols-4 gap-3 sm:gap-4">{tiles[kind] ?? tiles.all}</div>
}
