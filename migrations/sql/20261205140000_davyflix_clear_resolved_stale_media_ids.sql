-- +goose Up
-- DavyFlix fork: clear Stale External IDs rows that a match already resolved.
-- A row on a matched item whose value is still the item's own identity (its
-- provider anchor or current provider ID) stayed on the admin list after a
-- manual Match, and a provider 404 in the library language (a missing
-- translation) marked valid IDs stale. The next refresh checks these IDs again
-- and records an ID that is really gone once more, so clearing them is safe.
-- The anchor test mirrors actionableStaleIDWhere in
-- internal/metadata/stale_media_id_repo.go.
DELETE FROM stale_media_ids s
USING media_items mi
WHERE mi.content_id = s.content_id
  AND lower(btrim(COALESCE(mi.status, ''))) = 'matched'
  AND lower(btrim(s.provider)) IN ('tmdb', 'tvdb', 'imdb')
  AND btrim(s.provider_id) <> ''
  AND (
    (
      btrim(s.content_id) ~ '^(movie|series)-(tmdb|tvdb)-[0-9]+$|^season-(tmdb|tvdb)-[0-9]+-[0-9]+$|^episode-(tmdb|tvdb)-[0-9]+-[0-9]+-[0-9]+$|^(movie|series)-imdb-[tT][tT][0-9]+$|^season-imdb-[tT][tT][0-9]+-[0-9]+$|^episode-imdb-[tT][tT][0-9]+-[0-9]+-[0-9]+$'
      AND split_part(btrim(s.content_id), '-', 2) = lower(btrim(s.provider))
      AND CASE WHEN lower(btrim(s.provider)) = 'imdb'
        THEN lower(split_part(btrim(s.content_id), '-', 3)) = lower(btrim(s.provider_id))
        ELSE split_part(btrim(s.content_id), '-', 3) = btrim(s.provider_id)
      END
    )
    OR CASE lower(btrim(s.provider))
      WHEN 'tmdb' THEN btrim(COALESCE(mi.tmdb_id, '')) = btrim(s.provider_id)
      WHEN 'tvdb' THEN btrim(COALESCE(mi.tvdb_id, '')) = btrim(s.provider_id)
      ELSE lower(btrim(COALESCE(mi.imdb_id, ''))) = lower(btrim(s.provider_id))
    END
  );

-- +goose Down
-- Intentionally a no-op: deleted stale rows are recorded again by the next
-- refresh that gets a 404 for them.
SELECT 1;
