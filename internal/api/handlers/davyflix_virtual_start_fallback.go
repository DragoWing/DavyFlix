package handlers

// DavyFlix: an automatic virtual (AIOStreams) start must always fall back to a
// working stream, and a start that still fails names its exact cause in the
// server log. See CLAUDE.md "Audiotaal bij AIOStreams-streams" and
// docs/architecture/fork-divergence.md.

import (
	"context"
	"errors"
	"log/slog"

	"github.com/Silo-Server/silo-server/internal/logredact"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/virtuallibrary"
	"github.com/Silo-Server/silo-server/internal/virtuallibrary/resolver"
)

// davyflixPinnedSelection reports whether the resolve serves one release the
// viewer or the session is bound to. Only then may the candidate loop stop at
// virtuallibrary.ErrPinnedCandidateUnavailable. Upstream stopped on every
// start, so an automatic start (Android TV, the default version) whose first
// AIOStreams link failed never tried the next stream and ended in "The virtual
// source could not be resolved for playback."
func davyflixPinnedSelection(options virtualResolveOptionsV3, explicitSelection bool) bool {
	return options.sessionBound || explicitSelection
}

// davyflixVirtualStartFailureCause names why a virtual start found no stream,
// in words an operator can act on.
func davyflixVirtualStartFailureCause(err error) string {
	switch {
	case err == nil:
		return probeFingerprintUnset // "none"
	case errors.Is(err, context.DeadlineExceeded):
		return "provider_timeout"
	case errors.Is(err, resolver.ErrProviderUnavailable):
		return "provider_unavailable"
	case errors.Is(err, virtuallibrary.ErrPinnedCandidateUnavailable):
		return "selected_stream_unavailable"
	case errors.Is(err, virtuallibrary.ErrPersistedCandidateTrusted):
		return "selected_stream_delisted"
	case errors.Is(err, errVirtualCandidateVerdictUnknown):
		return "candidate_verdict_unknown"
	case errors.Is(err, errVirtualSelectedReleaseCannotPlay):
		return "selected_release_cannot_play"
	case errors.Is(err, errVirtualSelectedReleaseUnverified):
		return "selected_release_unverified"
	case errors.Is(err, errOfferedCandidateUnavailable):
		return "offered_release_unavailable"
	default:
		return "unclassified"
	}
}

// logDavyflixVirtualStartUnresolved writes one warning with the exact reason a
// virtual start answered a terminal instead of a stream.
func logDavyflixVirtualStartUnresolved(ctx context.Context, file *models.MediaFile, req playback.StartRequestV3, terminal playback.DecisionResponseV3, resolveErr error) {
	attrs := []any{
		virtualEvidenceLogKeyComponent, virtualEvidenceLogValueAPI, "signal", "davyflix_virtual_start_unresolved",
		"cause", davyflixVirtualStartFailureCause(resolveErr),
		"file_selection", string(req.FileSelection),
		virtualEvidenceLogKeyError, logredact.SanitizeURLError(resolveErr),
	}
	if file != nil {
		attrs = append(attrs,
			"file_id", file.ID, "content_id", file.ContentID, "episode_id", file.EpisodeID,
			"release", file.ProviderReleaseName)
	}
	if terminal.Terminal != nil {
		attrs = append(attrs, "terminal_reason", terminal.Terminal.Reason, "terminal_message", terminal.Terminal.Message)
	}
	slog.WarnContext(ctx, "davyflix: virtual playback start found no playable stream", attrs...)
}
