package watchstate

import (
	"context"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/userstore"
)

type recordingCompletionObserver struct{ ids []string }

func (o *recordingCompletionObserver) HandleWatchedCompleted(_ context.Context, _ int, _ string, ids []string) {
	o.ids = append(o.ids, ids...)
}

// An episode that progress marked watched has no play in history, so watch
// providers never received it and a mark watched was a no-op. The backfill
// gives it one play with its provider identity, once; a mark watched on it
// still reaches the completion observers.
func TestDavyFlixBackfillWatchedHistoryForLatchedItems(t *testing.T) {
	store, db := newTestUserStore(t)
	t.Cleanup(func() { _ = db.Close() })
	createWatchstateProfile(t, store)
	ctx := context.Background()

	resolver := NewStableIdentityResolver(nil, identityEpisodes{
		"ep-1": {ContentID: "ep-1", SeriesID: "series-1", SeasonNumber: 1, EpisodeNumber: 1, TvdbID: "1001"},
		"ep-2": {ContentID: "ep-2", SeriesID: "series-1", SeasonNumber: 1, EpisodeNumber: 2, TvdbID: "1002"},
	}, identityProviderIDs{})
	observer := &recordingCompletionObserver{}
	service := NewService(testStoreProvider{store: store}).WithStableIdentityResolver(resolver).WithCompletionObserver(observer)

	// ep-1: completed by a progress sample only. ep-2: watched with a play.
	if err := store.SetProgress(ctx, "profile-1", "ep-1", 1700, 1800, userstore.ProgressThresholds{}); err != nil {
		t.Fatal(err)
	}
	if _, err := service.RecordManualMarkWatchedWithResult(ctx, 1, "profile-1", []LeafWatchTarget{{MediaItemID: "ep-2", DurationSeconds: 1800}}, time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	observer.ids = nil

	// A mark on the already-watched ep-1 adds nothing but is still reported.
	result, err := service.RecordManualMarkWatchedWithResult(ctx, 1, "profile-1", []LeafWatchTarget{{MediaItemID: "ep-1", DurationSeconds: 1800}}, time.Now().UTC())
	if err != nil || len(result.Entries) != 0 {
		t.Fatalf("mark on latched item = %+v, %v; want no new play", result, err)
	}
	if len(observer.ids) != 1 || observer.ids[0] != "ep-1" {
		t.Fatalf("observer got %v, want [ep-1]", observer.ids)
	}

	added, err := service.BackfillWatchedHistory(ctx, 1, "profile-1", nil)
	if err != nil || added != 1 {
		t.Fatalf("BackfillWatchedHistory = %d, %v; want 1", added, err)
	}
	if again, err := service.BackfillWatchedHistory(ctx, 1, "profile-1", []string{"ep-1", "ep-2"}); err != nil || again != 0 {
		t.Fatalf("second backfill = %d, %v; want 0", again, err)
	}
	rows, err := store.ListCompletedHistory(ctx, userstore.CompletedHistoryQuery{ProfileID: "profile-1", MediaItemIDs: []string{"ep-1"}})
	if err != nil || len(rows) != 1 {
		t.Fatalf("ep-1 history = %+v, %v; want one play", rows, err)
	}
	identity := rows[0].Identity
	if identity.StableType != stableTypeEpisode || identity.ProviderIDs["tvdb"] != "1001" || identity.Episode == nil || *identity.Episode != 1 {
		t.Fatalf("backfilled identity = %+v, want episode tvdb 1001 S01E01", identity)
	}
}
