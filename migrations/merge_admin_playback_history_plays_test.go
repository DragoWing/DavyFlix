package migrations

import (
	"reflect"
	"testing"
)

// DavyFlix fork: the one-time cleanup folds the admin history rows of one
// sitting (the same profile and title, each starting within three hours of
// the play's end) into the first, adding their measured time and keeping the
// furthest position, the completion and the latest end, and maps each merged
// session to the play. A finished play started again from the beginning, a
// different profile or title, or a start more than three hours later stays a
// play of its own. Unfinished rows under 30 seconds of watch time go.
func TestMergeAdminPlaybackHistoryPlaysMigrationPostgres(t *testing.T) {
	tx, schema := adminMigrationFixture(t)
	migrationExec(t, tx, `
CREATE TABLE admin_playback_history (
    session_id text PRIMARY KEY, user_id integer NOT NULL, profile_id text NOT NULL,
    media_item_id text NOT NULL DEFAULT '', started_at timestamptz NOT NULL, ended_at timestamptz NOT NULL,
    watched_seconds double precision NOT NULL DEFAULT 0, duration_seconds double precision,
    completed boolean NOT NULL DEFAULT false, start_position_seconds double precision NOT NULL DEFAULT 0,
    played_seconds double precision NOT NULL DEFAULT 0, paused_seconds double precision NOT NULL DEFAULT 0,
    measured boolean NOT NULL DEFAULT false, measured_since timestamptz, measured_until timestamptz,
    device_id text, device_platform text, client_name text, client_version text,
    video_decision text, audio_decision text, end_reason text, end_reason_at timestamptz, lifecycle_seq bigint);
INSERT INTO admin_playback_history
    (session_id, user_id, profile_id, media_item_id, started_at, ended_at, watched_seconds, duration_seconds,
     completed, start_position_seconds, played_seconds, paused_seconds, measured, measured_since, measured_until,
     device_id, end_reason, end_reason_at, lifecycle_seq)
VALUES
    -- Freaky Friday: a stream switch, a 10 s failed attempt and a resume
    -- an hour later make one play.
    ('ff-1', 1, 'p', 'freaky', '2026-11-30 20:00Z', '2026-11-30 20:20Z', 1200, 5400, false, 0, 1200, 0, true, '2026-11-30 20:00Z', '2026-11-30 20:20Z', 'tv', 'aborted', '2026-11-30 20:20Z', 10),
    ('ff-2', 1, 'p', 'freaky', '2026-11-30 20:21Z', '2026-11-30 20:21:10Z', 1210, 5400, false, 1200, 10, 0, true, '2026-11-30 20:21Z', '2026-11-30 20:21:10Z', NULL, 'aborted', '2026-11-30 20:21:10Z', 11),
    ('ff-3', 1, 'p', 'freaky', '2026-11-30 20:22Z', '2026-11-30 21:00Z', 3500, 5400, false, 1210, 2280, 60, true, '2026-11-30 20:22Z', '2026-11-30 21:00Z', NULL, 'stopped', '2026-11-30 21:00Z', 12),
    ('ff-4', 1, 'p', 'freaky', '2026-11-30 22:00Z', '2026-11-30 22:35Z', 5300, 5400, true, 3500, 1800, 0, true, '2026-11-30 22:00Z', '2026-11-30 22:35Z', NULL, 'stopped', '2026-11-30 22:35Z', 13),
    -- Started from the beginning after finishing: a rewatch.
    ('ff-5', 1, 'p', 'freaky', '2026-11-30 23:00Z', '2026-11-30 23:30Z', 1800, 5400, false, 0, 1800, 0, true, '2026-11-30 23:00Z', '2026-11-30 23:30Z', NULL, 'stopped', '2026-11-30 23:30Z', 14),
    -- Next day: a new play.
    ('ff-6', 1, 'p', 'freaky', '2026-12-01 20:00Z', '2026-12-01 21:30Z', 5400, 5400, true, 0, 5400, 0, true, '2026-12-01 20:00Z', '2026-12-01 21:30Z', NULL, 'stopped', '2026-12-01 21:30Z', 15),
    -- Another profile on the same account, and another title.
    ('kid-1', 1, 'kid', 'freaky', '2026-11-30 20:05Z', '2026-11-30 21:00Z', 3300, 5400, false, 0, 3300, 0, true, '2026-11-30 20:05Z', '2026-11-30 21:00Z', NULL, 'stopped', '2026-11-30 21:00Z', 16),
    ('other-1', 1, 'p', 'other', '2026-11-30 20:30Z', '2026-11-30 21:30Z', 3600, 7200, false, 0, 3600, 0, true, '2026-11-30 20:30Z', '2026-11-30 21:30Z', NULL, 'stopped', '2026-11-30 21:30Z', 17),
    -- A lone failed start, unmeasured: 5 s of wall-clock time.
    ('fail-1', 1, 'p', 'broken', '2026-11-30 19:00Z', '2026-11-30 19:00:05Z', 0, NULL, false, 0, 0, 0, false, NULL, NULL, NULL, 'aborted', '2026-11-30 19:00:05Z', 18),
    -- No title: left alone.
    ('blank-1', 1, 'p', '', '2026-11-30 19:00Z', '2026-11-30 19:00:05Z', 0, NULL, false, 0, 0, 0, false, NULL, NULL, NULL, NULL, NULL, NULL);`)

	migrationExec(t, tx, adminMigrationSQL(t, "20261202070000_merge_admin_playback_history_plays", schema, false))

	type play struct {
		Profile, Item   string
		Started, Ended  string
		Watched, Played float64
		Paused          float64
		Completed       bool
		Device, Reason  string
		Seq             int64
	}
	rows, err := tx.Query(t.Context(), `
		SELECT session_id, profile_id, media_item_id, to_char(started_at AT TIME ZONE 'UTC', 'MM-DD HH24:MI'),
		       to_char(ended_at AT TIME ZONE 'UTC', 'MM-DD HH24:MI'), watched_seconds, played_seconds, paused_seconds,
		       completed, COALESCE(device_id, ''), COALESCE(end_reason, ''), COALESCE(lifecycle_seq, 0)
		FROM admin_playback_history`)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]play{}
	for rows.Next() {
		var id string
		var p play
		if err := rows.Scan(&id, &p.Profile, &p.Item, &p.Started, &p.Ended, &p.Watched, &p.Played, &p.Paused,
			&p.Completed, &p.Device, &p.Reason, &p.Seq); err != nil {
			t.Fatal(err)
		}
		got[id] = p
	}
	rows.Close()
	want := map[string]play{
		"ff-1":    {"p", "freaky", "11-30 20:00", "11-30 22:35", 5300, 1200 + 10 + 2280 + 1800, 60, true, "tv", "stopped", 13},
		"ff-5":    {"p", "freaky", "11-30 23:00", "11-30 23:30", 1800, 1800, 0, false, "", "stopped", 14},
		"ff-6":    {"p", "freaky", "12-01 20:00", "12-01 21:30", 5400, 5400, 0, true, "", "stopped", 15},
		"kid-1":   {"kid", "freaky", "11-30 20:05", "11-30 21:00", 3300, 3300, 0, false, "", "stopped", 16},
		"other-1": {"p", "other", "11-30 20:30", "11-30 21:30", 3600, 3600, 0, false, "", "stopped", 17},
		"blank-1": {"p", "", "11-30 19:00", "11-30 19:00", 0, 0, 0, false, "", "", 0},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("plays after the cleanup:\n got %+v\nwant %+v", got, want)
	}

	merged, err := tx.Query(t.Context(), `SELECT session_id, play_session_id, COALESCE(end_reason, '') FROM admin_playback_history_merges`)
	if err != nil {
		t.Fatal(err)
	}
	gotMerged := map[string][2]string{}
	for merged.Next() {
		var id, play, reason string
		if err := merged.Scan(&id, &play, &reason); err != nil {
			t.Fatal(err)
		}
		gotMerged[id] = [2]string{play, reason}
	}
	merged.Close()
	wantMerged := map[string][2]string{
		"ff-2": {"ff-1", "aborted"},
		"ff-3": {"ff-1", "stopped"},
		"ff-4": {"ff-1", "stopped"},
	}
	if !reflect.DeepEqual(gotMerged, wantMerged) {
		t.Fatalf("merged sessions = %v, want %v", gotMerged, wantMerged)
	}
}
