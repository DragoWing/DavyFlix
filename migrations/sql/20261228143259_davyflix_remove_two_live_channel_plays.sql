-- +goose Up
-- DavyFlix fork: a Live channel is no longer recorded in the admin history
-- (isLibraryChannelPlay). Two plays recorded before that fix were watched on a
-- channel, which the viewer confirmed; nothing stored on the row says so. This
-- removes exactly those two: a first episode that ended in either minute.
DELETE FROM public.admin_playback_history h
USING public.episodes e
WHERE e.content_id = h.media_item_id
  AND e.season_number = 1
  AND e.episode_number = 1
  AND date_trunc('minute', h.ended_at, 'UTC') IN (
      TIMESTAMPTZ '2026-12-27 21:43:00+00',
      TIMESTAMPTZ '2026-12-27 21:51:00+00');

-- +goose Down
-- Intentionally a no-op: the removed plays are not kept anywhere.
SELECT 1;
