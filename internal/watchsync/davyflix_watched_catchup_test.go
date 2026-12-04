package watchsync

import (
	"context"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/userdb"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

type identityBackfillStub struct {
	identities map[string]userstore.WatchIdentity
	backfilled [][]string
}

func (b *identityBackfillStub) BackfillWatchedHistory(_ context.Context, _ int, _ string, ids []string) (int, error) {
	b.backfilled = append(b.backfilled, ids)
	return 0, nil
}

func (b *identityBackfillStub) ResolveHistoryIdentities(_ context.Context, ids []string) map[string]userstore.WatchIdentity {
	out := map[string]userstore.WatchIdentity{}
	for _, id := range ids {
		if identity, ok := b.identities[id]; ok {
			out[id] = identity
		}
	}
	return out
}

// A completion sends the item's plays to the provider right away. A play whose
// stored identity has no provider IDs takes the catalog's current ones instead
// of never syncing, and a play imported from the provider itself stays home.
func TestDavyFlixCompletionExportsPlaysWithoutStoredIdentity(t *testing.T) {
	db := openUserDB(t)
	store := userdb.NewSQLiteUserStore(db)
	ctx := context.Background()
	if err := store.CreateProfile(ctx, userstore.Profile{ID: "profile-1", Name: "Viewer"}); err != nil {
		t.Fatal(err)
	}
	watchedAt := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	for _, entry := range []userstore.WatchHistoryEntry{
		{ID: "history-keyless", Source: userstore.WatchHistorySourcePlayback, WatchedAt: watchedAt.Format(time.RFC3339)},
		{ID: "history-imported", Source: userstore.WatchHistorySourceTrakt, WatchedAt: watchedAt.Add(-time.Hour).Format(time.RFC3339)},
	} {
		entry.ProfileID, entry.MediaItemID, entry.Completed = "profile-1", testMovieMediaID, true
		if err := store.AddHistory(ctx, entry); err != nil {
			t.Fatal(err)
		}
	}

	repo := newServiceFakeRepo()
	var exported []LocalPlay
	registry := NewRegistry()
	if err := registry.Register(watchedExporterStub{exported: &exported}); err != nil {
		t.Fatal(err)
	}
	backfill := &identityBackfillStub{identities: map[string]userstore.WatchIdentity{
		testMovieMediaID: {StableType: "movie", ProviderIDs: map[string]string{"tmdb": "603"}},
	}}
	service := NewService(repo, registry).
		WithUserStoreProvider(staticStoreProvider{store: store}).
		WithWatchedHistoryBackfill(backfill)
	conn := Connection{ID: "conn-1", Provider: "trakt", UserID: 7, ProfileID: "profile-1", ProviderAccountID: testProviderAccountID, ExportWatchedEnabled: true}
	repo.connections[connectionKey(conn.Provider, conn.UserID, conn.ProfileID)] = conn

	if err := service.exportCompletedItems(ctx, conn.UserID, conn.ProfileID, []string{testMovieMediaID}); err != nil {
		t.Fatal(err)
	}
	if len(backfill.backfilled) != 1 || len(backfill.backfilled[0]) != 1 {
		t.Fatalf("backfill calls = %v, want one for the completed item", backfill.backfilled)
	}
	if len(exported) != 1 || exported[0].HistoryID != "history-keyless" || exported[0].ProviderItemKey != "tmdb:603" {
		t.Fatalf("exported %+v, want only history-keyless keyed tmdb:603", exported)
	}
}

// A play that failed five times is retried a day after its last attempt
// instead of dropped, and a play the provider rejected or kept failing on is
// queued again from zero attempts once its item resolves to another key.
func TestDavyFlixHistoryExportRetryQueueDB(t *testing.T) {
	ctx := t.Context()
	repo, conn, _ := newSyncStateTestConnection(t)
	watchedAt := time.Date(2026, 11, 1, 20, 0, 0, 0, time.UTC)
	exports := []HistoryExport{
		{ConnectionID: conn.ID, HistoryID: "exhausted-old", MediaItemID: "m1", WatchedAt: watchedAt, ProviderItemKey: "tmdb:1", Status: historyExportStatusPending},
		{ConnectionID: conn.ID, HistoryID: "exhausted-recent", MediaItemID: "m2", WatchedAt: watchedAt.Add(time.Minute), ProviderItemKey: "tmdb:2", Status: historyExportStatusPending},
		{ConnectionID: conn.ID, HistoryID: "rejected", MediaItemID: "m3", WatchedAt: watchedAt.Add(2 * time.Minute), ProviderItemKey: "show:tvdb:9:s1:e1", Status: historyExportStatusPending},
	}
	if err := repo.UpsertHistoryExports(ctx, exports); err != nil {
		t.Fatal(err)
	}
	if _, err := repo.pool.Exec(ctx, `
		UPDATE watch_provider_history_exports SET
			status = CASE WHEN history_id = 'rejected' THEN 'not_found' ELSE 'failed' END,
			attempt_count = 5,
			last_attempt_at = CASE WHEN history_id = 'exhausted-old' THEN now() - interval '25 hours' ELSE now() END
		WHERE connection_id = $1::uuid`, conn.ID); err != nil {
		t.Fatal(err)
	}
	pendingIDs := func() []string {
		t.Helper()
		rows, err := repo.ListPendingHistoryExports(ctx, conn.ID, HistoryExportCursor{}, 100)
		if err != nil {
			t.Fatal(err)
		}
		ids := make([]string, 0, len(rows))
		for _, row := range rows {
			ids = append(ids, row.HistoryID)
		}
		return ids
	}
	if got := pendingIDs(); len(got) != 1 || got[0] != "exhausted-old" {
		t.Fatalf("pending = %v, want only the play last tried over a day ago", got)
	}
	byIDs, err := repo.ListPendingHistoryExportsByHistoryIDs(ctx, conn.ID, []string{"exhausted-old", "exhausted-recent"}, 10)
	if err != nil || len(byIDs) != 1 || byIDs[0].HistoryID != "exhausted-old" {
		t.Fatalf("pending by ids = %+v, %v; want exhausted-old", byIDs, err)
	}

	// The same key keeps the rejection; a better key queues it again.
	if err := repo.UpsertHistoryExports(ctx, exports[2:]); err != nil {
		t.Fatal(err)
	}
	if got := pendingIDs(); len(got) != 1 {
		t.Fatalf("pending after same-key upsert = %v, want the rejection kept", got)
	}
	rekeyed := exports[2]
	rekeyed.ProviderItemKey = "tvdb:4242"
	if err := repo.UpsertHistoryExports(ctx, []HistoryExport{rekeyed}); err != nil {
		t.Fatal(err)
	}
	var status string
	var attempts int
	if err := repo.pool.QueryRow(ctx, `SELECT status, attempt_count FROM watch_provider_history_exports
		WHERE connection_id = $1::uuid AND history_id = 'rejected'`, conn.ID).Scan(&status, &attempts); err != nil {
		t.Fatal(err)
	}
	if status != historyExportStatusPending || attempts != 0 {
		t.Fatalf("rekeyed rejection = %s/%d, want pending/0", status, attempts)
	}
}
