package remote

import (
	"context"

	"github.com/jackc/pgx/v5"
)

// sameVirtualTitleSQL is true for two virtual files (AIOStreams releases) of
// one title. A release can disappear between two screens' starts, and the
// server then plays the next one under the same request.
func sameVirtualTitleSQL(a, b string) string {
	return `EXISTS(SELECT FROM media_files x JOIN media_files y
 ON y.content_id=x.content_id AND y.episode_id IS NOT DISTINCT FROM x.episode_id
 WHERE x.id=` + a + ` AND y.id=` + b + ` AND x.file_path LIKE 'virtual:/%' AND y.file_path LIKE 'virtual:/%')`
}

func sameVirtualTitle(ctx context.Context, tx pgx.Tx, a, b string) (bool, error) {
	var same bool
	err := tx.QueryRow(ctx, `SELECT `+sameVirtualTitleSQL("$1::text::bigint", "$2::text::bigint"), a, b).Scan(&same)
	return same, err
}

// startedFile accepts the file a screen started on: the one it was asked for,
// or another release of the same title when a virtual stream died.
func startedFile(ctx context.Context, tx pgx.Tx, asked, started string) (string, error) {
	if asked == started {
		return asked, nil
	}
	same, err := sameVirtualTitle(ctx, tx, asked, started)
	if err != nil {
		return "", err
	}
	if !same {
		return "", ErrConflict
	}
	return started, nil
}
