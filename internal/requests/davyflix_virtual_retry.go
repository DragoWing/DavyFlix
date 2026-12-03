package requests

import (
	"context"
	"log/slog"
	"strings"
	"sync"
)

// DavyFlix: requests for the virtual library (AIOStreams) used to fail for
// two reasons this fork has since fixed: the monitor wrote its state file and
// a ".silo-monitor-*.tmp" next to it in the container's read-only working
// directory ("permission denied"), and the virtual router did not declare
// that it takes seasons, so a request for the missing seasons of a series in
// the library failed with "cannot fetch only the missing seasons". Requests
// that failed that way are reopened once per process, on the first reconcile
// pass, so they go through without an admin pressing Retry on each.

// fixedVirtualFailureMarkers match the last_error of a request that failed
// for one of those reasons.
var fixedVirtualFailureMarkers = []string{
	".silo-monitor-",
	"persist monitored media",
	"virtual-library-monitored",
	"cannot fetch only the missing seasons",
}

// retriedFixedVirtualFailures makes the reopen run once per process.
var retriedFixedVirtualFailures sync.Once

// isFixedVirtualFailure reports whether a failed request's error is one of
// the fixed virtual-library failures.
func isFixedVirtualFailure(lastError string) bool {
	msg := strings.ToLower(lastError)
	for _, marker := range fixedVirtualFailureMarkers {
		if strings.Contains(msg, marker) {
			return true
		}
	}
	return false
}

// reopenFixedVirtualFailures reopens every failed request whose error is a
// fixed virtual-library failure. The reconcile pass that follows submits
// them. It returns how many it reopened.
func (s *Service) reopenFixedVirtualFailures(ctx context.Context) int {
	const pageSize = 100
	var ids []string
	for offset := 0; offset < 10*pageSize; offset += pageSize {
		page, err := s.store.ListAdmin(ctx, ListFilter{Outcome: OutcomeFailed, Limit: pageSize, Offset: offset})
		if err != nil {
			slog.WarnContext(ctx, "requests: list failed requests to retry", "component", "requests", "err", err)
			return 0
		}
		for _, req := range page {
			if req != nil && isFixedVirtualFailure(req.LastError) {
				ids = append(ids, req.ID)
			}
		}
		if len(page) < pageSize {
			break
		}
	}
	reopened := 0
	for _, id := range ids {
		if _, err := s.store.ReopenFailed(ctx, id, Viewer{IsAdmin: true}); err != nil {
			slog.WarnContext(ctx, "requests: reopen failed virtual request", "component", "requests", "request_id", id, "err", err)
			continue
		}
		reopened++
	}
	if reopened > 0 {
		slog.InfoContext(ctx, "requests: reopened virtual-library requests that failed before the fix", "component", "requests", "count", reopened)
	}
	return reopened
}
