package watchsync

import (
	"context"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/userdb"
)

type progressImporterStub struct {
	rateLimitedImporterStub
	rows []RemoteProgress
}

func (p progressImporterStub) FetchProgress(context.Context, ServerConfig, Connection) ([]RemoteProgress, error) {
	return p.rows, nil
}

type fixedDurationRepo struct {
	*serviceFakeRepo
	seconds float64
}

func (r fixedDurationRepo) GetMediaDuration(context.Context, string) (float64, error) {
	return r.seconds, nil
}

// A stop seconds into a film leaves no resume point, but it is scrobbled, and
// the tracker's copy must not bring the film into Continue Watching either.
func TestImportProgressKeepsTheResumeFloor(t *testing.T) {
	store := userdb.NewSQLiteUserStore(openUserDB(t))
	conn := Connection{ID: "conn-1", Provider: "trakt", UserID: 7, ProfileID: "profile-1"}
	paused := time.Now().UTC().Add(-time.Hour)

	for _, tc := range []struct {
		percent, want float64
	}{
		{0.2, 0}, // no row at all
		{30, 1800},
		{1, 1800}, // a restart leaves the stored point alone, as here
	} {
		paused = paused.Add(time.Minute)
		repo := fixedDurationRepo{serviceFakeRepo: newServiceFakeRepo(), seconds: 6000}
		service := NewService(repo, NewRegistry()).
			WithUserStoreProvider(staticStoreProvider{store: store}).
			WithMatcher(matchedMatcherStub{mediaItemID: testMovieMediaID})
		if _, err := service.ImportProgress(t.Context(), conn, ServerConfig{},
			progressImporterStub{rows: []RemoteProgress{{ProgressPercent: tc.percent, PausedAt: paused}}}); err != nil {
			t.Fatal(err)
		}
		progress, err := store.GetProgress(t.Context(), conn.ProfileID, testMovieMediaID)
		if err != nil {
			t.Fatal(err)
		}
		var got float64
		if progress != nil {
			got = progress.PositionSeconds
		}
		if got != tc.want {
			t.Fatalf("after importing %v%%: position = %v, want %v", tc.percent, got, tc.want)
		}
	}
}
