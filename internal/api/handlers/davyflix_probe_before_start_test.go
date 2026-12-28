package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
)

// The listing calls the stream H.264, the file holds HEVC. A start of a row
// that was never probed must plan on the file, and a probe that outlives the
// start must not be replaced by the listing's guess: that guess is what turned
// a first Play into a transcode.
func TestDavyFlixStartPlansOnTheProbedStream(t *testing.T) {
	const uri = "virtual://movie/tt-probe-first?result=cand-1"
	for _, tc := range []struct {
		name     string
		finishes bool
	}{
		{name: "probe finishes", finishes: true},
		{name: "probe still running"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			key := virtualProbeFailureKey(uri, 5)
			virtualProbeFailures.clear(key)
			t.Cleanup(func() { virtualProbeFailures.clear(key) })
			stored := &models.MediaFile{
				ID: 451, ContentID: "movie-probe-first", FilePath: uri, Container: "virtual", VirtualOwnerInstallationID: 5,
			}
			h := virtualProbeGateCandidateHandler(stored,
				VirtualPlaybackStreamListerFunc(func(context.Context, string, int, string, int) ([]VirtualPlaybackStream, error) {
					return []VirtualPlaybackStream{{ID: "cand-1", URI: uri, Resolution: "1080p", CodecVideo: "h264", CodecAudio: "aac", Container: "mkv"}}, nil
				}),
				func(ctx context.Context, _ string, f *models.MediaFile) (*models.MediaFile, error) {
					if !tc.finishes {
						<-ctx.Done()
						return f, ctx.Err()
					}
					f.VideoTracks = []models.VideoTrack{{Codec: "hevc", Width: 1920, Height: 1080}}
					f.AudioTracks = []models.AudioTrack{{Codec: "eac3", Channels: 6, Language: "eng"}}
					f.CodecVideo, f.CodecAudio, f.Resolution, f.Container = "hevc", "eac3", "1080p", "mkv"
					return f, nil
				},
				func(context.Context, models.VirtualFilePersistArgs) (int64, error) { return 1, nil })
			h.DavyFlixProbeBeforeStart = true

			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			if !tc.finishes {
				ctx, cancel = context.WithTimeout(ctx, 200*time.Millisecond)
				defer cancel()
			}
			req := httptest.NewRequest(http.MethodPost, "/api/v2/playback/start", nil).WithContext(ctx)
			file := *stored
			resolved, err := h.resolveVirtualPlaybackSource(req, &file, "profile-1", true, nil, "", "", 0, false)
			if !tc.finishes {
				if !errors.Is(err, context.DeadlineExceeded) {
					t.Fatalf("a running probe answered %+v, %v; want a retryable deadline", resolved.File, err)
				}
				return
			}
			if err != nil {
				t.Fatalf("resolveVirtualPlaybackSource: %v", err)
			}
			if resolved.Provenance != ProbeProvenanceVerified || resolved.File.CodecVideo != "hevc" {
				t.Fatalf("planned on %q (%s), want the probed hevc stream", resolved.File.CodecVideo, resolved.Provenance)
			}
		})
	}
}
