-- +goose Up
-- DavyFlix fork: titles are prepared before the viewer presses Play, which
-- includes listing the provider's streams when a title is opened. The old
-- default was stored as 'false' at the first start; turn it on once. An
-- administrator can turn it off again afterwards.
UPDATE server_settings
SET value = 'true'
WHERE key = 'virtual_library.discover_before_playback'
  AND value = 'false';

-- +goose Down
-- Intentionally a no-op: the migrated default can't be told apart from an
-- administrator's choice.
SELECT 1;
