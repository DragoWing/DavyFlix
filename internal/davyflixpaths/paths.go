// Package davyflixpaths picks DavyFlix's default directories.
//
// DavyFlix: a new installation uses davyflix names (/var/lib/davyflix/...,
// /tmp/davyflix-transcode). Older images and compose files used the vio or
// silo names. An installation that still mounts, or has data in, one of those
// keeps using it, so an upgrade never strands artwork, plugins, the Jellyfin
// web client or transcodes. Brand order is DavyFlix, then Vio, then Silo, the
// same order envutil applies to DAVYFLIX_, VIO_ and SILO_ variables.
package davyflixpaths

import (
	"bufio"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// Brands lists the directory name prefixes, newest first.
var Brands = []string{"davyflix", "vio", "silo"}

// LibRoot holds the persistent data directories (/var/lib/<brand>/...).
const LibRoot = "/var/lib"

// TmpRoot holds the scratch directories (/tmp/<brand>-transcode). It is
// literally /tmp, not os.TempDir(), because the image and compose files mount
// these exact paths.
const TmpRoot = "/tmp"

// candidate is one brand's version of a directory. root is the brand's top
// directory: a mount at root or anywhere between root and path counts as the
// operator mounting this candidate.
type candidate struct {
	path string
	root string
}

// LibDir returns /var/lib/<brand>/<sub> for the brand in use.
func LibDir(sub string) string { return resolve(libCandidates(sub)) }

// LibDirs returns every brand's /var/lib/<brand>/<sub>, newest first.
func LibDirs(sub string) []string { return paths(libCandidates(sub)) }

// SiblingDir returns <parent>/<brand>-<name> for the brand in use.
func SiblingDir(parent, name string) string { return resolve(siblingCandidates(parent, name)) }

// SiblingDirs returns every brand's <parent>/<brand>-<name>, newest first.
func SiblingDirs(parent, name string) []string { return paths(siblingCandidates(parent, name)) }

// TmpDir returns /tmp/<brand>-<name> for the brand in use.
func TmpDir(name string) string { return SiblingDir(TmpRoot, name) }

// TmpDirs returns every brand's /tmp/<brand>-<name>, newest first.
func TmpDirs(name string) []string { return SiblingDirs(TmpRoot, name) }

// TranscodeDir is the default playback.transcode_dir.
func TranscodeDir() string { return TmpDir("transcode") }

// IsOneOf reports whether path names one of dirs, ignoring trailing slashes.
// Callers use it to treat a stored value that only repeats an old default as
// the default.
func IsOneOf(path string, dirs []string) bool {
	path = strings.TrimSpace(path)
	if path == "" {
		return false
	}
	path = filepath.Clean(path)
	for _, dir := range dirs {
		if path == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

func libCandidates(sub string) []candidate {
	out := make([]candidate, 0, len(Brands))
	for _, brand := range Brands {
		root := filepath.Join(LibRoot, brand)
		out = append(out, candidate{path: filepath.Join(root, sub), root: root})
	}
	return out
}

func siblingCandidates(parent, name string) []candidate {
	out := make([]candidate, 0, len(Brands))
	for _, brand := range Brands {
		dir := filepath.Join(parent, brand+"-"+name)
		out = append(out, candidate{path: dir, root: dir})
	}
	return out
}

func paths(cands []candidate) []string {
	out := make([]string, len(cands))
	for i, c := range cands {
		out[i] = c.path
	}
	return out
}

// resolve returns the first candidate in use, or the newest name when none
// is. A candidate is in use when it is mounted or already holds files, and
// this process can write there. The newest name wins ties, so an operator
// who mounts the davyflix path gets it even with an old directory around.
func resolve(cands []candidate) string {
	return resolveWith(cands, mountPoints())
}

func resolveWith(cands []candidate, mounts []string) string {
	if len(cands) == 0 {
		return ""
	}
	for _, c := range cands {
		if (mountedWithin(mounts, c) || nonEmptyDir(c.path)) && writable(c.path) {
			return c.path
		}
	}
	return cands[0].path
}

func mountedWithin(mounts []string, c candidate) bool {
	for _, m := range mounts {
		if within(m, c.root) && within(c.path, m) {
			return true
		}
	}
	return false
}

// within reports whether path is dir or lies beneath it.
func within(path, dir string) bool {
	path, dir = filepath.Clean(path), filepath.Clean(dir)
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

func nonEmptyDir(path string) bool {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return false
	}
	defer func() { _ = f.Close() }()
	names, _ := f.Readdirnames(1)
	return len(names) > 0
}

// writable reports whether this process can create a file in path, or, when
// path does not exist yet, in its nearest existing parent (where it would be
// created). It probes with a temporary file because permission bits alone do
// not answer this for bind mounts and user namespaces.
func writable(path string) bool {
	dir := filepath.Clean(path)
	for {
		info, err := os.Stat(dir)
		if err == nil {
			if !info.IsDir() {
				return false
			}
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return false
		}
		dir = parent
	}
	probe, err := os.CreateTemp(dir, ".davyflix-write-probe-*")
	if err != nil {
		return false
	}
	name := probe.Name()
	_ = probe.Close()
	_ = os.Remove(name)
	return true
}

var (
	mountsOnce sync.Once
	mounts     []string
	// mountInfoPath is a variable so tests can point it at a fixture.
	mountInfoPath = "/proc/self/mountinfo"
)

// mountPoints lists this process's mount points. Mounts do not change while
// the server runs, so the table is read once. Without /proc (macOS, Windows)
// it is empty and only existing data marks a directory in use.
func mountPoints() []string {
	mountsOnce.Do(func() { mounts = readMountPoints(mountInfoPath) })
	return mounts
}

func readMountPoints(path string) []string {
	f, err := os.Open(filepath.Clean(path))
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	var out []string
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) < 5 {
			continue
		}
		point := unescapeMountField(fields[4])
		if point == "/" {
			continue
		}
		out = append(out, point)
	}
	return out
}

// unescapeMountField decodes the octal escapes (\040 for a space) the kernel
// writes into mountinfo.
func unescapeMountField(s string) string {
	if !strings.Contains(s, `\`) {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+4 <= len(s) {
			if v, err := strconv.ParseUint(s[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(v))
				i += 3
				continue
			}
		}
		b.WriteByte(s[i])
	}
	return b.String()
}
