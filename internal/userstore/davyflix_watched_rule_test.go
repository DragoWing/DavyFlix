package userstore

import "testing"

func TestIsWatchedPositionNearTheEnd(t *testing.T) {
	credits := func(start float64) ProgressThresholds {
		return ProgressThresholds{}.WithCredits(&start)
	}
	cases := []struct {
		name     string
		position float64
		duration float64
		t        ProgressThresholds
		want     bool
	}{
		{"past the percentage", 5500, 6000, ProgressThresholds{}, true},
		{"movie, 6 min left, no marker", 6000 - 360, 6000, ProgressThresholds{}, true},
		{"movie, 11 min left, no marker", 6000 - 660, 6000, ProgressThresholds{}, false},
		{"22-min episode, 3 min left", 1320 - 180, 1320, ProgressThresholds{}, true},
		{"22-min episode, 4 min left", 1320 - 240, 1320, ProgressThresholds{}, false},
		{"short clip gets no tail", 120, 180, ProgressThresholds{}, false},
		{"reached the credits marker", 5450, 6000, credits(5400), true},
		{"marker replaces the tail", 5300, 6000, credits(5400), false},
		{"a marker in the first half is ignored", 6000 - 360, 6000, credits(1000), true},
		{"admin percentage still applies", 5300, 6000, ProgressThresholds{WatchedPct: 85}, true},
		{"no duration", 100, 0, ProgressThresholds{}, false},
	}
	for _, tc := range cases {
		if got := IsWatchedPosition(tc.position, tc.duration, tc.t); got != tc.want {
			t.Errorf("%s: IsWatchedPosition(%v, %v) = %v, want %v", tc.name, tc.position, tc.duration, got, tc.want)
		}
	}
}
