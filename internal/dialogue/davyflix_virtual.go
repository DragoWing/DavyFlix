package dialogue

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/Silo-Server/silo-server/internal/models"
)

// DavyFlix: a library here is mostly virtual:// rows, each one release an
// addon serves from a debrid account. Their embedded subtitles are read
// through the stream relay, a few kilobytes per line, and never by reading the
// whole release.

// VirtualInputResolver resolves a virtual:// row to an input the subtitle index
// can read: the stream relay's loopback URL. cleanup releases it.
// *handlers.PlaybackHandler implements it.
type VirtualInputResolver interface {
	ResolveVirtualDownloadInput(ctx context.Context, file *models.MediaFile) (inputPath string, cleanup func(), err error)
}

// errNoVirtualInput is a virtual row on a server that cannot open its stream.
var errNoVirtualInput = errors.New("the virtual stream cannot be opened")

func isVirtualFile(file *models.MediaFile) bool {
	return file.ResolvedVirtualProvenance() != models.VirtualProvenanceLocal
}

// virtualIdentity identifies a virtual row by the release it names. The probe
// at playback start rewrites the row's hash, size, duration and modification
// time, which would make every stored transcript and recap stale.
func virtualIdentity(file *models.MediaFile) Identity {
	return Identity{FileHash: "virtual:" + strings.TrimSpace(file.EditionRaw)}
}

// input is the path file's embedded tracks are read from. cleanup is never nil.
func (b *Builder) input(ctx context.Context, file *models.MediaFile) (string, func(), error) {
	noop := func() {}
	if !isVirtualFile(file) {
		return file.FilePath, noop, nil
	}
	if b.cfg.Virtual == nil {
		return "", noop, errNoVirtualInput
	}
	path, cleanup, err := b.cfg.Virtual.ResolveVirtualDownloadInput(ctx, file)
	if cleanup == nil {
		cleanup = noop
	}
	if err == nil && strings.TrimSpace(path) == "" {
		err = errNoVirtualInput
	}
	if err != nil {
		cleanup()
		return "", noop, fmt.Errorf("open virtual stream: %w", err)
	}
	return path, cleanup, nil
}

// indexesPictures reports whether the index may find PGS packets in file: it
// reads them from Matroska only. A virtual row may not know its container.
func indexesPictures(file *models.MediaFile) bool {
	if file.Container == "mkv" {
		return true
	}
	if !isVirtualFile(file) {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(file.Container)) {
	case "", "virtual", "matroska", "matroska,webm":
		return true
	}
	return false
}
