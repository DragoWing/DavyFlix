package transcodenode

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"

	"github.com/Silo-Server/silo-server/internal/nodesource"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// errNoSourceOpener is a job on a node that was given no source access.
var errNoSourceOpener = errors.New("source authority unavailable")

// approveInput returns what FFmpeg opens for a job input, and a release the
// caller runs when the job ends. A local file opens only through the grant the
// job carries (nodesource.Opener): from this node's own library mount or, with
// source access "core", streamed from the core. A virtual stream's relay URL
// is rebased onto the core (DavyFlix, virtualRelayInput).
func (s *Server) approveInput(ctx context.Context, path, grant string) (string, func(), error) {
	if input, ok, err := s.virtualRelayInput(path); ok || err != nil {
		return input, func() {}, err
	}
	if grant == "" {
		return "", nil, nodesource.ErrNoGrant
	}
	if s.opener == nil {
		return "", nil, errNoSourceOpener
	}
	source, err := s.opener.Open(ctx, grant)
	if err != nil {
		return "", nil, err
	}
	var once sync.Once
	return source.Input(), func() { once.Do(func() { _ = source.Close() }) }, nil
}

// approveRequestInput is approveInput for a job route: when it returns false
// it has answered the request.
func (s *Server) approveRequestInput(w http.ResponseWriter, r *http.Request, path, grant string) (string, func(), bool) {
	input, release, err := s.approveInput(r.Context(), path, grant)
	if err != nil {
		status, message := sourceFailure(r.Context(), err)
		http.Error(w, message, status)
		return "", nil, false
	}
	return input, release, true
}

// sourceFailure is how a job route answers a source it could not open: 400
// when the job carries no grant or the core refused it, 409 when this node's
// mount does not show the approved file (the caller runs the job elsewhere),
// 503 when the core could not be asked.
func sourceFailure(ctx context.Context, err error) (status int, message string) {
	switch {
	case errors.Is(err, nodesource.ErrNoGrant):
		return http.StatusBadRequest, "source_grant is required"
	case errors.Is(err, nodesource.ErrMountMismatch):
		return http.StatusConflict, err.Error()
	case errors.Is(err, errVirtualRelay):
		return http.StatusBadRequest, "input_path must be an approved stream"
	case errors.Is(err, errNodeIdentityUnknown):
		return http.StatusServiceUnavailable, "node identity unavailable"
	}
	if statusErr, ok := errors.AsType[*nodesource.StatusError](err); ok && statusErr.Fatal() {
		slog.WarnContext(ctx, "the core refused a job's source", "component", "transcodenode", "error", err)
		return http.StatusBadRequest, "source_grant must name an approved media file"
	}
	slog.WarnContext(ctx, "open a job's source", "component", "transcodenode", "error", err)
	return http.StatusServiceUnavailable, "source authority unavailable"
}

// holdSessionSource ties release to session: it runs when the session is
// closed, whichever path closes it.
func (s *Server) holdSessionSource(session *playback.TranscodeSession, release func()) {
	if session == nil || release == nil {
		return
	}
	s.sourcesMu.Lock()
	if s.sessionSources == nil {
		s.sessionSources = make(map[*playback.TranscodeSession]func())
	}
	s.sessionSources[session] = release
	s.sourcesMu.Unlock()
}

// releaseSessionSource runs and forgets session's source release.
func (s *Server) releaseSessionSource(session *playback.TranscodeSession) {
	s.sourcesMu.Lock()
	release := s.sessionSources[session]
	delete(s.sessionSources, session)
	s.sourcesMu.Unlock()
	if release != nil {
		release()
	}
}
