-- +goose Up
-- DavyFlix fork: a resume after a pause near the end looked like a rewatch
-- (playStartPosition), so one sitting of a film on 2026-12-19 left three admin
-- history rows. The viewer confirmed it was one viewing. This folds exactly
-- those three sessions into the earliest one, the way historyBatch merges a
-- session into its play. Nothing happens on a database without them.
-- +goose StatementBegin
DO $$
DECLARE
    target text;
BEGIN
    CREATE TEMP TABLE davyflix_sitting ON COMMIT DROP AS
    SELECT * FROM public.admin_playback_history
    WHERE profile_id = '14a862a9-260f-4621-8aa1-84d1ea608f84'
      AND ended_at >= TIMESTAMPTZ '2026-12-19 12:00:00+00'
      AND ended_at < TIMESTAMPTZ '2026-12-20 06:00:00+00'
      AND (session_id IN ('9e2f12d5-4044-4bff-8cac-043d90d2d673', '26d474ca-1cfe-43ad-a723-873693f96478')
           OR session_id LIKE 'c585c795-%');

    IF (SELECT count(*) FROM davyflix_sitting) < 2
       OR (SELECT count(DISTINCT media_item_id) FROM davyflix_sitting) <> 1 THEN
        RETURN;
    END IF;

    SELECT session_id INTO target FROM davyflix_sitting ORDER BY started_at, session_id LIMIT 1;

    UPDATE public.admin_playback_history h SET
        watched_seconds = a.watched_seconds,
        duration_seconds = a.duration_seconds,
        completed = a.completed,
        ended_at = a.ended_at,
        measured = a.measured,
        start_position_seconds = a.start_position_seconds,
        played_seconds = a.played_seconds,
        paused_seconds = a.paused_seconds,
        measured_since = a.measured_since,
        measured_until = a.measured_until,
        play_method = a.play_method,
        video_decision = a.video_decision,
        audio_decision = a.audio_decision,
        device_id = COALESCE(h.device_id, a.device_id),
        device_platform = COALESCE(h.device_platform, a.device_platform),
        client_name = COALESCE(h.client_name, a.client_name),
        client_version = COALESCE(h.client_version, a.client_version),
        end_reason = a.end_reason,
        end_reason_at = a.end_reason_at,
        lifecycle_seq = a.lifecycle_seq
    FROM (
        SELECT
            max(watched_seconds) AS watched_seconds,
            max(duration_seconds) AS duration_seconds,
            bool_or(completed) AS completed,
            max(ended_at) AS ended_at,
            bool_or(measured) AS measured,
            min(start_position_seconds) FILTER (WHERE measured) AS start_position_seconds,
            -- One viewing: never more watch time than the film is long.
            LEAST(COALESCE(sum(played_seconds) FILTER (WHERE measured), 0),
                  COALESCE(max(duration_seconds), 'Infinity'::float8)) AS played_seconds,
            COALESCE(sum(paused_seconds) FILTER (WHERE measured), 0) AS paused_seconds,
            min(measured_since) FILTER (WHERE measured) AS measured_since,
            max(measured_until) FILTER (WHERE measured) AS measured_until,
            -- The method of the longest stretch, as longerStretch keeps it.
            (array_agg(play_method ORDER BY played_seconds DESC NULLS LAST))[1] AS play_method,
            (array_agg(video_decision ORDER BY played_seconds DESC NULLS LAST))[1] AS video_decision,
            (array_agg(audio_decision ORDER BY played_seconds DESC NULLS LAST))[1] AS audio_decision,
            (array_agg(device_id) FILTER (WHERE device_id IS NOT NULL))[1] AS device_id,
            (array_agg(device_platform) FILTER (WHERE device_platform IS NOT NULL))[1] AS device_platform,
            (array_agg(client_name) FILTER (WHERE client_name IS NOT NULL))[1] AS client_name,
            (array_agg(client_version) FILTER (WHERE client_version IS NOT NULL))[1] AS client_version,
            (array_agg(end_reason ORDER BY end_reason_at DESC NULLS LAST) FILTER (WHERE end_reason IS NOT NULL))[1] AS end_reason,
            max(end_reason_at) FILTER (WHERE end_reason IS NOT NULL) AS end_reason_at,
            max(lifecycle_seq) AS lifecycle_seq
        FROM davyflix_sitting
    ) a
    WHERE h.session_id = target;

    INSERT INTO public.admin_playback_history_merges (session_id, play_session_id, end_reason, end_reason_at)
    SELECT session_id, target, end_reason, end_reason_at FROM davyflix_sitting WHERE session_id <> target
    ON CONFLICT (session_id) DO UPDATE SET play_session_id = EXCLUDED.play_session_id;
    UPDATE public.admin_playback_history_merges SET play_session_id = target
    WHERE play_session_id IN (SELECT session_id FROM davyflix_sitting WHERE session_id <> target);
    DELETE FROM public.admin_playback_history
    WHERE session_id IN (SELECT session_id FROM davyflix_sitting WHERE session_id <> target);
END $$;
-- +goose StatementEnd

-- +goose Down
-- Intentionally a no-op: the merged rows are not kept anywhere.
SELECT 1;
