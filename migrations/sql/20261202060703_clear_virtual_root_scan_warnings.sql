-- +goose Up
-- DavyFlix fork: an upstream sync dropped the virtual:// exemption from the
-- library root probe, so scans flagged virtual libraries (virtual://movies,
-- virtual://series) as unreachable mounts. Clear the warnings those scans left
-- on libraries whose roots are all virtual. File rows need no repair: an
-- unreachable root protects its rows from missing-marking, and virtual rows
-- (which use missing_since for their own collection membership) are left to
-- the virtual registrar.
UPDATE media_folders mf
SET scan_warning_code = NULL,
    scan_warning_message = NULL,
    scan_warning_at = NULL,
    allow_empty_cleanup_once = false
WHERE mf.scan_warning_code IN ('dead_root', 'empty_root', 'partial_walk')
  AND EXISTS (SELECT 1 FROM media_folder_paths p WHERE p.media_folder_id = mf.id)
  AND NOT EXISTS (
      SELECT 1 FROM media_folder_paths p
      WHERE p.media_folder_id = mf.id
        AND lower(btrim(p.path)) <> 'virtual'
        AND lower(btrim(p.path)) NOT LIKE 'virtual:/%'
  );

-- +goose Down
SELECT 1;
