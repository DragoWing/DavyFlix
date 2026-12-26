package playback

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Silo-Server/silo-server/internal/nodeauth"
	"github.com/Silo-Server/silo-server/internal/nodeauth/nodeauthtest"
)

// A remote output-bound read reaches the node signed with the node's key.
func TestRemoteOutputBoundIsSigned(t *testing.T) {
	t.Parallel()

	var gotAuth string
	node := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		_, _ = w.Write([]byte(`{"output_bound":true}`))
	}))
	defer node.Close()

	m := NewTranscodeManager()
	m.NodeKeysFn = func() nodeauth.Keyring { return nodeauthtest.SameKey("node-key") }
	bound, err := m.RemoteOutputBound(context.Background(), "transport-1", node.URL)
	if err != nil {
		t.Fatalf("RemoteOutputBound: %v", err)
	}
	if !bound {
		t.Error("bound = false, want true")
	}
	if gotAuth == "" {
		t.Error("the read went out unsigned")
	}
}
