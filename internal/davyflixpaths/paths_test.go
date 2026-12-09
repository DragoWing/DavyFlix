package davyflixpaths

import (
	"os"
	"path/filepath"
	"testing"
)

// An upgrade must keep the directory an old compose file mounts or an old
// install filled, and a new install must get the davyflix name.
func TestResolveKeepsLegacyDirectoriesInUse(t *testing.T) {
	cases := []struct {
		name    string
		mounted []string // brand dirs that are mount points
		filled  []string // brand dirs that hold a file
		want    string
	}{
		{name: "fresh install", want: "davyflix"},
		{name: "old compose mounts vio", mounted: []string{"vio"}, want: "vio"},
		{name: "silo data left on disk", filled: []string{"silo"}, want: "silo"},
		{name: "vio beats silo", filled: []string{"silo", "vio"}, want: "vio"},
		{name: "new mount beats old data", mounted: []string{"davyflix"}, filled: []string{"vio"}, want: "davyflix"},
		{name: "davyflix data beats old mount", mounted: []string{"vio"}, filled: []string{"davyflix"}, want: "davyflix"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			parent := t.TempDir()
			var mounts []string
			for _, brand := range tc.mounted {
				dir := filepath.Join(parent, brand+"-transcode")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				mounts = append(mounts, dir)
			}
			for _, brand := range tc.filled {
				dir := filepath.Join(parent, brand+"-transcode")
				if err := os.MkdirAll(dir, 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "x"), nil, 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got := resolveWith(siblingCandidates(parent, "transcode"), mounts)
			if want := filepath.Join(parent, tc.want+"-transcode"); got != want {
				t.Fatalf("got %s, want %s", got, want)
			}
		})
	}
}

// A mount of /var/lib/vio/compat must count for /var/lib/vio/compat/jellyfin-web,
// which does not exist yet inside it.
func TestResolveCountsAMountAboveTheDirectory(t *testing.T) {
	base := t.TempDir()
	var cands []candidate
	for _, brand := range Brands {
		root := filepath.Join(base, brand)
		cands = append(cands, candidate{path: filepath.Join(root, "compat", "jellyfin-web"), root: root})
	}
	compat := filepath.Join(base, "vio", "compat")
	if err := os.MkdirAll(compat, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := resolveWith(cands, []string{compat}), cands[1].path; got != want {
		t.Fatalf("got %s, want %s", got, want)
	}
	// A mount of the whole of /var/lib is not the operator choosing vio.
	if got, want := resolveWith(cands, []string{base}), cands[0].path; got != want {
		t.Fatalf("mount above the brand root: got %s, want %s", got, want)
	}
}

func TestReadMountPointsUnescapes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mountinfo")
	data := "22 1 0:21 / / rw - overlay overlay rw\n" +
		"30 22 8:1 /opt/vio/artwork /var/lib/vio/artwork rw - ext4 /dev/sda1 rw\n" +
		"31 22 8:1 /x /tmp/my\\040dir rw - ext4 /dev/sda1 rw\n"
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
	got := readMountPoints(path)
	if len(got) != 2 || got[0] != "/var/lib/vio/artwork" || got[1] != "/tmp/my dir" {
		t.Fatalf("got %q", got)
	}
}
