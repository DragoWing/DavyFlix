package transcodenode

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/nodesource"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// DavyFlix light transcode node.
//
// A light node (MODE=transcode with SILO_CORE_URL and SILO_NODE_KEY, see
// cmd/silo/davyflix_light_node.go) holds no database, Redis or shared secret.
// It takes its configuration from the main server (nodeconfig.Remote),
// verifies the main server's calls with its own key, and runs FFmpeg only on
// what the main server grants it:
//
//   - a local media file through a source grant (nodesource.Opener): read from
//     the node's own library mount, or, with source access "core", streamed
//     from the main server through a loopback relay on the node;
//   - a virtual (AIOStreams) stream through the main server's relay route,
//     with a URL the node signs with its own key (nodesource.RelayURL).
//
// A node that still holds the database approves its inputs against the
// catalog as before; nothing here changes it.

// RuntimeConfig is where the server takes its configuration from: the
// database watcher (*nodeconfig.Watcher) or, on a light node, the main
// server (*nodeconfig.Remote).
type RuntimeConfig interface {
	Config() *config.Config
	NodeDrainRequested() bool
	OnNodeDrainChange(fn func(requested bool))
	ForceReload(ctx context.Context) error
}

// SourceOpener opens a job's input with its grant and keeps the grant
// renewed until the source is closed. *nodesource.Opener implements it.
type SourceOpener interface {
	Open(ctx context.Context, grant string) (nodesource.Source, error)
}

// lightNode is what a light node needs to approve its inputs.
type lightNode struct {
	opener  SourceOpener
	coreURL string
	nodeKey string
	nodeID  func() (int, bool)
}

// SetLightNode turns this server into a light node: it verifies requests
// with nodeKey instead of the shared secret, and opens every job input
// through the main server at coreURL. nodeID returns the node's row id.
func (s *Server) SetLightNode(opener SourceOpener, coreURL, nodeKey string, nodeID func() (int, bool)) {
	s.light = &lightNode{opener: opener, coreURL: coreURL, nodeKey: nodeKey, nodeID: nodeID}
	s.nodeRowID = nodeID
}

// verificationKey is the key the main server's calls are verified with: the
// node's own key on a light node, the shared secret otherwise.
func (s *Server) verificationKey(cfg *config.Config) string {
	if s.light != nil {
		return s.light.nodeKey
	}
	if cfg == nil {
		return ""
	}
	return cfg.Auth.JWTSecret
}

// approveInput approves a job input and returns what FFmpeg opens, and a
// release the caller runs when the job ends. A node that holds the catalog
// checks path against it; a light node opens grant, or rebases a virtual
// relay URL onto the main server. When it returns false it has answered the
// request.
func (s *Server) approveInput(w http.ResponseWriter, r *http.Request, path, grant string) (string, func(), bool) {
	if s.light == nil {
		if !s.requireApprovedInputPath(w, r, path) {
			return "", nil, false
		}
		return path, func() {}, true
	}
	if relayPath, ok := nodesource.IsRelaySourceURL(path); ok {
		nodeID, known := s.light.nodeID()
		if !known {
			http.Error(w, "node identity unavailable", http.StatusServiceUnavailable)
			return "", nil, false
		}
		input, err := nodesource.RelayURL(s.light.coreURL, nodeID, s.light.nodeKey, relayPath, time.Now())
		if err != nil {
			http.Error(w, "input_path must be an approved stream", http.StatusBadRequest)
			return "", nil, false
		}
		return input, func() {}, true
	}
	if grant == "" {
		http.Error(w, "source_grant is required", http.StatusBadRequest)
		return "", nil, false
	}
	if s.light.opener == nil {
		http.Error(w, "source authority unavailable", http.StatusServiceUnavailable)
		return "", nil, false
	}
	source, err := s.light.opener.Open(r.Context(), grant)
	if err != nil {
		status, message := lightSourceFailure(r.Context(), err)
		http.Error(w, message, status)
		return "", nil, false
	}
	var once sync.Once
	return source.Input(), func() { once.Do(func() { _ = source.Close() }) }, true
}

// lightSourceFailure is how a job route answers a source it could not open:
// 400 when the job carries no grant or the main server refused it, 409 when
// this node's mount does not show the approved file (the caller runs the job
// elsewhere), 503 when the main server could not be asked.
func lightSourceFailure(ctx context.Context, err error) (int, string) {
	switch {
	case errors.Is(err, nodesource.ErrNoGrant):
		return http.StatusBadRequest, "source_grant is required"
	case errors.Is(err, nodesource.ErrMountMismatch):
		return http.StatusConflict, err.Error()
	}
	if statusErr, ok := errors.AsType[*nodesource.StatusError](err); ok && statusErr.Fatal() {
		slog.WarnContext(ctx, "main server refused a job's source", "component", "transcodenode", "error", err)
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
