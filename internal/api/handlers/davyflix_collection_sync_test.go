package handlers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
)

func TestDavyFlixManualSyncOutlivesItsRequest(t *testing.T) {
	syncs := newDavyFlixCollectionSyncs()
	started, release := make(chan struct{}), make(chan struct{})
	finished := make(chan error, 1)
	slow := func(ctx context.Context, id string) (*models.LibraryCollectionSyncRun, error) {
		close(started) // a second start would panic
		<-release
		finished <- ctx.Err()
		return &models.LibraryCollectionSyncRun{CollectionID: id, Status: "success"}, nil
	}

	// The connection drops while the sync runs.
	ctx, disconnect := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() {
		_, err := syncs.run(ctx, "list", time.Hour, slow)
		first <- err
	}()
	<-started
	disconnect()
	if err := <-first; !errors.Is(err, context.Canceled) {
		t.Fatalf("dropped request error = %v", err)
	}

	// A new request joins the same sync and is told that it still runs.
	run, err := syncs.run(t.Context(), "list", time.Millisecond, slow)
	if err != nil || run.Status != davyflixSyncRunning {
		t.Fatalf("second request = %+v, %v", run, err)
	}

	close(release)
	if err := <-finished; err != nil {
		t.Fatalf("the dropped request canceled the sync: %v", err)
	}
}

func TestDavyFlixManualSyncPanicIsAnError(t *testing.T) {
	_, err := newDavyFlixCollectionSyncs().run(t.Context(), "list", time.Hour,
		func(context.Context, string) (*models.LibraryCollectionSyncRun, error) { panic("boom") })
	if err == nil {
		t.Fatal("a panicking sync must answer an error")
	}
}
