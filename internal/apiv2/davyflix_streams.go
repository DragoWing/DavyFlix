package apiv2

import (
	"github.com/Silo-Server/silo-server/internal/davyflixstreams"
	"github.com/Silo-Server/silo-server/internal/models"
)

// davyflixOverlayOf is catalogOverlayOf, except that a title no source offers a
// stream of only says that: its other badges come from placeholder files that
// name a quality nobody can play (DavyFlix fork).
func davyflixOverlayOf(contentID string, o *models.OverlaySummary) *CatalogItemOverlay {
	if davyflixstreams.Default.Unavailable(contentID) {
		return &CatalogItemOverlay{DavyFlixUnavailable: true}
	}
	return catalogOverlayOf(o)
}
