package transcodenode

import (
	"errors"
	"log/slog"
	"net/http"

	"github.com/Silo-Server/silo-server/internal/httpheader"
	"github.com/Silo-Server/silo-server/internal/nodecontrol"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// sessionIdentity is the playback session a transcode serves, as the start
// request or the core's resolution named it.
type sessionIdentity struct {
	playbackSessionID string
}

// Rebuild failures a lost HLS session's request answers: a session the core
// denied, or a core it could not ask.
var (
	errReconstructDenied      = errors.New("transcode session denied")
	errReconstructUnavailable = errors.New("transcode recipe authority unavailable")
)

// reconstructFromToken rebuilds a session this node lost (it restarted) from
// the recipe the core resolves for it. The relay's stream token goes to the
// core unread: the core verifies it, checks the session's deny marker, falls
// back to the recipe it stored at transcode start, and grants the recipe's
// input. A transport the core does not know is (nil, nil), a 404.
func (s *Server) reconstructFromToken(r *http.Request, sessionID string, requestedSegment int) (*playback.TranscodeSession, error) {
	if s.core == nil {
		return nil, nil
	}
	// Cheap early refusal; spawnReconstruct re-checks under the lifecycle lock.
	if s.transcodeStopped(sessionID) {
		return nil, errTranscodeStopped
	}
	v, err, _ := s.reconstructGroup.Do(sessionID, func() (any, error) {
		// A concurrent reconstruct (or a fresh start) may already have registered the
		// session; serve it rather than spawning a duplicate ffmpeg.
		s.mu.RLock()
		existing, ok := s.sessions[sessionID]
		s.mu.RUnlock()
		if ok {
			return existing, nil
		}
		resolution, err := s.core.Resolve(r.Context(), nodecontrol.ResolveRequest{
			TransportID: sessionID,
			Purpose:     nodecontrol.ResolvePurposeHLS,
			StreamToken: httpheader.GetStreamToken(r.Header),
		})
		if err != nil {
			switch nodecontrol.Reason(err) {
			case nodecontrol.ResolveNotFound, nodecontrol.ResolveInvalidToken, nodecontrol.ResolveWrongRoute, nodecontrol.ResolveSourceChanged:
				return (*playback.TranscodeSession)(nil), nil
			case nodecontrol.ResolveDenied, nodecontrol.ResolveStopped:
				return nil, errReconstructDenied
			}
			slog.WarnContext(r.Context(), "transcode node reconstruct: recipe unavailable", "component", "transcodenode", "error", err,
				"session", sessionID, "playback_session_id", sessionID)
			return nil, errReconstructUnavailable
		}
		card := resolution.Recipe
		if !recipeServesTransport(card, sessionID) || !recipeIsComplete(card) {
			return (*playback.TranscodeSession)(nil), nil
		}
		return s.spawnReconstruct(r, sessionID, requestedSegment, card, resolution.SourceGrant)
	})
	if session, _ := v.(*playback.TranscodeSession); session != nil {
		return session, nil
	}
	return nil, err
}

// writeReconstructFailure answers a request for a lost session that could not
// be rebuilt.
func writeReconstructFailure(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errReconstructDenied), errors.Is(err, errTranscodeStopped):
		writeStreamDenied(w)
	case errors.Is(err, errReconstructUnavailable):
		http.Error(w, "recipe authority unavailable", http.StatusServiceUnavailable)
	case err != nil && isToneMapRecipeError(err):
		writeToneMapRecipeError(w, err)
	default:
		http.Error(w, "session not found", http.StatusNotFound)
	}
}
