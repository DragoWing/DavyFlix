package requests

import (
	"context"
	"testing"
	"time"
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
		"target fkey": {`create target: ERROR: insert or update on table "media_request_targets" violates foreign key constraint "media_request_targets_integration_id_fkey" (SQLSTATE 23503)`, true},
		"no metadata": {`evaluate virtual media: no metadata found from any provider`, true},
		"other":       {`Radarr returned 500`, false},
	}
	for id, tc := range cases {
		store.requests[id] = &Request{ID: id, MediaType: MediaTypeMovie, TMDBID: len(id), Status: StatusApproved, Outcome: OutcomeFailed, LastError: tc.lastError}
	}
	// An approved request still retrying a fixed error loses its backoff.
	next := time.Now().Add(time.Hour)
	store.requests["retrying"] = &Request{ID: "retrying", MediaType: MediaTypeMovie, TMDBID: 99, Status: StatusApproved, Outcome: OutcomeActive,
		SubmitAttempts: 4, NextSubmitAt: &next, LastError: cases["target fkey"].lastError}
	svc := newTestService(store)
	if got := svc.reopenFixedVirtualFailures(context.Background()); got != 4 {
		t.Fatalf("reopened %d requests, want 4", got)
	}
	if r := store.requests["retrying"]; r.NextSubmitAt != nil || r.SubmitAttempts != 0 {
		t.Errorf("approved request kept its backoff: attempts=%d next=%v", r.SubmitAttempts, r.NextSubmitAt)
	}
	for id, tc := range cases {
		req := store.requests[id]
		if reopened := req.Outcome == OutcomeActive && req.Status == StatusApproved; reopened != tc.reopen {
			t.Errorf("%s: outcome=%s status=%s, want reopened=%v", id, req.Outcome, req.Status, tc.reopen)
		}
	}
}
