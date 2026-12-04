-- +goose Up
-- DavyFlix fork: one-time catch-up for watch-provider history exports. Plays
-- that failed five times, or that a provider rejected, were never sent again,
-- so items stayed Watched in DavyFlix without reaching Simkl or another
-- tracker. Queue them once more from zero attempts; a play the provider still
-- rejects goes back to not_found, and one that keeps failing is retried daily
-- from now on (internal/watchsync/repository.go).
UPDATE watch_provider_history_exports
SET status = 'pending',
    attempt_count = 0,
    last_error = '',
    updated_at = now()
WHERE status IN ('failed', 'not_found');

-- +goose Down
-- The requeue is not reversible; the rows simply export again.
SELECT 1;
