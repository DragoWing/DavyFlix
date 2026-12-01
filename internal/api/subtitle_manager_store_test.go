package api

import (
	"testing"

	"github.com/Silo-Server/silo-server/internal/blobstore"
)

// A server on local storage (no S3 bucket) must still get a subtitle manager,
// or the AI subtitle service is never built and the player's status probe
// reports AI subtitles off regardless of the admin toggles.
func TestSubtitleManagerStoreFallsBackToLocalAssets(t *testing.T) {
	local, err := blobstore.NewFilesystem(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if got := subtitleManagerStore(nil, local); got != blobstore.Store(local) {
		t.Fatalf("store without S3 = %v, want the local assets store", got)
	}
	if got := subtitleManagerStore(nil, nil); got != nil {
		t.Fatalf("store without S3 or assets = %v, want nil", got)
	}
}
