-- DavyFlix: 20261205190000_davyflix_refresh_numbered_season_names queued a
-- refresh for nearly every TMDB-matched series (TMDB itself names most
-- seasons "Season 1") in the core-metadata band (priority 150). New virtual
-- movies and series wait in that same band for their poster, synopsis and
-- ratings, ordered by due time, so they sat behind the whole season-name
-- batch.
--
-- Move the season-name rows that are still waiting to the default band
-- (100): a series whose core metadata is complete owes nothing else, so only
-- its season names wait longer. The test for complete core metadata mirrors
-- hasCoreMetadataRefreshDebt in internal/metadata/refresh_debt.go.

-- +goose Up
-- +goose StatementBegin
UPDATE metadata_refresh_debt d
SET priority = 100,
    updated_at = NOW()
FROM media_items mi
WHERE d.target_type = 'item'
  AND d.content_id = mi.content_id
  AND d.priority = 150
  AND d.reason_mask = 8
  AND (d.lease_expires_at IS NULL OR d.lease_expires_at < NOW())
  AND mi.type = 'series'
  AND lower(btrim(COALESCE(mi.status, ''))) = 'matched'
  AND btrim(COALESCE(mi.overview, '')) <> ''
  AND btrim(COALESCE(mi.poster_path, '')) <> ''
  AND btrim(COALESCE(mi.backdrop_path, '')) <> ''
  AND (mi.rating_imdb IS NOT NULL OR mi.rating_tmdb IS NOT NULL
       OR mi.rating_rt_critic IS NOT NULL OR mi.rating_rt_audience IS NOT NULL);
-- +goose StatementEnd

-- +goose Down
-- Nothing to undo: the next refresh recomputes each row's priority.
SELECT 1;
