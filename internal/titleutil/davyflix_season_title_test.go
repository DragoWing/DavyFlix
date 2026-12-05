package titleutil

import "testing"

func TestIsNumberedSeasonTitle(t *testing.T) {
	for _, tc := range []struct {
		title  string
		number int
		want   bool
	}{
		{"Season 1", 1, true},
		{"Seizoen 3", 3, true},
		{"Staffel 03", 3, true},
		{"3. Sezon", 3, true},
		{"第 2 季", 2, true},
		{"Specials", 0, true},
		{"Season 2", 1, false},
		{"Murder House", 1, false},
		{"Season 1: Murder House", 1, false},
		{"", 1, false},
	} {
		if got := IsNumberedSeasonTitle(tc.title, tc.number); got != tc.want {
			t.Errorf("IsNumberedSeasonTitle(%q, %d) = %v, want %v", tc.title, tc.number, got, tc.want)
		}
	}
}
