package blobstore

import "github.com/Silo-Server/silo-server/internal/davyflixpaths"

// davyflixSameArtworkRoot reports whether a and b are both a brand's default
// artwork root (/var/lib/davyflix/artwork, /var/lib/vio/artwork or
// /var/lib/silo/artwork).
//
// DavyFlix: these are one location under three names. The image creates the
// davyflix one, older compose files mount the vio or silo one, and config
// opens whichever is mounted or holds artwork (davyflixpaths.LibDir). A
// recorded identity under one name therefore keeps matching when an operator
// moves the same host directory to another of these names; the store keeps
// the recorded identity, as it does for a root reached through a link.
func davyflixSameArtworkRoot(a, b string) bool {
	roots := davyflixpaths.LibDirs("artwork")
	return davyflixpaths.IsOneOf(a, roots) && davyflixpaths.IsOneOf(b, roots)
}
