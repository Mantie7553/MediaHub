import { useState } from "react"
import { linkedRecordMissing } from "../../utils/records"

/**
 * Shows the view (Active or Archived) that holds a record a link picks out. When the record
 * is missing from the shown view once that view has loaded fresh from the server, the other view
 * is tried, once per linked id. A cached list never decides: it may be from before the record
 * was archived or made
 * @param {string|null} id the linked record's key
 * @param {object[]} items the records in the shown view
 * @param {boolean} fresh whether items are the server's latest answer
 * @param {function} setArchived the view's state setter, takes an updater
 * @returns true when neither view has the record
 */
export default function useLinkedRecord(id, items, fresh, setArchived) {
    const [tried, setTried] = useState(null)
    const missing = linkedRecordMissing(items, id, fresh)
    // adjusting state while rendering, so the other view starts loading straight away
    if (tried !== null && tried !== id) setTried(null)
    else if (missing && tried !== id) {
        setTried(id)
        setArchived(archived => !archived)
    }
    return missing && tried === id
}
