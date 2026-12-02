package handlers

import (
	"context"
	"errors"
	"testing"

	"github.com/Silo-Server/silo-server/internal/rootcheck"
)

func TestApplyVirtualCatalogCheck(t *testing.T) {
	t.Parallel()

	paths := []string{"virtual://movies", "/media/tv", "virtual://series"}
	missing := rootcheck.Result{ErrorCode: rootcheck.ErrCodeNotFound}

	calls := 0
	h := &LibraryHandler{VirtualCatalogCheck: func(context.Context) error {
		calls++
		return errors.New("request streaming provider manifest failed")
	}}
	probes := []rootcheck.Result{{Reachable: true}, missing, {Reachable: true}}
	h.applyVirtualCatalogCheck(context.Background(), paths, probes)
	if calls != 1 {
		t.Fatalf("addon checked %d times, want once", calls)
	}
	for _, i := range []int{0, 2} {
		if probes[i].Reachable || probes[i].ErrorCode != errCodeCatalogUnreachable {
			t.Errorf("virtual root %d = %+v, want catalog_unreachable", i, probes[i])
		}
	}
	if probes[1] != missing {
		t.Errorf("filesystem root changed to %+v", probes[1])
	}

	h.VirtualCatalogCheck = func(context.Context) error { return nil }
	probes = []rootcheck.Result{{ErrorCode: rootcheck.ErrCodeNotFound}, missing, {}}
	h.applyVirtualCatalogCheck(context.Background(), paths, probes)
	if !probes[0].Reachable || !probes[2].Reachable || probes[1] != missing {
		t.Fatalf("healthy addon: probes = %+v", probes)
	}
}
