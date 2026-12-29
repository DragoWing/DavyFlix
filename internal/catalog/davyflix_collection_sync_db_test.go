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

// TestDavyFlixResyncWritesOnlyChangedEpisodesDB: a re-sync leaves episode files
// that are already right alone, or long series do not fit the sync's time
// limit, and still repairs the ones that are not.
func TestDavyFlixResyncWritesOnlyChangedEpisodesDB(t *testing.T) {
	pool := newDavyFlixCollectionSyncTestPool(t)
	ctx := context.Background()
	for _, statement := range []string{
		`INSERT INTO media_folders(id,name,type,enabled) VALUES(981,'Airing','series',true)`,
		`INSERT INTO library_collections(id,slug,title,collection_type,library_id,source_config) VALUES('davyflix-airing','davyflix-airing','Airing Today','tmdb',981,'{"mode":"tmdb_preset","preset":"airing_today","media_type":"tv","virtual_playback":true}')`,
		`INSERT INTO library_collection_libraries(collection_id,library_id) VALUES('davyflix-airing',981)`,
		`INSERT INTO media_items(content_id,type,title,sort_title,tmdb_id,status) VALUES('df-soap-1','series','Soap','Soap','9810001','matched')`,
		`INSERT INTO media_item_libraries(content_id,media_folder_id) VALUES('df-soap-1',981)`,
		`INSERT INTO seasons(content_id,series_id,season_number,title) VALUES('df-soap-1-s1','df-soap-1',1,'Season 1')`,
		`INSERT INTO episodes(content_id,series_id,season_id,season_number,episode_number,title,air_date)
		 SELECT 'df-soap-1-e'||e,'df-soap-1','df-soap-1-s1',1,e,'Episode '||e,CURRENT_DATE-30 FROM generate_series(1,4) e`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	service := NewLibraryCollectionService(NewLibraryCollectionRepository(pool), NewItemRepository(pool), NewLibraryItemRepository(pool), nil)
	service.TMDBCollections = &mockTMDBFailSyncFetcher{entries: []TMDBCollectionEntry{{ID: 9810001, MediaType: "tv", Title: "Soap", ReleaseDate: "2000-01-01"}}}
	service.VirtualVariants = func(_ context.Context, uri, _ string) ([]VirtualPlaybackVariant, error) {
		return []VirtualPlaybackVariant{{OwnerInstallationID: 11, VirtualURI: uri}}, nil
	}
	sync := func() {
		t.Helper()
		if _, err := service.SyncCollectionWithOptions(ctx, "davyflix-airing", SyncCollectionOptions{SkipCollage: true}); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	// Episode 1 went missing, 2 lost its library and 3 has other details.
	for _, statement := range []string{
		`UPDATE media_files SET missing_since=NOW() WHERE episode_id='df-soap-1-e1'`,
		`DELETE FROM episode_libraries WHERE episode_id='df-soap-1-e2'`,
		`UPDATE media_files SET resolution='480p' WHERE episode_id='df-soap-1-e3'`,
		`UPDATE media_files SET updated_at='2001-01-01' WHERE content_id='df-soap-1'`,
		`UPDATE virtual_media_file_source_claims SET last_seen_at='2001-01-01' WHERE content_id='df-soap-1'`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	sync()
	var untouched string
	var right, claimed int
	if err := pool.QueryRow(ctx, `
		SELECT COALESCE(string_agg(mf.episode_id,',') FILTER (WHERE mf.updated_at<'2002-01-01'),''),
		       count(*) FILTER (WHERE mf.missing_since IS NULL AND mf.resolution IS NULL AND el.episode_id IS NOT NULL),
		       count(*) FILTER (WHERE claim.last_seen_at>'2002-01-01')
		FROM media_files mf
		LEFT JOIN episode_libraries el ON el.episode_id=mf.episode_id AND el.media_folder_id=mf.media_folder_id
		LEFT JOIN virtual_media_file_source_claims claim ON claim.file_path=mf.file_path AND claim.media_folder_id=mf.media_folder_id
		WHERE mf.content_id='df-soap-1' AND mf.episode_id IS NOT NULL`).Scan(&untouched, &right, &claimed); err != nil {
		t.Fatal(err)
	}
	if untouched != "df-soap-1-e4" || right != 4 || claimed != 4 {
		t.Fatalf("untouched=%q right=%d claimed=%d, want only df-soap-1-e4 untouched and all 4 right and claimed", untouched, right, claimed)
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
	// Without its file the kept movie is up for repair, which has to wait for
	// its release too.
	if _, err := pool.Exec(ctx, `DELETE FROM media_files WHERE content_id='movie-tmdb-98202'`); err != nil {
		t.Fatal(err)
	}
	if err := sync(map[int]bool{98201: true}, nil); err != nil {
		t.Fatalf("repairing an unconfirmed movie failed the collection: %v", err)
	}
	if err := sync(nil, context.DeadlineExceeded); !errors.Is(err, ErrProviderUnavailable) {
		t.Fatalf("complete outage = %v, want ErrProviderUnavailable", err)
	}
	if got, want := members(), "movie-tmdb-98201,movie-tmdb-98202"; got != want {
		t.Fatalf("outage changed members to %s", got)
	}
}
