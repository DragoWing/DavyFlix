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

  useEffect(() => {
    if (!anyPlaying) return;
    const timer = window.setInterval(() => setNowMs(Date.now()), 1000);
    return () => window.clearInterval(timer);
  }, [anyPlaying]);

  return useMemo(
    () =>
      sessions.map((session) => {
        const position = liveSessionPosition(session, receivedAtMs, nowMs);
        return position === session.position_seconds
          ? session
          : { ...session, position_seconds: position };
      }),
    [sessions, receivedAtMs, nowMs],
  );
}
