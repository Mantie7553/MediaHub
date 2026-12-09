import { useCallback } from "react"
import usePreferences, { savePreferences } from "./usePreferences"
import { DEFAULT_HOME, homePage } from "../utils/homePages"

/**
 * The page the user picked as their home, and a way to change it. It's stored on the server, so
 * it follows them to every device. A home whose type they've since hidden falls back to the
 * overview
 * @returns home (a homePages entry), loading (until the setting has loaded the first time),
 *  error, and setHomePage(key), a promise that settles once it's saved
 */
export default function useHomePage() {
    const prefs = usePreferences()
    const setHomePage = useCallback(key => savePreferences({ home_page: key }), [])

    const key = prefs.data?.home_page ?? DEFAULT_HOME
    const hidden = prefs.data?.hidden_types ?? []
    return {
        home: homePage(hidden.includes(key) ? DEFAULT_HOME : key),
        loading: prefs.loading,
        error: prefs.error,
        setHomePage,
    }
}
