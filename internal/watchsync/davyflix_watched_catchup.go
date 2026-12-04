package watchsync

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/userstore"
)

// DavyFlix fork: every watched item reaches the watch providers.
//
// Upstream sends a play to a provider from three places: a mark watched in
// the native API, a playback scrobble, and the hourly history export. Plays
// still went missing (an episode showed Watched in DavyFlix but never reached
// Simkl or another tracker):
//
//   - an item completed by a progress sample has no completed history row, so
//     no export ever saw it, and a later mark watched was a no-op;
//   - a history row whose stored identity has no provider IDs never got a
//     provider item key, so the export skipped it for good;
//   - a play only went out live for a mark in the native API; a completion
//     from playback or a Jellyfin client waited for the hourly export.
//
// This file closes those gaps for every provider. The export queue itself
// (watch_provider_history_exports) retries failures, see the repository and
// "Watch-provider export catch-up" in docs/architecture/fork-divergence.md.

// watchedHistoryBackfiller is the watch-state side of the catch-up:
// *watchstate.Service implements it.
type watchedHistoryBackfiller interface {
	BackfillWatchedHistory(ctx context.Context, userID int, profileID string, mediaItemIDs []string) (int, error)
	ResolveHistoryIdentities(ctx context.Context, mediaItemIDs []string) map[string]userstore.WatchIdentity
}

// completionExportTimeout bounds the live export after a completion.
const completionExportTimeout = 2 * time.Minute

// davyflixState is the fork's extra service state (Service.davyflixState).
type davyflixState struct {
	backfill     watchedHistoryBackfiller
	exportLocks  sync.Map
	lastBackfill sync.Map
}

func (s *Service) davyflix() *davyflixState {
	return &s.davyflixState
}

// WithWatchedHistoryBackfill lets the service backfill history for watched
// items that have none and resolve identities that history rows lack.
func (s *Service) WithWatchedHistoryBackfill(backfill watchedHistoryBackfiller) *Service {
	if s != nil {
		s.davyflix().backfill = backfill
	}
	return s
}

// HandleWatchedCompleted makes the service a watchstate.CompletionObserver:
// any completion (playback, a mark watched, a Jellyfin client, also on an
// item that was already watched) sends its plays to the connected providers
// right away instead of waiting for the hourly export.
func (s *Service) HandleWatchedCompleted(ctx context.Context, userID int, profileID string, mediaItemIDs []string) {
	if s == nil || userID == 0 || profileID == "" || len(mediaItemIDs) == 0 {
		return
	}
	ids := append([]string(nil), mediaItemIDs...)
	// Detached from the caller, which answers before the export finishes.
	detached := context.WithoutCancel(ctx)
	go func() {
		ctx, cancel := context.WithTimeout(detached, completionExportTimeout)
		defer cancel()
		if err := s.exportCompletedItems(ctx, userID, profileID, ids); err != nil {
			slog.WarnContext(ctx, "failed to export completed watch to providers; the hourly sync retries it",
				"component", "watchsync", "user_id", userID, "profile_id", profileID, "error", err)
		}
	}()
}

func (s *Service) exportCompletedItems(ctx context.Context, userID int, profileID string, mediaItemIDs []string) error {
	if s.storeProvider == nil {
		return nil
	}
	conns, err := s.repo.ListLocalWatchEventConnections(ctx, userID, profileID, LocalWatchEventMarkedWatched)
	if err != nil || len(conns) == 0 {
		return err
	}
	if backfill := s.davyflix().backfill; backfill != nil {
		if _, err := backfill.BackfillWatchedHistory(ctx, userID, profileID, mediaItemIDs); err != nil {
			return err
		}
	}
	store, err := s.storeProvider.ForUser(ctx, userID)
	if err != nil {
		return err
	}
	rows, err := listAllCompletedHistory(ctx, store, userstore.CompletedHistoryQuery{
		ProfileID:    profileID,
		MediaItemIDs: mediaItemIDs,
	})
	if err != nil {
		return err
	}
	plays := s.localPlaysResolvingIdentity(ctx, rows)
	if len(plays) == 0 {
		return nil
	}
	return s.processLocalWatchEvent(ctx, LocalWatchEvent{
		Kind:       LocalWatchEventMarkedWatched,
		UserID:     userID,
		ProfileID:  profileID,
		Plays:      plays,
		completion: true,
	})
}

// localPlaysResolvingIdentity converts history rows to plays. A row whose
// stored identity yields no provider item key (it was written before the
// item had provider IDs) takes the item's current catalog identity instead.
func (s *Service) localPlaysResolvingIdentity(ctx context.Context, rows []userstore.WatchHistoryEntry) []LocalPlay {
	plays := make([]LocalPlay, 0, len(rows))
	var unresolved []userstore.WatchHistoryEntry
	for _, row := range rows {
		if play, ok := localPlayFromHistory(row); ok {
			plays = append(plays, play)
			continue
		}
		if row.ID != "" && row.MediaItemID != "" {
			unresolved = append(unresolved, row)
		}
	}
	backfill := s.davyflix().backfill
	if len(unresolved) == 0 || backfill == nil {
		return plays
	}
	ids := make([]string, 0, len(unresolved))
	for _, row := range unresolved {
		ids = append(ids, row.MediaItemID)
	}
	identities := backfill.ResolveHistoryIdentities(ctx, ids)
	for _, row := range unresolved {
		identity, ok := identities[row.MediaItemID]
		if !ok {
			continue
		}
		row.Identity = identity
		if play, ok := localPlayFromHistory(row); ok {
			plays = append(plays, play)
		}
	}
	return plays
}

// davyflixPlaysForConnection drops the plays a connection must not receive
// from a live event: a play imported from that same provider, as the hourly
// export does, and, for a completion, a playback play on a connection that
// scrobbles, which the scrobble stop already delivers (its export row stays
// pending until the scrobble confirms, so the hourly export still retries a
// lost one).
func davyflixPlaysForConnection(conn Connection, provider Provider, exporter WatchedExporter, event LocalWatchEvent, plays []LocalPlay) []LocalPlay {
	ownSource := historySourceForProvider(exporter)
	scrobbles := event.completion && conn.ScrobbleEnabled && provider.Capabilities().ScrobblePlayback
	kept := plays[:0:0]
	for _, play := range plays {
		if play.Source == ownSource {
			continue
		}
		if scrobbles && play.Source == userstore.WatchHistorySourcePlayback {
			continue
		}
		kept = append(kept, play)
	}
	return kept
}

// lockLocalExport serializes live exports per connection, so a mark watched
// and its completion event do not send the same play twice.
func (s *Service) lockLocalExport(connectionID string) func() {
	value, _ := s.davyflix().exportLocks.LoadOrStore(connectionID, &sync.Mutex{})
	mu := value.(*sync.Mutex) //nolint:errcheck,forcetypeassert // only *sync.Mutex is stored
	mu.Lock()
	return mu.Unlock
}

// backfillInterval is how often a connection's sync walks the profile's
// whole watched state for items without a history row.
const backfillInterval = 6 * time.Hour

// catchUpWatchedHistory runs before a sync's history export. It gives every
// item the profile counts as watched a history row, so the export that
// follows sends items that only ever had their watched latch set.
func (s *Service) catchUpWatchedHistory(ctx context.Context, conn Connection) {
	backfill := s.davyflix().backfill
	if backfill == nil || conn.UserID == 0 || conn.ProfileID == "" {
		return
	}
	key := conn.ProfileID
	now := s.now()
	if last, ok := s.davyflix().lastBackfill.Load(key); ok {
		if ran, ok := last.(time.Time); ok && now.Sub(ran) < backfillInterval {
			return
		}
	}
	added, err := backfill.BackfillWatchedHistory(ctx, conn.UserID, conn.ProfileID, nil)
	if err != nil {
		slog.WarnContext(ctx, "watched history catch-up failed", "component", "watchsync",
			"provider", conn.Provider, "profile_id", conn.ProfileID, "error", err)
		return
	}
	s.davyflix().lastBackfill.Store(key, now)
	if added > 0 {
		slog.InfoContext(ctx, "watched history catch-up added plays for watch providers", "component", "watchsync",
			"provider", conn.Provider, "profile_id", conn.ProfileID, "added", added)
	}
}
