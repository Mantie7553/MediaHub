import { Settings } from "lucide-react"
import { Link } from "react-router-dom"
import PageHeader from "../../components/layout/PageHeader"
import useMe from "../../hooks/useMe"
import StatsView from "./StatsView"

/**
 * The user's own page: for now their stats, what they watch, listen to and read. Settings stay
 * on their own page, linked from here
 */
export default function AccountPage() {
    const { me } = useMe()

    return <div>
        <PageHeader title="Account" subtitle={me ? `Signed in as ${me.username}` : "Your MediaHub account."}
            actions={<Link to="/settings" className="btn btn-sm btn-ghost"><Settings size={15}/> Settings</Link>}/>
        <StatsView/>
    </div>
}
