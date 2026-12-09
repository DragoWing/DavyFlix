package handlers

import (
	"context"
	"math"
	"sync"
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
	davyflixProgressMu    sync.Mutex
	davyflixProgressMarks = map[string]davyflixProgressMark{}
	davyflixProgressCalls uint64
)

// davyflixSeeked records the sample and reports whether it jumped.
func davyflixSeeked(sessionID string, position float64, paused bool, now time.Time) bool {
	if sessionID == "" || math.IsNaN(position) || math.IsInf(position, 0) {
		return false
	}
	davyflixProgressMu.Lock()
	mark, ok := davyflixProgressMarks[sessionID]
	davyflixProgressMarks[sessionID] = davyflixProgressMark{position: position, paused: paused, at: now}
	davyflixProgressCalls++
	if davyflixProgressCalls%512 == 0 {
		davyflixForgetOldProgressMarksLocked(now)
	}
	davyflixProgressMu.Unlock()
	if !ok {
		return false
	}
	expected := mark.position
	if !mark.paused {
		expected += now.Sub(mark.at).Seconds()
	}
	return math.Abs(position-expected) > davyflixSeekToleranceSeconds
}

// davyflixForgetOldProgressMarksLocked drops sessions that stopped reporting.
func davyflixForgetOldProgressMarksLocked(now time.Time) {
	for id, mark := range davyflixProgressMarks {
		if now.Sub(mark.at) > 30*time.Minute {
			delete(davyflixProgressMarks, id)
		}
	}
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
