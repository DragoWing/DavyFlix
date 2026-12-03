package statefile

import (
	"os"
	"path/filepath"
	"testing"
)

// A relative state file never lands in an unwritable working directory: it
// goes to the plugin volume, and an existing copy there is carried over.
func TestResolveMovesRelativeNameToStateDir(t *testing.T) {
	volume := t.TempDir()
	t.Setenv("VIO_PLUGIN_CACHE_DIR", volume)
	t.Setenv("SILO_PLUGIN_CACHE_DIR", "")
	work := t.TempDir()
	t.Chdir(work)

	// Writable working directory with an existing file: kept as is.
	if err := os.WriteFile("state.json", []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := Resolve("state.json"); got != "state.json" {
		t.Fatalf("existing writable file resolved to %q", got)
	}

	// New file: goes to the plugin volume, not the working directory.
	want := filepath.Join(volume, "virtual-library", "new.json")
	if got := Resolve("new.json"); got != want {
		t.Fatalf("Resolve(new.json) = %q, want %q", got, want)
	}
	if err := WriteAtomic(want, []byte("[]\n"), ".silo-monitor-*.tmp"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(want)
	if err != nil || string(data) != "[]\n" {
		t.Fatalf("written state = %q, %v", data, err)
	}
	if entries, _ := os.ReadDir(work); len(entries) != 1 {
		t.Fatalf("working directory has %d entries, want only state.json", len(entries))
	}

	if got := Resolve("/abs/state.json"); got != "/abs/state.json" {
		t.Fatalf("absolute path changed to %q", got)
	}
}
