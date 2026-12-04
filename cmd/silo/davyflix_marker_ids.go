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
			id, err := davyflixFindTMDBID(ctx, client, kind, known)
			if err != nil || id == "" {
				return found, err
			}
			tmdbID = id
			found.TmdbID = id
		}
		id, _ := strconv.Atoi(tmdbID)
		if id <= 0 {
			return found, nil
		}
		mediaType := "tv"
		if kind == markers.VirtualKindMovie {
			mediaType = markers.VirtualKindMovie
		}
		external, err := client.GetExternalIDs(ctx, mediaType, id)
		if err != nil && found.TmdbID == "" {
			return found, err
		}
		// A failed external_ids read keeps the TMDB ID found above.
		if err == nil && external != nil {
			found.ImdbID = strings.TrimSpace(external.IMDbID)
			if external.TVDBID > 0 {
				found.TvdbID = strconv.Itoa(external.TVDBID)
			}
		}
		return found, nil
	}
}

// davyflixFindTMDBID finds kind's TMDB ID by its IMDb ID, then its TVDB ID.
func davyflixFindTMDBID(ctx context.Context, client *tmdb.Client, kind string, known markers.VirtualIDs) (string, error) {
	for _, source := range []struct{ name, id string }{
		{tmdb.ExternalSourceIMDb, known.ImdbID},
		{tmdb.ExternalSourceTVDB, known.TvdbID},
	} {
		if strings.TrimSpace(source.id) == "" {
			continue
		}
		results, err := client.FindByExternalIDCached(ctx, source.name, source.id)
		if err != nil {
			return "", err
		}
		for _, result := range results {
			if result.MediaType == kind && result.ID > 0 {
				return strconv.Itoa(result.ID), nil
			}
		}
	}
	return "", nil
}
