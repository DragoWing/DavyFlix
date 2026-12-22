// Package residentplugintest builds the resident plugin fixture for tests
// outside internal/plugins.
package residentplugintest

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

// BuildBinary compiles testdata/residentplugin and returns the executable.
//
// Go's test cache cannot see the fixture's sources, so a package that calls
// this must run uncached in CI. Its one caller, cmd/silo, does: Go test shard
// 2/6 passes -count=1. The shared CI rules (go-checks.mk) no longer list
// cmd/silo among the packages whose own tests may start go.
func BuildBinary(t testing.TB) []byte {
	t.Helper()
	bin := filepath.Join(t.TempDir(), "residentplugin")
	build := exec.CommandContext(t.Context(), "go", "build", "-o", bin, "github.com/Silo-Server/silo-server/internal/plugins/testdata/residentplugin") //nolint:gosec // G204: the only variable is this test's own temp path
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build residentplugin: %v\n%s", err, out)
	}
	data, err := os.ReadFile(bin) //nolint:gosec // G304: the binary built above
	if err != nil {
		t.Fatal(err)
	}
	return data
}
