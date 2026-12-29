package catalog

import (
	"slices"

	"github.com/Silo-Server/silo-server/internal/access"
)

// davyflixPreparedVersionsFirst moves a version whose tracks were already read
// ahead of the unread ones, because it starts faster, but never ahead of a
// playable version with a higher resolution. Upstream's
// partitionPreparedVersions had no such limit: a 720p release that played once
// became the default over the 1080p release the provider lists first.
func davyflixPreparedVersionsFirst(versions []FileVersion) []FileVersion {
	ordered := slices.Clone(versions)
	for i, version := range ordered {
		if !versionInventoryPrepared(version) {
			continue
		}
		to := i
		for j := i - 1; j >= 0; j-- {
			ahead := ordered[j]
			prepared := versionInventoryPrepared(ahead)
			playable := !ahead.Failed && (ahead.Available == nil || *ahead.Available)
			higher := access.CompareQuality(ahead.Resolution, version.Resolution)
			if (playable && higher > 0) || (prepared && higher == 0) {
				break
			}
			if !prepared {
				to = j
			}
		}
		if to < i {
			ordered = slices.Insert(slices.Delete(ordered, i, i+1), to, version)
		}
	}
	return ordered
}
