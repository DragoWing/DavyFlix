package scanner

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

// SetDavyFlixCurrentListingOnly makes ReplaceVirtualCandidates delete every
// stored candidate that a successful (non-empty) provider listing no longer
// offers, also when it was played before, delivered bytes, or is inside the
// candidate store window. DavyFlix filters releases in AIOStreams (size,
// resolution); a REMUX played once before the filter otherwise stayed in the
// version list and stayed the default for 30 days or forever.
//
// Only a row that a session is playing right now is kept: one that
// playback_sessions_sync reported in the last davyflixLiveSessionWindow. An
// unexpired playback attempt alone does not count, because attempts live for
// 24 hours (playback.MaxTokenTTL): one failed try last night kept the REMUX in
// the list all day. Deleting such a row cascades into that stale attempt, which
// nothing plays any more. An empty listing still changes nothing
// (ReplaceVirtualCandidates returns early).
func (r *FileRepository) SetDavyFlixCurrentListingOnly(enabled bool) *FileRepository {
	if r == nil {
		return nil
	}
	r.davyflixCurrentListingOnly = enabled
	return r
}

// davyflixLiveSessionWindow is how recently a session must have synced to count
// as playing. The reconciler syncs local sessions every 3 s, paused ones too.
const davyflixLiveSessionWindow = 10 * time.Minute

func davyflixSweepAbsentVirtualCandidates(ctx context.Context, tx pgx.Tx, stale []int) error {
	if len(stale) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM media_files
		WHERE id = ANY($1::bigint[])
		  AND NOT EXISTS (
			SELECT 1 FROM playback_sessions_sync s
			WHERE media_files.id IN (s.media_file_id, s.requested_media_file_id)
			  AND COALESCE(s.last_sync_at, s.updated_at) > NOW() - make_interval(secs => $2)
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM playback_v3_attempts a
			JOIN playback_sessions_sync s ON s.session_id = a.session_id::text
			WHERE a.expires_at > NOW()
			  AND a.effective_media_file_id = media_files.id
			  AND COALESCE(s.last_sync_at, s.updated_at) > NOW() - make_interval(secs => $2)
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM abs_playback_sessions s
			WHERE s.media_file_id = media_files.id
			  AND s.closed_at IS NULL
		  )`, stale, davyflixLiveSessionWindow.Seconds()); err != nil {
		return fmt.Errorf("delete absent virtual candidates: %w", err)
	}
	return nil
}
