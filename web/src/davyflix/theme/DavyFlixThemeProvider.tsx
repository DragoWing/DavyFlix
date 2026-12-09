import { useEffect, useState, useSyncExternalStore } from "react";

import { useAppearanceCacheOwner } from "@/hooks/themePreferences";
import { useEffectiveSettings } from "@/hooks/queries/settingValues";
import { SETTING_KEYS } from "@/lib/settingsContract";

import { KEYS, readCache, setState, snapshot, state, subscribe, writeCache } from "./themeStore";
import { applyDavyFlixThemeToDOM, parseDavyFlixTheme, type DavyFlixThemeId } from "./themes";

/**
 * DavyFlix fork: the profile's colour theme (`ui.davyflix_theme`).
 *
 * The server holds the choice per profile, so it follows the profile to every
 * browser and to the DavyFlix Android apps. Like the readability settings in
 * hooks/useTheme.tsx, the last value is mirrored into localStorage under the
 * same owner token (user id plus profile id), so a cold start paints the right
 * theme before the settings request answers; themeBoot.js applies that cache
 * before first paint.
 *
 * `DavyFlixThemeSync` is rendered once in App.tsx (a sibling, so upstream's
 * provider tree stays untouched) and publishes the theme in a small store that
 * the picker reads with `useDavyFlixTheme`.
 */

/** Loads the active profile's theme and paints it on <html>. Renders nothing. */
export function DavyFlixThemeSync() {
  const owner = useAppearanceCacheOwner();
  const loadApi = owner !== null;
  const current = useSyncExternalStore(subscribe, snapshot, snapshot);

  // The warm start of this identity: a different account or profile starts
  // from its own cache rather than the previous one's look.
  const [local, setLocal] = useState<DavyFlixThemeId>(() => readCache(owner));
  const [seededOwner, setSeededOwner] = useState(owner);
  if (seededOwner !== owner) {
    setSeededOwner(owner);
    setLocal(readCache(owner));
  }

  const { data: effective } = useEffectiveSettings({ keys: KEYS, enabled: loadApi });
  const setting = effective?.[SETTING_KEYS.UI_DAVYFLIX_THEME];
  const server = setting === undefined ? undefined : parseDavyFlixTheme(setting.value);

  const optimistic = current.optimistic;
  const theme = optimistic ?? (loadApi ? (server ?? local) : local);

  useEffect(() => {
    if (optimistic !== null && server === optimistic) setState({ optimistic: null });
  }, [optimistic, server]);

  useEffect(() => {
    applyDavyFlixThemeToDOM(theme);
    if (state.theme !== theme || state.owner !== owner) setState({ theme, owner });
  }, [owner, theme]);

  useEffect(() => {
    if (loadApi && server !== undefined) writeCache(owner, server);
  }, [loadApi, owner, server]);

  return null;
}
