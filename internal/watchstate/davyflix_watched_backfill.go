package watchstate

import (
	"context"
	"fmt"
	"time"

	"github.com/Silo-Server/silo-server/internal/userstore"
)

// DavyFlix fork: watched items that never reach watch providers.
//
// Watch providers (Simkl and the other watch-sync plugins) receive completed
// plays from watch history. An item can count as watched without one: a
// playback progress sample past the watched threshold sets the completed
// latch without a history row, and a mark watched on such an item is a no-op
// because the item is already completed. Those items showed as Watched in
// DavyFlix but never synced. BackfillWatchedHistory gives them the completed
// history row the export needs. See "Watch-provider export catch-up" in
// docs/architecture/fork-divergence.md.

const backfillProgressPage = 500

// CompletionObservers fans one completion out to several observers, so the
// watchlist maintainer and the watch-provider export both hear it.
type CompletionObservers []CompletionObserver

func (o CompletionObservers) HandleWatchedCompleted(ctx context.Context, userID int, profileID string, mediaItemIDs []string) {
	for _, observer := range o {
		if observer != nil {
			observer.HandleWatchedCompleted(ctx, userID, profileID, mediaItemIDs)
		}
	}
}

// ResolveHistoryIdentities resolves the current catalog identity of each
// item, for history rows whose stored identity carries no provider IDs.
func (s *Service) ResolveHistoryIdentities(ctx context.Context, mediaItemIDs []string) map[string]userstore.WatchIdentity {
	return s.resolveStableIdentities(ctx, mediaItemIDs)
}

// BackfillWatchedHistory records a completed history row for every movie or
// episode the profile counts as watched (completed progress) that has no
// visible completed play. With mediaItemIDs it checks only those items;
// without, every completed item of the profile. The row is dated at the
// progress update that completed the item and reports how many it added.
func (s *Service) BackfillWatchedHistory(ctx context.Context, userID int, profileID string, mediaItemIDs []string) (int, error) {
	if s == nil || userID == 0 || profileID == "" {
		return 0, nil
	}
	store, err := s.storeForUser(ctx, userID)
	if err != nil {
		return 0, err
	}
	if len(mediaItemIDs) > 0 {
		progress, err := store.ListProgressByMediaItems(ctx, profileID, mediaItemIDs)
		if err != nil {
			return 0, fmt.Errorf("listing progress for watched backfill: %w", err)
		}
		rows := make([]userstore.WatchProgress, 0, len(progress))
		for _, id := range mediaItemIDs {
			if row, ok := progress[id]; ok {
				rows = append(rows, row)
			}
		}
		return s.backfillCompletedRows(ctx, store, profileID, rows)
	}
	added := 0
	var after *userstore.ProgressKey
	for {
		if err := ctx.Err(); err != nil {
			return added, err
		}
		page, err := store.ListProgressPage(ctx, profileID, "completed", after, backfillProgressPage)
		if err != nil {
			return added, fmt.Errorf("listing completed progress for watched backfill: %w", err)
		}
		n, err := s.backfillCompletedRows(ctx, store, profileID, page)
		added += n
		if err != nil {
			return added, err
		}
		if len(page) < backfillProgressPage {
			return added, nil
		}
		last := page[len(page)-1]
		after = &userstore.ProgressKey{UpdatedAt: last.UpdatedAt, MediaItemID: last.MediaItemID}
	}
}

func (s *Service) backfillCompletedRows(ctx context.Context, store userstore.UserStore, profileID string, rows []userstore.WatchProgress) (int, error) {
	candidates := make([]string, 0, len(rows))
	byID := make(map[string]userstore.WatchProgress, len(rows))
	for _, row := range rows {
		if !row.Completed || row.MediaItemID == "" {
			continue
		}
		candidates = append(candidates, row.MediaItemID)
		byID[row.MediaItemID] = row
	}
	if len(candidates) == 0 {
		return 0, nil
	}
	withHistory, err := store.ListCompletedHistoryItems(ctx, userstore.CompletedHistoryItemQuery{
		ProfileID:    profileID,
		MediaItemIDs: candidates,
	})
	if err != nil {
		return 0, fmt.Errorf("listing completed history for watched backfill: %w", err)
	}
	played := make(map[string]bool, len(withHistory))
	for _, item := range withHistory {
		played[item.MediaItemID] = true
	}
	missing := make([]string, 0, len(candidates))
	for _, id := range candidates {
		if !played[id] {
			missing = append(missing, id)
		}
	}
	if len(missing) == 0 {
		return 0, nil
	}
	identities := s.resolveStableIdentities(ctx, missing)
	added := 0
	for _, id := range missing {
		identity := identities[id]
		// Only a movie or an episode is a play a provider can take; anything
		// else (a removed item, a series row) is left alone.
		if identity.StableType != stableTypeMovie && identity.StableType != stableTypeEpisode {
			continue
		}
		row := byID[id]
		watchedAt := row.UpdatedAtTime
		if watchedAt.IsZero() {
			if parsed, err := time.Parse(time.RFC3339, row.UpdatedAt); err == nil {
				watchedAt = parsed
			}
		}
		if watchedAt.IsZero() {
			watchedAt = time.Now().UTC()
		}
		created, err := store.AddHistoryIfMissing(ctx, userstore.WatchHistoryEntry{
			ProfileID:       profileID,
			MediaItemID:     id,
			WatchedAt:       watchedAt.UTC().Format(time.RFC3339Nano),
			DurationSeconds: row.DurationSeconds,
			Completed:       true,
			Source:          userstore.WatchHistorySourceManual,
			Identity:        identity,
		})
		if err != nil {
			return added, err
		}
		if created {
			added++
		}
	}
	return added, nil
}

// notifyAlreadyCompleted reports the requested targets that a mark watched
// skipped because the profile already completed them.
func (s *Service) notifyAlreadyCompleted(ctx context.Context, userID int, profileID string, requested, remaining []LeafWatchTarget) {
	if len(requested) == len(remaining) {
		return
	}
	kept := make(map[string]bool, len(remaining))
	for _, target := range remaining {
		kept[target.MediaItemID] = true
	}
	skipped := make([]string, 0, len(requested)-len(remaining))
	for _, target := range requested {
		if !kept[target.MediaItemID] {
			skipped = append(skipped, target.MediaItemID)
		}
	}
	s.notifyWatchedCompleted(ctx, userID, profileID, skipped)
}
