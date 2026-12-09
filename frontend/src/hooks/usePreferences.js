import { useEffect } from "react"
import api from "../services/api"
import { setCached } from "../services/apiCache"
import useApi from "./useApi"

export const PREFERENCES_PATH = "/me/preferences"

// every mounted usePreferences, so a change saved anywhere (the home page, hidden types) shows in
// the tabs, Discover and Settings together
const listeners = new Set()

/**
 * The user's preferences as the server has them, reloading whenever savePreferences saves new ones
 * @returns useApi's { data, loading, error, reload }
 */
export default function usePreferences() {
    const prefs = useApi(PREFERENCES_PATH)
    const { reload } = prefs

    useEffect(() => {
        const listener = () => reload(true)
        listeners.add(listener)
        return () => { listeners.delete(listener) }
    }, [reload])

    return prefs
}

/**
 * Save some preferences, leaving the rest as they are
 * @param {object} changes fields of /me/preferences to change (home_page, hidden_types, ...)
 * @returns a promise of the saved preferences
 */
export async function savePreferences(changes) {
    // the languages are required, and the player may have changed them since anything loaded
    const { data: current } = await api.get(PREFERENCES_PATH)
    const { data: saved } = await api.put(PREFERENCES_PATH, {
        audio_language: current.audio_language,
        subtitle_language: current.subtitle_language,
        ...changes,
    })
    setCached(PREFERENCES_PATH, saved)
    listeners.forEach(listener => listener())
    return saved
}
