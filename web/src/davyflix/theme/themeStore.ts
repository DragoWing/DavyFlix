import { SETTING_KEYS } from "@/lib/settingsContract";

import { DAVYFLIX_THEME_CACHE_KEY, parseDavyFlixTheme, type DavyFlixThemeId } from "./themes";

/** DavyFlix fork: the theme store shared by DavyFlixThemeSync and useDavyFlixTheme. */

/** Same key as storage.KEYS.UI_CACHE_OWNER (utils/storage.ts). */
const CACHE_OWNER_KEY = "silo-ui-cache-owner";
export const KEYS = [SETTING_KEYS.UI_DAVYFLIX_THEME] as const;

function cacheKey(owner: string | null): string {
  let namespace = owner;
  if (namespace === null) {
    try {
      namespace = localStorage.getItem(CACHE_OWNER_KEY);
    } catch {
      namespace = null;
    }
  }
  return `${DAVYFLIX_THEME_CACHE_KEY}:${namespace ?? "device"}`;
}

export function readCache(owner: string | null): DavyFlixThemeId {
  try {
    return parseDavyFlixTheme(localStorage.getItem(cacheKey(owner)));
  } catch {
    return parseDavyFlixTheme(null);
  }
}

export function writeCache(owner: string | null, theme: DavyFlixThemeId): void {
  try {
    localStorage.setItem(cacheKey(owner), theme);
    if (owner !== null) localStorage.setItem(CACHE_OWNER_KEY, owner);
  } catch {
    // Storage blocked: the theme still applies for this session.
  }
}

interface ThemeState {
  /** The theme on screen. */
  theme: DavyFlixThemeId;
  /** The identity a choice is saved for; null before a profile is active. */
  owner: string | null;
  /** A choice being saved, shown until the server's answer catches up. */
  optimistic: DavyFlixThemeId | null;
}

export let state: ThemeState = { theme: readCache(null), owner: null, optimistic: null };
const listeners = new Set<() => void>();

export function setState(next: Partial<ThemeState>) {
  state = { ...state, ...next };
  listeners.forEach((listener) => listener());
}

export function subscribe(listener: () => void) {
  listeners.add(listener);
  return () => {
    listeners.delete(listener);
  };
}

export function snapshot() {
  return state;
}
