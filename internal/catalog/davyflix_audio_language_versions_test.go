package catalog

import (
	"testing"
	"time"
)

func TestDavyFlixPreferredAudioLanguageOrderAndLastFile(t *testing.T) {
	rank := func(r int) *int { return &r }
	id := func(n int) *int { return &n }
	probed := time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)

	// The probed Japanese row would come first on its own; the German dub
	// stays ahead of it.
	versions := []FileVersion{
		{FileID: 1, audioLanguageRank: rank(3)},
		{FileID: 2, audioLanguageRank: rank(3), ProbedAt: &probed},
		{FileID: 3, audioLanguageRank: rank(0)},
	}
	versions = davyflixPreparedVersionsFirst(versions)
	preferAudioLanguageVersionOrder(versions)
	if versions[0].FileID != 3 || !versions[0].AudioLanguageMatch() || versions[1].FileID != 2 {
		t.Fatalf("order = %d,%d,%d; want 3,2,1", versions[0].FileID, versions[1].FileID, versions[2].FileID)
	}

	cases := []struct {
		name     string
		versions []FileVersion
		last     int
		keep     bool
	}{
		{"last file in another language is dropped", versions, 1, false},
		{"last file in the preferred language stays", versions, 3, true},
		{"no ranks keeps the last file", []FileVersion{{FileID: 1}, {FileID: 3}}, 1, true},
		{"local row without rank keeps the last file", append([]FileVersion{{FileID: 9}}, versions...), 9, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			userData := &SeasonUserData{LastFileID: id(tc.last)}
			PreferAudioLanguageOverLastFile(userData, tc.versions)
			if got := userData.LastFileID != nil; got != tc.keep {
				t.Fatalf("kept last file = %v, want %v", got, tc.keep)
			}
		})
	}
}
