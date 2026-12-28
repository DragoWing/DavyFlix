package handlers

import (
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/userstore"
)

func TestHistoryPlayOutcome(t *testing.T) {
	const duration = 4920.0 // 1h 22m
	start := time.Date(2026, 12, 27, 20, 0, 0, 0, time.UTC)
	played := func(from, to float64) playback.WatchTime {
		var w playback.WatchTime
		w.Observe(from, false, start)
		w.Observe(to, false, start.Add(time.Duration(to-from)*time.Second))
		return w
	}
	restarted := played(0, duration)
	restarted.Observe(0, false, restarted.Until.Add(time.Second))
	restarted.Observe(5, false, restarted.Until.Add(5*time.Second))
	seekedToEnd := played(0, 60)
	seekedToEnd.Observe(4900, false, seekedToEnd.Until.Add(time.Second))
	seekedToEnd.Observe(65, false, seekedToEnd.Until.Add(time.Second))

	cases := []struct {
		name          string
		position      float64
		watch         playback.WatchTime
		sampled       bool
		wantPosition  float64
		wantCompleted bool
	}{
		{"stopped at the end", duration, played(0, duration), true, duration, true},
		{"started again after the end", 5, restarted, true, duration, true},
		{"looked at the end and went back", 65, seekedToEnd, true, 65, false},
		{"stopped halfway", 2400, played(0, 2400), true, 2400, false},
		{"expired without a progress report", duration, playback.WatchTime{}, false, duration, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			session := &playback.Session{Position: tc.position, Watch: tc.watch}
			position, completed := historyPlayOutcome(session, duration, userstore.ProgressThresholds{}, tc.sampled)
			if position != tc.wantPosition || completed != tc.wantCompleted {
				t.Fatalf("outcome = %v, %v; want %v, %v", position, completed, tc.wantPosition, tc.wantCompleted)
			}
		})
	}
}

// A virtual film stopped before its probe has no duration of its own; its
// catalog runtime stands in, or the Continue Watching minimum cannot apply.
func TestProgressDurationUsesFilmRuntime(t *testing.T) {
	h := &PlaybackHandler{DavyFlixTitleLookup: staticRuntimeItemLookup{runtime: 108}}
	if got := h.progressDurationSeconds(t.Context(), &models.MediaFile{ContentID: "film"}); got != 108*60 {
		t.Fatalf("duration = %v, want the film's runtime", got)
	}
	if got := h.progressDurationSeconds(t.Context(), &models.MediaFile{ContentID: "film", Duration: 6500}); got != 6500 {
		t.Fatalf("duration = %v, want the file's own", got)
	}
}
