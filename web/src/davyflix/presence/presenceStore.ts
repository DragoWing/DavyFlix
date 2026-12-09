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
