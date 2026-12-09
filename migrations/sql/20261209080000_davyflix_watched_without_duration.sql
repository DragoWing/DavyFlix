-- +goose Up
-- DavyFlix fork: plays recorded without a file duration ("of 0m").
--
-- A virtual (AIOStreams) row stopped before its probe stored a duration was
-- recorded with duration 0, so neither the watched percentage nor the end
-- tail could apply and the play stayed partial. The playback handler now
-- falls back to the catalog runtime (progressDurationSeconds in
-- internal/api/handlers/davyflix_watched_duration.go). This fills the missing
-- durations of recorded plays the same way (the file's duration as probed
-- since, else the episode's or title's runtime) and then applies the watched
-- rule of 20261209070000_davyflix_watched_near_end.sql again. Dates stay as
-- they were.

UPDATE admin_playback_history h
SET duration_seconds = d.seconds
FROM (
  SELECT h2.session_id, COALESCE(
      NULLIF((SELECT mf.duration FROM media_files mf WHERE mf.id = h2.media_file_id), 0)::double precision,
      NULLIF((SELECT e.runtime FROM episodes e WHERE e.content_id = h2.media_item_id), 0) * 60.0,
      NULLIF((SELECT mi.runtime FROM media_items mi WHERE mi.content_id = h2.media_item_id), 0) * 60.0
    ) AS seconds
  FROM admin_playback_history h2
  WHERE COALESCE(h2.duration_seconds, 0) <= 0 AND NOT h2.completed AND h2.watched_seconds > 0
) d
WHERE h.session_id = d.session_id AND d.seconds > 0;

UPDATE user_watch_progress p
SET duration_seconds = d.seconds
FROM (
  SELECT p2.user_id, p2.profile_id, p2.media_item_id, COALESCE(
      NULLIF((SELECT mf.duration FROM media_files mf WHERE mf.id = p2.last_file_id), 0)::double precision,
      NULLIF((SELECT e.runtime FROM episodes e WHERE e.content_id = p2.media_item_id), 0) * 60.0,
      NULLIF((SELECT mi.runtime FROM media_items mi WHERE mi.content_id = p2.media_item_id), 0) * 60.0
    ) AS seconds
  FROM user_watch_progress p2
  WHERE p2.duration_seconds <= 0 AND NOT p2.completed AND p2.position_seconds > 0
) d
WHERE p.user_id = d.user_id AND p.profile_id = d.profile_id AND p.media_item_id = d.media_item_id AND d.seconds > 0;

-- 1. Admin playback history (the Partial/Completed rows): watched_seconds is
-- where the play ended.
WITH rule AS (
  SELECT COALESCE((
      SELECT CASE WHEN btrim(value) ~ '^[0-9]{1,3}$' THEN btrim(value)::double precision END
      FROM server_settings WHERE key = 'playback.watched_threshold'
  ), 90) / 100.0 AS watched_fraction
)
UPDATE admin_playback_history h
SET completed = true
FROM rule
WHERE NOT h.completed
  AND h.duration_seconds > 0
  AND h.watched_seconds > 0
  AND (
    h.watched_seconds / h.duration_seconds > rule.watched_fraction
    OR EXISTS (
      SELECT 1 FROM media_files mf
      WHERE mf.id = h.media_file_id
        AND mf.credits_start > 0
        AND mf.credits_start < h.duration_seconds
        AND mf.credits_start >= h.duration_seconds * 0.5
        AND h.watched_seconds >= mf.credits_start
    )
    OR (
      NOT EXISTS (
        SELECT 1 FROM media_files mf
        WHERE mf.id = h.media_file_id
          AND mf.credits_start > 0
          AND mf.credits_start < h.duration_seconds
          AND mf.credits_start >= h.duration_seconds * 0.5
      )
      AND h.duration_seconds >= 240
      AND h.duration_seconds - h.watched_seconds <= LEAST(600, GREATEST(120, h.duration_seconds * 0.15))
    )
  );

-- 2. Watch history (what the profile, Next Up and trackers read): a partial
-- row recorded by the stop of a play that is now completed. The stop writes
-- both rows at the same moment, so they match on profile, item and time.
UPDATE user_watch_history w
SET completed = true
WHERE NOT w.completed
  AND COALESCE(w.source, 'playback') = 'playback'
  AND EXISTS (
    SELECT 1 FROM admin_playback_history h
    WHERE h.completed
      AND h.profile_id = w.profile_id
      AND h.media_item_id = w.media_item_id
      AND h.ended_at BETWEEN w.watched_at - interval '10 minutes' AND w.watched_at + interval '10 minutes'
  );

-- 3. Watch progress (Continue Watching and the watched latch): a resume point
-- inside the rule becomes watched. Completed rows hold no resume point.
WITH rule AS (
  SELECT COALESCE((
      SELECT CASE WHEN btrim(value) ~ '^[0-9]{1,3}$' THEN btrim(value)::double precision END
      FROM server_settings WHERE key = 'playback.watched_threshold'
  ), 90) / 100.0 AS watched_fraction
)
UPDATE user_watch_progress p
SET completed = true, position_seconds = 0
FROM rule
WHERE NOT p.completed
  AND p.duration_seconds > 0
  AND p.position_seconds > 0
  AND (
    p.position_seconds / p.duration_seconds > rule.watched_fraction
    OR EXISTS (
      SELECT 1 FROM media_files mf
      WHERE mf.id = p.last_file_id
        AND mf.credits_start > 0
        AND mf.credits_start < p.duration_seconds
        AND mf.credits_start >= p.duration_seconds * 0.5
        AND p.position_seconds >= mf.credits_start
    )
    OR (
      NOT EXISTS (
        SELECT 1 FROM media_files mf
        WHERE mf.id = p.last_file_id
          AND mf.credits_start > 0
          AND mf.credits_start < p.duration_seconds
          AND mf.credits_start >= p.duration_seconds * 0.5
      )
      AND p.duration_seconds >= 240
      AND p.duration_seconds - p.position_seconds <= LEAST(600, GREATEST(120, p.duration_seconds * 0.15))
    )
  );
-- +goose Down
-- Nothing to undo: the durations it filled are the ones playback records now.
SELECT 1;
