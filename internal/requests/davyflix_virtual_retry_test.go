package requests

import (
	"context"
	"testing"
)

// Requests that failed on the fixed virtual-library errors come back as
// approved for the next reconcile pass; other failures stay failed.
func TestReopenFixedVirtualFailures(t *testing.T) {
	store := newFakeStore()
	cases := map[string]struct {
		lastError string
		reopen    bool
	}{
		"monitor tmp": {`evaluate: persist monitored media: open .silo-monitor-123.tmp: permission denied`, true},
		"seasons":     {`The request backend cannot fetch only the missing seasons of a series already in the library: its plugin would add the whole series`, true},
		"other":       {`Radarr returned 500`, false},
	}
	for id, tc := range cases {
		store.requests[id] = &Request{ID: id, MediaType: MediaTypeMovie, TMDBID: len(id), Status: StatusApproved, Outcome: OutcomeFailed, LastError: tc.lastError}
	}
	svc := newTestService(store)
	if got := svc.reopenFixedVirtualFailures(context.Background()); got != 2 {
		t.Fatalf("reopened %d requests, want 2", got)
	}
	for id, tc := range cases {
		req := store.requests[id]
		if reopened := req.Outcome == OutcomeActive && req.Status == StatusApproved; reopened != tc.reopen {
			t.Errorf("%s: outcome=%s status=%s, want reopened=%v", id, req.Outcome, req.Status, tc.reopen)
		}
	}
}
