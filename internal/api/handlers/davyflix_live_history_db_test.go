package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// TestDavyFlixLiveChannelLeavesNoHistoryDB guards that watching a DavyFlix
// Live channel ends its session without an admin history row, also when no
// server holds the session and its end is read back from the row it recorded
// at its start, or when the session in hand lost the policy its start asked
// for. A picked title and an audiobook keep their row.
func TestDavyFlixLiveChannelLeavesNoHistoryDB(t *testing.T) {
	ctx, pool, account := lifecycleTestDB(t)
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM admin_playback_history WHERE user_id = $1`, account)
	})
	store := NewPGPlaybackAdminStore(pool, nil)
	started := time.Now().Add(-time.Hour)

	for name, tc := range map[string]struct {
		clientOwned bool
		baseType    string
		wantRows    int
	}{
		"channel":      {clientOwned: true, baseType: "series", wantRows: 0},
		"picked title": {baseType: "series", wantRows: 1},
		"audiobook":    {clientOwned: true, baseType: "audiobook", wantRows: 1},
	} {
		for _, mode := range []string{"held", "detached", "lost"} {
			session := &playback.Session{
				ID: uuid.NewString(), UserID: account, ProfileID: "p-1", MediaFileID: 42, RequestedMediaFileID: 42,
				Position: 1500, StartedAt: started, PlayMethod: playback.PlayDirect, DisableProgressPersistence: tc.clientOwned,
				Watch: playback.WatchTime{Measured: true, PlayedSeconds: 1500, Since: started, Until: started.Add(25 * time.Minute)},
			}
			if _, ok, err := store.StartLifecycle(ctx, LifecycleStart{
				SessionID: session.ID, Frontend: LifecycleFrontendNative, UserID: account, ProfileID: "p-1",
				MediaFileID: 42, RequestedMediaFileID: 42, PersistenceDisabled: tc.clientOwned, StartedAt: started,
			}); err != nil || !ok {
				t.Fatalf("%s: start ok=%v err=%v", name, ok, err)
			}
			if mode == "lost" {
				session.DisableProgressPersistence = false
			}
			if mode == "detached" {
				facts, err := store.LiveSession(ctx, session.ID)
				if err != nil {
					t.Fatal(err)
				}
				facts.Position, facts.Watch = session.Position, session.Watch
				session = facts
			}
			h := newKeyedPlaybackHandler(playback.NewSessionManager(0, 0), mapPlaybackFileResolver{files: map[int]*models.MediaFile{
				42: {ID: 42, BaseType: tc.baseType, Duration: 3000},
			}})
			h.AdminStore = store
			h.recordAdminStopHistory(ctx, session, PlaybackEndStopped)

			var rows int
			var state string
			if err := pool.QueryRow(ctx, `SELECT (SELECT count(*) FROM admin_playback_history WHERE session_id = $1),
				(SELECT state FROM playback_session_lifecycle WHERE session_id = $1::uuid)`, session.ID).Scan(&rows, &state); err != nil {
				t.Fatal(err)
			}
			if rows != tc.wantRows || state != LifecycleStopped {
				t.Errorf("%s (%s): %d rows, state %s; want %d rows, stopped", name, mode, rows, state, tc.wantRows)
			}
		}
	}
}
