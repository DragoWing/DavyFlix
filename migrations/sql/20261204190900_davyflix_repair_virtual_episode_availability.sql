-- +goose Up
-- DavyFlix fork: new-episode notifications for virtual libraries
-- (virtual://series). A virtual series links every listed episode to the
-- library before it airs, and the scan-end detector recorded availability
-- from those links, so unaired episodes were "available" early and never
-- became release events when they aired. Availability in a virtual library
-- now follows the playable file (internal/notifications/
-- davyflix_virtual_availability.go). Repair what the old detection left:

-- 1. Release events for episodes that have no playable file in the library.
DELETE FROM release_events re
WHERE re.kind = 'episode'
  AND EXISTS (
      SELECT 1 FROM media_folder_paths p
      WHERE p.media_folder_id = re.library_id
        AND (lower(btrim(p.path)) = 'virtual' OR lower(btrim(p.path)) LIKE 'virtual:/%'))
  AND NOT EXISTS (
      SELECT 1 FROM media_files mf
      WHERE mf.media_folder_id = re.library_id
        AND mf.episode_id = re.episode_id
        AND mf.missing_since IS NULL);

-- 2. Availability for episodes that have no playable file in the library
--    (not aired yet); they are recorded when their file appears.
DELETE FROM episode_availability ea
WHERE EXISTS (
      SELECT 1 FROM media_folder_paths p
      WHERE p.media_folder_id = ea.library_id
        AND (lower(btrim(p.path)) = 'virtual' OR lower(btrim(p.path)) LIKE 'virtual:/%'))
  AND NOT EXISTS (
      SELECT 1 FROM media_files mf
      WHERE mf.media_folder_id = ea.library_id
        AND mf.episode_id = ea.episode_id
        AND mf.missing_since IS NULL);

-- 3. Catch up: episodes that aired since 27 November 2026, became playable
--    since then and were recorded without a release event. Dropping their
--    availability lets the next detection pass record them as releases, so
--    the profiles waiting for them get the notification now.
DELETE FROM episode_availability ea
USING episodes e
WHERE e.content_id = ea.episode_id
  AND ea.released_at IS NULL
  AND e.air_date >= DATE '2026-11-26'
  AND EXISTS (
      SELECT 1 FROM media_folder_paths p
      WHERE p.media_folder_id = ea.library_id
        AND (lower(btrim(p.path)) = 'virtual' OR lower(btrim(p.path)) LIKE 'virtual:/%'))
  AND (
      SELECT min(mf.created_at) FROM media_files mf
      WHERE mf.media_folder_id = ea.library_id
        AND mf.episode_id = ea.episode_id
        AND mf.missing_since IS NULL
  ) >= TIMESTAMPTZ '2026-11-26 00:00:00+00'
  AND NOT EXISTS (
      SELECT 1 FROM release_events re
      WHERE re.library_id = ea.library_id
        AND re.series_id = ea.series_id
        AND re.episode_key = ea.episode_key);

-- +goose Down
-- Intentionally a no-op: the removed rows are derived and re-recorded by the
-- detector.
SELECT 1;
