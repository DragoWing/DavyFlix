package transcodenode

import (
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/nodecontrol"
	"github.com/Silo-Server/silo-server/internal/nodesource"
)

// A lost transcode is rebuilt from what the core answers, never from the
// relay's token: the node passes the token on unread and maps each refusal.
func TestReconstructAsksTheCore(t *testing.T) {
	const sessionID = "sess-core"
	const transportID = sessionID + "-plan1234-abcd1234"
	for _, tc := range []struct {
		name    string
		refuse  error
		wantErr error
	}{
		{name: "unknown transport", refuse: refusal(http.StatusNotFound, nodecontrol.ResolveNotFound)},
		{name: "invalid token", refuse: refusal(http.StatusUnauthorized, nodecontrol.ResolveInvalidToken)},
		{name: "denied session", refuse: refusal(http.StatusForbidden, nodecontrol.ResolveDenied), wantErr: errReconstructDenied},
		{name: "stopped session", refuse: refusal(http.StatusGone, nodecontrol.ResolveStopped), wantErr: errReconstructDenied},
		{name: "core unreachable", refuse: errors.New("connection refused"), wantErr: errReconstructUnavailable},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s := newTestServer(t)
			core := &fakeCore{}
			s.core = core
			core.refuse(transportID, tc.refuse)
			session, err := s.reconstructFromToken(requestWithToken(transportID, "relay-token"), transportID, 5)
			if session != nil || !errors.Is(err, tc.wantErr) || (tc.wantErr == nil && err != nil) {
				t.Fatalf("reconstruct = (%v, %v), want (nil, %v)", session, err, tc.wantErr)
			}
			calls := core.resolveCalls()
			if len(calls) != 1 || calls[0].StreamToken != "relay-token" || calls[0].Purpose != nodecontrol.ResolvePurposeHLS {
				t.Fatalf("resolve calls = %+v, want one HLS resolve carrying the relay token", calls)
			}
		})
	}
}

// A rebuilt session runs the core's recipe on the core's grant and files its
// bytes under the playback session the core named.
func TestReconstructRunsTheCoresRecipe(t *testing.T) {
	const sessionID = "sess-core-rebuild"
	const transportID = sessionID + "-plan1234-abcd1234"
	s := newLoopingFFmpegServer(t)
	core := &fakeCore{}
	s.core = core
	card := *nativeTransportCard(sessionID, transportID)
	resolution := resolutionOf(card)
	resolution.SourceGrant = "/media/granted.mkv"
	core.resolve(transportID, resolution)

	session, err := s.reconstructFromToken(requestWithToken(transportID, ""), transportID, 5)
	if err != nil || session == nil {
		t.Fatalf("reconstruct = (%v, %v), want the session rebuilt", session, err)
	}
	t.Cleanup(func() { _ = session.CloseProcess() })
	if got := session.Opts().InputPath; got != "/media/granted.mkv" {
		t.Fatalf("input = %q, want the granted source", got)
	}
	if got := s.playbackSessionID(transportID); got != sessionID {
		t.Fatalf("telemetry session = %q, want %q", got, sessionID)
	}
	if open := sourcesOf(s).open(); len(open) != 1 {
		t.Fatalf("open sources = %d, want the session holding its grant", len(open))
	}
}

// DavyFlix: a virtual (AIOStreams) stream's loopback relay URL is rebased
// onto the core's relay route and signed with this node's key; it needs the
// node's registered id to sign.
func TestVirtualRelayInputRebasesOntoTheCore(t *testing.T) {
	runtime := newTestRuntime(&config.Config{})
	s := &Server{runtime: runtime, nodeKey: "snk1_7_node-key"}
	s.SetCoreURL("https://core.example")
	const loopback = "http://127.0.0.1:41234/source/tok123/movie.mkv"

	if _, ok, err := s.virtualRelayInput(loopback); !ok || !errors.Is(err, errNodeIdentityUnknown) {
		t.Fatalf("unregistered node: ok=%v err=%v, want errNodeIdentityUnknown", ok, err)
	}
	runtime.nodeID = 7
	input, ok, err := s.virtualRelayInput(loopback)
	if !ok || err != nil {
		t.Fatalf("rebase: ok=%v err=%v", ok, err)
	}
	u, err := url.Parse(input)
	if err != nil || u.Host != "core.example" || !strings.HasSuffix(u.Path, "/source/tok123/movie.mkv") {
		t.Fatalf("rebased input = %q, want the core's relay route", input)
	}
	relayPath := strings.TrimPrefix(u.EscapedPath(), nodesource.PathVirtualRelay)
	if id, valid := nodesource.VerifyRelayRequest(relayPath, u.Query(), func(int) (string, error) { return "snk1_7_node-key", nil }, time.Now()); !valid || id != 7 {
		t.Fatalf("core verification = (%d, %v), want node 7", id, valid)
	}
	if _, ok, _ := s.virtualRelayInput("/media/movie.mkv"); ok {
		t.Fatal("a library path was treated as a virtual stream")
	}
}
