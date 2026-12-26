package davyflixlive

import (
	"cmp"
	"hash/fnv"
	"maps"
	"slices"
	"strconv"
	"time"
)

// This file is Silo's rotation (internal/tv/rotation.go upstream), on titles
// instead of files: streams of a virtual library come and go.

// slotTurn is a slot's place in a rotation: its round, and where in the round
// its turn falls, above 0 and at most 1. The zero slotTurn is a slot laid out
// without a rotation.
type slotTurn struct {
	Round int64   `json:"r"`
	Place float64 `json:"p"`
}

// rotationState is what a rotation remembers of the slots that have started, so
// that a show goes on from its last episode however long ago that was: slots
// themselves are kept for a day.
type rotationState struct {
	// Through is the start of the last slot counted.
	Through time.Time `json:"through"`
	// Last is that slot's turn: where the rounds go on when no slot is left,
	// after a long time off or a restore, which brings back no slots.
	Last slotTurn `json:"last"`
	// Shows is the last episode aired of each series, by content id.
	Shows map[string]episodePlace `json:"shows,omitempty"`
	// Movies is the place in the shuffled movies that equal turns take from.
	Movies moviePlace `json:"movies"`
}

// episodePlace names an episode by its id and, for when it left the
// library, by its numbers.
type episodePlace struct {
	ContentID string `json:"id"`
	Season    int    `json:"s,omitempty"`
	Episode   int    `json:"e,omitempty"`
}

// moviePlace is the last movie aired: its round through the movies and its
// place in that round, 0 before any has aired.
type moviePlace struct {
	Round int64   `json:"r,omitempty"`
	Place float64 `json:"p,omitempty"`
}

// rotationShow is one series of a rotation, in episode order.
type rotationShow struct {
	id       string
	episodes []candidate
	// joined[i] is true when episode i+1 carries on the story of episode i.
	joined []bool
}

// turnsThrough is how many turns of perTurn episodes play the show about
// once. A turn plays on to the end of a story. Fewer episodes than half a
// turn left at the end are no turn of their own: it would play a whole one.
func (s *rotationShow) turnsThrough(perTurn int) (turns int) {
	for at := 0; at < len(s.episodes) && (turns == 0 || 2*(len(s.episodes)-at) >= perTurn); turns++ {
		at = min(at+perTurn, len(s.episodes))
		for s.joined[at-1] {
			at++
		}
	}
	return turns
}

// next is the index of the episode that follows place.
func (s *rotationShow) next(place episodePlace) int {
	for i := range s.episodes {
		if s.episodes[i].ContentID == place.ContentID {
			return (i + 1) % len(s.episodes)
		}
	}
	at := candidate{Season: place.Season, Number: place.Episode}
	for i := range s.episodes {
		if compareEpisodes(s.episodes[i], at) > 0 {
			return i
		}
	}
	return 0
}

// rotator lays out turns. It holds the state of the generation as it goes.
type rotator struct {
	balance string
	start   string
	perTurn int
	seed    int64
	shuffle bool
	shows   []rotationShow
	byShow  map[string]int
	movies  []candidate
	// stories are the units of a shuffle of everything: a movie, an episode,
	// or the parts of one story.
	stories [][]candidate
	// movieOrder is the movies in the order of round movieRound.
	movieOrder []placedMovie
	movieRound int64
	progress   rotationState
}

// newRotator reads candidates, in any order, for a channel.
func newRotator(c Channel, candidates []candidate) *rotator {
	titles := playable(candidates)
	slices.SortFunc(titles, func(a, b candidate) int {
		return cmp.Or(cmp.Compare(a.ItemID, b.ItemID), compareEpisodes(a, b), cmp.Compare(a.ContentID, b.ContentID))
	})
	r := &rotator{balance: c.Balance, start: c.Start, perTurn: max(c.EpisodesPerTurn, 1), seed: c.seed,
		shuffle: c.Ordering == OrderShuffle, byShow: map[string]int{}, progress: c.progress}
	// The caller's map is not written to.
	shows := maps.Clone(c.progress.Shows)
	if shows == nil {
		shows = map[string]episodePlace{}
	}
	r.progress.Shows = shows
	for start := 0; start < len(titles); {
		end := start + 1
		if !titles[start].Episode {
			r.movies = append(r.movies, titles[start])
			r.stories = append(r.stories, titles[start:end])
			start = end
			continue
		}
		for end < len(titles) && titles[end].ItemID == titles[start].ItemID && titles[end].Episode {
			end++
		}
		show := rotationShow{id: titles[start].ItemID, episodes: titles[start:end], joined: joinedParts(titles[start:end])}
		r.byShow[show.id] = len(r.shows)
		r.shows = append(r.shows, show)
		for first := 0; first < len(show.episodes); {
			last := first
			for show.joined[last] {
				last++
			}
			r.stories = append(r.stories, show.episodes[first:last+1])
			first = last + 1
		}
		start = end
	}
	// Movies alone have no shows to take turns: they are a plain shuffle, whose
	// rounds keep a movie from following itself.
	r.shuffle = r.shuffle || len(r.shows) == 0
	return r
}

// joinedParts marks each episode whose story goes on in the next one.
func joinedParts(episodes []candidate) []bool {
	parts := make([]storyEpisode, len(episodes))
	for i, e := range episodes {
		parts[i] = storyEpisode{Title: e.Subtitle, Season: e.Season, Number: e.Number}
	}
	return joinedStories(parts)
}

func (r *rotator) empty() bool { return len(r.shows) == 0 && len(r.movies) == 0 }

// observe counts a slot that has aired, or that generation just laid out.
func (r *rotator) observe(c candidate) {
	if c.Episode {
		r.progress.Shows[c.ItemID] = episodePlace{ContentID: c.ContentID, Season: c.Season, Episode: c.Number}
		return
	}
	at := &r.progress.Movies
	place := r.spacedPlace(at.Round, c)
	if place <= at.Place {
		at.Round++
		place = r.spacedPlace(at.Round, c)
	}
	at.Place = place
}

// roundTurn is one turn of a round. A series' turn has show set and plays
// that show's next episodes; any other plays files, and one with neither
// plays the next movie.
type roundTurn struct {
	place float64
	show  *rotationShow
	files []candidate
}

// round is the turns of round n, in order.
func (r *rotator) round(n int64) []roundTurn {
	var turns []roundTurn
	switch {
	case r.shuffle:
		return r.shuffledRound(n)
	case r.balance == BalanceByLength:
		for _, movie := range r.movies {
			turns = append(turns, roundTurn{place: r.spacedPlace(n, movie), files: []candidate{movie}})
		}
		for i := range r.shows {
			show := &r.shows[i]
			count := show.turnsThrough(r.perTurn)
			for k := range count {
				within := drawn(r.seed, n, show.id+"/"+strconv.Itoa(k))
				turns = append(turns, roundTurn{place: (float64(k) + within) / float64(count), show: show})
			}
		}
	default:
		return r.equalRound(n)
	}
	sortTurns(turns)
	return turns
}

func sortTurns(turns []roundTurn) {
	slices.SortStableFunc(turns, func(a, b roundTurn) int { return cmp.Compare(a.place, b.place) })
}

// shuffledRound is every story once, in an order drawn anew each round. As
// in equalRound, nothing follows itself across two rounds.
func (r *rotator) shuffledRound(n int64) []roundTurn {
	if len(r.stories) <= 2 {
		n = 0
	}
	turns := make([]roundTurn, len(r.stories))
	for i, story := range r.stories {
		turns[i] = roundTurn{place: r.spacedPlace(n, story[0]), files: story}
	}
	sortTurns(turns)
	if n == 0 {
		return turns
	}
	closing, latest := "", 0.0
	for _, story := range r.stories {
		if place := r.spacedPlace(n-1, story[0]); place >= latest {
			closing, latest = story[0].ContentID, place
		}
	}
	if turns[0].files[0].ContentID == closing {
		turns[0].files, turns[1].files = turns[1].files, turns[0].files
	}
	return turns
}

// equalRound gives each show one turn, and the movies one between them. The
// order is drawn anew each round, except that nothing follows itself across
// two rounds: with two to choose from that leaves one order, and with more
// the first two change places when the round would open as the last closed.
func (r *rotator) equalRound(n int64) []roundTurn {
	draw := func(n int64) []roundTurn {
		turns := make([]roundTurn, 0, len(r.shows)+1)
		for i := range r.shows {
			turns = append(turns, roundTurn{place: drawn(r.seed, n, r.shows[i].id), show: &r.shows[i]})
		}
		if len(r.movies) > 0 {
			turns = append(turns, roundTurn{place: drawn(r.seed, n, "")})
		}
		sortTurns(turns)
		return turns
	}
	if len(r.shows)+min(len(r.movies), 1) <= 2 {
		return draw(0)
	}
	turns := draw(n)
	if before := draw(n - 1); n > 0 && before[len(before)-1].show == turns[0].show {
		turns[0].show, turns[1].show = turns[1].show, turns[0].show
	}
	return turns
}

// spacedPlace is a story's place in round n. One drawn late in a round is
// kept out of the first quarter of the next, so it is not soon back.
func (r *rotator) spacedPlace(n int64, first candidate) float64 {
	key := "f" + first.ContentID
	place := drawn(r.seed, n, key)
	if n > 0 && drawn(r.seed, n-1, key) > 2.0/3 {
		place = 0.25 + 0.75*place
	}
	return place
}

// placedMovie is a movie with its place in a round through the movies.
type placedMovie struct {
	place float64
	movie candidate
}

// nextMovie is the movie after the last one aired in the shuffled movies.
// The movies of a round are put in order once: a channel can hold tens of
// thousands and take thousands of turns.
func (r *rotator) nextMovie() candidate {
	at := r.progress.Movies
	for round := at.Round; ; round, at.Place = round+1, 0 {
		if r.movieOrder == nil || r.movieRound != round {
			r.movieRound, r.movieOrder = round, make([]placedMovie, len(r.movies))
			for i, movie := range r.movies {
				r.movieOrder[i] = placedMovie{r.spacedPlace(round, movie), movie}
			}
			slices.SortFunc(r.movieOrder, func(a, b placedMovie) int { return cmp.Compare(a.place, b.place) })
		}
		next, _ := slices.BinarySearchFunc(r.movieOrder, at.Place, func(m placedMovie, after float64) int {
			if m.place <= after {
				return -1
			}
			return 1
		})
		if next < len(r.movieOrder) {
			return r.movieOrder[next].movie
		}
	}
}

// episodesFor is the rest of a show's turn when aired episodes of it have
// played: its next episodes, and on to the end of a story that is begun.
func (r *rotator) episodesFor(show *rotationShow, aired int) []candidate {
	place, started := r.progress.Shows[show.id]
	at := 0
	switch {
	case started:
		at = show.next(place)
	case r.start == StartRandom:
		at = int(drawn(r.seed, 0, "start/"+show.id) * float64(len(show.episodes)))
		at = min(at, len(show.episodes)-1)
		for at > 0 && show.joined[at-1] {
			at--
		}
	}
	// A turn never plays a show's episodes twice.
	left := min(r.perTurn, len(show.episodes)) - aired
	var out []candidate
	for len(out) < len(show.episodes) {
		before := (at - 1 + len(show.episodes)) % len(show.episodes)
		goesOn := show.joined[before] && (started || len(out) > 0)
		if len(out) >= left && !goesOn {
			break
		}
		out = append(out, show.episodes[at])
		at = (at + 1) % len(show.episodes)
	}
	return out
}

// rotate is rebuild for a shuffled channel. Slots that started at or before
// now are kept, and the turns go on after the last of them: the turn it is in
// is finished, then the round, then the next round. Every series goes on from
// its last episode aired, which the channel's progress carries past the slots
// still stored. It returns the progress through now. A channel that has
// nothing stored starts at now, or at its anchor when that is later.
//
// A slot progress counts has started, whatever now says: a server whose clock
// is behind the one that counted it keeps it, and passes over no episode.
//
//nolint:gocyclo // kept in step with upstream's RebuildRotation
func rotate(c Channel, candidates []candidate, stored []slot, now time.Time) (timeline []slot, reached rotationState) {
	from, until := now.Add(-windowBack), now.Add(windowAhead)
	r := newRotator(c, candidates)
	byID := make(map[string]*candidate, len(candidates))
	for i := range candidates {
		byID[candidates[i].ContentID] = &candidates[i]
	}
	for _, sl := range stored {
		// One counted elsewhere that this rule no longer plays has nothing left
		// to label it with, and by this clock has not started: it is given up.
		if sl.Start.After(now) && (sl.Start.After(c.progress.Through) || byID[sl.ContentID] == nil) {
			break // stored is in start order: nothing after it has started
		}
		if sl.Start.After(r.progress.Through) {
			r.progress.Through, r.progress.Last = sl.Start, sl.Turn
			if title := byID[sl.ContentID]; title != nil {
				r.observe(*title)
			}
		}
		if sl.End.After(from) {
			timeline = append(timeline, sl)
		}
	}
	reached = r.progress
	reached.Shows = maps.Clone(r.progress.Shows)
	if r.empty() {
		return timeline, reached
	}

	at := time.Unix(max(c.anchor.Unix(), now.Unix()), 0).UTC()
	last := c.progress.Last
	if len(timeline) > 0 {
		at, last = timeline[len(timeline)-1].End, timeline[len(timeline)-1].Turn
	}
	upcoming := 0
	play := func(turn slotTurn, files []candidate) bool {
		for _, file := range files {
			if !at.Before(until) {
				return false
			}
			if upcoming == maxAheadSlots {
				return false
			}
			end := at.Add(file.Duration)
			timeline = append(timeline, slot{ContentID: file.ContentID, ItemID: file.ItemID, Start: at, End: end, Turn: turn})
			r.observe(file)
			if end.After(now) {
				upcoming++
			}
			at = end
		}
		return true
	}
	if len(timeline) > 0 && last.Place > 0 && !play(last, r.restOfTurn(timeline, last, byID)) {
		return timeline, reached
	}
	for round := last.Round; ; round, last.Place = round+1, 0 {
		for _, turn := range r.round(round) {
			if turn.place <= last.Place {
				continue
			}
			files := turn.files
			switch {
			case turn.show != nil:
				files = r.episodesFor(turn.show, 0)
			case files == nil:
				files = []candidate{r.nextMovie()}
			}
			if !play(slotTurn{Round: round, Place: turn.place}, files) {
				return timeline, reached
			}
		}
	}
}

// restOfTurn is what is left to play of the turn the last kept slot is in.
func (r *rotator) restOfTurn(kept []slot, turn slotTurn, byID map[string]*candidate) []candidate {
	last := byID[kept[len(kept)-1].ContentID]
	if last == nil || !last.Episode {
		return nil
	}
	if r.shuffle {
		for _, story := range r.stories {
			for i := range story {
				if story[i].ContentID == last.ContentID {
					return story[i+1:]
				}
			}
		}
		return nil
	}
	aired := 0
	for i := len(kept) - 1; i >= 0 && kept[i].Turn == turn; i-- {
		aired++
	}
	return r.episodesFor(&r.shows[r.byShow[last.ItemID]], aired)
}

// drawn is a number above 0 and at most 1 fixed by a seed, a round and a key.
func drawn(seed, round int64, key string) float64 {
	h := fnv.New64a()
	_, _ = h.Write([]byte(key))
	s, n := uint64(seed), uint64(round) //nolint:gosec // G115: only the bits are mixed
	x := mix64(h.Sum64() ^ mix64(s^mix64(n+0x9E3779B97F4A7C15)))
	return float64(x>>11+1) / (1 << 53)
}

// mix64 is the splitmix64 finalizer, as in shuffleKey.
func mix64(x uint64) uint64 {
	x ^= x >> 30
	x *= 0xBF58476D1CE4E5B9
	x ^= x >> 27
	x *= 0x94D049BB133111EB
	x ^= x >> 31
	return x
}
