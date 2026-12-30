package worker

import (
	"sync"
	"time"
)

// DavyFlix: the admin session overview shows each play time live. The
// reconciler copies the local sessions into playback_sessions_sync every
// davyflixReconcileInterval instead of upstream's 15 s, so a position the
// clients report every few seconds reaches the overview within seconds. The
// overview extrapolates between syncs, and pause, resume and seek sync at once.
const davyflixReconcileInterval = 3 * time.Second

// davyflixAggregateInvalidationInterval keeps the faster tick from also
// invalidating the playback-derived admin aggregates (stats, activity,
// leaderboards) every few seconds: a change in position or updated_at alone
// invalidates them at most this often, as upstream's 15 s tick did. Any other
// change (a session starting, stopping, pausing, changing route) still
// invalidates them at once.
const davyflixAggregateInvalidationInterval = 15 * time.Second

var (
	davyflixAggregateMu            sync.Mutex
	davyflixAggregateInvalidations = map[string]time.Time{} // reporting node -> last invalidation
)

// davyflixShouldInvalidateAggregates reports whether a changed snapshot should
// publish the playback invalidation event.
func davyflixShouldInvalidateAggregates(reportingNode string, current, incoming []SessionSync, now time.Time) bool {
	structural := !sessionSnapshotsEqual(davyflixWithoutProgress(current), davyflixWithoutProgress(incoming))
	davyflixAggregateMu.Lock()
	defer davyflixAggregateMu.Unlock()
	if last, ok := davyflixAggregateInvalidations[reportingNode]; !structural && ok && now.Sub(last) < davyflixAggregateInvalidationInterval {
		return false
	}
	davyflixAggregateInvalidations[reportingNode] = now
	return true
}

// davyflixWithoutProgress copies a snapshot without the fields every
// heartbeat moves.
func davyflixWithoutProgress(sessions []SessionSync) []SessionSync {
	out := make([]SessionSync, len(sessions))
	for i, session := range sessions {
		session.PositionSeconds = 0
		session.UpdatedAt = time.Time{}
		session.PositionUpdatedAt = time.Time{}
		out[i] = session
	}
	return out
}
