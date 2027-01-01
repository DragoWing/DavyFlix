package resolver

import (
	"context"
	"strings"
	"sync"

	"github.com/Silo-Server/silo-server/internal/davyflixstreams"
)

// DavyFlix: tell internal/davyflixstreams what each listing answered, for the
// "Not available" label. AIOStreams reports a source that failed or timed out as
// an entry without a playable URL, so an answer without streams that holds such
// an entry says nothing about the title.

// davyflixUnclearAnswers holds the cache keys whose last answer had no stream
// but did report an error.
type davyflixUnclearAnswers struct{ keys sync.Map }

func (u *davyflixUnclearAnswers) note(cacheKey string, playable int, entries []StreamCandidate) {
	if playable == 0 && davyflixReportsError(entries) {
		u.keys.Store(cacheKey, struct{}{})
		return
	}
	u.keys.Delete(cacheKey)
}

func davyflixReportsError(entries []StreamCandidate) bool {
	for _, entry := range entries {
		text := strings.ToLower(entry.Name + "\n" + entry.Title + "\n" + entry.Description)
		for _, marker := range []string{"❌", "🔴", "error", "timeout", "timed out", "failed", "rate limit", "too many requests"} {
			if strings.Contains(text, marker) {
				return true
			}
		}
	}
	return false
}

func (r *Resolver) davyflixReportListing(ctx context.Context, virtualPath, cacheKey string, listed int) {
	answer := davyflixstreams.None
	if listed > 0 {
		answer = davyflixstreams.Found
	} else if _, unclear := r.davyflixUnclear.keys.Load(cacheKey); unclear {
		answer = davyflixstreams.Unclear
	}
	davyflixstreams.Default.Listed(ctx, virtualPath, answer)
}
