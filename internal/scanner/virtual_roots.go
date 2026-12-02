package scanner

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/rootcheck"
)

// DavyFlix: virtual libraries (virtual://movies, virtual://series) list
// titles from a catalog addon such as AIOStreams. Their roots are not
// directories, so the scanner never walks or probes them; filepath.Clean
// would also turn virtual://series into virtual:/series and report it as a
// missing mount. A virtual-only library is healthy when its addon answers.
// Virtual rows are already exempt from missing-marking and the trash sweep.

// virtualCatalogWarningPrefix starts the dead_root message a scan records
// when the addon does not answer.
const virtualCatalogWarningPrefix = "Virtual library catalog addon unreachable"

// SetVirtualCatalogCheck installs the reachability check for the catalog
// addon behind virtual library roots. Nil treats virtual roots as healthy.
func (s *Scanner) SetVirtualCatalogCheck(check func(context.Context) error) {
	if s != nil {
		s.virtualCatalogCheck = check
	}
}

// splitVirtualRoots drops virtual roots from paths and reports whether any
// were present.
func splitVirtualRoots(paths []string) ([]string, bool) {
	var virtual bool
	out := paths[:0:0]
	for _, path := range paths {
		if rootcheck.IsVirtualRootPath(path) {
			virtual = true
			continue
		}
		out = append(out, path)
	}
	return out, virtual
}

// checkVirtualOnlyFolder replaces the filesystem scan of a library whose
// roots are all virtual. It records a dead_root warning only when the addon
// does not answer, and otherwise clears any root warning a scan left behind.
func (s *Scanner) checkVirtualOnlyFolder(ctx context.Context, folderID int) (*ScanResult, error) {
	warning, err := s.scanWarningBeforeWalk(ctx, folderID, true)
	if err != nil {
		return nil, err
	}
	if s.folderRepo == nil {
		return &ScanResult{}, nil
	}
	if s.virtualCatalogCheck != nil {
		if checkErr := s.virtualCatalogCheck(ctx); checkErr != nil {
			slog.WarnContext(ctx, "scanner: virtual library catalog addon unreachable", "component", "scanner",
				"folder_id", folderID,
				"error", checkErr,
			)
			message := fmt.Sprintf("%s: %v. Its titles stay in the library; nothing is removed.", virtualCatalogWarningPrefix, checkErr)
			if err := s.folderRepo.SetScanWarning(ctx, folderID, "dead_root", message, time.Now().UTC()); err != nil {
				return nil, fmt.Errorf("recording virtual catalog warning for folder %d: %w", folderID, err)
			}
			return &ScanResult{}, nil
		}
	}
	if warning.Code != nil {
		if err := s.folderRepo.UpdateScanWarningIfUnchanged(ctx, folderID, warning, catalog.ScanWarning{}); err != nil {
			return nil, fmt.Errorf("clearing scan warning for virtual folder %d: %w", folderID, err)
		}
	}
	return &ScanResult{}, nil
}
