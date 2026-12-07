package resolver

import "context"

// DavyFlix: empty and failed provider answers are never remembered against a
// playback start. storeCandidateCache drops empty answers instead of caching
// them for negativeCacheTTL, and a start-path listing (WithStartPathListing)
// ignores the providerFailureBackoff another listing recorded, so pressing Play
// always gets a fresh AIOStreams answer. Background sweeps keep the backoff.
func davyflixStartPathSkipsFailureBackoff(ctx context.Context) bool {
	return IsStartPathListing(ctx)
}
