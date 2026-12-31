package apiv2

import (
	"net/http"
	"strings"
	"testing"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// The request lines of a play name its playback session, so "View logs" in the
// playback history finds them. Heartbeats only do when they fail.
func TestDavyFlixPlaybackRequestsAreLoggedUnderTheirSession(t *testing.T) {
	const session = "44444444-4444-4444-8444-444444444444"
	deps, _ := catalogDeps(t)
	fake := &fakePlaybackService{response: playback.DecisionResponseV3{SessionID: session}, mutation: handlers.PlaybackMutationView{Outcome: "applied"}}
	deps.Playback = fake
	deps.PlaybackMedia = &PlaybackMediaHandlers{Original: http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })}
	h := newTestHandler(t, deps)
	logs := captureLogs(t)

	progress := playbackJSON(t, map[string]any{"installation_id": playbackTestInstallation, "sequence": 1, "position": 3, "is_paused": false})
	refused := &handlers.PlaybackOperationError{Status: http.StatusConflict, Code: "progress_conflict", Message: "conflict"}
	for _, tc := range []struct {
		name, method, path, body string
		err                      error
		want                     bool
	}{
		{"start", http.MethodPost, "/playback/start", playbackJSON(t, playbackStartFixture(t)), nil, true},
		{"stream", http.MethodGet, "/stream/" + session, "", nil, true},
		{"stop", http.MethodDelete, "/playback/" + session, playbackJSON(t, map[string]any{"installation_id": playbackTestInstallation, "stop_id": playbackTestStop}), nil, true},
		{"progress", http.MethodPost, "/playback/" + session + "/progress", progress, nil, false},
		{"refused progress", http.MethodPost, "/playback/" + session + "/progress", progress, refused, true},
	} {
		logs.Reset()
		fake.err = tc.err
		rec := do(t, h, tc.method, Prefix+tc.path, tc.body, viewerHeaders())
		if (rec.Code >= http.StatusBadRequest) != (tc.err != nil) {
			t.Fatalf("%s: status %d %s", tc.name, rec.Code, rec.Body.String())
		}
		if got := strings.Contains(logs.String(), `"playback_session_id":"`+session+`"`); got != tc.want {
			t.Errorf("%s: filed under the session = %v, want %v: %s", tc.name, got, tc.want, logs.String())
		}
	}
}
