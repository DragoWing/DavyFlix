package scanner

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/models"
)

// TestDavyFlixRelistKeepsOnlyCurrentCandidatesDB: with the DavyFlix sweep on, a
// successful re-list deletes every row the provider no longer offers, also a
// last-played, delivered or in-window row, and an empty re-list changes nothing.
func TestDavyFlixRelistKeepsOnlyCurrentCandidatesDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, dsn)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)

	suffix := time.Now().UnixNano()
	contentID := fmt.Sprintf("davyflix-current-listing-%d", suffix)
	basePath := fmt.Sprintf("virtual://movie/tt%d", suffix)
	playedPath := basePath + "?result=played"
	deliveredPath := basePath + "?result=delivered"
	unplayedPath := basePath + "?result=unplayed"
	currentPath := basePath + "?result=current"

	folderID, userID := davyflixSeedCurrentListingItem(ctx, t, pool, contentID, suffix)
	seed := func(path string, delivered bool) int {
		var deliveredAt *time.Time
		if delivered {
			now := time.Now()
			deliveredAt = &now
		}
		var id int
		if err := pool.QueryRow(ctx, `
			INSERT INTO media_files(content_id,media_folder_id,file_path,file_size,container,virtual_owner_installation_id,last_delivered_at)
			VALUES($1,$2,$3,0,'mkv',5,$4) RETURNING id`,
			contentID, folderID, path, deliveredAt).Scan(&id); err != nil {
			t.Fatalf("seed virtual file %q: %v", path, err)
		}
		return id
	}
	playedID := seed(playedPath, false)
	_ = seed(deliveredPath, true)
	_ = seed(unplayedPath, false)
	_ = seed(currentPath, false)
	if _, err := pool.Exec(ctx, `
		INSERT INTO user_watch_progress(user_id, profile_id, media_item_id, position_seconds, duration_seconds, last_file_id)
		VALUES($1,'default',$2,100,7200,$3)`, userID, contentID, playedID); err != nil {
		t.Fatalf("seed watch progress: %v", err)
	}

	repo := NewFileRepository(pool).
		SetVirtualCandidateStoreWindow(func() time.Duration { return 720 * time.Hour }).
		SetDavyFlixCurrentListingOnly(true)
	source := &models.MediaFile{
		ContentID:                  contentID,
		MediaFolderID:              folderID,
		FilePath:                   basePath,
		VirtualOwnerInstallationID: 5,
	}
	count := func() int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM media_files WHERE content_id=$1`, contentID).Scan(&n); err != nil {
			t.Fatalf("count candidates: %v", err)
		}
		return n
	}

	if err := repo.ReplaceVirtualCandidates(ctx, source, nil); err != nil {
		t.Fatalf("empty re-list: %v", err)
	}
	if got := count(); got != 4 {
		t.Fatalf("empty re-list changed the stored rows: count=%d, want 4", got)
	}

	if err := repo.ReplaceVirtualCandidates(ctx, source, []VirtualCandidate{{URI: currentPath, Label: "1080p"}}); err != nil {
		t.Fatalf("replace virtual candidates: %v", err)
	}
	var paths []string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(array_agg(file_path), '{}') FROM media_files WHERE content_id=$1`, contentID).Scan(&paths); err != nil {
		t.Fatalf("list candidates: %v", err)
	}
	if len(paths) != 1 || paths[0] != currentPath {
		t.Fatalf("rows after re-list = %v, want only %q", paths, currentPath)
	}
}

func davyflixSeedCurrentListingItem(ctx context.Context, t *testing.T, pool *pgxpool.Pool, contentID string, suffix int64) (folderID, userID int) {
	t.Helper()
	if err := pool.QueryRow(ctx, `
		INSERT INTO media_folders(type,name,enabled)
		VALUES('movies',$1,true) RETURNING id`, fmt.Sprintf("DavyFlix Current Listing %d", suffix)).Scan(&folderID); err != nil {
		t.Fatalf("seed folder: %v", err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO users(username, role) VALUES($1,'user') RETURNING id`,
		fmt.Sprintf("davyflix-current-listing-%d", suffix)).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM user_watch_progress WHERE user_id=$1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM media_files WHERE content_id=$1`, contentID)
		_, _ = pool.Exec(ctx, `DELETE FROM media_item_libraries WHERE content_id=$1`, contentID)
		_, _ = pool.Exec(ctx, `DELETE FROM media_items WHERE content_id=$1`, contentID)
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id=$1`, folderID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id=$1`, userID)
	})
	if _, err := pool.Exec(ctx, `
		INSERT INTO media_items(content_id,type,title,status,genres)
		VALUES($1,'movie','DavyFlix Current Listing','matched','{}'::text[])`, contentID); err != nil {
		t.Fatalf("seed item: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO media_item_libraries(content_id,media_folder_id)
		VALUES($1,$2)`, contentID, folderID); err != nil {
		t.Fatalf("seed item library: %v", err)
	}
	return folderID, userID
}
