package davyflixcinema

import (
	"slices"
	"testing"
	"time"
)

// TestScreenEvents walks one screen through an evening, one second a step.
func TestScreenEvents(t *testing.T) {
	const credits = 5400
	start := time.Date(2026, 12, 31, 20, 0, 0, 0, time.UTC)
	film := Playing{DeviceID: "tv", Type: "movie", Duration: 6000, CreditsStart: credits, Position: 10}
	paused, atCredits, noMarker := film, film, film
	paused.Paused = true
	atCredits.Position = credits
	noMarker.CreditsStart, noMarker.Position = 0, 5990
	type step struct {
		playing *Playing
		seconds int
	}
	for _, tt := range []struct {
		name  string
		steps []step
		want  []string
	}{
		{"play, pause, resume, stop", []step{{&film, 5}, {&paused, 5}, {&film, 5}, {nil, 12}}, []string{EventPlay, EventPause, EventPlay, EventStop}},
		{"a tap on pause", []step{{&film, 5}, {&paused, 1}, {&film, 5}}, []string{EventPlay}},
		{"the next episode", []step{{&film, 5}, {nil, 5}, {&film, 5}}, []string{EventPlay}},
		{"credits, paused in them, stop", []step{{&film, 5}, {&atCredits, 5}, {nil, 12}}, []string{EventPlay, EventCredits, EventStop}},
		{"back from the credits", []step{{&atCredits, 5}, {&film, 5}}, []string{EventCredits, EventPlay}},
		{"no credits marker", []step{{&noMarker, 5}, {nil, 12}}, []string{EventPlay, EventStop}},
		{"opened paused", []step{{nil, 70}, {&paused, 5}, {&film, 5}}, []string{EventStop, EventPlay}},
		{"nothing after a server start", []step{{nil, 50}}, nil},
		{"ended while the server was down", []step{{nil, 70}}, []string{EventStop}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var tr tracker
			var got []string
			now := start
			for _, s := range tt.steps {
				for range s.seconds {
					playing := map[string]Playing{}
					if s.playing != nil {
						playing["tv"] = *s.playing
					}
					for _, e := range tr.observe(now, []string{"tv"}, playing) {
						got = append(got, e.Name)
					}
					now = now.Add(time.Second)
				}
			}
			if !slices.Equal(got, tt.want) {
				t.Fatalf("events = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestCreditsAreCountedOnFromTheLastReport(t *testing.T) {
	now := time.Now()
	p := Playing{Duration: 6000, CreditsStart: 5400, Position: 5398, PositionAt: now.Add(-3 * time.Second)}
	if !p.inCredits(now) {
		t.Fatal("the credits began since the last report")
	}
	if p.Paused = true; p.inCredits(now) {
		t.Fatal("a paused film does not move")
	}
	if p = (Playing{Duration: 6000, CreditsStart: 100, Position: 200}); p.inCredits(now) {
		t.Fatal("a marker in the first half is not one of end credits")
	}
}
