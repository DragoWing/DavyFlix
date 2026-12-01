package api

import (
	"context"

	"github.com/Silo-Server/silo-server/internal/blobstore"
	"github.com/Silo-Server/silo-server/internal/s3client"
	"github.com/Silo-Server/silo-server/internal/subtitles"
	"github.com/Silo-Server/silo-server/internal/subtitles/opensubtitles"
	"github.com/Silo-Server/silo-server/internal/subtitles/subdl"
	"github.com/Silo-Server/silo-server/internal/subtitles/subsource"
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

// registerSubtitleProviders loads the provider configs from the database and
// registers each enabled, fully configured provider with the manager.
func registerSubtitleProviders(ctx context.Context, repo *subtitles.PgRepository, manager *subtitles.Manager) {
	// Load provider configs from DB and register enabled providers.
	providerConfigs, _ := repo.ListProviderConfigs(ctx)
	for _, cfg := range providerConfigs {
		if !cfg.Enabled {
			continue
		}
		switch cfg.ProviderName {
		case "opensubtitles":
			if cfg.Username == "" || cfg.Password == "" {
				continue
			}
			manager.RegisterProvider(opensubtitles.New(opensubtitles.Config{
				Username: cfg.Username,
				Password: cfg.Password,
			}))
		case "subdl":
			if cfg.APIKey == "" {
				continue
			}
			manager.RegisterProvider(subdl.New(subdl.Config{APIKey: cfg.APIKey}))
		case "subsource":
			if cfg.APIKey == "" {
				continue
			}
			manager.RegisterProvider(subsource.New(subsource.Config{APIKey: cfg.APIKey}))
		}
	}
}
