// Package davyflixcinema is DavyFlix's cinema mode ("Bioscoopstand"): it
// tells a Home Assistant webhook when a chosen screen starts playing, pauses,
// reaches the credits or stops, so that the lamps can follow. The lamps
// themselves are Home Assistant's (deploy/davyflix/home-assistant). See
// CLAUDE.md.
package davyflixcinema

import "time"

// The events a screen reports.
const (
	EventPlay    = "play"
	EventPause   = "pause"
	EventCredits = "credits"
	EventStop    = "stop"
	EventTest    = "test"
)

const (
	// pauseAfter keeps a tap on pause and play, or a seek, from flashing the
	// lamps.
	pauseAfter = time.Second
	// stopAfter covers the gap between two episodes.
	stopAfter = 8 * time.Second
	// unknownAfter is how long a screen may show nothing after the server
	// started, or after it was chosen, before it counts as stopped. A film
	// may have ended while the server was down, with the lamps still dimmed.
	unknownAfter = time.Minute
	// maxAhead bounds how far a position is counted on from its last report.
	maxAhead = 30 * time.Second
)

// Playing is what a screen plays now.
type Playing struct {
	DeviceID string
	// Type is "movie" or "episode".
	Type  string
	Title string

	Paused     bool
	Position   float64
	PositionAt time.Time
	Duration   float64
	// CreditsStart is where the credits begin, 0 when the file has no marker.
	CreditsStart float64
}

// inCredits reports whether the credits run at now. A marker in the first
// half is not one of end credits.
func (p Playing) inCredits(now time.Time) bool {
	if p.CreditsStart <= 0 || p.Duration <= 0 || p.CreditsStart < p.Duration/2 {
		return false
	}
	position := p.Position
	if !p.Paused && !p.PositionAt.IsZero() {
		position += min(max(now.Sub(p.PositionAt), 0), maxAhead).Seconds()
	}
	return position >= p.CreditsStart
}

// Event is one change on a screen.
type Event struct {
	Name    string
	Playing Playing
}

// screen is what Home Assistant was last told about a screen.
type screen struct {
	told string
	last Playing
	// since is when the screen began to show something else than told.
	since time.Time
	next  string
	grace time.Duration
}

// tracker turns what the screens play into events. It is used by one
// goroutine.
type tracker struct{ screens map[string]*screen }

// observe takes what each of the followed screens plays now, and returns the
// events to send, in the order of devices.
func (t *tracker) observe(now time.Time, devices []string, playing map[string]Playing) []Event {
	followed := make(map[string]*screen, len(devices))
	var events []Event
	for _, id := range devices {
		if followed[id] != nil {
			continue
		}
		s := t.screens[id]
		if s == nil {
			s = &screen{grace: unknownAfter, last: Playing{DeviceID: id}}
		}
		followed[id] = s
		p, on := playing[id]
		if on {
			s.last = p
		}
		if name := s.step(now, p, on); name != "" {
			events = append(events, Event{Name: name, Playing: s.last})
		}
	}
	t.screens = followed
	return events
}

// step returns the event the screen's state calls for now, "" for none.
func (s *screen) step(now time.Time, p Playing, on bool) string {
	next, after := EventPlay, time.Duration(0)
	switch {
	case !on:
		next, after = EventStop, max(stopAfter, s.grace)
	case p.inCredits(now):
		next = EventCredits
	case p.Paused:
		next, after = EventPause, pauseAfter
		// Nothing to brighten for a film that starts out paused.
		if s.told == "" || s.told == EventStop {
			next, after = s.told, 0
		}
	}
	if next == s.told {
		s.next = ""
		return ""
	}
	if next != s.next {
		s.next, s.since = next, now
	}
	if now.Sub(s.since) < after {
		return ""
	}
	s.told, s.next, s.grace = next, "", 0
	return next
}
