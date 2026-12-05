package jellycompat

import (
	"github.com/Silo-Server/silo-server/internal/nodeauth"
	"github.com/Silo-Server/silo-server/internal/nodeauth/nodeauthtest"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// keyedTestTranscodeManager is a transcode manager that signs its calls to
// transcode nodes, as NewPlaybackHandler wires the real one with the node
// keys (every node call is signed with the node's own key).
func keyedTestTranscodeManager() *playback.TranscodeManager {
	tm := playback.NewTranscodeManager()
	tm.NodeKeysFn = func() nodeauth.Keyring { return nodeauthtest.SameKey("test-secret") }
	return tm
}
