import { Activity } from "lucide-react"
import { Panel } from "../../../components/DataTable"
import ColumnChart from "../../../components/charts/ColumnChart"
import EmptyState from "../../../components/states/EmptyState"
import { bucketLabel, hoursText, pointSecs, unitName } from "../../../utils/stats"

const bucketWords = { day: "day", week: "week", month: "month" }

// hours short enough for the chart's narrow axis: 0.5, 3, 12
const axisHours = v => (v < 10 ? Number(v.toFixed(1)) : Math.round(v)).toLocaleString()

/**
 * Hours spent per day, week or month over the range, and for a single type the episodes,
 * chapters, volumes or plays finished, as two charts rather than one with two scales
 * @param {object} report the stats report
 * @param {string} kind the type tab
 * @param {string} rangeLabel the range, for the description
 */
export default function ActivityChart({ report, kind, rangeLabel }) {
    const { bucket, points } = report.activity
    const units = unitName(kind)
    const label = p => bucketLabel(p.start, bucket)
    const totalSecs = points.reduce((sum, p) => sum + pointSecs(p, kind), 0)
    const totalUnits = points.reduce((sum, p) => sum + p.units, 0)
    const unit = `${bucketWords[bucket]}s`

    return <Panel title="Activity" icon={Activity} description={`${rangeLabel}, by ${bucketWords[bucket]}.`}>
        {points.length === 0
            ? <EmptyState compact title="Nothing yet" hint="Watch, listen or read something and it shows up here."/>
            : <div className="flex flex-col gap-6">
                <ColumnChart title="Hours" unit={unit} formatValue={axisHours}
                    summary={`${hoursText(totalSecs)} in all`}
                    data={points.map(p => ({ key: p.start, label: label(p), value: pointSecs(p, kind) / 3600 }))}/>
                {units && <ColumnChart title={units} unit={unit} color="bg-secondary"
                    summary={`${totalUnits.toLocaleString()} in all`}
                    data={points.map(p => ({ key: p.start, label: label(p), value: p.units }))}/>}
            </div>}
    </Panel>
}
