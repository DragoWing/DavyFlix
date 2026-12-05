-- DavyFlix: seasons of anthology series such as American Horror Story lost
-- their real names ("Murder House", "Asylum") to numbered stand-ins
-- ("Season 1", "Seizoen 1") from TVDB or from TMDB in a language without a
-- translation. Refreshes now keep and restore the real names
-- (internal/metadata/davyflix_season_titles.go), and a scheduled refresh
-- replaces a stored stand-in with a real name.
--
-- Queue one scheduled refresh for every TMDB-matched series with a regular
-- season still titled by number only. Rows come due from 15 minutes on, so
-- an instance still running the previous release during the upgrade does not
-- claim them, and spread over an hour so the providers are not flooded. Each
-- refresh recomputes the series' debt and deletes the row when nothing else
-- is owed.

-- +goose Up
-- +goose StatementBegin
INSERT INTO metadata_refresh_debt (target_type, content_id, priority, reason_mask, next_refresh_at, updated_at)
SELECT 'item',
       series.content_id,
       150,
       8,
       NOW() + INTERVAL '15 minutes' + (series.rn % 360) * INTERVAL '10 seconds',
       NOW()
FROM (
    SELECT mi.content_id, ROW_NUMBER() OVER (ORDER BY mi.content_id) AS rn
    FROM media_items mi
    WHERE mi.type = 'series'
      AND BTRIM(COALESCE(mi.tmdb_id, '')) <> ''
      AND EXISTS (
          SELECT 1
          FROM seasons s
          WHERE s.series_id = mi.content_id
            AND s.season_number > 0
            AND BTRIM(COALESCE(s.title, '')) ~* '^(season|seizoen|staffel|saison|temporada|stagione|säsong|sæson|sesong|sezon|kausi|series)\s+0*[0-9]+$'
      )
) series
ON CONFLICT (target_type, content_id) DO UPDATE SET
    reason_mask = metadata_refresh_debt.reason_mask | EXCLUDED.reason_mask,
    next_refresh_at = LEAST(metadata_refresh_debt.next_refresh_at, EXCLUDED.next_refresh_at),
    updated_at = NOW();
-- +goose StatementEnd

-- +goose Down
-- Nothing to undo: queueing a refresh only schedules a re-evaluation.
SELECT 1;
