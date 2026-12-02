package handlers

import (
	"context"

	"github.com/Silo-Server/silo-server/internal/rootcheck"
)

// errCodeCatalogUnreachable marks a virtual:// root whose catalog addon did
// not answer the mount check.
const errCodeCatalogUnreachable = "catalog_unreachable"

// applyVirtualCatalogCheck replaces the probe result of every virtual:// root
// with the catalog addon's reachability: a virtual root has no directory to
// stat, so it is unreachable only when the addon does not answer. The addon
// is checked once per call. DavyFlix fork.
func (h *LibraryHandler) applyVirtualCatalogCheck(ctx context.Context, paths []string, probes []rootcheck.Result) {
	if h == nil || h.VirtualCatalogCheck == nil {
		return
	}
	checked := false
	var result rootcheck.Result
	for i, path := range paths {
		if i >= len(probes) || !rootcheck.IsVirtualRootPath(path) {
			continue
		}
		if !checked {
			checked = true
			result = rootcheck.Result{Reachable: true}
			if err := h.VirtualCatalogCheck(ctx); err != nil {
				result = rootcheck.Result{
					ErrorCode:    errCodeCatalogUnreachable,
					ErrorMessage: "Catalog addon unreachable: " + err.Error(),
				}
			}
		}
		probes[i] = result
	}
}
