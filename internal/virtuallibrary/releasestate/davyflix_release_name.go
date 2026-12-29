package releasestate

import (
	"regexp"

	"github.com/Silo-Server/silo-server/internal/virtuallibrary/releaseidentity"
)

// davyflixTitleYear is what sets a release name apart from a mere quality:
// the year of a film, or the season and episode.
var (
	davyflixTitleYear = regexp.MustCompile(`(?:19|20)\d\d|s\d\d?e\d\d?`)
	davyflixQuality   = regexp.MustCompile(`\d{3,4}p|4k|uhd|hd$`)
)

// davyflixNamesRelease reports whether name can tell one title from another. A
// provider's own key passes; a name with a quality but no year or episode does
// not.
//
// AIOStreams can be set to name each stream after its quality only, such as
// "1080p". Under such a name every film of about the same size counted as one
// release here: once one had been checked, all others were "completed" and were
// never checked before a start, and one that failed marked them all. A name like
// that is no identity, so nothing is recorded or found under it.
func davyflixNamesRelease(name string) bool {
	name = releaseidentity.CanonicalName(name)
	return davyflixTitleYear.MatchString(name) || !davyflixQuality.MatchString(name)
}
