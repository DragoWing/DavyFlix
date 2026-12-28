import { useEffect, useSyncExternalStore } from "react";

import type { PresenceWatching } from "./presenceStatus";

/**
 * DavyFlix fork: what an open player reports, so the heartbeat says
 * "Kijkt nu: …" with the series and episode instead of the route's guess.
 */
let current: PresenceWatching | null = null;
const listeners = new Set<() => void>();

function emit() {
  for (const listener of listeners) listener();
}

export function setPresenceWatching(next: PresenceWatching | null) {
  current = next;
  emit();
}

export function usePresenceWatchingState(): PresenceWatching | null {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => current,
    () => null,
  );
}

let opened: { itemId: string; fileId: number } | null = null;

/** The version Play opens on the detail page of this title, if that page says. */
export function openedVersion(itemId: string | undefined): number | undefined {
  return opened !== null && opened.itemId === itemId ? opened.fileId : undefined;
}

/**
 * Reports which version Play opens on a detail page, so the server prepares
 * that one (CLAUDE.md, "Titels vooraf klaarzetten").
 */
export function useReportOpenedVersion(itemId: string, fileId: number | undefined) {
  useEffect(() => {
    if (fileId === undefined) return;
    const mine = { itemId, fileId };
    opened = mine;
    emit();
    return () => {
      if (opened === mine) opened = null;
    };
  }, [itemId, fileId]);
}

/** The opened version as state, so a change is reported at once. */
export function useOpenedVersionKey(): string {
  return useSyncExternalStore(
    (listener) => {
      listeners.add(listener);
      return () => listeners.delete(listener);
    },
    () => (opened === null ? "" : `${opened.itemId}|${opened.fileId}`),
    () => "",
  );
}

/** Reports what this player plays while it is mounted. */
export function useReportWatching(watching: PresenceWatching | null) {
  const title = watching?.title ?? "";
  const season = watching?.season ?? null;
  const episode = watching?.episode ?? null;
  const live = watching?.live ?? false;
  const itemId = watching?.itemId;
  useEffect(() => {
    if (!title) return;
    const mine: PresenceWatching = { title, season, episode, live, itemId };
    setPresenceWatching(mine);
    return () => {
      if (current === mine) setPresenceWatching(null);
    };
  }, [title, season, episode, live, itemId]);
}
