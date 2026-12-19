package scanner

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// SetDavyFlixCurrentListingOnly makes ReplaceVirtualCandidates delete every
// stored candidate that a successful (non-empty) provider listing no longer
// offers, also when it was played before, delivered bytes, or is inside the
// candidate store window. DavyFlix filters releases in AIOStreams (size,
// resolution); a REMUX played once before the filter otherwise stayed in the
// version list and stayed the default for 30 days or forever.
//
// Only a row a live playback attempt or an open ABS session points at is kept,
// because deleting it would cascade into live session state. An empty listing
// still changes nothing (ReplaceVirtualCandidates returns early).
func (r *FileRepository) SetDavyFlixCurrentListingOnly(enabled bool) *FileRepository {
	if r == nil {
		return nil
	}
	r.davyflixCurrentListingOnly = enabled
	return r
}

func davyflixSweepAbsentVirtualCandidates(ctx context.Context, tx pgx.Tx, stale []int) error {
	if len(stale) == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		DELETE FROM media_files
		WHERE id = ANY($1::bigint[])
		  AND NOT EXISTS (
			SELECT 1 FROM playback_v3_attempts a
			WHERE a.expires_at > NOW()
			  AND a.effective_media_file_id = media_files.id
		  )
		  AND NOT EXISTS (
			SELECT 1 FROM abs_playback_sessions s
			WHERE s.media_file_id = media_files.id
			  AND s.closed_at IS NULL
		  )`, stale); err != nil {
		return fmt.Errorf("delete absent virtual candidates: %w", err)
	}
	return nil
}
