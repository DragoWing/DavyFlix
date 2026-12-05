package handlers

import (
	"github.com/Silo-Server/silo-server/internal/nodeauth/nodeauthtest"
)

// testNodeKeys signs a test handler's calls to transcode nodes, as the router
// wires the real handler with the node credential registry.
var testNodeKeys = nodeauthtest.SameKey("test-secret")

// newKeyedPlaybackHandler is NewPlaybackHandler with node keys wired.
func newKeyedPlaybackHandler(sessions SessionManagerInterface, opts ...FilePathResolver) *PlaybackHandler {
	h := NewPlaybackHandler(sessions, opts...)
	h.NodeKeys = testNodeKeys
	return h
}
