package catalog

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
)

// davyflixEpisodeFile is the episode a stored virtual file already plays.
type davyflixEpisodeFile struct {
	episodeID       string
	season, episode int
}

// davyflixReuseEpisodePlans makes this transaction plan each trigger query
// once. Linking an episode refreshes its catalog entry, and PostgreSQL planned
// that large query again for every episode, which took far longer than running
// it. The returned function restores the default.
func davyflixReuseEpisodePlans(ctx context.Context, tx pgx.Tx) (restore func() error, err error) {
	if _, err := tx.Exec(ctx, `SET LOCAL plan_cache_mode = force_generic_plan`); err != nil {
		return nil, fmt.Errorf("reuse episode plans: %w", err)
	}
	return func() error {
		if _, err := tx.Exec(ctx, `SET LOCAL plan_cache_mode TO DEFAULT`); err != nil {
			return fmt.Errorf("restore episode plans: %w", err)
		}
		return nil
	}, nil
}

// davyflixCurrentEpisodeFiles returns, by path, the episode files of a base
// that the upsert would leave as they are. A list re-syncs the same long
// series every few hours, so nearly every episode is one of these.
func davyflixCurrentEpisodeFiles(ctx context.Context, tx pgx.Tx, seriesID string, base collectionVirtualSeriesBase, probeSource string, linkLibraries bool) (map[string]davyflixEpisodeFile, error) {
	rows, err := tx.Query(ctx, `
		SELECT mf.file_path, mf.episode_id, mf.season_number, mf.episode_number
		FROM media_files mf
		WHERE mf.content_id=$1 AND mf.virtual_owner_installation_id=$2 AND mf.media_folder_id=$3
		  AND mf.episode_id IS NOT NULL AND mf.season_number IS NOT NULL AND mf.episode_number IS NOT NULL
		  AND mf.container='virtual' AND mf.probe_source=$4
		  AND mf.resolution IS NOT DISTINCT FROM NULLIF($5::text,'')
		  AND mf.codec_video IS NOT DISTINCT FROM NULLIF($6::text,'')
		  AND mf.codec_audio IS NOT DISTINCT FROM NULLIF($7::text,'')
		  AND mf.hdr IS NOT DISTINCT FROM $8::boolean
		  AND mf.edition_raw IS NOT DISTINCT FROM $9::text
		  AND (NOT $10::boolean OR (mf.missing_since IS NULL AND EXISTS (
		      SELECT 1 FROM episode_libraries el
		      WHERE el.episode_id=mf.episode_id AND el.media_folder_id=mf.media_folder_id)))`,
		seriesID, base.ownerID, base.folderID, probeSource, base.resolution,
		base.codecVideo, base.codecAudio, base.hdr, base.editionRaw, linkLibraries)
	if err != nil {
		return nil, fmt.Errorf("list current virtual episode files: %w", err)
	}
	defer rows.Close()
	current := make(map[string]davyflixEpisodeFile)
	for rows.Next() {
		var path string
		var file davyflixEpisodeFile
		if err := rows.Scan(&path, &file.episodeID, &file.season, &file.episode); err != nil {
			return nil, fmt.Errorf("scan current virtual episode file: %w", err)
		}
		current[path] = file
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate current virtual episode files: %w", err)
	}
	return current, nil
}
