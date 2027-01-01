-- +goose Up
-- DavyFlix fork: a Live channel is not recorded in the admin history
-- (isLibraryChannelPlay), but a server without that fix still recorded its
-- plays. The session lifecycle keeps, for about a day, whether a session
-- started with client-owned progress, which is how a channel starts. This
-- removes the rows of such sessions that are still known. Audiobooks and
-- multipart files also own their progress; they are plays and stay. A row
-- that holds a folded session not known as a channel stays too: part of it
-- may have been a real play.
DELETE FROM public.admin_playback_history h
USING public.playback_session_lifecycle lc
LEFT JOIN public.media_files mf ON mf.id = lc.media_file_id
WHERE h.session_id = lc.session_id::text
  AND lc.progress_persistence_disabled
  AND lc.frontend IN ('native', 'bridge')
  AND COALESCE(mf.presentation_part_total, 1) <= 1
  AND COALESCE(mf.base_type, '') NOT IN ('audiobook', 'podcast')
  AND NOT EXISTS (
      SELECT 1 FROM public.admin_playback_history_merges m
      WHERE m.play_session_id = h.session_id
        AND NOT EXISTS (
            SELECT 1 FROM public.playback_session_lifecycle folded
            WHERE folded.session_id::text = m.session_id
              AND folded.progress_persistence_disabled));

-- The viewer confirmed that Jurassic Park, which ended on the evening of
-- 1 January 2027, was watched on a channel; remove that play by name too, in
-- case its lifecycle row is already gone when this runs.
DELETE FROM public.admin_playback_history h
USING public.media_items mi
WHERE mi.content_id = h.media_item_id
  AND mi.type = 'movie'
  AND mi.title = 'Jurassic Park'
  AND h.ended_at >= TIMESTAMPTZ '2027-01-01 17:00:00+00'
  AND h.ended_at <  TIMESTAMPTZ '2027-01-01 23:00:00+00';

-- +goose Down
-- Intentionally a no-op: the removed plays are not kept anywhere.
SELECT 1;
