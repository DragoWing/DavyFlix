package handlers

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"golang.org/x/sync/singleflight"

	"github.com/Silo-Server/silo-server/internal/logredact"
	"github.com/Silo-Server/silo-server/internal/models"
)

const (
	// davyflixSyncAnswerWithin is how long "Sync now" waits for the result. A
	// proxy in front of the server gives up on a silent request (Cloudflare
	// after 120 seconds, others after 100 or less), so the answer comes earlier.
	davyflixSyncAnswerWithin = 50 * time.Second
	// davyflixSyncLimit bounds one sync, like the scheduler does.
	davyflixSyncLimit = 15 * time.Minute
	// davyflixSyncConcurrency matches the scheduler, so "Sync selected" on many
	// slow lists does not pile them up on the database.
	davyflixSyncConcurrency = 3

	davyflixSyncRunning = "running"
)

// davyflixCollectionSyncs runs "Sync now" apart from the request that asked for
// it: a dropped connection no longer cancels a long sync. A second request for
// a list that is still syncing waits for the same run.
type davyflixCollectionSyncs struct {
	group singleflight.Group
	slots chan struct{}
}

func newDavyFlixCollectionSyncs() *davyflixCollectionSyncs {
	return &davyflixCollectionSyncs{slots: make(chan struct{}, davyflixSyncConcurrency)}
}

var davyflixManualSyncs = newDavyFlixCollectionSyncs()

type davyflixCollectionSyncFunc func(ctx context.Context, id string) (*models.LibraryCollectionSyncRun, error)

// run answers the finished sync, or a run with status "running" when it takes
// longer than answerWithin. The sync itself records its outcome on the
// collection.
func (d *davyflixCollectionSyncs) run(ctx context.Context, id string, answerWithin time.Duration, sync davyflixCollectionSyncFunc) (*models.LibraryCollectionSyncRun, error) {
	startedAt := time.Now().UTC()
	detached := context.WithoutCancel(ctx)
	done := d.group.DoChan(id, func() (result any, err error) {
		// This is not the request goroutine, so no router recovers a panic here.
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("collection sync panicked: %v", p)
				slog.ErrorContext(detached, "davyflix: collection sync panicked", "component", "api",
					"collection_id", id, "panic", p, "stack", string(debug.Stack()))
			}
		}()
		d.slots <- struct{}{}
		defer func() { <-d.slots }()

		syncCtx, cancel := context.WithTimeout(detached, davyflixSyncLimit)
		defer cancel()
		run, err := sync(syncCtx, id)
		if err != nil {
			slog.ErrorContext(detached, "davyflix: manual collection sync failed", "component", "api",
				"collection_id", id, "duration", time.Since(startedAt).Round(time.Millisecond),
				"error", logredact.SanitizeURLError(err))
		}
		return run, err
	})

	timer := time.NewTimer(answerWithin)
	defer timer.Stop()
	select {
	case result := <-done:
		run, _ := result.Val.(*models.LibraryCollectionSyncRun)
		return run, result.Err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return &models.LibraryCollectionSyncRun{
			ID: davyflixSyncRunning + "-" + id, CollectionID: id, Status: davyflixSyncRunning,
			StartedAt: &startedAt, CreatedAt: startedAt,
		}, nil
	}
}
