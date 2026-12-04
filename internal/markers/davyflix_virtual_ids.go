package markers

// DavyFlix: online marker lookups (TheIntroDB) for virtual AIOStreams items.
//
// Virtual series and movies come from a Stremio catalog, so their media_items
// row often carries only the IMDb ID (or only TMDB), and their episode rows
// carry no provider IDs at all. Two things kept the "Skip intro" button away
// from those episodes:
//
//  1. The marker population identity hashed the file's duration, size and
//     hash. A virtual file gets those from the stream probe that runs at
//     playback start, at the same moment as the lazy marker lookup, so the
//     lookup's identity check failed ("marker file identity changed during
//     lookup") and its answer was thrown away; a new release on the next play
//     did it again. virtualMarkerFileIdentity leaves those volatile fields out
//     for virtual files: their markers belong to the episode, not to one
//     release's bytes.
//  2. A series without TVDB or TMDB ID could not be addressed in the numbering
//     TheIntroDB keys media by (TVDB). VirtualIDResolver fills missing series
//     IDs through TMDB (find by IMDb/TVDB ID, then external_ids), caches them
//     in memory, and tells the provider the episode follows TVDB numbering
//     (the order Cinemeta and TVMaze episodes use) unless the series records
//     another numbering source.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Silo-Server/silo-server/internal/models"
)

// isVirtualMarkerFile reports whether file is a virtual (stream-backed) file.
func isVirtualMarkerFile(file *models.MediaFile) bool {
	if file == nil {
		return false
	}
	return strings.HasPrefix(file.FilePath, "virtual://") || strings.EqualFold(file.Container, "virtual")
}

// virtualMarkerFileIdentity is models.MarkerFileIdentity, except that a
// virtual file is identified by its catalog position only.
func virtualMarkerFileIdentity(file *models.MediaFile) string {
	if !isVirtualMarkerFile(file) {
		return models.MarkerFileIdentity(file)
	}
	identity := fmt.Sprintf("virtual\x00%d\x00%q\x00%q\x00%q\x00%d\x00%d",
		file.ID, file.ContentID, file.EpisodeID, file.ExtraID, file.SeasonNumber, file.EpisodeNumber)
	hash := sha256.Sum256([]byte(identity))
	return hex.EncodeToString(hash[:])
}

// Kinds a VirtualIDLookup is asked for.
const (
	VirtualKindSeries = "series"
	VirtualKindMovie  = "movie"
)

// VirtualIDs are provider IDs found for a virtual item.
type VirtualIDs struct {
	TmdbID string
	ImdbID string
	TvdbID string
}

// VirtualIDLookup finds the IDs a virtual item lacks. kind is "series" or
// "movie"; known holds the IDs the catalog already has.
type VirtualIDLookup func(ctx context.Context, kind string, known VirtualIDs) (VirtualIDs, error)

// VirtualIDResolver wraps an ExternalIDResolver and completes the IDs of
// virtual items. Non-virtual files pass through unchanged.
type VirtualIDResolver struct {
	inner  ExternalIDResolver
	pool   *pgxpool.Pool
	lookup VirtualIDLookup
	now    func() time.Time

	mu    sync.Mutex
	cache map[string]virtualIDCacheEntry
}

type virtualIDCacheEntry struct {
	ids     VirtualIDs
	expires time.Time
}

const (
	virtualIDHitTTL  = 24 * time.Hour
	virtualIDMissTTL = time.Hour
	virtualIDTimeout = 8 * time.Second
	virtualIDMaxKeys = 4096
)

// NewVirtualIDResolver returns inner wrapped with the virtual ID fill.
func NewVirtualIDResolver(inner ExternalIDResolver, pool *pgxpool.Pool, lookup VirtualIDLookup) *VirtualIDResolver {
	return &VirtualIDResolver{inner: inner, pool: pool, lookup: lookup, now: time.Now, cache: make(map[string]virtualIDCacheEntry)}
}

// ResolveForFile implements ExternalIDResolver.
func (r *VirtualIDResolver) ResolveForFile(ctx context.Context, file *models.MediaFile) (ExternalIDs, error) {
	ids, err := r.inner.ResolveForFile(ctx, file)
	if err != nil || r.pool == nil || !isVirtualMarkerFile(file) {
		return ids, err
	}
	if ids.Kind != ItemKindEpisode && ids.Kind != ItemKindMovie {
		return ids, nil
	}
	var contentID, numbering string
	err = r.pool.QueryRow(ctx, `
		SELECT mi.content_id, COALESCE(mi.season_numbering_source, '')
		FROM media_files mf
		LEFT JOIN episodes e ON e.content_id = mf.episode_id
		JOIN media_items mi ON mi.content_id = COALESCE(e.series_id, mf.content_id)
		WHERE mf.id = $1`, file.ID).Scan(&contentID, &numbering)
	if err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return ids, nil
		}
		return ids, err
	}
	kind := VirtualKindSeries
	if ids.Kind == ItemKindMovie {
		kind = VirtualKindMovie
	}
	ids = r.complete(ctx, contentID, kind, ids)
	if ids.Kind == ItemKindEpisode && ids.EpisodeNumbering == "" {
		ids.EpisodeNumbering = virtualEpisodeNumbering(numbering, ids)
	}
	return ids, nil
}

// virtualEpisodeNumbering picks the numbering a virtual episode follows: the
// series' recorded source when its ID is known, else TVDB, the order
// Cinemeta and TVMaze episode lists use and the one TheIntroDB keys media by.
func virtualEpisodeNumbering(source string, ids ExternalIDs) string {
	switch strings.ToLower(strings.TrimSpace(source)) {
	case ExternalIDKeyTMDB:
		if ids.TmdbID != "" {
			return ExternalIDKeyTMDB
		}
	case ExternalIDKeyTVDB:
		if ids.TvdbID != "" {
			return ExternalIDKeyTVDB
		}
	}
	if ids.TvdbID != "" {
		return ExternalIDKeyTVDB
	}
	return ""
}

// complete fills the IDs ids lacks. The answer is cached per item, also when
// the lookup fails, so the two resolves of one population pass agree.
func (r *VirtualIDResolver) complete(ctx context.Context, contentID, kind string, ids ExternalIDs) ExternalIDs {
	if r.lookup == nil || (ids.TmdbID != "" && ids.ImdbID != "" && ids.TvdbID != "") || !ids.HasAnyID() {
		return ids
	}
	known := VirtualIDs{TmdbID: ids.TmdbID, ImdbID: ids.ImdbID, TvdbID: ids.TvdbID}
	key := kind + "|" + contentID + "|" + known.TmdbID + "|" + known.ImdbID + "|" + known.TvdbID
	now := r.now()
	r.mu.Lock()
	entry, ok := r.cache[key]
	r.mu.Unlock()
	if !ok || !entry.expires.After(now) {
		entry = r.fetch(ctx, contentID, kind, known, now)
		r.store(key, entry, now)
	}
	if ids.TmdbID == "" {
		ids.TmdbID = strings.TrimSpace(entry.ids.TmdbID)
	}
	if ids.ImdbID == "" {
		ids.ImdbID = strings.TrimSpace(entry.ids.ImdbID)
	}
	if ids.TvdbID == "" {
		ids.TvdbID = strings.TrimSpace(entry.ids.TvdbID)
	}
	return ids
}

// fetch asks the lookup once; a failure is remembered for an hour as "nothing
// found".
func (r *VirtualIDResolver) fetch(ctx context.Context, contentID, kind string, known VirtualIDs, now time.Time) virtualIDCacheEntry {
	lookupCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), virtualIDTimeout)
	defer cancel()
	found, err := r.lookup(lookupCtx, kind, known)
	if err != nil {
		slog.InfoContext(ctx, "virtual marker ids: TMDB lookup failed", "component", "markers",
			"content_id", contentID, "error", err)
		return virtualIDCacheEntry{expires: now.Add(virtualIDMissTTL)}
	}
	return virtualIDCacheEntry{ids: found, expires: now.Add(virtualIDHitTTL)}
}

// store caches entry, dropping expired entries (or all) when the cache is full.
func (r *VirtualIDResolver) store(key string, entry virtualIDCacheEntry, now time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.cache) >= virtualIDMaxKeys {
		for k, v := range r.cache {
			if !v.expires.After(now) {
				delete(r.cache, k)
			}
		}
	}
	if len(r.cache) >= virtualIDMaxKeys {
		r.cache = make(map[string]virtualIDCacheEntry)
	}
	r.cache[key] = entry
}
