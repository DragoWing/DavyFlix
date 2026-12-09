package handlers

import (
	"context"
	"math"
	"sync"
	"sync/atomic"
	"time"
)

// DavyFlix: the admin session overview runs the play time live per second.
// It extrapolates from the last synced position, so a pause, resume or seek
// has to reach playback_sessions_sync at once. Upstream syncs right away only
// on a pause flip; a seek waited for the periodic reconcile tick. This adds
// the seek: a sample whose position is not where steady playback since the
// previous sample would put it.

// davyflixSeekToleranceSeconds absorbs buffering stalls and heartbeat jitter.
const davyflixSeekToleranceSeconds = 6

type davyflixProgressMark struct {
	position float64
	paused   bool
	at       time.Time
}

var (
	davyflixProgressMarks sync.Map // session id -> davyflixProgressMark
	davyflixProgressCalls atomic.Uint64
)

// davyflixSeeked records the sample and reports whether it jumped.
func davyflixSeeked(sessionID string, position float64, paused bool, now time.Time) bool {
	if sessionID == "" || math.IsNaN(position) || math.IsInf(position, 0) {
		return false
	}
	previous, ok := davyflixProgressMarks.Swap(sessionID, davyflixProgressMark{position: position, paused: paused, at: now})
	if davyflixProgressCalls.Add(1)%512 == 0 {
		davyflixForgetOldProgressMarks(now)
	}
	if !ok {
		return false
	}
	mark := previous.(davyflixProgressMark)
	expected := mark.position
	if !mark.paused {
		expected += now.Sub(mark.at).Seconds()
	}
	return math.Abs(position-expected) > davyflixSeekToleranceSeconds
}

// davyflixForgetOldProgressMarks drops sessions that stopped reporting.
func davyflixForgetOldProgressMarks(now time.Time) {
	davyflixProgressMarks.Range(func(key, value any) bool {
		if now.Sub(value.(davyflixProgressMark).at) > 30*time.Minute {
			davyflixProgressMarks.Delete(key)
		}
		return true
	})
}

// davyflixSyncSessionsOnProgress replaces syncSessionsOnPauseChange: it syncs
// on a pause flip, as upstream does, and on a seek.
func (h *PlaybackHandler) davyflixSyncSessionsOnProgress(ctx context.Context, sessionID string, position float64, wasPaused, isPaused bool) {
	seeked := davyflixSeeked(sessionID, position, isPaused, time.Now())
	h.syncSessionsOnPauseChange(ctx, wasPaused, isPaused)
	if wasPaused == isPaused && seeked {
		h.syncSessionsNow(ctx, "davyflix_progress_seek")
	}
}
