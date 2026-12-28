package handlers

import (
	"context"
	"errors"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
)

// DavyFlix: a start plans on what a stream really contains.
//
// Upstream gives the probe of an unchecked virtual stream three seconds, or
// moves it behind the start, and plans on what the listing says meanwhile. What
// the listing leaves out is filled in with defaults (Matroska, H.264, AAC, an
// assumed profile and bitrate), so a stream the device plays as it is got a
// transcode on the first press of Play and direct play on the second, once the
// probe was in.
//
// With DavyFlixProbeBeforeStart the start waits for the probe as long as its
// resolve budget lasts. A probe that is still running then answers the
// retryable 503 of an exhausted budget: the probe carries on in the shared
// cache, and the client's next attempt finds its result.

// davyflixMustProbe reports a row whose stored tracks were never measured, so
// the fast paths that plan on them may not serve it.
func (h *PlaybackHandler) davyflixMustProbe(file *models.MediaFile) bool {
	return h.DavyFlixProbeBeforeStart && (file == nil || file.ProbeUpdatedAt == nil)
}

// davyflixStartProbeBudget gives a start's probe the whole resolve budget; the
// context it runs under already holds what is left of that.
func (h *PlaybackHandler) davyflixStartProbeBudget(budget time.Duration, startPath bool) time.Duration {
	if h.DavyFlixProbeBeforeStart && startPath {
		return max(budget, virtualStartResolveBudget)
	}
	return budget
}

// davyflixProbeStillRunning reports a start's probe that ran out of time, which
// says nothing about the stream.
func (h *PlaybackHandler) davyflixProbeStillRunning(probeErr error, startPath bool) bool {
	return h.DavyFlixProbeBeforeStart && startPath && errors.Is(probeErr, context.DeadlineExceeded)
}

// davyflixRetrySoon lets the client ask again after a second: the probe it
// waited for is still running, and the next attempt joins it.
func (h *PlaybackHandler) davyflixRetrySoon(err *PlaybackOperationError) *PlaybackOperationError {
	if h.DavyFlixProbeBeforeStart && err != nil {
		err.RetryAfter = 1
	}
	return err
}
