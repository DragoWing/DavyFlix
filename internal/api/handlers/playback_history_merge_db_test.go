package handlers

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/playback"
)

// TestAdminHistoryMergesPlaysDB pins the DavyFlix rule that the admin
// history keeps one row per play: a session of the same profile and title
// that starts within three hours of the play's end (a stream switch, a
// buffering error, a short close) folds into the play's row and adds its
// measured time once, however often it is finalized; a merged session still
// reads its own end reason; an unfinished attempt under 30 seconds with no
// play to join records nothing; and a later start or a rewatch from the
// beginning is a play of its own. An upstream sync that drops the merge
// fails here.
func TestAdminHistoryMergesPlaysDB(t *testing.T) {
	ctx, pool, account := lifecycleTestDB(t)
	store := NewPGPlaybackAdminStore(pool, nil)
	base := time.Date(2026, 11, 30, 20, 0, 0, 0, time.UTC)
	item := "freaky-" + uuid.NewString()
	t.Cleanup(func() {
		_, _ = pool.Exec(t.Context(), `DELETE FROM admin_playback_history WHERE user_id = $1`, account)
	})

	type attempt struct {
		start, end      time.Duration
		startPos, until float64
		completed       bool
		reason          PlaybackEndReason
		mediaItemID     string
		method          string
	}
	record := func(id string, a attempt) {
		t.Helper()
		if a.mediaItemID == "" {
			a.mediaItemID = item
		}
		if a.method == "" {
			a.method = "direct"
		}
		started, ended := base.Add(a.start), base.Add(a.end)
		if err := store.RecordHistory(ctx, AdminPlaybackHistoryEntry{
			SessionID: id, UserID: account, ProfileID: "p-1", MediaItemID: a.mediaItemID, MediaFileID: 7,
			PlayMethod: a.method, VideoDecision: a.method, StartedAt: started.Format(time.RFC3339Nano), EndedAt: ended.Format(time.RFC3339Nano),
			WatchedSeconds: a.until, Completed: a.completed, EndReason: a.reason,
			Watch: playback.WatchTime{Measured: true, StartPosition: a.startPos, PlayedSeconds: ended.Sub(started).Seconds(), Since: started, Until: ended},
		}); err != nil {
			t.Fatal(err)
		}
	}
	rows := func() map[string]mergedPlayRow { t.Helper(); return mergedPlayRows(t, pool, account) }
	endReason := func(id string) PlaybackEndReason {
		t.Helper()
		reason, err := store.HistoryEndReason(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return reason
	}

	play, switched, failed, resumed := uuid.NewString(), uuid.NewString(), uuid.NewString(), uuid.NewString()
	record(play, attempt{start: 0, end: 20 * time.Minute, until: 1200, reason: PlaybackEndAborted, method: "transcode"})
	// A stream switch a minute later, a 10 s failed attempt, then the viewer
	// resumes an hour after that.
	record(switched, attempt{start: 21 * time.Minute, end: 50 * time.Minute, startPos: 1200, until: 2940, reason: PlaybackEndAborted})
	record(failed, attempt{start: 51 * time.Minute, end: 51*time.Minute + 10*time.Second, startPos: 2940, until: 2950, reason: PlaybackEndAborted})
	record(resumed, attempt{start: 2 * time.Hour, end: 2*time.Hour + 40*time.Minute, startPos: 2950, until: 5300, completed: true, reason: PlaybackEndStopped})
	// A second copy of the resumed session finalizes again.
	record(resumed, attempt{start: 2 * time.Hour, end: 2*time.Hour + 40*time.Minute, startPos: 2950, until: 5300, completed: true, reason: PlaybackEndStopped})

	want := map[string]mergedPlayRow{play: {Ended: base.Add(2*time.Hour + 40*time.Minute), Watched: 5300, Played: 1200 + 1740 + 10 + 2400, Completed: true, Reason: string(PlaybackEndStopped)}}
	if got := rows(); len(got) != 1 || got[play] != want[play] {
		t.Fatalf("history after one sitting = %+v, want %+v", got, want)
	}
	// The first 20 minutes were transcoded, the longer rest played directly.
	var method, video string
	if err := pool.QueryRow(ctx, `SELECT play_method, video_decision FROM admin_playback_history WHERE session_id = $1`, play).Scan(&method, &video); err != nil || method != "direct" || video != "direct" {
		t.Fatalf("play's method = %q, video %q (%v), want direct", method, video, err)
	}
	if got := endReason(failed); got != PlaybackEndAborted {
		t.Fatalf("a merged session's end reason = %q, want its own %q", got, PlaybackEndAborted)
	}

	// The lifecycle end of a merged session numbers the play's row.
	lifecycleEnd := uuid.NewString()
	lt, _, err := store.RecordEnd(ctx, AdminPlaybackHistoryEntry{
		SessionID: lifecycleEnd, UserID: account, ProfileID: "p-1", MediaItemID: item, MediaFileID: 7, PlayMethod: "direct_play",
		StartedAt: base.Add(2*time.Hour + 45*time.Minute).Format(time.RFC3339Nano), EndedAt: base.Add(2*time.Hour + 50*time.Minute).Format(time.RFC3339Nano),
		WatchedSeconds: 5400, Completed: true, EndReason: PlaybackEndStopped,
	}, LifecycleFrontendJellyfin)
	if err != nil {
		t.Fatal(err)
	}
	var seq int64
	if err := pool.QueryRow(ctx, `SELECT lifecycle_seq FROM admin_playback_history WHERE session_id = $1`, play).Scan(&seq); err != nil || seq != lt.Seq {
		t.Fatalf("play's lifecycle_seq = %d (%v), want %d", seq, err, lt.Seq)
	}

	// A lone failed start on another title records nothing.
	lone := uuid.NewString()
	record(lone, attempt{start: 3 * time.Hour, end: 3*time.Hour + 5*time.Second, until: 5, reason: PlaybackEndAborted, mediaItemID: "other-" + uuid.NewString()})
	if _, ok := rows()[lone]; ok || endReason(lone) != "" {
		t.Fatal("a lone attempt under 30 seconds was recorded")
	}

	// Started again from the beginning after finishing: a rewatch. And the
	// next day: a new play.
	rewatch, nextDay := uuid.NewString(), uuid.NewString()
	record(rewatch, attempt{start: 3 * time.Hour, end: 3*time.Hour + 30*time.Minute, until: 1800, reason: PlaybackEndStopped})
	record(nextDay, attempt{start: 40 * time.Hour, end: 41 * time.Hour, startPos: 1800, until: 5400, completed: true, reason: PlaybackEndStopped})
	got := rows()
	if len(got) != 3 || got[rewatch].Played != 1800 || got[nextDay].Played != 3600 {
		t.Fatalf("history = %+v, want the play, a rewatch and the next day's play", got)
	}

	// Paused in the end credits, so the play is already Completed, then
	// resumed: the player reports 0:00 before it seeks back to the credits.
	// That is the same play, not a rewatch from the beginning.
	film := "film-" + uuid.NewString()
	paused, resumedAtEnd := uuid.NewString(), uuid.NewString()
	record(paused, attempt{start: 50 * time.Hour, end: 52 * time.Hour, until: 7500, completed: true, reason: PlaybackEndExpired, mediaItemID: film})
	started, ended := base.Add(52*time.Hour+30*time.Minute), base.Add(52*time.Hour+50*time.Minute)
	if err := store.RecordHistory(ctx, AdminPlaybackHistoryEntry{
		SessionID: resumedAtEnd, UserID: account, ProfileID: "p-1", MediaItemID: film, MediaFileID: 7,
		PlayMethod: "direct", StartedAt: started.Format(time.RFC3339Nano), EndedAt: ended.Format(time.RFC3339Nano),
		WatchedSeconds: 7920, Completed: true, EndReason: PlaybackEndStopped,
		Watch: playback.WatchTime{Measured: true, StartPosition: 0, PlayedSeconds: 1170, FurthestPosition: 7920, Since: started, Until: ended},
	}); err != nil {
		t.Fatal(err)
	}
	got = rows()
	if _, separate := got[resumedAtEnd]; separate || got[paused].Played != 2*3600+1170 || !got[paused].Ended.Equal(ended) {
		t.Fatalf("film rows = %+v, want the resume merged into the paused play", got)
	}
}

// mergedPlayRow is the part of an admin history row the merge test checks.
type mergedPlayRow struct {
	Ended     time.Time
	Watched   float64
	Played    float64
	Completed bool
	Reason    string
}

// mergedPlayRows reads the account's admin history rows by session id.
func mergedPlayRows(t *testing.T, pool *pgxpool.Pool, account int) map[string]mergedPlayRow {
	t.Helper()
	out := map[string]mergedPlayRow{}
	r, err := pool.Query(t.Context(), `SELECT session_id, ended_at, watched_seconds, played_seconds, completed, COALESCE(end_reason, '')
		FROM admin_playback_history WHERE user_id = $1`, account)
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for r.Next() {
		var id string
		var got mergedPlayRow
		if err := r.Scan(&id, &got.Ended, &got.Watched, &got.Played, &got.Completed, &got.Reason); err != nil {
			t.Fatal(err)
		}
		got.Ended = got.Ended.UTC()
		out[id] = got
	}
	if err := r.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}
