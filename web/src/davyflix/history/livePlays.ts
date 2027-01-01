import type { AdminPlaybackHistoryItem, AdminSession } from "@/api/types";

/** A history row, with its session while the play is still going. */
export type HistoryPlay = AdminPlaybackHistoryItem & { live?: AdminSession };

export interface LivePlayFilter {
  userId?: number;
  profileId?: string;
  mediaItemId?: string;
  completed: string;
}

/** The server folds a session into a play that ended at most this long before. */
const MERGE_WINDOW_MS = 3 * 60 * 60 * 1000;

function continuesPlay(session: AdminSession, row: AdminPlaybackHistoryItem): boolean {
  if (row.session_id === session.session_id) return true;
  return (
    !!session.media_item_id &&
    row.media_item_id === session.media_item_id &&
    row.user_id === session.user_id &&
    row.profile_id === session.profile_id &&
    Date.parse(session.started_at) - Date.parse(row.ended_at) <= MERGE_WINDOW_MS
  );
}

function rowOf(session: AdminSession): HistoryPlay {
  return {
    session_id: session.session_id,
    user_id: session.user_id,
    username: session.username,
    profile_id: session.profile_id,
    profile_name: session.profile_name ?? "",
    media_item_id: session.media_item_id ?? "",
    media_file_id: session.media_file_id,
    media_title: session.media_title,
    media_type: session.media_type,
    play_method: session.play_method,
    started_at: session.started_at,
    ended_at: session.updated_at,
    watched_seconds: session.position_seconds,
    duration_seconds: session.file_duration,
    completed: false,
    played_seconds: null,
    series_title: session.series_title ?? "",
    season_number: session.season_number ?? null,
    episode_number: session.episode_number ?? null,
    live: session,
  };
}

/**
 * DavyFlix: the history with the plays that are still going on top. The server
 * records a play when its session ends, so someone still watching was missing,
 * or stood there as an earlier, stopped attempt. A session that continues such
 * a row takes its place, as the server will when it ends. With a status filter
 * only recorded plays are listed: a play still going has no outcome yet.
 * Watching a DavyFlix Live channel is not a play, so it never shows here; the
 * live overviews still list it.
 */
export function mergeLivePlays(
  rows: AdminPlaybackHistoryItem[],
  sessions: AdminSession[],
  filter: LivePlayFilter,
): HistoryPlay[] {
  if (filter.completed !== "all") return rows;
  const taken = new Set<AdminPlaybackHistoryItem>();
  const live: HistoryPlay[] = [];
  for (const session of sessions) {
    if (session.davyflix_live) continue;
    if (filter.userId !== undefined && session.user_id !== filter.userId) continue;
    if (filter.profileId && session.profile_id !== filter.profileId) continue;
    if (filter.mediaItemId && session.media_item_id !== filter.mediaItemId) continue;
    const row = rows.find((entry) => !taken.has(entry) && continuesPlay(session, entry));
    if (row) taken.add(row);
    live.push(row ? { ...rowOf(session), started_at: row.started_at } : rowOf(session));
  }
  return live.length ? [...live, ...rows.filter((row) => !taken.has(row))] : rows;
}
