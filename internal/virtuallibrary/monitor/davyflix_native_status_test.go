package monitor

import (
	"context"
	"testing"
)

// TestDavyFlixRefreshNativeStatusWithoutAltmount pins that a server without
// AltMount (AIOStreams/debrid only) answers the start path's native refresh as
// a no-op. An error here makes the playback start refuse every unprobed
// AIOStreams version that names a release.
func TestDavyFlixRefreshNativeStatusWithoutAltmount(t *testing.T) {
	m := New(nil, nil, nil, nil)
	if err := m.RefreshNativeStatus(context.Background()); err != nil {
		t.Fatalf("RefreshNativeStatus without AltMount = %v, want nil", err)
	}
}
