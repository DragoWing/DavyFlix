package main

import (
	"context"
	"strconv"
	"strings"

	"github.com/Silo-Server/silo-server/internal/markers"
	"github.com/Silo-Server/silo-server/internal/metadata/tmdb"
)

// davyflixVirtualMarkerIDLookup completes a virtual item's provider IDs
// through TMDB, so TheIntroDB can be asked by TVDB (its key) or TMDB ID: find
// the TMDB ID by IMDb or TVDB ID when it is missing, then read its
// external_ids for the IMDb and TVDB IDs.
func davyflixVirtualMarkerIDLookup(client *tmdb.Client) markers.VirtualIDLookup {
	if client == nil {
		return nil
	}
	return func(ctx context.Context, kind string, known markers.VirtualIDs) (markers.VirtualIDs, error) {
		found := markers.VirtualIDs{}
		tmdbID := strings.TrimSpace(known.TmdbID)
		if tmdbID == "" {
			for _, source := range []struct{ name, id string }{
				{tmdb.ExternalSourceIMDb, known.ImdbID},
				{tmdb.ExternalSourceTVDB, known.TvdbID},
			} {
				if strings.TrimSpace(source.id) == "" {
					continue
				}
				results, err := client.FindByExternalIDCached(ctx, source.name, source.id)
				if err != nil {
					return found, err
				}
				for _, result := range results {
					if result.MediaType == kind && result.ID > 0 {
						tmdbID = strconv.Itoa(result.ID)
						break
					}
				}
				if tmdbID != "" {
					break
				}
			}
			if tmdbID == "" {
				return found, nil
			}
			found.TmdbID = tmdbID
		}
		id, err := strconv.Atoi(tmdbID)
		if err != nil || id <= 0 {
			return found, nil
		}
		mediaType := "tv"
		if kind == "movie" {
			mediaType = "movie"
		}
		external, err := client.GetExternalIDs(ctx, mediaType, id)
		if err != nil {
			// Keep the TMDB ID found above; it is already usable.
			if found.TmdbID != "" {
				return found, nil
			}
			return found, err
		}
		if external != nil {
			found.ImdbID = strings.TrimSpace(external.IMDbID)
			if external.TVDBID > 0 {
				found.TvdbID = strconv.Itoa(external.TVDBID)
			}
		}
		return found, nil
	}
}
