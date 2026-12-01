package api

import (
	"github.com/Silo-Server/silo-server/internal/blobstore"
	"github.com/Silo-Server/silo-server/internal/s3client"
)

// subtitleManagerStore picks where the subtitle manager writes downloaded and
// AI-generated tracks: the public S3 bucket when one is configured, otherwise
// the assets blob store the player already reads stored subtitles from.
//
// DavyFlix: upstream builds the manager only with S3, so a server on local
// storage had no subtitle manager and therefore no AI subtitle service; the
// status probe then reported AI subtitles off whatever the admin toggles said.
func subtitleManagerStore(s3Public *s3client.Client, assets blobstore.Store) blobstore.Store {
	if s3Public != nil {
		return blobstore.NewS3(s3Public)
	}
	return assets
}
