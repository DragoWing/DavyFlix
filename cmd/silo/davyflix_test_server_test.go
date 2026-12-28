package main

import (
	"strings"
	"testing"

	"github.com/Silo-Server/silo-server/internal/database"
)

// A test build that is ahead of the live database must not start: it can
// neither migrate it nor run without its migrations.
func TestDavyFlixTestServerNeedsAppliedMigrations(t *testing.T) {
	applied := []database.MigrationStatus{{Version: 1, State: "applied"}, {Version: 2, State: "applied"}}
	if err := missingTestMigrations(applied); err != nil {
		t.Fatalf("up-to-date database refused: %v", err)
	}
	err := missingTestMigrations(append(applied, database.MigrationStatus{Version: 3, State: "pending"}))
	if err == nil || !strings.Contains(err.Error(), "(3)") {
		t.Fatalf("want an error naming migration 3, got %v", err)
	}
}
