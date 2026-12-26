package davyflixlive

import (
	"cmp"
	"hash/fnv"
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
	Episode   bool
	Season    int
	Number    int
	Aired     time.Time
	Added     time.Time
}

// slot is one movie or episode on a channel's timeline, from Start up to and
// not including End.
type slot struct {
	ContentID string
	ItemID    string
	Start     time.Time
	End       time.Time
}

// rebuild returns the timeline a channel should have, given the slots stored
// in start order. It is a pure function, so every server lays out the same
// one. Slots that started at or before now stay as they are: what is on air
// keeps its start when the rule or the library changes. The rest follows
// without a gap from the last kept slot, with the title after it in the
// channel's order; the order repeats.
func rebuild(c Channel, candidates []candidate, stored []slot, now time.Time) []slot {
	now = now.UTC().Truncate(time.Second)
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

// inOrder returns the playable candidates, each once, in the channel's order.
func inOrder(c Channel, candidates []candidate) []candidate {
	order := make([]candidate, 0, len(candidates))
	seen := make(map[string]bool, len(candidates))
	for _, o := range candidates {
		if o.Duration = o.Duration.Truncate(time.Second); o.Duration >= minimumPlaying && !seen[o.ContentID] {
			seen[o.ContentID] = true
			order = append(order, o)
		}
	}
	if c.Ordering == OrderShuffleShows {
		return shuffleShows(c.seed, max(c.EpisodesPerTurn, 1), order)
	}
	less := func(a, b candidate) int { return cmp.Compare(place(c.seed, a.ContentID), place(c.seed, b.ContentID)) }
	switch c.Ordering {
	case OrderOldest, OrderNewest:
		sign := 1
		if c.Ordering == OrderNewest {
			sign = -1
		}
		less = func(a, b candidate) int {
			return cmp.Or(
				// Titles without a date go last either way.
				compareBool(a.Aired.IsZero(), b.Aired.IsZero()),
				sign*a.Aired.Compare(b.Aired),
				cmp.Compare(a.ItemID, b.ItemID),
				compareEpisodes(a, b),
			)
		}
	case OrderAdded:
		less = func(a, b candidate) int {
			return cmp.Or(b.Added.Compare(a.Added), cmp.Compare(a.ItemID, b.ItemID), compareEpisodes(a, b))
		}
	}
	slices.SortFunc(order, func(a, b candidate) int {
		return cmp.Or(less(a, b), cmp.Compare(a.ContentID, b.ContentID))
	})
	return order
}

// shuffleShows mixes the titles while every series keeps its episode order:
// a series' episodes are cut in turns of perTurn, and its k-th of n turns is
// drawn from the k-th n-th of the pass. Every title plays once a pass, spread
// over it, and each time a series comes up it goes on where it was.
func shuffleShows(seed int64, perTurn int, all []candidate) []candidate {
	slices.SortFunc(all, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(a.ItemID, b.ItemID), compareEpisodes(a, b), cmp.Compare(a.ContentID, b.ContentID))
	})
	type turn struct {
		at     float64
		titles []candidate
	}
	var turns []turn
	for start := 0; start < len(all); {
		end := start + 1
		for all[start].Episode && end < len(all) && all[end].ItemID == all[start].ItemID {
			end++
		}
		show := all[start:end]
		count := (len(show) + perTurn - 1) / perTurn
		for k := range count {
			titles := show[k*perTurn : min((k+1)*perTurn, len(show))]
			turns = append(turns, turn{(float64(k) + place(seed, titles[0].ContentID)) / float64(count), titles})
		}
		start = end
	}
	slices.SortFunc(turns, func(a, b turn) int {
		return cmp.Or(cmp.Compare(a.at, b.at), cmp.Compare(a.titles[0].ContentID, b.titles[0].ContentID))
	})
	out := make([]candidate, 0, len(all))
	for _, t := range turns {
		out = append(out, t.titles...)
	}
	return out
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

// place is a title's spot in a seed's shuffle, from 0 up to 1. The mixing is
// written out (splitmix64) so the order cannot change with the Go release.
func place(seed int64, id string) float64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(id))
	x := uint64(seed) ^ h.Sum64() //nolint:gosec // G115: only the bits are mixed
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	x ^= x >> 31
	return float64(x>>11) / (1 << 53)
}
