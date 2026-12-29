package sections

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/catalog"
)

// TestReturningShowsDB pins which series Returning Shows lists: the ones the
// profile watched that are still returning, next air date first. It forces the
// generic plan Postgres caches for a statement a connection keeps running.
func TestReturningShowsDB(t *testing.T) {
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	ctx := context.Background()
	config, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatalf("parse test database url: %v", err)
	}
	config.ConnConfig.RuntimeParams["plan_cache_mode"] = "force_generic_plan"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		t.Fatalf("connect test database: %v", err)
	}
	t.Cleanup(pool.Close)

	suffix := time.Now().UnixNano()
	id := func(name string) string { return fmt.Sprintf("returning-%s-%d", name, suffix) }
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed: %v\n%s", err, sql)
		}
	}

	var folderID, userID int
	if err := pool.QueryRow(ctx, `INSERT INTO media_folders (type, name, enabled) VALUES ('series', $1, true) RETURNING id`, id("folder")).Scan(&folderID); err != nil {
		t.Fatalf("seed folder: %v", err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, email, password_hash, role) VALUES ($1, $2, '', 'user') RETURNING id`, id("user"), id("user")+"@example.test").Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	profileID, otherProfileID := id("profile"), id("other-profile")

	// Every episode was added just now, as a virtual library does; only the
	// series status decides. nextAir and lastAir are days from today.
	soon, later, noDate, pastDate := id("soon"), id("later"), id("no-date"), id("past-date")
	series := []struct {
		id        string
		status    string
		watchedBy string
		nextAir   *int
		lastAir   int
	}{
		{later, "returning", profileID, new(60), -200},
		{soon, "returning", profileID, new(3), -300},
		{noDate, "returning", profileID, nil, -20},
		{pastDate, "returning", profileID, new(-5), -40},
		{id("cancelled"), "cancelled", profileID, nil, -10}, //nolint:misspell // the catalog's show_status spelling
		{id("ended"), "ended", profileID, new(5), -10},
		{id("other-profile-series"), "returning", otherProfileID, new(1), -10},
		{id("unwatched"), "returning", "", new(1), -10},
	}
	var seriesIDs []string
	for _, s := range series {
		seriesIDs = append(seriesIDs, s.id)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(ctx, `DELETE FROM user_watch_history WHERE user_id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
		_, _ = pool.Exec(ctx, `DELETE FROM episodes WHERE series_id = ANY($1)`, seriesIDs)
		_, _ = pool.Exec(ctx, `DELETE FROM media_items WHERE content_id = ANY($1)`, seriesIDs)
		_, _ = pool.Exec(ctx, `DELETE FROM media_folders WHERE id = $1`, folderID)
	})

	for _, s := range series {
		episode := s.id + "-s1e1"
		exec(`INSERT INTO media_items (content_id, type, title, status, genres, show_status, next_air_date_at, last_air_date_at)
			VALUES ($1, 'series', $1, 'matched', '{}'::text[], $2, CURRENT_DATE + $3::int, CURRENT_DATE + $4::int)`, s.id, s.status, s.nextAir, s.lastAir)
		exec(`INSERT INTO episodes (content_id, series_id, season_number, episode_number, title, overview, runtime, rating_imdb)
			VALUES ($1, $2, 1, 1, 'One', '', 30, 0)`, episode, s.id)
		if s.watchedBy != "" {
			exec(`INSERT INTO user_watch_history (id, user_id, profile_id, media_item_id, watched_at) VALUES ($1, $2, $3, $4, NOW() - interval '200 days')`,
				id("history-"+s.id), userID, s.watchedBy, episode)
		}
	}
	exec(`INSERT INTO media_item_libraries (content_id, media_folder_id) SELECT unnest($1::text[]), $2`, seriesIDs, folderID)

	section := ResolvedSection{ID: id("section"), SectionType: SectionReturningShows, ItemLimit: 20}
	filter := catalog.AccessFilter{AllowedLibraryIDs: []int{folderID}}
	got, err := NewFetcher(pool).FetchOne(ctx, section, nil, []int{folderID}, userID, profileID, filter)
	if err != nil {
		t.Fatalf("FetchOne: %v", err)
	}
	if ids, want := contentIDs(got.Items), []string{soon, later, noDate, pastDate}; strings.Join(ids, ",") != strings.Join(want, ",") {
		t.Fatalf("row = %v, want %v", ids, want)
	}
}
