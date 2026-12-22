-- +goose Up
-- DavyFlix fork: the Android apps send their reports only to this server, so
-- it accepts them by default. The old default was stored as 'false' at the first
-- start; turn it on once. An administrator can turn it off again afterwards.
UPDATE server_settings
SET value = 'true'
WHERE key = 'diagnostics.uploads_enabled'
  AND value = 'false';

-- +goose Down
-- Intentionally a no-op: the migrated default can't be told apart from an
-- administrator's choice.
SELECT 1;
