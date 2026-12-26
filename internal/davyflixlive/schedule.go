package davyflixlive

import (
	"cmp"
	"slices"
	"time"
)

// The stretch of a timeline that is stored, around now, and the most slots
// that are laid out ahead of now.
const (
	windowBack     = 24 * time.Hour
	windowAhead    = 7 * 24 * time.Hour
	maxAheadSlots  = 3000
	minimumPlaying = time.Minute
)

// candidate is a movie or episode a channel can play.
type candidate struct {
	ContentID string
	ItemID    string
	Duration  time.Duration
	Title     string
	// Subtitle is an episode's own title; its parts of one story are told by it.
	Subtitle string
	// Position is the title's place in the rule's collection.
	Position int
	Episode  bool
	Season   int
	Number   int
	Aired    time.Time
	Added    time.Time
}

// slot is one movie or episode on a channel's timeline, from Start up to and
// not including End.
type slot struct {
	ContentID string
	ItemID    string
	Start     time.Time
	End       time.Time
	// Turn is the slot's place in the rotation; zero without one.
	Turn slotTurn
}

// rebuild returns the timeline a channel should have, given the slots stored
// in start order, and how far its series have come. It is a pure function, so
// every server lays out the same one. Slots that started at or before now stay
// as they are: what is on air keeps its start when the rule or the library
// changes. The rest follows without a gap from the last kept slot.
func rebuild(c Channel, candidates []candidate, stored []slot, now time.Time) ([]slot, rotationState) {
	now = now.UTC().Truncate(time.Second)
	if c.Ordering == OrderShuffle || c.Ordering == OrderShuffleShows {
		return rotate(c, candidates, stored, now)
	}
	return repeat(c, candidates, stored, now), c.progress
}

// repeat lays out one fixed order over and over, going on with the title
// after the last kept slot.
func repeat(c Channel, candidates []candidate, stored []slot, now time.Time) []slot {
	from, until := now.Add(-windowBack), now.Add(windowAhead)
	var timeline []slot
	for _, s := range stored {
		if !s.Start.After(now) && s.End.After(from) {
			timeline = append(timeline, s)
		}
	}
	order := inOrder(c, candidates)
	if len(order) == 0 {
		return timeline
	}
	at, next := resume(c, order, timeline, from)
	// Long off the air: do not fill the past, go on from here.
	for ahead := 0; at.Before(until) && ahead < maxAheadSlots; next = (next + 1) % len(order) {
		end := at.Add(order[next].Duration)
		if end.After(from) {
			timeline = append(timeline, slot{ContentID: order[next].ContentID, ItemID: order[next].ItemID, Start: at, End: end})
		}
		if end.After(now) {
			ahead++
		}
		at = end
	}
	return timeline
}

// resume is when the next slot starts and which title of order it plays.
func resume(c Channel, order []candidate, kept []slot, from time.Time) (time.Time, int) {
	if len(kept) > 0 {
		at := kept[len(kept)-1].End
		place := make(map[string]int, len(order))
		for i := range order {
			place[order[i].ContentID] = i
		}
		for i := len(kept) - 1; i >= 0; i-- {
			if p, ok := place[kept[i].ContentID]; ok {
				return at, (p + 1) % len(order)
			}
		}
		return at, 0
	}
	anchor := c.anchor.UTC().Truncate(time.Second)
	if !anchor.Before(from) {
		return anchor, 0
	}
	// Skip the whole passes through the order that end before the window.
	var pass time.Duration
	for _, o := range order {
		pass += o.Duration
	}
	return anchor.Add(from.Sub(anchor).Truncate(pass)), 0
}

// playable returns the candidates that can be scheduled, each once.
func playable(candidates []candidate) []candidate {
	out := make([]candidate, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for _, o := range candidates {
		if o.Duration = o.Duration.Truncate(time.Second); o.Duration >= minimumPlaying && !seen[o.ContentID] {
			seen[o.ContentID] = true
			out = append(out, o)
		}
	}
	return out
}

// inOrder returns the playable candidates in the channel's fixed order.
func inOrder(c Channel, candidates []candidate) []candidate {
	order := playable(candidates)
	var less func(a, b candidate) int
	switch c.Ordering {
	case OrderCollection:
		less = func(a, b candidate) int { return cmp.Compare(a.Position, b.Position) }
	case OrderAdded:
		less = func(a, b candidate) int { return b.Added.Compare(a.Added) }
	default:
		sign := 1
		if c.Ordering == OrderNewest {
			sign = -1
		}
		less = func(a, b candidate) int {
			// Titles without a date go last either way.
			return cmp.Or(compareBool(a.Aired.IsZero(), b.Aired.IsZero()), sign*a.Aired.Compare(b.Aired))
		}
	}
	slices.SortFunc(order, func(a, b candidate) int {
		return cmp.Or(less(a, b), cmp.Compare(a.ItemID, b.ItemID), compareEpisodes(a, b), cmp.Compare(a.ContentID, b.ContentID))
	})
	return order
}

func compareEpisodes(a, b candidate) int {
	return cmp.Or(cmp.Compare(a.Season, b.Season), cmp.Compare(a.Number, b.Number))
}

func compareBool(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}
