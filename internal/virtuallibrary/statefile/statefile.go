// Package statefile places and writes the virtual library's small JSON state
// files (monitored queue, Prowlarr index, AltMount state).
//
// DavyFlix: their default names are relative, so upstream wrote them, and the
// temporary file of each atomic write, into the process working directory. In
// the container that is the read-only image directory, and every write failed
// with "permission denied" — including the one a request approval makes, which
// failed the request. Resolve moves a relative name to a writable state
// directory, and WriteAtomic keeps its temporary file out of a directory it
// cannot write.
package statefile

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"
)

// legacyDirs are where the retired virtual-library plugin, and DavyFlix
// before the davyflix directory names, kept these files. An existing file
// there keeps being used.
var legacyDirs = []string{
	"/var/lib/silo/plugins/com.drondeseries.vio-virtual-library",
	"/var/lib/silo/plugins",
	"/var/lib/vio/virtual-library",
	filepath.Join(os.TempDir(), "vio-virtual-library"),
}

// stateDirs lists the directories a relative state file may live in, most
// durable first: the persistent plugin volume, the image's data directory,
// then the temp directory, which always exists but does not survive a
// container rebuild.
func stateDirs() []string {
	var dirs []string
	for _, env := range []string{"DAVYFLIX_PLUGIN_CACHE_DIR", "VIO_PLUGIN_CACHE_DIR", "SILO_PLUGIN_CACHE_DIR"} {
		if dir := strings.TrimSpace(os.Getenv(env)); dir != "" {
			dirs = append(dirs, filepath.Join(dir, "virtual-library"))
		}
	}
	dirs = append(dirs, "/var/lib/davyflix/virtual-library", filepath.Join(os.TempDir(), "davyflix-virtual-library"))
	return dirs
}

// Resolve returns where the state file name should be read and written. An
// absolute path is kept. A relative one is kept when it already exists in a
// writable working directory, then an existing copy in a legacy plugin
// directory is used, and otherwise the name goes into the first writable
// state directory. An existing file in a directory that cannot be written is
// copied to the new place so its state survives the move.
func Resolve(name string) string {
	name = strings.TrimSpace(name)
	if name == "" || filepath.IsAbs(name) {
		return name
	}
	var unwritable string
	if _, err := os.Stat(name); err == nil {
		if Writable(filepath.Dir(name)) {
			return name
		}
		unwritable = name
	}
	if unwritable == "" {
		for _, dir := range legacyDirs {
			candidate := filepath.Join(dir, name)
			if _, err := os.Stat(candidate); err == nil {
				if Writable(dir) {
					return candidate
				}
				unwritable = candidate
				break
			}
		}
	}
	for _, dir := range stateDirs() {
		if err := os.MkdirAll(dir, 0o750); err != nil || !Writable(dir) {
			continue
		}
		target := filepath.Join(dir, filepath.Base(name))
		if unwritable != "" {
			if _, err := os.Stat(target); errors.Is(err, os.ErrNotExist) {
				_ = copyFile(unwritable, target)
			}
		}
		return target
	}
	return name
}

// Writable reports whether a file can be created in dir.
func Writable(dir string) bool {
	if dir == "" {
		dir = "."
	}
	probe, err := os.CreateTemp(dir, ".vio-write-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

// WriteAtomic replaces path with data. The temporary file goes next to path
// so the final rename is atomic; when that directory refuses it, the
// temporary file goes to the temp directory instead and is renamed or, across
// file systems, copied into place.
func WriteAtomic(path string, data []byte, pattern string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), pattern)
	if err != nil {
		if !errors.Is(err, os.ErrPermission) {
			return err
		}
		tmp, err = os.CreateTemp("", pattern)
		if err != nil {
			return err
		}
	}
	name := tmp.Name()
	defer func() { _ = os.Remove(name) }()
	if _, err = tmp.Write(data); err == nil {
		err = tmp.Sync()
	}
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	err = os.Rename(name, path)
	if err != nil && errors.Is(err, syscall.EXDEV) {
		return copyFile(name, path)
	}
	return err
}

func copyFile(from, to string) error {
	src, err := os.Open(filepath.Clean(from))
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }()
	dst, err := os.OpenFile(filepath.Clean(to), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(dst, src); err == nil {
		err = dst.Sync()
	}
	if closeErr := dst.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return fmt.Errorf("copy %s: %w", filepath.Base(from), err)
	}
	return nil
}
