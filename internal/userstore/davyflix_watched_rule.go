package userstore

// DavyFlix fork: a play counts as watched near its end, not only past the
// watched percentage.
//
// Without a credits marker the server cannot tell where the credits start, and
// viewers stop when they do. With the percentage alone such a play stayed
// partial: out of Continue Watching it never went, Next Up did not move on, and
// trackers never heard of it. A play now also counts as watched when:
//
//   - the file has a credits marker (TheIntroDB, chapters, local detection) and
//     the position reached it, or
//   - the file has none and less than the end tail is left: 15% of the
//     runtime, at least 2 and at most 10 minutes. A 22-minute episode needs
//     under 3.3 minutes left, a 45-minute one under 6.75, anything from about
//     67 minutes on under 10.
//
// The watched percentage still applies as well. The same rule, with the
// default percentage, marks existing history in migration
// 20261209070000_davyflix_watched_near_end.sql; keep the two in step.

const (
	// endTailFraction is the share of the runtime the end tail covers.
	endTailFraction = 0.15
	// endTailMinSeconds and endTailMaxSeconds bound the end tail.
	endTailMinSeconds = 120.0
	endTailMaxSeconds = 600.0
	// creditsMarkerMinFraction rejects a credits marker that starts in the
	// first half of the file, which is a misdetection rather than credits.
	creditsMarkerMinFraction = 0.5
)

// EndTailSeconds is how close to the end a play without a credits marker must
// get to count as watched.
func EndTailSeconds(duration float64) float64 {
	tail := duration * endTailFraction
	if tail < endTailMinSeconds {
		tail = endTailMinSeconds
	}
	if tail > endTailMaxSeconds {
		tail = endTailMaxSeconds
	}
	return tail
}

// IsWatchedPosition reports whether a play that ended at position counts as
// watched: past the watched percentage, at the credits marker, or (without a
// marker) inside the end tail. The single home of the rule; every place that
// decides completion from a position calls it.
func IsWatchedPosition(position, duration float64, t ProgressThresholds) bool {
	if duration <= 0 || position <= 0 {
		return false
	}
	if position/duration > WatchedFraction(t.WatchedPct) {
		return true
	}
	if credits := t.CreditsStartSeconds; credits > 0 && credits < duration && credits >= duration*creditsMarkerMinFraction {
		return position >= credits
	}
	// A clip under four minutes gets no tail, so it is not watched as soon as
	// it starts.
	tail := EndTailSeconds(duration)
	if tail > duration/2 {
		return false
	}
	return duration-position <= tail
}
