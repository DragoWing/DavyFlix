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

// layOut lays a channel out and stores what it reached, as a build does.
func layOut(c *Channel, titles []candidate, stored []slot, now time.Time) []slot {
	timeline, reached := rebuild(*c, titles, stored, now)
	c.progress = reached
	return timeline
}

func TestRebuildKeepsWhatIsOnAir(t *testing.T) {
	for _, ordering := range []string{OrderShuffleShows, OrderShuffle, OrderOldest} {
		c := Channel{Ordering: ordering, EpisodesPerTurn: 2, Balance: BalanceEqual, Start: StartFirst, seed: 7, anchor: testNow}
		first := layOut(&c, testTitles(), nil, testNow)
		checkTimeline(t, first, testNow, testNow.Add(windowAhead))

		// Hours later the same rule continues exactly as announced.
		again, later := first, testNow
		for range 5 {
			later = later.Add(7 * time.Hour)
			before := again
			again = layOut(&c, testTitles(), before, later)
			checkTimeline(t, again, later, later.Add(windowAhead))
			for _, s := range before {
				if s.Start.After(later) && onAt(again, s.Start) != s {
					t.Fatalf("%s: %+v moved to %+v", ordering, s, onAt(again, s.Start))
				}
			}
		}

		// Another rule keeps the programme on air to its end.
		on := onAt(again, later)
		changed := layOut(&c, []candidate{{ContentID: "new", ItemID: "new", Duration: time.Hour}}, again, later)
		checkTimeline(t, changed, later, later.Add(windowAhead))
		if onAt(changed, later) != on || onAt(changed, on.End).ContentID != "new" {
			t.Fatalf("on air %+v, then %+v", onAt(changed, later), onAt(changed, on.End))
		}

		// Nothing left to play: what is on air ends, nothing follows.
		if empty := layOut(&c, nil, changed, later); empty[len(empty)-1] != on {
			t.Fatalf("empty rule ends with %+v", empty[len(empty)-1])
		}
		// A server that was off for a month has no month to fill in.
		month := testNow.Add(30 * 24 * time.Hour)
		back := layOut(&c, testTitles(), first, month)
		checkTimeline(t, back, month, month.Add(windowAhead))
		if len(back) > maxAheadSlots {
			t.Fatalf("%d slots", len(back))
		}
	}
}

func TestFixedOrders(t *testing.T) {
	for _, ordering := range []string{OrderOldest, OrderNewest, OrderAdded, OrderCollection} {
		order := inOrder(Channel{Ordering: ordering}, testTitles())
		shuffled := testTitles()
		slices.Reverse(shuffled)
		if len(order) != 37 || !slices.Equal(order, inOrder(Channel{Ordering: ordering}, shuffled)) {
			t.Fatalf("%s plays %d of 37 titles, or depends on the order the library was read in", ordering, len(order))
		}
	}
}

// Series take turns, each in episode order, however short the memory of the
// stored slots is; the length of a series decides only by_length.
func TestRotationTakesTurns(t *testing.T) {
	var titles []candidate
	for show, count := range map[string]int{"long": 60, "short": 6, "mid": 20} {
		for e := range count {
			titles = append(titles, candidate{ContentID: fmt.Sprintf("%s-%03d", show, e), ItemID: show, Duration: 30 * time.Minute, Episode: true, Season: 1, Number: e + 1})
		}
	}
	for i := range titles {
		if titles[i].ItemID == "mid" && titles[i].Number <= 2 {
			titles[i].Subtitle = fmt.Sprintf("The Siege (%d)", titles[i].Number)
		}
	}
	size := map[string]int{"long": 60, "short": 6, "mid": 20}
	for _, balance := range []string{BalanceEqual, BalanceByLength} {
		c := Channel{Ordering: OrderShuffleShows, EpisodesPerTurn: 1, Balance: balance, Start: StartFirst, seed: 11, anchor: testNow}
		var stored []slot
		played, last := map[string]int{}, map[string]int{}
		previous := slot{}
		for day := range 12 {
			now := testNow.Add(time.Duration(day) * 24 * time.Hour)
			stored = layOut(&c, titles, stored, now)
			for _, s := range stored {
				if s.Start.Before(now) || !s.Start.Before(now.Add(24*time.Hour)) {
					continue
				}
				var number int
				if _, err := fmt.Sscanf(s.ContentID[len(s.ContentID)-3:], "%d", &number); err != nil {
					t.Fatal(err)
				}
				number++
				if number != last[s.ItemID]%size[s.ItemID]+1 {
					t.Fatalf("%s: %s follows episode %d", balance, s.ContentID, last[s.ItemID])
				}
				if s.ContentID == "mid-001" && previous.ContentID != "mid-000" {
					t.Fatalf("%s: part two follows %s", balance, previous.ContentID)
				}
				last[s.ItemID], previous = number, s
				played[s.ItemID]++
			}
		}
		if even := played["short"] > played["long"]/2; even != (balance == BalanceEqual) {
			t.Fatalf("%s plays %v", balance, played)
		}
	}
}
