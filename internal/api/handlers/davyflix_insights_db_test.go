package handlers

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/playback"
)

// TestDavyFlixInsightsReadsForkHistoryDB pins that Insights (ported from
// upstream) reads the fork's own history: rows written by the fork's
// RecordHistory, with a resumed session merged into its play's row
// (playback_history_merge.go), count as one play, and every Insights read
// runs against the fork's schema. An upstream sync that changes the history
// columns Insights reads, or drops the merge, fails here.
func TestDavyFlixInsightsReadsForkHistoryDB(t *testing.T) {
	pool := davyflixInsightsTestPool(t)
	ctx := t.Context()
	mustRow := func(sql string, dest *int, args ...any) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql, args...).Scan(dest); err != nil {
			t.Fatal(err)
		}
	}
	mustExec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	var alice, bob, moviesLib, tvLib, movieFile, epFile int
	mustRow(`INSERT INTO users (username, role) VALUES ('alice', 'admin') RETURNING id`, &alice)
	mustRow(`INSERT INTO users (username, role) VALUES ('bob', 'user') RETURNING id`, &bob)
	mustRow(`INSERT INTO media_folders (type, name) VALUES ('movies', 'Movies') RETURNING id`, &moviesLib)
	mustRow(`INSERT INTO media_folders (type, name) VALUES ('tv', 'TV Shows') RETURNING id`, &tvLib)
	mustExec(`INSERT INTO media_items (content_id, type, title, year, genres) VALUES ('movie-1', 'movie', 'Dune', 2021, ARRAY['Sci-Fi']), ('series-1', 'series', 'Severance', 2022, ARRAY['Drama'])`)
	mustExec(`INSERT INTO episodes (content_id, series_id, title, season_number, episode_number) VALUES ('ep-1', 'series-1', 'Good News About Hell', 1, 1)`)
	mustExec(`INSERT INTO media_item_libraries (content_id, media_folder_id) VALUES ('movie-1', $1), ('series-1', $2)`, moviesLib, tvLib)
	mustRow(`INSERT INTO media_files (media_folder_id, file_path, content_id, container, codec_video, resolution, codec_audio, audio_channels, bitrate, hdr)
		VALUES ($1, '/movies/dune.mkv', 'movie-1', 'mkv', 'hevc', '2160p', 'truehd', 8, 42000, TRUE) RETURNING id`, &movieFile, moviesLib)
	mustRow(`INSERT INTO media_files (media_folder_id, file_path, episode_id, container, codec_video, resolution, codec_audio, audio_channels, bitrate, hdr)
		VALUES ($1, '/tv/s01e01.mkv', 'ep-1', 'mkv', 'h264', '1080p', 'eac3', 6, 8500, FALSE) RETURNING id`, &epFile, tvLib)

	store := NewPGPlaybackAdminStore(pool, nil)
	base := time.Now().UTC().Truncate(time.Hour).Add(-48 * time.Hour)
	record := func(id string, user int, item string, file int, method string, start, end time.Duration, startPos, until float64, completed bool) {
		t.Helper()
		started, ended := base.Add(start), base.Add(end)
		if err := store.RecordHistory(ctx, AdminPlaybackHistoryEntry{
			SessionID: id, UserID: user, ProfileID: "default", ProfileName: "Main", MediaItemID: item, MediaFileID: file,
			PlayMethod: method, StartedAt: started.Format(time.RFC3339Nano), EndedAt: ended.Format(time.RFC3339Nano),
			WatchedSeconds: until, Completed: completed, EndReason: PlaybackEndStopped,
			ClientName: "DavyFlix Android TV", DevicePlatform: "android",
			Watch: playback.WatchTime{Measured: true, StartPosition: startPos, PlayedSeconds: ended.Sub(started).Seconds(), Since: started, Until: ended},
		}); err != nil {
			t.Fatal(err)
		}
	}
	// Alice watches Dune in two sittings a minute apart: the fork merges them
	// into one row, and Insights counts one play.
	record("s-dune-1", alice, "movie-1", movieFile, "direct_play", 0, 40*time.Minute, 0, 2400, false)
	record("s-dune-2", alice, "movie-1", movieFile, "direct_play", 41*time.Minute, 150*time.Minute, 2400, 9300, true)
	// Bob watches the episode, transcoded.
	record("s-ep-1", bob, "ep-1", epFile, "transcode", 5*time.Hour, 6*time.Hour, 0, 3300, true)

	var rows int
	mustRow(`SELECT count(*) FROM admin_playback_history`, &rows)
	if rows != 2 {
		t.Fatalf("history rows = %d, want 2 (the Dune sittings merged)", rows)
	}

	h := &AdminHandler{pool: pool}
	week := AdminInsightsWindowQuery{Range: InsightsRange7d, TZ: "Europe/Amsterdam"}
	act, err := h.ReadAdminInsightsActivity(ctx, week, false)
	if err != nil {
		t.Fatal(err)
	}
	if act.Summary.Plays != 2 || act.Summary.Movies != 1 || act.Summary.Episodes != 1 || act.Summary.CompletedPlays != 2 {
		t.Fatalf("activity summary = %+v, want 2 completed plays (1 movie, 1 episode)", act.Summary)
	}
	if watched := act.Summary.WatchSeconds; watched < 150*60+60*60-120 {
		t.Fatalf("watch seconds = %d, want both plays' measured time", watched)
	}
	tv, err := h.ReadAdminInsightsActivity(ctx, AdminInsightsWindowQuery{Range: InsightsRange7d, TZ: "UTC", LibraryID: tvLib}, false)
	if err != nil || tv.Summary.Plays != 1 || tv.Summary.Episodes != 1 {
		t.Fatalf("TV-library activity = %+v, %v", tv, err)
	}

	people, err := h.ReadAdminInsightsPeople(ctx, AdminInsightsPeopleQuery{AdminInsightsWindowQuery: week, Sort: "watch_time", Dir: "desc"}, false)
	if err != nil || people.ActiveAccounts != 2 || len(people.Accounts) != 2 || people.Accounts[0].Username != "alice" {
		t.Fatalf("people = %+v, %v", people, err)
	}

	titles, err := h.ReadAdminInsightsTitles(ctx, AdminInsightsTitlesQuery{AdminInsightsWindowQuery: week, Sort: "plays"}, false)
	if err != nil || len(titles.Movies) != 1 || titles.Movies[0].Title != "Dune" || titles.Movies[0].Plays != 1 ||
		len(titles.Shows) != 1 || titles.Shows[0].ContentID != "series-1" {
		t.Fatalf("titles = %+v, %v", titles, err)
	}
	if _, err := h.ReadAdminInsightsTitle(ctx, AdminInsightsTitleQuery{AdminInsightsWindowQuery: week, ContentID: "series-1"}); err != nil {
		t.Fatalf("title detail: %v", err)
	}
	if _, err := h.ReadAdminInsightsDevices(ctx, AdminInsightsDevicesQuery{AdminInsightsWindowQuery: week}, false); err != nil {
		t.Fatalf("devices: %v", err)
	}
	if _, err := h.ReadAdminInsightsBandwidth(ctx, AdminInsightsBandwidthQuery{Range: InsightsRange7d, TZ: "UTC"}, false); err != nil {
		t.Fatalf("bandwidth: %v", err)
	}
	if _, err := h.ReadAdminInsightsLibrary(ctx, week, false); err != nil {
		t.Fatalf("library: %v", err)
	}
	if _, err := h.ReadAdminInsightsAI(ctx, AdminInsightsAIQuery{Range: InsightsRange7d}); err != nil {
		t.Fatalf("ai: %v", err)
	}
	for _, rng := range []string{InsightsRange30d, "90d", "1y", "all"} {
		if _, err := h.ReadAdminInsightsActivity(ctx, AdminInsightsWindowQuery{Range: rng, TZ: "UTC"}, false); err != nil {
			t.Fatalf("activity %s: %v", rng, err)
		}
	}
}

// davyflixInsightsTestPool clones the tables Insights and the history writer
// touch into a throwaway schema of the package's disposable database.
func davyflixInsightsTestPool(t *testing.T) *pgxpool.Pool {
	t.Helper()
	dsn := os.Getenv("SILO_TEST_DATABASE_URL")
	if dsn == "" {
		t.Skip("SILO_TEST_DATABASE_URL is not set")
	}
	admin, err := pgxpool.New(t.Context(), dsn)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(admin.Close)
	schema := pgx.Identifier{fmt.Sprintf("davyflix_insights_%d", time.Now().UnixNano())}.Sanitize()
	if _, err := admin.Exec(t.Context(), "CREATE SCHEMA "+schema); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_, _ = admin.Exec(ctx, "DROP SCHEMA "+schema+" CASCADE")
	})
	for _, tbl := range []string{
		"users", "media_folders", "media_items", "episodes", "media_item_libraries",
		"media_files", "stream_nodes", "people", "admin_playback_history", "admin_playback_history_merges",
		"playback_sessions_sync", "dashboard_metric_samples", "dashboard_node_egress_samples",
		"dashboard_metric_daily", "dashboard_node_egress_daily",
	} {
		if _, err := admin.Exec(t.Context(), fmt.Sprintf("CREATE TABLE %s.%s (LIKE public.%s INCLUDING ALL)", schema, tbl, tbl)); err != nil {
			t.Fatalf("clone table %s: %v", tbl, err)
		}
	}
	cfg, err := pgxpool.ParseConfig(dsn)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ConnConfig.RuntimeParams["search_path"] = schema + ",public"
	pool, err := pgxpool.NewWithConfig(t.Context(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	return pool
}

func labeledCountsEqual(got []AdminInsightsLabeledCount, want map[string]int64) bool {
	if len(got) != len(want) {
		return false
	}
	for _, c := range got {
		if v, ok := want[c.Key]; !ok || v != c.Sessions {
			return false
		}
	}
	return true
}
