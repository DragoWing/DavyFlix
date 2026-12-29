package handlers

import (
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

// historyPlayOutcome is where the play recorded for session got to and
// whether it counts as completed in the admin history.
//
// DavyFlix fork: upstream judges only the position the session stopped at. A
// film that ran to its end and was then started again, or rewound, in the same
// player stopped near the beginning, so a play of 1h 22m of 1h 22m was listed
// as partial. The furthest position reached by playing (never by seeking)
// counts as well, and is then the position the row records.
//
// sampled is false for an expired session whose attempt accepted no progress:
// its position is only where it was asked to start.
func historyPlayOutcome(session *playback.Session, duration float64, thresholds userstore.ProgressThresholds, sampled bool) (position float64, completed bool) {
	if sampled && userstore.IsWatchedPosition(session.Position, duration, thresholds) {
		return session.Position, true
	}
	if furthest := session.Watch.FurthestPosition; furthest > session.Position &&
		userstore.IsWatchedPosition(furthest, duration, thresholds) {
		return furthest, true
	}
	return session.Position, false
}
