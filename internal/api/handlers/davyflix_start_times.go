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
func (h *PlaybackHandler) davyflixRecordStart(r *http.Request, trace *davyflixstarts.Trace, attemptID string, took time.Duration) {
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
		davyflixstarts.Default.Add(start)
	}()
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
	if h.ItemLookup == nil || contentID == "" {
		return ""
	}
	item, err := h.ItemLookup.GetByID(ctx, contentID)
	if err != nil || item == nil {
		return ""
	}
	return item.Title
}
