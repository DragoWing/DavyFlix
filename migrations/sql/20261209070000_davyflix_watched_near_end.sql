-- +goose Up
-- DavyFlix fork: mark existing plays watched under the near-the-end rule.
--
-- A play now counts as watched when it passed the watched percentage, reached
-- the file's credits marker, or (without a marker) stopped inside the end
-- tail: 15% of the runtime, at least 2 and at most 10 minutes, for files of 4
-- minutes and longer. The rule lives in
-- internal/userstore/davyflix_watched_rule.go; this applies it once to what
-- was recorded before, with the admin's watched percentage (default 90).
--
-- Dates stay as they were: admin rows keep ended_at, watch history keeps
-- watched_at and progress keeps updated_at. Trackers (Simkl and the other
-- watch-sync plugins) therefore get these plays as history on the day they
-- were watched, not as new scrobbles.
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
-- The plays it marked are not told apart from plays watched since; nothing to
-- undo.
SELECT 1;
