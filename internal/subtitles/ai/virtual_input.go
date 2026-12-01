package ai

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Silo-Server/silo-server/internal/models"
)

// VirtualInputResolver turns a zero-storage virtual catalog row (a
// `virtual://` provider URI such as an AIOStreams / Real-Debrid / StremThru
// release) into an input ffmpeg can read: the loopback stream-relay URL the
// playback and download paths use. cleanup releases the relay registration.
// Satisfied by *handlers.PlaybackHandler (ResolveVirtualDownloadInput).
type VirtualInputResolver interface {
	ResolveVirtualDownloadInput(ctx context.Context, file *models.MediaFile) (inputPath string, cleanup func(), err error)
}

// errVirtualInputUnavailable is returned when a virtual file needs resolving
// and no resolver is wired (playback disabled) or the provider has no stream.
var errVirtualInputUnavailable = errors.New("virtual stream is unavailable for AI subtitles")

// failureVirtualStream is the viewer-facing reason for errVirtualInputUnavailable.
const failureVirtualStream = "The stream for this title couldn't be opened for AI subtitles. Start playback again or try another release."

func init() { publicFailureReasons[failureVirtualStream] = true }

// SetVirtualInputResolver lets transcription and embedded-subtitle
// translation read virtual (streamed) files. Without it those jobs fail on a
// virtual file because ffmpeg cannot open a `virtual://` URI.
func (s *Service) SetVirtualInputResolver(resolver VirtualInputResolver) {
	s.virtualInput = resolver
}

// isVirtualFile reports a catalog row backed by a provider URI instead of
// bytes on disk.
func isVirtualFile(file *models.MediaFile) bool {
	if file == nil {
		return false
	}
	return strings.HasPrefix(strings.ToLower(strings.TrimSpace(file.FilePath)), "virtual://") ||
		strings.EqualFold(strings.TrimSpace(file.Container), "virtual")
}

// mediaInput returns the path ffmpeg should open for file: the file path for
// a local file, or a freshly resolved relay URL for a virtual one. cleanup is
// never nil.
func (s *Service) mediaInput(ctx context.Context, file *models.MediaFile) (string, func(), error) {
	noop := func() {}
	if !isVirtualFile(file) {
		return file.FilePath, noop, nil
	}
	if s.virtualInput == nil {
		return "", noop, errVirtualInputUnavailable
	}
	input, cleanup, err := s.virtualInput.ResolveVirtualDownloadInput(ctx, file)
	if cleanup == nil {
		cleanup = noop
	}
	if err != nil {
		cleanup()
		return "", noop, fmt.Errorf("%w: %w", errVirtualInputUnavailable, err)
	}
	if strings.TrimSpace(input) == "" {
		cleanup()
		return "", noop, errVirtualInputUnavailable
	}
	return input, cleanup, nil
}
