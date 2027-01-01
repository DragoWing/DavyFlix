-- +goose Up
-- DavyFlix fork: a Live channel is not recorded in the admin history
-- (isLibraryChannelPlay). The viewer confirmed that The Lost World: Jurassic
-- Park, which ended on the evening of 1 January 2027, was watched on a channel;
-- nothing stored on the row says so. This removes exactly that play and nothing else.
DELETE FROM public.admin_playback_history h
USING public.media_items mi
WHERE mi.content_id = h.media_item_id
  AND mi.type = 'movie'
  AND mi.title ILIKE '%jurassic park%'
  AND mi.title ILIKE '%lost world%'
  AND h.ended_at >= TIMESTAMPTZ '2027-01-01 17:00:00+00'
  AND h.ended_at <  TIMESTAMPTZ '2027-01-01 23:00:00+00';

-- +goose Down
-- Intentionally a no-op: the removed play is not kept anywhere.
SELECT 1;
