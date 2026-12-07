package handlers

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/virtuallibrary"
)

// TestDavyFlixAutoStartRotatesPastUnavailableCandidate pins the fallback the
// Vio sync removed: an automatic start whose first AIOStreams candidate cannot
// be resolved tries the next one instead of answering "The virtual source
// could not be resolved for playback." Session-bound and explicit picks keep
// stopping (TestPinnedCandidateUnavailableStopsWithoutRotating).
func TestDavyFlixAutoStartRotatesPastUnavailableCandidate(t *testing.T) {
	const (
		neutralURI = "virtual://movie/tt-auto"
		deadURI    = "virtual://movie/tt-auto?result=dead"
		liveURI    = "virtual://movie/tt-auto?result=live"
	)
	var resolved []string
	h := &PlaybackHandler{
		PlaybackConfig: func() config.PlaybackConfig {
			return config.PlaybackConfig{MaxVirtualFailoverAttempts: 3}
		},
		VirtualPlaybackStreamLister: VirtualPlaybackStreamListerFunc(func(_ context.Context, _ string, _ int, _ string, _ int) ([]VirtualPlaybackStream, error) {
			return []VirtualPlaybackStream{
				{ID: "dead", URI: deadURI, Resolution: "2160p"},
				{ID: "live", URI: liveURI, Resolution: "1080p"},
			}, nil
		}),
		VirtualMediaDetailedResolver: VirtualMediaDetailedResolverFunc(func(_ context.Context, path string, _ int, _ int, _ string, _ bool, _ []string, _ string) (ResolvedVirtualMedia, error) {
			resolved = append(resolved, path)
			if path == deadURI {
				return ResolvedVirtualMedia{}, fmt.Errorf("link failed validation: %w", virtuallibrary.ErrPinnedCandidateUnavailable)
			}
			return ResolvedVirtualMedia{URL: "http://localhost:8080/live.mkv", URI: path}, nil
		}),
		VirtualPlaybackResolver: VirtualPlaybackResolverFunc(func(_ context.Context, path string, _ int, _ string, _ int) (string, error) {
			return "http://localhost:8080/" + virtualResultCandidateID(path) + ".mkv", nil
		}),
	}
	file := &models.MediaFile{ID: 31, ContentID: "movie-tt-auto", FilePath: neutralURI, VirtualOwnerInstallationID: 5}
	req := httptest.NewRequest(http.MethodPost, "/api/v2/playback/start", nil)

	got, err := h.resolveVirtualPlaybackSource(req, file, "profile-1", true, nil, "", "", 0, false, virtualResolveOptionsV3{})
	if err != nil {
		t.Fatalf("automatic start failed instead of rotating: %v (resolved %v)", err, resolved)
	}
	if got.URI != liveURI {
		t.Fatalf("served %q, want the next working candidate %q (resolved %v)", got.URI, liveURI, resolved)
	}
}
