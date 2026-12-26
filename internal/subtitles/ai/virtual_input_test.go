package ai

import (
	"context"
	"errors"
	"testing"

	"github.com/Silo-Server/silo-server/internal/models"
)

type fakeVirtualInput struct {
	url      string
	err      error
	released int
}

func (f *fakeVirtualInput) ResolveVirtualDownloadInput(context.Context, *models.MediaFile) (string, func(), error) {
	return f.url, func() { f.released++ }, f.err
}

// A transcription job on a virtual (streamed) row must hand ffmpeg the
// resolved relay URL, never the `virtual://` URI, release the relay
// registration afterwards, and fail with the stream reason when the stream
// cannot be resolved.
func TestRunTranscribeResolvesVirtualInput(t *testing.T) {
	virtualFile := func() *models.MediaFile {
		return &models.MediaFile{ID: 10, FilePath: "virtual://movie/tt0000001", Container: "virtual", Duration: 180}
	}
	cases := []struct {
		name         string
		resolver     *fakeVirtualInput
		wantPath     string
		wantFailure  string
		wantReleased int
	}{
		{name: "resolved", resolver: &fakeVirtualInput{url: "http://127.0.0.1:8080/source/tok/stream"}, wantPath: "http://127.0.0.1:8080/source/tok/stream", wantReleased: 1},
		{name: "resolve error", resolver: &fakeVirtualInput{err: errors.New("no candidates")}, wantFailure: failureVirtualStream, wantReleased: 1},
		{name: "no resolver", wantFailure: failureVirtualStream},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			transcriber := &chunkedTranscriber{detected: "en", chunks: [][]SubtitleCue{{testCue(0, "hello")}}}
			repo := &recordingRepo{}
			svc := newRunTranscribeServiceWithFile(repo, nil, transcriber, &recordingSubtitleStore{}, nil, Config{}, virtualFile())
			if tc.resolver != nil {
				svc.SetVirtualInputResolver(tc.resolver)
			}

			svc.runTranscribe(context.Background(), &Job{ID: 1, MediaFileID: 10, Kind: JobKindTranscribe, SourceIndex: -1})

			gotFailure := ""
			if len(repo.failures) > 0 {
				gotFailure = repo.failures[0].message
			}
			if len(repo.failures) > 1 || gotFailure != tc.wantFailure {
				t.Fatalf("failures = %#v, want %q", repo.failures, tc.wantFailure)
			}
			if transcriber.lastReq.FilePath != tc.wantPath || transcriber.lastReq.AudioTrackIndex != 0 {
				t.Fatalf("transcriber got path %q track %d, want %q track 0",
					transcriber.lastReq.FilePath, transcriber.lastReq.AudioTrackIndex, tc.wantPath)
			}
			if tc.resolver != nil && tc.resolver.released != tc.wantReleased {
				t.Fatalf("relay released %d times, want %d", tc.resolver.released, tc.wantReleased)
			}
		})
	}
}

type virtualInputFunc func(context.Context, *models.MediaFile) (string, func(), error)

func (f virtualInputFunc) ResolveVirtualDownloadInput(ctx context.Context, file *models.MediaFile) (string, func(), error) {
	return f(ctx, file)
}
