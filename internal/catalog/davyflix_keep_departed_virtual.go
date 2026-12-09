package catalog

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// DavyFlixKeptVirtualSourceKey owns the virtual files of titles that left the
// catalog list or collection that brought them in.
//
// DavyFlix: upstream deletes a virtual title's streams as soon as its catalog
// list (for example a "trending" collection of 100 titles) or the monitor's
// catalog source drops it. A series someone is halfway through then loses
// every episode that has no resume point. In DavyFlix a title, once in the
// library, stays with its streams: the files about to lose their last claim
// are claimed by this source instead. Nothing reconciles this source, so the
// title stays until an admin removes it. Request withdrawals ("request:...")
// and deliberate collection deletes or member removals still clean up.
const DavyFlixKeptVirtualSourceKey = "davyflix:kept"

// davyflixKeepDepartedVirtual switches the keep on. Only the package's tests
// turn it off (davyflix_keep_departed_virtual_test.go), so the upstream tests
// keep checking the cleanup they were written for.
var davyflixKeepDepartedVirtual = true

// davyflixKeepDepartedVirtualFiles claims, under DavyFlixKeptVirtualSourceKey,
// every virtual file listed in filesTable (columns plugin_installation_id,
// content_id, media_folder_id, file_path) that still exists and no longer has
// any source claim. Call it after the departing source's claims are gone and
// before the unclaimed-file sweep, so the sweep finds the file claimed. The
// source claim is dated at the epoch so a live source always wins the
// metadata-ownership election over it.
func davyflixKeepDepartedVirtualFiles(ctx context.Context, tx pgx.Tx, filesTable string) error {
	if !davyflixKeepDepartedVirtual {
		return nil
	}
	departed := `
		SELECT DISTINCT f.plugin_installation_id, f.content_id, f.media_folder_id, f.file_path
		FROM ` + filesTable + ` f
		WHERE f.plugin_installation_id >= 0
		  AND EXISTS (
		      SELECT 1 FROM media_files mf
		      WHERE mf.virtual_owner_installation_id = f.plugin_installation_id
		        AND mf.content_id = f.content_id
		        AND mf.media_folder_id = f.media_folder_id
		        AND mf.file_path = f.file_path
		        AND (mf.container = 'virtual' OR mf.file_path LIKE 'virtual://%')
		  )
		  AND NOT EXISTS (
		      SELECT 1 FROM virtual_media_file_source_claims claim
		      WHERE claim.plugin_installation_id = f.plugin_installation_id
		        AND claim.content_id = f.content_id
		        AND claim.media_folder_id = f.media_folder_id
		        AND claim.file_path = f.file_path
		  )`
	if _, err := tx.Exec(ctx, `
		CREATE TEMP TABLE IF NOT EXISTS davyflix_departed_virtual_files(
			plugin_installation_id bigint, content_id text, media_folder_id integer, file_path text
		) ON COMMIT DROP`); err != nil {
		return fmt.Errorf("davyflix: create departed virtual files: %w", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM davyflix_departed_virtual_files`); err != nil {
		return fmt.Errorf("davyflix: reset departed virtual files: %w", err)
	}
	tag, err := tx.Exec(ctx, `INSERT INTO davyflix_departed_virtual_files `+departed)
	if err != nil {
		return fmt.Errorf("davyflix: collect departed virtual files: %w", err)
	}
	if tag.RowsAffected() == 0 {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO virtual_media_source_claims(
			plugin_installation_id, source_key, content_id, media_folder_id,
			owns_item_metadata, last_seen_at, updated_at
		)
		SELECT DISTINCT plugin_installation_id, $1, content_id, media_folder_id, false, 'epoch'::timestamptz, NOW()
		FROM davyflix_departed_virtual_files
		ON CONFLICT (plugin_installation_id, source_key, content_id, media_folder_id)
		DO UPDATE SET updated_at = NOW()`, DavyFlixKeptVirtualSourceKey); err != nil {
		return fmt.Errorf("davyflix: keep departed virtual titles: %w", err)
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO virtual_media_file_source_claims(
			plugin_installation_id, source_key, content_id, media_folder_id,
			file_path, last_seen_at, updated_at
		)
		SELECT plugin_installation_id, $1, content_id, media_folder_id, file_path, NOW(), NOW()
		FROM davyflix_departed_virtual_files
		ON CONFLICT (plugin_installation_id, source_key, content_id, media_folder_id, file_path)
		DO UPDATE SET last_seen_at = NOW(), updated_at = NOW()`, DavyFlixKeptVirtualSourceKey); err != nil {
		return fmt.Errorf("davyflix: keep departed virtual files: %w", err)
	}
	return nil
}
