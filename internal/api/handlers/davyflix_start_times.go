package handlers

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/davyflixstarts"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// DavyFlix: keep the time each start of a virtual title took (Admin →
// Insights; see internal/davyflixstarts).

const davyflixTitleLookupTimeout = 5 * time.Second

// davyflixTraceStart reports the provider work of one resolution.
func (t *virtualResolveTrace) davyflixTraceStart(ctx context.Context, file *models.MediaFile) {
	contentID := file.ContentID
	if file.EpisodeID != "" {
		contentID = file.EpisodeID
	}
	davyflixstarts.Resolved(ctx, contentID, t.list+t.fetch, t.resolve+t.fallback, t.probe,
		t.fetchCalls == 0 && !t.probeRan)
}

// davyflixRecordStart stores a finished start and names its title afterwards,
// so the lookup costs the viewer nothing.
func (h *PlaybackHandler) davyflixRecordStart(r *http.Request, trace *davyflixstarts.Trace, attemptID string, plan *playback.PlanV3, took time.Duration) {
	start, ok := trace.Finish()
	if !ok || attemptID == "" {
		return
	}
	start.AttemptID = attemptID
	start.At = time.Now()
	start.Server = took
	start.Client = strings.TrimSpace(r.Header.Get("X-Silo-Client"))
	if claims := apimw.GetClaims(r.Context()); claims != nil {
		start.UserID = claims.UserID
	}
	ctx := context.WithoutCancel(r.Context())
	go func() {
		lookupCtx, cancel := context.WithTimeout(ctx, davyflixTitleLookupTimeout)
		defer cancel()
		start.Title = h.davyflixTitle(lookupCtx, start.ContentID)
		if plan != nil && h.fileResolver != nil {
			if file, err := h.fileResolver.GetByID(lookupCtx, plan.EffectiveMediaFileID); err == nil && file != nil {
				start.Version, start.Resolution, start.Size = davyflixVersionName(file), file.Resolution, file.FileSize
			}
		}
		davyflixstarts.Default.Add(start)
	}()
}

// davyflixVersionName is the release a file holds, on one line. A provider may
// advertise a release as several lines of text.
func davyflixVersionName(file *models.MediaFile) string {
	for _, name := range []string{file.ProviderReleaseName, file.EditionRaw, file.ReleaseName} {
		if name = strings.Join(strings.Fields(name), " "); name != "" {
			return name
		}
	}
	return ""
}

func (h *PlaybackHandler) davyflixTitle(ctx context.Context, contentID string) string {
	if h.EpisodeLookup != nil {
		if ep, err := h.EpisodeLookup.GetByID(ctx, contentID); err == nil && ep != nil {
			return strings.TrimSpace(fmt.Sprintf("%s S%02dE%02d", h.davyflixItemTitle(ctx, ep.SeriesID), ep.SeasonNumber, ep.EpisodeNumber))
		}
	}
	return h.davyflixItemTitle(ctx, contentID)
}

func (h *PlaybackHandler) davyflixItemTitle(ctx context.Context, contentID string) string {
	if h.DavyFlixTitleLookup == nil || contentID == "" {
		return ""
	}
	item, err := h.DavyFlixTitleLookup.GetByID(ctx, contentID)
	if err != nil || item == nil {
		return ""
	}
	return item.Title
}
