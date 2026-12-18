package handlers

import (
	"context"
	"log/slog"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/nodesource"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// DavyFlix: virtual (AIOStreams) streams on light transcode nodes.
//
// Vio never sent a virtual stream to a transcode node: the start refused any
// virtual:// input ("unresolved virtual sources require an integrated transcode
// transport"), so every AIOStreams transcode fell back to the API server after
// a wasted node attempt. A light node reads the stream through the API
// server's relay instead (internal/transcodenode/davyflix_virtual_relay.go),
// so the start resolves the virtual source here and hands the node the
// loopback relay URL, which the node rebases onto its signed relay route.
//
// The relay registration stays live after a successful start: the node reads
// it for as long as the transcode runs, and the relay expires it on its own
// (24 hours, bounded entries). A failed start releases it.

// davyflixRemoteVirtualInputV3 resolves a virtual file for a remote transcode
// start. It returns an empty input for a local file, and also when no relay is
// configured, in which case the node start refuses the virtual path as before.
func (h *PlaybackHandler) davyflixRemoteVirtualInputV3(ctx context.Context, session *playback.Session, file *models.MediaFile, nodeURL string) (string, func(), *transportErrorV3) {
	if h == nil || file == nil || session == nil || !isVirtualPlaybackFile(file) || h.RemoteStreamRelay == nil {
		return "", nil, nil
	}
	owner := effectiveVirtualOwner(file.VirtualOwnerInstallationID, session.VirtualSourceOwnerInstallationID)
	resolved, cleanup, err := h.ResolveVirtualTransportInput(ctx, file.FilePath, owner, session.UserID, session.ProfileID)
	if cleanup == nil {
		cleanup = func() {}
	}
	if err != nil {
		cleanup()
		return "", nil, &transportErrorV3{
			reason:    virtualSourceUnavailableReasonV3,
			message:   "The virtual source could not be resolved for the transcode node.",
			retryable: true,
			cause:     err,
		}
	}
	if _, ok := nodesource.IsRelaySourceURL(resolved.URL); !ok {
		// Only a relay URL can be rebased onto the node's signed route; any
		// other input would reach the provider from the node directly.
		cleanup()
		return "", nil, nil
	}
	slog.InfoContext(ctx, "davyflix: transcode node reads a virtual stream through the relay",
		"component", "api", "session", session.ID, "file_id", file.ID, "virtual_uri", file.FilePath,
		"node", nodeURL)
	return resolved.URL, cleanup, nil
}
