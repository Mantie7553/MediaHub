import { useEffect, useRef, useState } from "react";
import api from "../../services/api";
import Format from "../../utils/format";
import { errorMessage } from "../../utils/errors";
import { AudioWaveform, Search } from "lucide-react";
import { Panel } from "../../components/DataTable";
import StatusPill from "../../components/StatusPill";
import { toast } from "../../stores/useToastStore";

const POLL_MS = 5000;

/**
 * Admin section for finding TV intros and credits: shows with no chapters and no AniSkip times
 * get skip buttons from the audio a season's episodes share. Scans run after each library sync
 * on their own; this shows how they're going and looks at everything again on demand
 */
export default function IntroScanSection() {
    const [status, setStatus] = useState(null);
    const [error, setError] = useState("");
    const [busy, setBusy] = useState(false);
    const pollRef = useRef(null);

    function poll() {
        clearTimeout(pollRef.current);
        api.get("/admin/intro-scan")
            .then(res => {
                setStatus(res.data);
                if (res.data?.running) pollRef.current = setTimeout(poll, POLL_MS);
            })
            .catch(err => setError(errorMessage(err, "Could not load the intro scan")));
    }

    useEffect(() => {
        poll();
        return () => clearTimeout(pollRef.current);
    // eslint-disable-next-line react-hooks/exhaustive-deps -- only the first check starts polling, poll schedules itself after that
    }, []);

    function scan() {
        setBusy(true);
        setError("");
        api.post("/admin/intro-scan")
            .then(res => {
                const n = res.data?.queued ?? 0;
                toast.success(n ? `Looking for intros and credits in ${n} ${n === 1 ? "show" : "shows"}` : "Every episode was looked at already");
                poll();
            })
            .catch(err => setError(errorMessage(err, "Could not start the scan")))
            .finally(() => setBusy(false));
    }

    const unavailable = status && !status.available;

    return (
        <Panel
            title="Skip intro and credits for TV"
            icon={AudioWaveform}
            description="Shows with no chapters and no AniSkip times get Skip opening and Skip ending buttons from the music a season's episodes share. New episodes are looked at after each library sync."
            actions={<button className="btn btn-sm" onClick={scan} disabled={busy || !status || unavailable}>
                {busy ? <span className="loading loading-spinner loading-xs"/> : <Search size={15}/>}
                Look again
            </button>}
        >
            {error && <p role="alert" className="text-error text-sm mb-3">{error}</p>}
            {unavailable && <p className="text-sm text-warning">This server's ffmpeg can't fingerprint audio (it needs Chromaprint). The Docker image's ffmpeg can.</p>}
            {status?.available && <div className="flex flex-wrap items-center gap-2 text-sm text-base-content/70">
                {status.running
                    ? <StatusPill label={`Scanning · ${status.queued} to go`} tone="info" pulse/>
                    : <StatusPill label="Idle" tone="neutral"/>}
                {status.seasons > 0 && <span>{status.seasons} {status.seasons === 1 ? "season" : "seasons"} scanned, intros found in {status.found} and credits in {status.credits ?? 0} episodes since the server started</span>}
                {status.last_done && <span className="text-base-content/45">· last {Format.relativeTime(status.last_done)}</span>}
            </div>}
        </Panel>
    );
}
