package catalog

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/models"
)

// The upstream tests in this package check the cleanup DavyFlix replaces, so
// they run with the keep off; TestDavyFlixDepartedVirtualTitlesKeepTheirStreamsDB
// turns it on.
func init() { davyflixKeepDepartedVirtual = false }

func withDavyFlixKeep(t *testing.T) {
	t.Helper()
	davyflixKeepDepartedVirtual = true
	t.Cleanup(func() { davyflixKeepDepartedVirtual = false })
}

// newDavyFlixKeepTestPool connects to the test database without the global
// wipe of newVirtualMediaTestPool, so the dbpins runner can run it: it removes
// only the rows this test seeds, before and after each subtest.
func newDavyFlixKeepTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	pool, err := pgxpool.New(context.Background(), dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	cleanup := func() {
		ctx := context.Background()
		contentIDs := []string{"movie-tmdb-9206", "movie-tmdb-keep-source", "movie-tmdb-keep-request"}
		folderIDs := []int{9076, 9066, 9067}
		for _, statement := range []string{
			`DELETE FROM virtual_media_file_source_claims WHERE content_id = ANY($1)`,
			`DELETE FROM virtual_media_source_claims WHERE content_id = ANY($1)`,
			`DELETE FROM library_collection_items WHERE media_item_id = ANY($1)`,
			`DELETE FROM media_files WHERE content_id = ANY($1)`,
			`DELETE FROM media_item_libraries WHERE content_id = ANY($1)`,
			`DELETE FROM media_items WHERE content_id = ANY($1)`,
		} {
			_, _ = pool.Exec(ctx, statement, contentIDs)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM library_collections WHERE id = 'keep-a'`)
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id = ANY($1)`, folderIDs)
	}
	cleanup()
	t.Cleanup(func() {
		cleanup()
		pool.Close()
	})
	return pool
}

// TestDavyFlixDepartedVirtualTitlesKeepTheirStreamsDB pins the DavyFlix rule
// that a title leaving its catalog list or catalog source keeps its streams,
// while a withdrawn request still removes them.
func TestDavyFlixDepartedVirtualTitlesKeepTheirStreamsDB(t *testing.T) {
	withDavyFlixKeep(t)
	ctx := context.Background()

	t.Run("collection drops the title", func(t *testing.T) {
		pool := newDavyFlixKeepTestPool(t)
		if _, err := pool.Exec(ctx, `
			INSERT INTO media_folders(id,name,type,enabled) VALUES (9076,'Keep A','movies',true);
			INSERT INTO library_collections(id,library_id,slug,title,collection_type) VALUES
				('keep-a',9076,'keep-a','Keep A','manual');
			INSERT INTO library_collection_libraries(collection_id,library_id) VALUES ('keep-a',9076)`); err != nil {
			t.Fatalf("seed collection: %v", err)
		}
		repo := NewItemRepository(pool)
		item := &models.MediaItem{
			ContentID: "movie-tmdb-9206", Type: "movie", Title: "Kept",
			SortTitle: "Kept", TmdbID: "9206", ImdbID: "tt9206", Status: "matched",
		}
		variant := []VirtualPlaybackVariant{{VirtualURI: "virtual://movie/tt9206", OwnerInstallationID: 11}}
		if _, err := repo.MaterializeVirtualPlaybackItemWithVariants(ctx, item, []int{9076}, variant); err != nil {
			t.Fatalf("materialize: %v", err)
		}
		collections := NewLibraryCollectionRepository(pool)
		if err := collections.ReplaceItems(ctx, "keep-a", []LibraryCollectionItemInput{{MediaItemID: item.ContentID}}); err != nil {
			t.Fatalf("add to collection: %v", err)
		}
		if err := collections.ReplaceItems(ctx, "keep-a", nil); err != nil {
			t.Fatalf("drop from collection: %v", err)
		}
		if got := countRetentionRows(t, pool, `SELECT count(*) FROM media_files WHERE content_id=$1`, item.ContentID); got != 1 {
			t.Fatalf("files=%d after the list dropped the title, want 1", got)
		}
		if got := countRetentionRows(t, pool, `SELECT count(*) FROM virtual_media_file_source_claims WHERE content_id=$1 AND source_key=$2`, item.ContentID, DavyFlixKeptVirtualSourceKey); got != 1 {
			t.Fatalf("kept claims=%d, want 1", got)
		}
		if got := countRetentionRows(t, pool, `SELECT count(*) FROM media_item_libraries WHERE content_id=$1 AND media_folder_id=9076`, item.ContentID); got != 1 {
			t.Fatalf("library links=%d, want 1", got)
		}
		// A later sync of the same list leaves the kept title alone.
		if err := collections.ReplaceItems(ctx, "keep-a", nil); err != nil {
			t.Fatalf("resync: %v", err)
		}
		if got := countRetentionRows(t, pool, `SELECT count(*) FROM media_files WHERE content_id=$1`, item.ContentID); got != 1 {
			t.Fatalf("files=%d after a resync, want 1", got)
		}
	})

	t.Run("catalog source drops the title", func(t *testing.T) {
		pool := newDavyFlixKeepTestPool(t)
		seedRetentionFolder(t, pool, 9066, "KeepSource")
		const contentID = "movie-tmdb-keep-source"
		fileID, _ := seedRetentionVirtualItem(t, pool, contentID, "9107", "provider-keep", 9066, 11, true)
		result, err := NewVirtualMediaRegistrar(pool).ReconcileVirtualMedia(ctx, 11, "provider-keep", []string{"movie-tmdb-other"}, []int{9066})
		if err != nil {
			t.Fatalf("reconcile: %v", err)
		}
		if result.FilesRemoved != 0 || result.ItemsRemoved != 0 {
			t.Fatalf("reconcile removed files=%d items=%d, want 0/0", result.FilesRemoved, result.ItemsRemoved)
		}
		if got := countRetentionRows(t, pool, `SELECT count(*) FROM media_files WHERE id=$1`, fileID); got != 1 {
			t.Fatalf("file rows=%d, want 1", got)
		}
	})

	t.Run("withdrawn request still cleans up", func(t *testing.T) {
		pool := newDavyFlixKeepTestPool(t)
		seedRetentionFolder(t, pool, 9067, "KeepRequest")
		const contentID = "movie-tmdb-keep-request"
		const source = "request:movie:req-keep-1"
		_, _ = seedRetentionVirtualItem(t, pool, contentID, "9108", source, 9067, 11, true)
		result, err := NewVirtualMediaRegistrar(pool).ReconcileVirtualMedia(ctx, 11, source, nil, []int{9067})
		if err != nil {
			t.Fatalf("reconcile request: %v", err)
		}
		if result.ItemsRemoved != 1 {
			t.Fatalf("items_removed=%d, want 1", result.ItemsRemoved)
		}
	})
}
