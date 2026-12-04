-- +goose Up
-- DavyFlix fork: the virtual library monitor re-checks monitored series for
-- newly aired episodes every 60 minutes instead of every 6 hours, so a new
-- episode reaches the library and Notifications within the hour. Move only
-- the old default; any other value is an administrator's choice and stays.
UPDATE server_settings
SET value = '60'
WHERE key = 'virtual_library.schedule_refresh_minutes'
  AND value = '360';

-- +goose Down
-- Intentionally a no-op: after the update there is no reliable way to
-- distinguish the migrated default from an operator-chosen 60.
SELECT 1;
