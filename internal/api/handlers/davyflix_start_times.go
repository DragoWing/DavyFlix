package handlers

import (
	"cmp"
	"context"
	"errors"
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
func (h *PlaybackHandler) davyflixRecordStart(r *http.Request, trace *davyflixstarts.Trace, attemptID string, decision playback.DecisionResponseV3, refused error, timings *playbackStartTimingsV3, live bool) {
	start, ok := trace.Finish()
	if !ok || attemptID == "" {
		return
	}
	start.AttemptID, start.SessionID = attemptID, decision.SessionID
	start.At, start.Live = time.Now(), live
	start.Server = time.Since(timings.started)
	start.Steps = append(davyflixStartSteps(timings.attrs), trace.Checks()...)
	start.Client = strings.TrimSpace(r.Header.Get("X-Silo-Client"))
	if claims := apimw.GetClaims(r.Context()); claims != nil {
		start.UserID = claims.UserID
	}
	ctx := context.WithoutCancel(r.Context())
	// Read the handler's lookups here, not in the goroutine, which outlives the
	// request.
	files, names := h.fileResolver, davyflixTitleNames{items: h.DavyFlixTitleLookup, episodes: h.EpisodeLookup}
	fileID := 0
	if plan := decision.PlaybackPlan; plan != nil {
		if start.SessionID == "" {
			start.SessionID = plan.SessionID
		}
		fileID = plan.EffectiveMediaFileID
		start.FileID = fileID
		start.Delivery, start.Reason = string(plan.Delivery), plan.DecisionReason
		start.Video = davyflixVideoFacts(plan.Source)
	} else {
		start.Reason = davyflixRefusal(decision.Terminal, refused)
	}
	if names.items == nil {
		davyflixstarts.Default.Add(start)
		return
	}
	go func() {
		lookupCtx, cancel := context.WithTimeout(ctx, davyflixTitleLookupTimeout)
		defer cancel()
		start.Title = names.title(lookupCtx, start.ContentID)
		if fileID != 0 && files != nil {
			if file, err := files.GetByID(lookupCtx, fileID); err == nil && file != nil {
				start.Version, start.Resolution, start.Size = davyflixVersionName(file), file.Resolution, file.FileSize
			}
		}
		davyflixstarts.Default.Add(start)
	}()
}

// davyflixRefusal says why a start got no plan.
func davyflixRefusal(terminal *playback.TerminalV3, err error) string {
	if terminal != nil {
		return strings.TrimSuffix(terminal.Reason+": "+cmp.Or(terminal.Detail, terminal.Message), ": ")
	}
	if refused, ok := errors.AsType[*PlaybackOperationError](err); ok {
		return fmt.Sprintf("%s (%d): %s", refused.Code, refused.Status, refused.Message)
	}
	if err != nil {
		return "internal error" // its text may hold a provider URL
	}
	return ""
}

// davyflixVideoFacts describes a source's picture in a few words.
func davyflixVideoFacts(source playback.SourceDescriptorV3) string {
	facts := source.VideoCodec
	if source.DVProfile > 0 {
		facts += fmt.Sprintf(", dolby vision profile %d", source.DVProfile)
		if source.DVBLCompatID > 0 {
			facts += fmt.Sprintf(".%d", source.DVBLCompatID)
		}
	} else if source.DynamicRange != "" {
		facts += ", " + source.DynamicRange
	}
	return facts
}

// davyflixStepMin leaves out the stages that say nothing about a slow start.
const davyflixStepMin = 100 * time.Millisecond

// davyflixStartSteps reads the stages from the attributes of the start's timing
// line in the log ("planning_ms", 12).
func davyflixStartSteps(attrs []any) []davyflixstarts.Step {
	var steps []davyflixstarts.Step
	for i := 0; i+1 < len(attrs); i += 2 {
		name, _ := attrs[i].(string)
		ms, _ := attrs[i+1].(int64)
		if took := time.Duration(ms) * time.Millisecond; took >= davyflixStepMin {
			steps = append(steps, davyflixstarts.Step{Name: strings.TrimSuffix(name, "_ms"), Took: took})
		}
	}
	return steps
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

type davyflixTitleNames struct {
	items    PlaybackItemLookup
	episodes PlaybackEpisodeLookup
}

func (n davyflixTitleNames) title(ctx context.Context, contentID string) string {
	if n.episodes != nil {
		if ep, err := n.episodes.GetByID(ctx, contentID); err == nil && ep != nil {
			return strings.TrimSpace(fmt.Sprintf("%s S%02dE%02d", n.itemTitle(ctx, ep.SeriesID), ep.SeasonNumber, ep.EpisodeNumber))
		}
	}
	return n.itemTitle(ctx, contentID)
}

func (n davyflixTitleNames) itemTitle(ctx context.Context, contentID string) string {
	if contentID == "" {
		return ""
	}
	item, err := n.items.GetByID(ctx, contentID)
	if err != nil || item == nil {
		return ""
	}
	return item.Title
}
