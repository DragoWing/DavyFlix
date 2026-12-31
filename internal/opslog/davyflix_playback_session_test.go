package opslog

import (
	"log/slog"
	"slices"
	"testing"
)

func TestDavyFlixPlaybackLinesAreFiledUnderTheirSession(t *testing.T) {
	for _, tc := range []struct {
		name  string
		attrs []any
		want  string
	}{
		{"own key", []any{"component", "api", "playback_session_id", "play", "session", "other"}, "play"},
		{"session", []any{"component", "api", "session", "play"}, "play"},
		{"playback session_id", []any{"component", "playback", "session_id", "play"}, "play"},
		{"login session_id", []any{"component", "api", "session_id", "login"}, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			entry := logEntry(t, func(logger *slog.Logger) { logger.Info("line", tc.attrs...) })
			if entry.PlaybackSessionID != tc.want {
				t.Errorf("playback session = %q, want %q", entry.PlaybackSessionID, tc.want)
			}
		})
	}
}

func TestDavyFlixListFindsEverySessionOfAPlayDB(t *testing.T) {
	pool := privateLogPool(t)
	if _, err := pool.Exec(t.Context(), `
		CREATE TABLE admin_playback_history_merges (session_id text PRIMARY KEY, play_session_id text NOT NULL);
		INSERT INTO admin_playback_history_merges VALUES ('second', 'first'), ('elsewhere', 'another');
		INSERT INTO operational_logs (timestamp, level, component, message, playback_session_id)
		SELECT now() + n * interval '1 second', 'info', 'api', id, id
		FROM unnest(ARRAY['first', 'second', 'elsewhere']) WITH ORDINALITY AS s(id, n)`); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string][]string{"first": {"second", "first"}, "second": {"second"}} {
		result, err := NewRepo(pool).List(t.Context(), ListOptions{PlaybackSessionID: id})
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for _, entry := range result.Entries {
			got = append(got, entry.Message)
		}
		if !slices.Equal(got, want) {
			t.Errorf("logs of %s = %v, want %v", id, got, want)
		}
	}
}
