package profileavatar

import (
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"testing"

	"github.com/Silo-Server/silo-server/internal/userstore"
)

// Every built-in avatar needs its picture, and a default never replaces an own
// avatar, never repeats within a household and does not move when another
// profile picks an avatar.
func TestDavyFlixDefaults(t *testing.T) {
	for _, id := range davyFlixPresetIDs {
		if _, err := os.Stat(filepath.Join("..", "..", "web", "public", "profile-avatars", id+".png")); err != nil {
			t.Errorf("picture of %s: %v", id, err)
		}
	}

	for _, style := range DavyFlixGeneratedStyles {
		for _, seed := range DavyFlixGeneratedSeeds {
			if id, _ := style.Preset(seed); !KnownPreset(id) {
				t.Errorf("the picker offers %s, which cannot be saved", id)
			}
		}
	}

	household := make([]userstore.Profile, len(davyFlixPresetIDs))
	for i := range household {
		household[i] = userstore.Profile{ID: "profile-" + strconv.Itoa(i), CreatedAt: "2026-01-01T00:00:" + strconv.Itoa(10+i)}
	}
	before := WithDavyFlixDefaults(household)
	seen := map[string]bool{}
	for _, p := range before {
		if seen[p.Avatar] || p.Avatar == "" {
			t.Errorf("profile %s got %q, empty or already taken", p.ID, p.Avatar)
		}
		seen[p.Avatar] = true
	}
	if household[0].Avatar != "" {
		t.Error("the stored profiles were changed")
	}

	household[0].Avatar = "upload:profile-avatars/1/a/original.webp"
	household[1].Avatar = "preset:avatar-3"
	slices.Reverse(household)
	after := WithDavyFlixDefaults(household)
	slices.Reverse(after)
	if after[0].Avatar != "upload:profile-avatars/1/a/original.webp" || after[1].Avatar != "preset:avatar-3" {
		t.Errorf("an own avatar was replaced: %q, %q", after[0].Avatar, after[1].Avatar)
	}
	for i := 2; i < len(after); i++ {
		if after[i].Avatar != before[i].Avatar {
			t.Errorf("profile %s moved from %q to %q", after[i].ID, before[i].Avatar, after[i].Avatar)
		}
	}
}
