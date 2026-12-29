package handlers

import (
	"context"

	"github.com/Silo-Server/silo-server/internal/models"
)

// DavyFlix fork: a play of a file without a known duration can still count as
// watched.
//
// A virtual (AIOStreams) row is often stopped before its probe has stored a
// duration. With duration 0 neither the percentage nor the end tail can
// apply, so such plays stayed partial ("of 0m" in the admin history) and
// never left Continue Watching. The catalog runtime of the episode or title
// stands in until the file has its own duration. See "Watched near the end"
// in docs/architecture/fork-divergence.md.

// progressDurationSeconds is the duration the watched rule measures a play of
// file against: the file's own, else the catalog runtime, else 0.
func (h *PlaybackHandler) progressDurationSeconds(ctx context.Context, file *models.MediaFile) float64 {
	if file == nil {
		return 0
	}
	if file.Duration > 0 {
		return float64(file.Duration)
	}
	if minutes := h.virtualExpectedRuntimeMinutes(ctx, file); minutes > 0 {
		return float64(minutes) * 60
	}
	// ItemLookup is not wired in this fork, so the lookup above only knows
	// episodes. Without a duration a film showed up in Continue Watching from
	// its first second and could never count as watched.
	if file.EpisodeID == "" && file.ContentID != "" && h.DavyFlixTitleLookup != nil {
		if item, err := h.DavyFlixTitleLookup.GetByID(ctx, file.ContentID); err == nil && item != nil && item.Runtime > 0 {
			return float64(item.Runtime) * 60
		}
	}
	return 0
}
