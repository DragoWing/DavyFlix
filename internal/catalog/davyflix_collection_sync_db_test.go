package catalog

import (
	"context"
	"errors"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// newDavyFlixCollectionSyncTestPool connects without the global wipe of
// newVirtualMediaTestPool, so the dbpins runner can run these tests: it removes
// only the rows they seed, before and after each test.
func newDavyFlixCollectionSyncTestPool(t *testing.T) *pgxpool.Pool {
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
		for _, statement := range []string{
			`DELETE FROM library_collections WHERE id IN ('davyflix-airing','davyflix-western')`,
			`DELETE FROM media_files WHERE media_folder_id IN (981,982)`,
			`DELETE FROM media_items WHERE content_id LIKE 'df-soap-%' OR content_id LIKE 'movie-tmdb-9820_'`,
			`DELETE FROM media_folders WHERE id IN (981,982)`,
		} {
			if _, err := pool.Exec(context.Background(), statement); err != nil {
				t.Errorf("clean up test rows: %v", err)
			}
		}
	}
	cleanup()
	t.Cleanup(func() {
		cleanup()
		pool.Close()
	})
	return pool
}

// TestDavyFlixSeriesCollectionSyncFitsLockTableDB syncs a list like "Airing
// Today": many long-running series at once. Every episode used to take one
// advisory lock per provider ID, all held until the sync committed, so such a
// list ran PostgreSQL out of lock space (SQLSTATE 53200) and failed every time.
func TestDavyFlixSeriesCollectionSyncFitsLockTableDB(t *testing.T) {
	pool := newDavyFlixCollectionSyncTestPool(t)
	ctx := context.Background()
	const seriesCount, episodesPerSeries = 40, 500
	if _, err := pool.Exec(ctx, `
		INSERT INTO media_folders(id,name,type,enabled) VALUES(981,'Airing','series',true);
		INSERT INTO library_collections(id,slug,title,collection_type,library_id,source_config) VALUES('davyflix-airing','davyflix-airing','Airing Today','tmdb',981,'{"mode":"tmdb_preset","preset":"airing_today","media_type":"tv","virtual_playback":true}');
		INSERT INTO library_collection_libraries(collection_id,library_id) VALUES('davyflix-airing',981)`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO media_items(content_id,type,title,sort_title,tmdb_id,imdb_id,tvdb_id,status)
		SELECT 'df-soap-'||n,'series','Soap '||n,'Soap '||n,(9810000+n)::text,'tt98'||lpad(n::text,5,'0'),(9820000+n)::text,'matched'
		FROM generate_series(1,$1::int) n`, seriesCount); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO media_item_libraries(content_id,media_folder_id) SELECT content_id,981 FROM media_items WHERE content_id LIKE 'df-soap-%'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO seasons(content_id,series_id,season_number,title) SELECT content_id||'-s1',content_id,1,'Season 1' FROM media_items WHERE content_id LIKE 'df-soap-%'`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO episodes(content_id,series_id,season_id,season_number,episode_number,title,air_date)
		SELECT content_id||'-e'||e,content_id,content_id||'-s1',1,e,'Episode '||e,CURRENT_DATE+30
		FROM media_items, generate_series(1,$1::int) e WHERE content_id LIKE 'df-soap-%'`, episodesPerSeries); err != nil {
		t.Fatal(err)
	}
	entries := make([]TMDBCollectionEntry, 0, seriesCount)
	for n := 1; n <= seriesCount; n++ {
		entries = append(entries, TMDBCollectionEntry{ID: 9810000 + n, MediaType: "tv", Title: fmt.Sprintf("Soap %d", n), ReleaseDate: "2000-01-01"})
	}
	service := NewLibraryCollectionService(NewLibraryCollectionRepository(pool), NewItemRepository(pool), NewLibraryItemRepository(pool), nil)
	service.TMDBCollections = &mockTMDBFailSyncFetcher{entries: entries}
	service.VirtualVariants = func(_ context.Context, uri, _ string) ([]VirtualPlaybackVariant, error) {
		return []VirtualPlaybackVariant{{OwnerInstallationID: 11, VirtualURI: uri}}, nil
	}
	started := time.Now()
	run, err := service.SyncCollectionWithOptions(ctx, "davyflix-airing", SyncCollectionOptions{SkipCollage: true})
	if err != nil {
		t.Fatalf("sync after %s: %v", time.Since(started), err)
	}
	if run.ItemsMatched != seriesCount {
		t.Fatalf("matched = %d, want %d", run.ItemsMatched, seriesCount)
	}
}

// TestDavyFlixUnconfirmedMovieDoesNotFailCollectionDB: one movie without a
// confirmed home release costs a collection that movie, not the whole sync,
// and a movie the collection already holds stays. A complete provider outage
// still fails the run.
func TestDavyFlixUnconfirmedMovieDoesNotFailCollectionDB(t *testing.T) {
	pool := newDavyFlixCollectionSyncTestPool(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `
		INSERT INTO media_folders(id,name,type,enabled) VALUES(982,'Westerns','movies',true);
		INSERT INTO library_collections(id,slug,title,collection_type,library_id,source_config) VALUES('davyflix-western','davyflix-western','Western','tmdb',982,'{"mode":"tmdb_preset","preset":"popular","virtual_playback":true}');
		INSERT INTO library_collection_libraries(collection_id,library_id) VALUES('davyflix-western',982);
		INSERT INTO media_items(content_id,type,title,sort_title,tmdb_id,status) VALUES('movie-tmdb-98203','movie','Requested','Requested','98203','matched');
		INSERT INTO media_item_libraries(content_id,media_folder_id) VALUES('movie-tmdb-98203',982)`); err != nil {
		t.Fatal(err)
	}
	fetcher := &mockTMDBFailSyncFetcher{entries: []TMDBCollectionEntry{
		{ID: 98201, MediaType: "movie", Title: "First", ReleaseDate: "2000-01-01"},
		{ID: 98202, MediaType: "movie", Title: "Second", ReleaseDate: "2000-01-01"},
	}}
	service := NewLibraryCollectionService(NewLibraryCollectionRepository(pool), NewItemRepository(pool), NewLibraryItemRepository(pool), nil)
	service.TMDBCollections = fetcher
	service.VirtualVariants = func(_ context.Context, uri, _ string) ([]VirtualPlaybackVariant, error) {
		return []VirtualPlaybackVariant{{OwnerInstallationID: 11, VirtualURI: uri}}, nil
	}
	sync := func(released map[int]bool, lookupErr error) error {
		service.TMDBDigitalReleases = &fakeDigitalReleaseChecker{released: released, err: lookupErr}
		_, err := service.SyncCollectionWithOptions(ctx, "davyflix-western", SyncCollectionOptions{SkipCollage: true})
		return err
	}
	members := func() string {
		var ids string
		if err := pool.QueryRow(ctx, `SELECT COALESCE(string_agg(media_item_id,',' ORDER BY position),'') FROM library_collection_items WHERE collection_id='davyflix-western'`).Scan(&ids); err != nil {
			t.Fatal(err)
		}
		return ids
	}
	if err := sync(map[int]bool{98201: true, 98202: true}, nil); err != nil {
		t.Fatal(err)
	}
	// 98202 lost its release evidence, 98203 is in the library but was never a
	// member and has none.
	fetcher.entries = append(fetcher.entries, TMDBCollectionEntry{ID: 98203, MediaType: "movie", Title: "Requested", ReleaseDate: "2000-01-01"})
	if err := sync(map[int]bool{98201: true}, nil); err != nil {
		t.Fatalf("unconfirmed movies failed the collection: %v", err)
	}
	if got, want := members(), "movie-tmdb-98201,movie-tmdb-98202"; got != want {
		t.Fatalf("members = %s, want %s", got, want)
	}
	var files int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM media_files WHERE content_id='movie-tmdb-98202'`).Scan(&files); err != nil || files != 1 {
		t.Fatalf("kept movie files = %d error=%v", files, err)
	}
	if err := sync(nil, context.DeadlineExceeded); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("complete outage = %v, want ErrProviderUnavailable", err)
	}
	if got, want := members(), "movie-tmdb-98201,movie-tmdb-98202"; got != want {
		t.Fatalf("outage changed members to %s", got)
	}
}
