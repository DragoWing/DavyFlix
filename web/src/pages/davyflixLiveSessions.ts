import { useEffect, useMemo, useState } from "react";
import type { AdminSession } from "@/api/types";

/**
 * DavyFlix: the admin session overview runs each play time live, per second.
 *
 * The server syncs every session's position every few seconds, and at once on
 * pause, resume and seek. Between two syncs a playing session's position is
 * extrapolated from the last one, so "0:03 / 48:31" and the progress bar keep
 * moving; a paused session stands still.
 */

/** How far the server's row may trail the moment the browser received it. */
const MAX_ROW_AGE_SECONDS = 10;
/**
 * How far past its last reported position a session may run. A client that
 * stops reporting (stalled, lost network) stops here instead of running on.
 */
const MAX_EXTRAPOLATION_SECONDS = 30;
/**
 * A player reports every few seconds, also while paused. One that has been
 * quiet this long is off or lost its connection, whatever it last reported.
 */
const SILENT_AFTER_SECONDS = 60;
/** How often a list of only paused sessions checks for silent players. */
const PAUSED_TICK_MS = 10_000;

/** Seconds since the player last reported, or undefined while it still does. */
export function silentSeconds(
  session: Pick<AdminSession, "updated_at">,
  nowMs: number,
): number | undefined {
  const silent = (nowMs - Date.parse(session.updated_at ?? "")) / 1000;
  return silent >= SILENT_AFTER_SECONDS ? Math.floor(silent) : undefined;
}

/**
 * The position of `session` at `nowMs`, extrapolated from its last sync.
 * `receivedAtMs` is when the browser received the row; the row's `updated_at`
 * comes from the server's clock, so only its difference to the receive time is
 * used, clamped against clock skew.
 */
export function liveSessionPosition(
  session: Pick<AdminSession, "position_seconds" | "is_paused" | "updated_at" | "file_duration">,
  receivedAtMs: number,
  nowMs: number,
): number {
  const reported = session.position_seconds;
  if (session.is_paused || !Number.isFinite(reported) || receivedAtMs <= 0) {
    return reported;
  }
  const updatedAtMs = Date.parse(session.updated_at ?? "");
  const rowAge = Number.isFinite(updatedAtMs)
    ? Math.min(MAX_ROW_AGE_SECONDS, Math.max(0, (receivedAtMs - updatedAtMs) / 1000))
    : 0;
  const sinceReceived = Math.max(0, (nowMs - receivedAtMs) / 1000);
  let live = reported + Math.min(MAX_EXTRAPOLATION_SECONDS, rowAge + sinceReceived);
  if (session.file_duration != null && session.file_duration > 0) {
    live = Math.min(live, session.file_duration);
  }
  return live;
}

/**
 * `sessions` with each playing session's position moved on to now, refreshed
 * every second while any session plays. `receivedAtMs` is the query's
 * `dataUpdatedAt`.
 */
export function useLiveAdminSessions(
  sessions: AdminSession[],
  receivedAtMs: number,
): AdminSession[] {
  const [nowMs, setNowMs] = useState(() => Date.now());
  const anyPlaying = sessions.some((session) => !session.is_paused);

  const anySession = sessions.length > 0;

  useEffect(() => {
    if (!anySession) return;
    const timer = window.setInterval(
      () => setNowMs(Date.now()),
      anyPlaying ? 1000 : PAUSED_TICK_MS,
    );
    return () => window.clearInterval(timer);
  }, [anyPlaying, anySession]);

  return useMemo(
    () =>
      sessions.map((session) => {
        const position = liveSessionPosition(session, receivedAtMs, nowMs);
        const silent = silentSeconds(session, nowMs);
        return position === session.position_seconds && silent === session.silent_seconds
          ? session
          : { ...session, position_seconds: position, silent_seconds: silent };
      }),
    [sessions, receivedAtMs, nowMs],
  );
}
