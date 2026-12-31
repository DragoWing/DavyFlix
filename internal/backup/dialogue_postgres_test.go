package backup

import (
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// checkNoLiveServerTurnsOffDialogueProcessing: a restore with no live server
// (another deployment's full restore, or a separate restore) leaves every
// restored library with dialogue processing off, because the destination
// keeps its own AI settings, and says which.
func checkNoLiveServerTurnsOffDialogueProcessing(t *testing.T, loader PGLoader, into string, restored *pgxpool.Pool) {
	t.Helper()
	ctx := t.Context()
	var id int64
	if err := restored.QueryRow(ctx, `INSERT INTO media_folders (name, type, enabled, dialogue_processing_enabled)
		VALUES ('Dialogue on in the backup', 'movies', true, true) RETURNING id`).Scan(&id); err != nil {
		t.Fatal(err)
	}
	carried, err := loader.CarryCredentials(ctx, into, "")
	if err != nil {
		t.Fatal(err)
	}
	var on bool
	if err := restored.QueryRow(ctx, `SELECT dialogue_processing_enabled FROM media_folders WHERE id = $1`, id).Scan(&on); err != nil || on {
		t.Fatalf("a restore with no live server left dialogue processing %v (%v), want it off", on, err)
	}
	if !slices.Contains(carried.DialogueOff, "Dialogue on in the backup") {
		t.Fatalf("reported %v, want the library turned off", carried.DialogueOff)
	}
}
