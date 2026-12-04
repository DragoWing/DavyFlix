package notifications

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

// DavyFlix: new-episode notifications for virtual libraries
// (virtual://series, AIOStreams/Real-Debrid).
//
// Upstream records availability when a library scan finishes, from
// episode_libraries. A virtual series links every episode the catalog addon
// lists, aired or not, to the library as soon as the series is registered,
// while the playable virtual:// file only appears once the episode has aired
// (catalog.upsertVirtualEpisode). The upstream detector therefore recorded
// unaired episodes as available, and an episode airing later never became a
// release event. The 14-day window also judged episodes by
// episode_libraries.first_seen_at, the day the series was registered, so a
// newly aired episode of an older series was a silent "late match".
//
// For a library with a virtual root, availability therefore follows the
// playable file: an episode is available once it has a present media_files
// row in the library, and it is new when that library's earliest present
// file for it was created inside newReleaseWindow. Virtual episodes are
// registered by the virtual library monitor, not by a scan, so
// VirtualAvailabilityLoop records them after every monitor pass and at least
// hourly, instead of waiting for the nightly library scan.

// virtualLibraryAvailabilityInterval bounds how long a newly aired virtual
// episode waits for its release event when no monitor pass nudges the loop.
const virtualLibraryAvailabilityInterval = time.Hour

// virtualRootPathSQL is true for a media_folder_paths row p that names a
// virtual root (virtual://series, or virtual:/series after filepath.Clean);
// it matches rootcheck.IsVirtualRootPath.
const virtualRootPathSQL = `(lower(btrim(p.path)) = 'virtual' OR lower(btrim(p.path)) LIKE 'virtual:/%')`

// isVirtualLibrary reports whether the library has at least one virtual root.
func (r *ReleaseRepository) isVirtualLibrary(ctx context.Context, libraryID int) (bool, error) {
	var virtual bool
	err := r.pool.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM media_folder_paths p
			WHERE p.media_folder_id = $1 AND `+virtualRootPathSQL+`)`,
		libraryID).Scan(&virtual)
	if err != nil {
		return false, fmt.Errorf("check virtual library: %w", err)
	}
	return virtual, nil
}

// virtualEpisodeLibraryIDs lists the libraries with a virtual root that can
// hold episodes.
func (r *ReleaseRepository) virtualEpisodeLibraryIDs(ctx context.Context) ([]int, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT DISTINCT f.id
		FROM media_folders f
		JOIN media_folder_paths p ON p.media_folder_id = f.id
		WHERE `+virtualRootPathSQL+`
		  AND lower(btrim(f.type)) IN ('series', 'tv', 'show', 'tvshows', 'mixed')
		ORDER BY f.id`)
	if err != nil {
		return nil, fmt.Errorf("list virtual libraries: %w", err)
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int])
	if err != nil {
		return nil, fmt.Errorf("list virtual libraries: %w", err)
	}
	return ids, nil
}

// recordVirtualAvailabilityForLibrary is RecordAvailabilityForLibrary for a
// library with a virtual root: only episodes with a present file in the
// library are available, and the release window is measured from that file.
func (r *ReleaseRepository) recordVirtualAvailabilityForLibrary(ctx context.Context, libraryID int, emitEvents bool) (int, int, error) {
	tx, err := r.pool.Begin(ctx)
	if err != nil {
		return 0, 0, fmt.Errorf("begin virtual availability tx: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()

	rows, err := tx.Query(ctx, `
		INSERT INTO episode_availability
			(library_id, episode_id, series_id, season_number, episode_number, episode_key)
		SELECT DISTINCT mf.media_folder_id, e.content_id, e.series_id, e.season_number, e.episode_number,
		       `+availabilityKeyExpr+`
		FROM media_files mf
		JOIN episodes e ON e.content_id = mf.episode_id
		WHERE mf.media_folder_id = $1
		  AND mf.missing_since IS NULL
		  AND mf.episode_id IS NOT NULL
		  AND `+availabilityOrdinalGuard+`
		ON CONFLICT DO NOTHING`+availabilityReturning, libraryID)
	if err != nil {
		return 0, 0, fmt.Errorf("insert virtual episode availability: %w", err)
	}
	inserted := make([]newAvailability, 0, 16)
	for rows.Next() {
		var row newAvailability
		if err := rows.Scan(&row.EpisodeID, &row.SeriesID, &row.SeasonNumber, &row.EpisodeNumber, &row.EpisodeKey, &row.AvailableAt); err != nil {
			rows.Close()
			return 0, 0, fmt.Errorf("scan virtual availability: %w", err)
		}
		inserted = append(inserted, row)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return 0, 0, fmt.Errorf("read virtual availability: %w", err)
	}

	events, err := virtualReleaseEvents(ctx, tx, libraryID, emitEvents, inserted)
	if err != nil {
		return 0, 0, err
	}
	if err := tx.Commit(ctx); err != nil {
		return 0, 0, fmt.Errorf("commit virtual availability tx: %w", err)
	}
	return len(inserted), events, nil
}

// virtualReleaseEvents marks the releases among the inserted rows and, when
// emitEvents is set, creates their release events.
func virtualReleaseEvents(ctx context.Context, tx pgx.Tx, libraryID int, emitEvents bool, inserted []newAvailability) (int, error) {
	if len(inserted) == 0 {
		return 0, nil
	}
	releases, err := markVirtualReleasedAvailability(ctx, tx, libraryID, emitEvents, inserted)
	if err != nil || !emitEvents || len(releases) == 0 {
		return 0, err
	}
	return insertReleaseEvents(ctx, tx, libraryID, releases)
}

// markVirtualReleasedAvailability is markReleasedAvailability with the
// window measured from the episode's earliest present file in the library
// rather than from episode_libraries.first_seen_at.
func markVirtualReleasedAvailability(ctx context.Context, tx pgx.Tx, libraryID int, seeded bool, inserted []newAvailability) ([]newAvailability, error) {
	if !seeded {
		if err := tx.QueryRow(ctx,
			`SELECT EXISTS (SELECT 1 FROM notification_library_seed_state WHERE library_id = $1)`,
			libraryID,
		).Scan(&seeded); err != nil {
			return nil, fmt.Errorf("read library seed state: %w", err)
		}
	}
	if !seeded {
		return nil, nil
	}
	ids := make([]string, len(inserted))
	for i, row := range inserted {
		ids[i] = row.EpisodeID
	}
	addedEarlier, err := collectIDSet(ctx, tx, `
		SELECT episode_id FROM media_files
		WHERE media_folder_id = $1 AND episode_id = ANY($2)
		  AND missing_since IS NULL
		GROUP BY episode_id
		HAVING min(created_at) < now() - ($3 * interval '1 second')`,
		libraryID, ids, newReleaseWindow.Seconds())
	if err != nil {
		return nil, err
	}
	releases := make([]newAvailability, 0, len(inserted))
	releasedIDs := make([]string, 0, len(inserted))
	for _, row := range inserted {
		if _, ok := addedEarlier[row.EpisodeID]; !ok {
			releases = append(releases, row)
			releasedIDs = append(releasedIDs, row.EpisodeID)
		}
	}
	if len(releasedIDs) == 0 {
		return nil, nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE episode_availability SET released_at = available_at
		WHERE library_id = $1 AND episode_id = ANY($2)`,
		libraryID, releasedIDs); err != nil {
		return nil, fmt.Errorf("mark released virtual availability: %w", err)
	}
	return releases, nil
}

// RecordVirtualLibraries runs episode availability detection for every
// library with a virtual root, as a full library scan would: an unseeded
// library is recorded silently and then seeded, a seeded one emits release
// events for newly playable episodes and wakes fanout.
func (d *AvailabilityDetector) RecordVirtualLibraries(ctx context.Context) {
	if d == nil || d.releases == nil || d.releases.pool == nil {
		return
	}
	libraryIDs, err := d.releases.virtualEpisodeLibraryIDs(ctx)
	if err != nil {
		d.logger.WarnContext(ctx, "virtual availability: list libraries failed", "error", err)
		return
	}
	for _, libraryID := range libraryIDs {
		if ctx.Err() != nil {
			return
		}
		d.runKind(ctx, libraryID, true, nil, availabilityKindOps{
			kind:             EventKindEpisode,
			recordForLibrary: d.releases.RecordAvailabilityForLibrary,
			recordForPaths:   d.releases.RecordAvailabilityForPaths,
		})
	}
}

// VirtualAvailabilityLoop records virtual-library episode availability every
// hour and whenever Nudge is called (after a virtual library monitor pass).
type VirtualAvailabilityLoop struct {
	detector *AvailabilityDetector
	interval time.Duration
	nudge    chan struct{}
	logger   *slog.Logger
}

// NewVirtualAvailabilityLoop creates the loop; a nil detector makes Run a
// no-op.
func NewVirtualAvailabilityLoop(detector *AvailabilityDetector) *VirtualAvailabilityLoop {
	return &VirtualAvailabilityLoop{
		detector: detector,
		interval: virtualLibraryAvailabilityInterval,
		nudge:    make(chan struct{}, 1),
		logger:   slog.Default().With("component", "notifications.virtual_availability"),
	}
}

// Nudge asks for a pass soon. It never blocks.
func (l *VirtualAvailabilityLoop) Nudge() {
	if l == nil {
		return
	}
	select {
	case l.nudge <- struct{}{}:
	default:
	}
}

// Run records availability once at start, then on every tick or nudge, until
// ctx ends.
func (l *VirtualAvailabilityLoop) Run(ctx context.Context) {
	if l == nil || l.detector == nil {
		return
	}
	pass := func() {
		passCtx, cancel := context.WithTimeout(ctx, availabilityDetectTimeout)
		defer cancel()
		l.detector.RecordVirtualLibraries(passCtx)
	}
	pass()
	ticker := time.NewTicker(l.interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			pass()
		case <-l.nudge:
			pass()
		}
	}
}
