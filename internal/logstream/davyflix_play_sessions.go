package logstream

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// DavyFlixPlaySessions lists the playback sessions behind one row of the
// playback history. The history merges a restarted play into its first
// session's row, and the logs keep each session's own id, so a filter on the
// row's id alone would hide everything after the first restart. The result
// starts with sessionID; when the merges cannot be read it holds only that.
func DavyFlixPlaySessions(ctx context.Context, db interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
}, sessionID string) []string {
	if sessionID == "" {
		return nil
	}
	rows, err := db.Query(ctx, `SELECT session_id FROM admin_playback_history_merges WHERE play_session_id = $1`, sessionID)
	if err != nil {
		return []string{sessionID}
	}
	merged, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return []string{sessionID}
	}
	return append([]string{sessionID}, merged...)
}
