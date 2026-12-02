-- +goose Up
-- DavyFlix fork: a play that was briefly closed and resumed, that switched
-- stream, or that hit a buffering error used to leave one admin history row
-- per playback session, so the dashboard and a profile's history filled with
-- partial rows for one sitting. A session that starts within three hours of
-- the same profile's last row for the same title is now folded into that row
-- (admin_playback_history_merges maps it there), and an unfinished attempt
-- that watched less than 30 seconds without such a row is not recorded.
--
-- This migration adds the map and applies the same rules once to the rows
-- already recorded: consecutive rows of one profile and title merge into the
-- first, and unfinished rows under 30 seconds of watch time are removed.
-- +goose StatementBegin
CREATE TABLE public.admin_playback_history_merges (
    session_id text PRIMARY KEY,
    play_session_id text NOT NULL
        REFERENCES public.admin_playback_history(session_id) ON UPDATE CASCADE ON DELETE CASCADE,
    -- The end reason the merged session recorded, which playEndedElsewhere
    -- reads for that session; the play's row keeps the latest end overall.
    end_reason text,
    end_reason_at timestamptz
);

CREATE INDEX idx_admin_playback_history_merges_play
    ON public.admin_playback_history_merges (play_session_id);

DO $$
DECLARE
    r public.admin_playback_history%ROWTYPE;
    t public.admin_playback_history%ROWTYPE;
    have_target boolean := false;
BEGIN
    FOR r IN
        SELECT * FROM public.admin_playback_history
        WHERE media_item_id <> ''
        ORDER BY user_id, profile_id, media_item_id, started_at, session_id
    LOOP
        IF have_target
           AND r.user_id = t.user_id
           AND r.profile_id = t.profile_id
           AND r.media_item_id = t.media_item_id
           AND r.started_at <= t.ended_at + interval '3 hours'
           -- A finished play that starts again from the beginning is a rewatch.
           AND NOT (t.completed AND r.measured AND r.start_position_seconds < t.watched_seconds * 0.5)
        THEN
            IF r.watched_seconds > t.watched_seconds THEN
                t.duration_seconds := COALESCE(r.duration_seconds, t.duration_seconds);
            END IF;
            t.watched_seconds := GREATEST(t.watched_seconds, r.watched_seconds);
            t.completed := t.completed OR r.completed;
            t.ended_at := GREATEST(t.ended_at, r.ended_at);
            IF r.measured THEN
                t.start_position_seconds := CASE WHEN t.measured
                    THEN LEAST(t.start_position_seconds, r.start_position_seconds)
                    ELSE r.start_position_seconds END;
                t.played_seconds := CASE WHEN t.measured THEN t.played_seconds ELSE 0 END + r.played_seconds;
                t.paused_seconds := CASE WHEN t.measured THEN t.paused_seconds ELSE 0 END + r.paused_seconds;
                t.measured_since := CASE WHEN t.measured THEN LEAST(t.measured_since, r.measured_since) ELSE r.measured_since END;
                t.measured_until := CASE WHEN t.measured THEN GREATEST(t.measured_until, r.measured_until) ELSE r.measured_until END;
                t.measured := TRUE;
            END IF;
            t.device_id := COALESCE(t.device_id, r.device_id);
            t.device_platform := COALESCE(t.device_platform, r.device_platform);
            t.client_name := COALESCE(t.client_name, r.client_name);
            t.client_version := COALESCE(t.client_version, r.client_version);
            t.video_decision := COALESCE(t.video_decision, r.video_decision);
            t.audio_decision := COALESCE(t.audio_decision, r.audio_decision);
            IF r.end_reason IS NOT NULL AND (t.end_reason_at IS NULL OR r.end_reason_at >= t.end_reason_at) THEN
                t.end_reason := r.end_reason;
                t.end_reason_at := r.end_reason_at;
            END IF;
            t.lifecycle_seq := GREATEST(t.lifecycle_seq, r.lifecycle_seq);

            INSERT INTO public.admin_playback_history_merges (session_id, play_session_id, end_reason, end_reason_at)
            VALUES (r.session_id, t.session_id, r.end_reason, r.end_reason_at);
            -- Sessions merged into r earlier in this loop follow it.
            UPDATE public.admin_playback_history_merges SET play_session_id = t.session_id
            WHERE play_session_id = r.session_id;
            DELETE FROM public.admin_playback_history WHERE session_id = r.session_id;
        ELSE
            IF have_target THEN
                UPDATE public.admin_playback_history SET
                    duration_seconds = t.duration_seconds, watched_seconds = t.watched_seconds,
                    completed = t.completed, ended_at = t.ended_at,
                    start_position_seconds = t.start_position_seconds, played_seconds = t.played_seconds,
                    paused_seconds = t.paused_seconds, measured = t.measured,
                    measured_since = t.measured_since, measured_until = t.measured_until,
                    device_id = t.device_id, device_platform = t.device_platform,
                    client_name = t.client_name, client_version = t.client_version,
                    video_decision = t.video_decision, audio_decision = t.audio_decision,
                    end_reason = t.end_reason, end_reason_at = t.end_reason_at,
                    lifecycle_seq = t.lifecycle_seq
                WHERE session_id = t.session_id;
            END IF;
            t := r;
            have_target := TRUE;
        END IF;
    END LOOP;

    IF have_target THEN
        UPDATE public.admin_playback_history SET
            duration_seconds = t.duration_seconds, watched_seconds = t.watched_seconds,
            completed = t.completed, ended_at = t.ended_at,
            start_position_seconds = t.start_position_seconds, played_seconds = t.played_seconds,
            paused_seconds = t.paused_seconds, measured = t.measured,
            measured_since = t.measured_since, measured_until = t.measured_until,
            device_id = t.device_id, device_platform = t.device_platform,
            client_name = t.client_name, client_version = t.client_version,
            video_decision = t.video_decision, audio_decision = t.audio_decision,
            end_reason = t.end_reason, end_reason_at = t.end_reason_at,
            lifecycle_seq = t.lifecycle_seq
        WHERE session_id = t.session_id;
    END IF;
END $$;

-- Unfinished attempts under 30 seconds of watch time (the estimate the
-- dashboard uses: measured play time, or the end position capped at the
-- session's length) are failed starts or stream switches, not plays.
DELETE FROM public.admin_playback_history h
WHERE h.media_item_id <> ''
  AND NOT h.completed
  AND CASE WHEN h.measured THEN h.played_seconds
           ELSE LEAST(GREATEST(h.watched_seconds, 0), GREATEST(EXTRACT(EPOCH FROM (h.ended_at - h.started_at)), 0))
      END < 30;
-- +goose StatementEnd

-- +goose Down
-- +goose StatementBegin
DROP TABLE IF EXISTS public.admin_playback_history_merges;
-- +goose StatementEnd
