package transcodenode

import (
	"errors"
	"time"

	"github.com/Silo-Server/silo-server/internal/nodesource"
)

// DavyFlix: virtual (AIOStreams) streams on transcode nodes.
//
// The core hands a virtual stream to a node as its own loopback relay URL
// (http://127.0.0.1:<port>/source/<token>/<name>), which only the core can
// open. The node rebases it onto the core's relay route,
// {SILO_CORE_URL}/api/internal/nodes/relay/source/<token>/<name>, signed with
// its own key (nodesource.RelayURL); the core verifies the signature and
// serves the same resolved stream (internal/api/davyflix_node_routes.go).

var (
	errVirtualRelay        = errors.New("not an approved virtual stream")
	errNodeIdentityUnknown = errors.New("node identity unavailable")
)

// SetCoreURL sets the core URL a virtual stream's relay URL is rebased onto.
// It must be called during construction.
func (s *Server) SetCoreURL(coreURL string) {
	s.coreURL = coreURL
}

// virtualRelayInput rebases path onto the core when it is a virtual stream's
// relay URL. ok is false for any other input.
func (s *Server) virtualRelayInput(path string) (input string, ok bool, err error) {
	relayPath, ok := nodesource.IsRelaySourceURL(path)
	if !ok {
		return "", false, nil
	}
	nodeID, known := 0, false
	if s.runtime != nil {
		nodeID, known = s.runtime.NodeRowID()
	}
	if !known {
		return "", true, errNodeIdentityUnknown
	}
	input, err = nodesource.RelayURL(s.coreURL, nodeID, s.nodeKey, relayPath, time.Now())
	if err != nil {
		return "", true, errVirtualRelay
	}
	return input, true, nil
}
