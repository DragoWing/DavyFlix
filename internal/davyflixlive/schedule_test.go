package davyflixlive

import (
	"fmt"
	"slices"
	"testing"
	"time"
)

var testNow = time.Date(2026, 12, 26, 20, 0, 0, 0, time.UTC)

func testTitles() []candidate {
	var out []candidate
	for _, show := range []string{"a", "b", "c"} {
		for e := 1; e <= 12; e++ {
			out = append(out, candidate{ContentID: fmt.Sprintf("%s-%02d", show, e), ItemID: show, Duration: 22 * time.Minute, Episode: true, Season: 1 + e/7, Number: e})
		}
	}
	return append(out, candidate{ContentID: "m", ItemID: "m", Duration: 100 * time.Minute},
		candidate{ContentID: "unknown-length", ItemID: "unknown-length"})
}

// A channel is on around the clock: no gap, no overlap, whatever is stored.
func checkTimeline(t *testing.T, slots []slot, from, until time.Time) {
	t.Helper()
	for i, s := range slots {
		if !s.End.After(s.Start) || i > 0 && !s.Start.Equal(slots[i-1].End) {
			t.Fatalf("slot %d breaks the timeline: %+v", i, s)
		}
	}
	if slots[0].Start.After(from) || slots[len(slots)-1].End.Before(until) {
		t.Fatalf("timeline runs %s - %s", slots[0].Start, slots[len(slots)-1].End)
	}
}

func onAt(slots []slot, at time.Time) slot {
	for _, s := range slots {
		if !s.Start.After(at) && s.End.After(at) {
			return s
		}
	}
	return slot{}
}

func TestRebuildKeepsWhatIsOnAir(t *testing.T) {
	c := Channel{Ordering: OrderShuffleShows, EpisodesPerTurn: 2, seed: 7, anchor: testNow}
	first := rebuild(c, testTitles(), nil, testNow)
	checkTimeline(t, first, testNow, testNow.Add(windowAhead))

	// An hour later the same rule continues exactly as announced.
	later := testNow.Add(time.Hour)
	again := rebuild(c, testTitles(), first, later)
	checkTimeline(t, again, testNow, later.Add(windowAhead))
	for i := range first {
		if i < len(again) && first[i] != again[i] {
			t.Fatalf("slot %d moved from %+v to %+v", i, first[i], again[i])
		}
	}

	// Another rule keeps the programme on air to its end.
	on := onAt(again, later)
	changed := rebuild(c, []candidate{{ContentID: "new", ItemID: "new", Duration: time.Hour}}, again, later)
	checkTimeline(t, changed, later, later.Add(windowAhead))
	if onAt(changed, later) != on || onAt(changed, on.End).ContentID != "new" {
		t.Fatalf("on air %+v, then %+v", onAt(changed, later), onAt(changed, on.End))
	}

	// Nothing left to play: what is on air ends, nothing follows.
	if empty := rebuild(c, nil, changed, later); empty[len(empty)-1] != on {
		t.Fatalf("empty rule ends with %+v", empty[len(empty)-1])
	}
	// A server that was off for a month has no month to fill in.
	month := testNow.Add(30 * 24 * time.Hour)
	back := rebuild(c, testTitles(), first, month)
	checkTimeline(t, back, month.Add(-windowBack), month.Add(windowAhead))
	if len(back) > maxAheadSlots {
		t.Fatalf("%d slots", len(back))
	}
}

func TestOrders(t *testing.T) {
	for _, ordering := range []string{OrderShuffleShows, OrderShuffle, OrderOldest, OrderNewest, OrderAdded} {
		c := Channel{Ordering: ordering, EpisodesPerTurn: 2, seed: 7}
		order := inOrder(c, testTitles())
		if len(order) != 37 {
			t.Fatalf("%s plays %d of 37 titles", ordering, len(order))
		}
		shuffled := testTitles()
		slices.Reverse(shuffled)
		if !slices.Equal(order, inOrder(c, shuffled)) {
			t.Fatalf("%s depends on the order the library was read in", ordering)
		}
	}
	// Series run in episode order, and are mixed.
	last, switches, previous := map[string]int{}, 0, ""
	for _, o := range inOrder(Channel{Ordering: OrderShuffleShows, EpisodesPerTurn: 2, seed: 7}, testTitles()) {
		if o.Episode {
			if o.Number != last[o.ItemID]+1 {
				t.Fatalf("%s follows episode %d", o.ContentID, last[o.ItemID])
			}
			last[o.ItemID] = o.Number
		}
		if o.ItemID != previous {
			switches++
		}
		previous = o.ItemID
	}
	if switches < 10 {
		t.Fatalf("only %d changes of show", switches)
	}
}
