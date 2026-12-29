-- +goose Up
-- DavyFlix fork: a play was judged by where its session stopped, so a title
-- that ran to its end and was then started again or rewound stayed Partial
-- (see historyPlayOutcome). The furthest position is not stored on old rows,
-- but the measured watch time is: a play that was watched for at least 95% of
-- the runtime is marked completed. Only the admin history changes; its dates,
-- positions and the profiles' own watch state stay as they are.
UPDATE public.admin_playback_history
SET completed = true
WHERE NOT completed
  AND measured
  AND duration_seconds > 0
  AND played_seconds >= duration_seconds * 0.95;

-- +goose Down
-- The plays it marked are not told apart from plays watched since; nothing to
-- undo.
SELECT 1;
