package handlers

import (
	"math"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Silo-Server/silo-server/internal/playback"
)

// DavyFlix fork: one admin history row per play, not per playback session.
//
// A stream switch, a buffering error or a viewer who closes and reopens a
// title starts a new playback session each time. Recorded as is, every one
// became its own row, so the dashboard counted one sitting as several plays
// and a profile's history filled with partial rows. historyBatch now folds a
// session into the play it continues:
//
//   - A session whose profile has a row for the same title that ended no more
//     than playMergeWindow before the session started is merged into that
//     row. admin_playback_history_merges maps the session to the row, and the
//     row's upsert adds the session's measured time (a later stretch) and
//     moves its end and furthest position. A finished play that starts again
//     from the beginning is a rewatch and is not merged.
//   - An unfinished attempt with less than shortAttemptSeconds of watch time
//     and no row to join records nothing: it was a failed start, not a play.
//
// Every lookup by session id (the history entry a lifecycle event carries,
// its sequence number, the end reason playEndedElsewhere reads) resolves a
// merged session through the map. The migration
// 20261202070000_merge_admin_playback_history_plays applied the same rules to
// the rows recorded before.
const (
	playMergeWindow     = 3 * time.Hour
	shortAttemptSeconds = 30.0
)

// historyPlayKeySQL is the history row a statement whose $1 is the session id
// writes: the play the session was merged into, or the session's own row.
const historyPlayKeySQL = `COALESCE((SELECT m.play_session_id FROM admin_playback_history_merges m WHERE m.session_id = $1), $1)`

// queueHistoryMerge queues the statement that maps a session without a row of
// its own onto the play it continues, when there is one. It runs first in
// the batch's transaction, so the upsert after it writes the play's row. A
// session mapped once stays mapped; one that already has its own row is
// never moved.
func queueHistoryMerge(batch *pgx.Batch, entry AdminPlaybackHistoryEntry) {
	if entry.MediaItemID == "" {
		return
	}
	var startPosition any
	if entry.Watch.Measured {
		startPosition = playStartPosition(entry.Watch)
	}
	batch.Queue(`
		INSERT INTO admin_playback_history_merges (session_id, play_session_id)
		SELECT $1, p.session_id
		FROM admin_playback_history p
		WHERE p.user_id = $2 AND p.profile_id = $3 AND p.media_item_id = $4
		  AND p.session_id <> $1
		  AND p.started_at <= $5::timestamptz
		  AND p.ended_at >= $5::timestamptz - make_interval(secs => $7)
		  -- A finished play that starts again from the beginning is a rewatch.
		  AND NOT (p.completed AND $6::double precision IS NOT NULL AND $6::double precision < p.watched_seconds * 0.5)
		  -- A play the profile removed from History stays removed, and what it
		  -- watches afterwards is a new play.
		  AND NOT p.history_removed
		  AND NOT EXISTS (SELECT 1 FROM user_history_removed_files rf
		    WHERE rf.user_id = p.user_id AND rf.profile_id = p.profile_id
		      AND rf.media_file_id = p.media_file_id AND p.started_at <= rf.removed_before)
		  AND NOT EXISTS (SELECT 1 FROM user_history_hidden_items hi
		    WHERE hi.user_id = p.user_id AND hi.profile_id = p.profile_id
		      AND hi.media_item_id = p.media_item_id
		      AND p.started_at <= COALESCE(hi.removed_before, hi.hidden_before))
		  AND NOT EXISTS (SELECT 1 FROM admin_playback_history own WHERE own.session_id = $1)
		ORDER BY p.ended_at DESC, p.session_id DESC
		LIMIT 1
		ON CONFLICT (session_id) DO NOTHING`,
		entry.SessionID, entry.UserID, entry.ProfileID, entry.MediaItemID,
		entry.StartedAt, startPosition, playMergeWindow.Seconds(),
	)
}

// playStartPosition is where a session began watching, for the rewatch
// check. A resumed player can report 0:00 before it seeks to the resume
// point; a seek is never credited as played, so the point it watched from is
// at least its furthest played position minus the time it played. Without
// this a resume after a pause near the end looked like a rewatch from the
// beginning and became a row of its own.
func playStartPosition(w playback.WatchTime) float64 {
	return math.Max(w.StartPosition, w.FurthestPosition-w.PlayedSeconds)
}

// isShortPlaybackAttempt reports an unfinished attempt with less than
// shortAttemptSeconds of watch time, measured the way the dashboard measures
// it (adminPlaybackWatchTimeSQL): the measured play time, or else the end
// position capped at the session's wall-clock length. Entries without a
// title, and entries whose times do not parse, are never short.
func isShortPlaybackAttempt(entry AdminPlaybackHistoryEntry) bool {
	if entry.Completed || entry.MediaItemID == "" {
		return false
	}
	if entry.Watch.Measured {
		return entry.Watch.PlayedSeconds < shortAttemptSeconds
	}
	started, err := time.Parse(time.RFC3339Nano, entry.StartedAt)
	if err != nil {
		return false
	}
	ended, err := time.Parse(time.RFC3339Nano, entry.EndedAt)
	if err != nil {
		return false
	}
	watched := math.Min(math.Max(entry.WatchedSeconds, 0), math.Max(ended.Sub(started).Seconds(), 0))
	return watched < shortAttemptSeconds
}
