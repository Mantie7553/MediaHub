import { useCallback, useMemo } from "react"
import usePreferences, { savePreferences } from "./usePreferences"
import { homePages } from "../utils/homePages"

/**
 * Which types the user hides from their tabs, Discover and overview, and whether anime films show
 * on the Movies page. Until the preferences load, nothing is hidden
 * @returns isHidden(key), visiblePages (homePages without hidden ones), hiddenTypes,
 *  showAnimeMovies, loading, and save(changes) with hidden_types / show_anime_movies
 */
export default function useTypeVisibility() {
    const prefs = usePreferences()
    const hiddenTypes = useMemo(() => prefs.data?.hidden_types ?? [], [prefs.data])
    const isHidden = useCallback(key => hiddenTypes.includes(key), [hiddenTypes])
    const save = useCallback(changes => savePreferences(changes), [])

    return {
        hiddenTypes,
        isHidden,
        visiblePages: homePages.filter(page => !hiddenTypes.includes(page.key)),
        showAnimeMovies: prefs.data?.show_anime_movies ?? true,
        loading: prefs.loading,
        save,
    }
}
