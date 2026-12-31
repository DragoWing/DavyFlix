package apiv2

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	catalogpkg "github.com/Silo-Server/silo-server/internal/catalog"
)

// fakePrepare plays the catalog and the provider side of a preparation and
// records what was done to which title.
type fakePrepare struct {
	*fakeCatalog
	mu      sync.Mutex
	details map[string]catalogpkg.ItemDetail
	seasons map[int][]string
	probed  map[string]bool
	linkErr error
	calls   []string
	done    chan struct{}
	// stored versions are known from an earlier listing; listing blocks until
	// release when that is set.
	stored  map[string]bool
	release chan struct{}
	// lostProbes is how many checks still lose their row to a new listing.
	lostProbes atomic.Int32
	// didProbe: a failing link ends a preparation only after its probe.
	didProbe atomic.Bool
}

func (f *fakePrepare) record(call string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, call)
}

func (f *fakePrepare) log() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return strings.Join(f.calls, " ")
}

func (f *fakePrepare) ItemDetail(_ context.Context, _ handlers.ItemViewer, id string) (*catalogpkg.ItemDetail, error) {
	detail, ok := f.details[id]
	if !ok {
		return nil, errors.New("not found")
	}
	return &detail, nil
}

func (f *fakePrepare) SeriesSeasons(context.Context, handlers.ItemViewer, string, bool) ([]handlers.SeasonView, error) {
	var out []handlers.SeasonView
	for number := range f.seasons {
		out = append(out, handlers.SeasonView{SeasonNumber: number})
	}
	return out, nil
}

func (f *fakePrepare) SeasonEpisodes(_ context.Context, _ handlers.ItemViewer, _ string, season int) ([]handlers.EpisodeView, error) {
	var out []handlers.EpisodeView
	for i, id := range f.seasons[season] {
		out = append(out, handlers.EpisodeView{ContentID: id, SeasonNumber: season, EpisodeNumber: i + 1})
	}
	return out, nil
}

func (f *fakePrepare) HasVirtualSource(context.Context, string) (bool, error) { return true, nil }

func (f *fakePrepare) DiscoverVirtualCandidates(_ context.Context, _ int, _, id string, _ catalogpkg.AccessFilter, _ handlers.VirtualDiscoveryMode) ([]catalogpkg.FileVersion, error) {
	if f.release != nil {
		<-f.release
	}
	f.record("list:" + id)
	return nil, nil
}

// versionName is "id" for the default version and "id#file" for a named one.
func versionName(id string, filter catalogpkg.AccessFilter) string {
	if filter.SelectedFileID == 0 {
		return id
	}
	return id + "#" + strconv.Itoa(filter.SelectedFileID)
}

func (f *fakePrepare) DavyFlixDefaultVersionProbed(_ context.Context, id string, filter catalogpkg.AccessFilter) (bool, bool) {
	name := versionName(id, filter)
	return f.probed[name], filter.SelectedFileID != goneVersion
}

func (f *fakePrepare) DavyFlixPreparedFile(_ context.Context, _ string, filter catalogpkg.AccessFilter) int {
	return filter.SelectedFileID
}

func (f *fakePrepare) DavyFlixProbeStoredVersion(_ context.Context, id string, filter catalogpkg.AccessFilter) bool {
	name := versionName(id, filter)
	if f.stored[name] {
		f.record("stored:" + name)
		f.didProbe.Store(true)
	}
	return f.stored[name]
}

func (f *fakePrepare) DavyFlixProbeDefaultVersion(_ context.Context, id string, filter catalogpkg.AccessFilter) bool {
	f.record("probe:" + versionName(id, filter))
	f.didProbe.Store(true)
	return f.lostProbes.Add(-1) < 0
}

func (f *fakePrepare) DavyFlixOpenDefaultLink(_ context.Context, id string, filter catalogpkg.AccessFilter) error {
	f.record("link:" + versionName(id, filter))
	if f.linkErr == nil || f.didProbe.Load() {
		f.done <- struct{}{}
	}
	return f.linkErr
}

// goneVersion is a version the provider no longer offers.
const goneVersion = 99

func (f *fakePrepare) wait(t *testing.T) {
	t.Helper()
	select {
	case <-f.done:
	case <-time.After(5 * time.Second):
		t.Fatalf("nothing was prepared; calls: %q", f.log())
	}
}

func prepareFixture(t *testing.T) (*fakePrepare, Dependencies) {
	t.Helper()
	deps, base := catalogDeps(t)
	one, three := 1, 3
	f := &fakePrepare{
		fakeCatalog: base,
		details: map[string]catalogpkg.ItemDetail{
			"show":  {ContentID: "show", Type: "series", PlayContentID: "s1e3"},
			"s1e3":  {ContentID: "s1e3", Type: "episode", SeriesID: "show", SeasonNumber: &one, EpisodeNumber: &three},
			"movie": {ContentID: "movie", Type: "movie"},
		},
		seasons: map[int][]string{0: {"special"}, 1: {"s1e1", "s1e2", "s1e3"}, 2: {"s2e1", "s2e2"}},
		probed:  map[string]bool{},
		done:    make(chan struct{}, 16),
	}
	deps.CatalogItems = f
	deps.VirtualCandidatesDiscovery = f
	deps.DavyFlixPrepare = f
	deps.PreplayDiscoveryEnabled = func(context.Context) bool { return true }
	return f, deps
}

const presencePath = "/api/v2/davyflix/presence"

func reportOpened(t *testing.T, h http.Handler, id string) {
	t.Helper()
	rec := do(t, h, http.MethodPut, presencePath, `{"activity":"detail","label":"x","item_id":"`+id+`"}`, viewerHeaders())
	if rec.Code != http.StatusNoContent {
		t.Fatalf("presence: %d %s", rec.Code, rec.Body.String())
	}
}

func TestOpenedSeriesPreparesItsNextEpisodeOnce(t *testing.T) {
	f, deps := prepareFixture(t)
	h := newTestHandler(t, deps)
	for range 3 {
		reportOpened(t, h, "show")
	}
	f.wait(t)
	// The episode itself is the same preparation as its series.
	reportOpened(t, h, "s1e3")
	reportOpened(t, h, "movie")
	f.wait(t)
	if got := f.log(); got != "list:s1e3 probe:s1e3 link:s1e3 list:movie probe:movie link:movie" {
		t.Fatalf("calls = %q", got)
	}
}

func TestProbedTitleOnlyOpensItsLinkUnlessTheProviderDroppedIt(t *testing.T) {
	f, deps := prepareFixture(t)
	f.probed["s1e3"] = true
	reportOpened(t, newTestHandler(t, deps), "s1e3")
	f.wait(t)
	if got := f.log(); got != "link:s1e3" {
		t.Fatalf("calls = %q", got)
	}

	f, deps = prepareFixture(t)
	f.probed["s1e3"], f.linkErr = true, errors.New("gone")
	reportOpened(t, newTestHandler(t, deps), "s1e3")
	f.wait(t)
	if got := f.log(); got != "link:s1e3 list:s1e3 probe:s1e3 link:s1e3" {
		t.Fatalf("calls = %q", got)
	}
}

// An opened title does not wait for the provider's listing when a version of it
// is known, and checks the row that a new listing put in its place.
func TestOpenedTitlePreparesItsStoredVersionBesideTheListing(t *testing.T) {
	f, deps := prepareFixture(t)
	f.stored, f.release = map[string]bool{"movie": true}, make(chan struct{})
	f.lostProbes.Store(1)
	h := newTestHandler(t, deps)
	reportOpened(t, h, "movie")
	f.wait(t)
	if got := f.log(); got != "stored:movie link:movie" {
		t.Fatalf("before the listing: calls = %q", got)
	}
	close(f.release)
	f.wait(t)
	if got := f.log(); got != "stored:movie link:movie list:movie probe:movie probe:movie link:movie" {
		t.Fatalf("after the listing: calls = %q", got)
	}
}

// The version Play opens is prepared: the one the client reports, else the one
// the profile played last, else the default.
func TestPreparesTheVersionPlayOpens(t *testing.T) {
	last := 7
	for _, tc := range []struct{ name, file, want string }{
		{"reported by the client", "5", "link:movie#5"},
		{"last played", "", "link:movie#7"},
		{"reported but no longer offered", strconv.Itoa(goneVersion), "link:movie"},
	} {
		f, deps := prepareFixture(t)
		f.details["movie"] = catalogpkg.ItemDetail{ContentID: "movie", Type: "movie", SeasonUserData: &catalogpkg.SeasonUserData{LastFileID: &last}}
		f.probed = map[string]bool{"movie": true, "movie#5": true, "movie#7": true}
		body := `{"activity":"detail","label":"x","item_id":"movie","file_id":"` + tc.file + `"}`
		if tc.file == "" {
			body = `{"activity":"detail","label":"x","item_id":"movie"}`
		}
		if rec := do(t, newTestHandler(t, deps), http.MethodPut, presencePath, body, viewerHeaders()); rec.Code != http.StatusNoContent {
			t.Fatalf("%s: %d %s", tc.name, rec.Code, rec.Body.String())
		}
		f.wait(t)
		if got := f.log(); got != tc.want {
			t.Errorf("%s: calls = %q, want %q", tc.name, got, tc.want)
		}
	}
}

// The apps read the detail of cards nobody opened; only the web's detail read
// shows intent.
func TestAppDetailReadAheadPreparesNothing(t *testing.T) {
	f, deps := prepareFixture(t)
	h := newTestHandler(t, deps)
	path := "/api/v2/catalog/items/show"
	if rec := do(t, h, http.MethodGet, path, "", with(viewerHeaders(), "X-Silo-Client", "DavyFlix Android TV")); rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body.String())
	}
	reportOpened(t, h, "movie")
	f.wait(t)
	if got := f.log(); got != "list:movie probe:movie link:movie" {
		t.Fatalf("calls = %q, want only the opened title", got)
	}
	if rec := do(t, h, http.MethodGet, path, "", viewerHeaders()); rec.Code != http.StatusOK {
		t.Fatal(rec.Code, rec.Body.String())
	}
	f.wait(t)
}

func TestPrepareTargetIsTheFollowingEpisode(t *testing.T) {
	f, deps := prepareFixture(t)
	reg := &Registry{deps: deps}
	two := 2
	f.details["s1e2"] = catalogpkg.ItemDetail{ContentID: "s1e2", Type: "episode", SeriesID: "show", SeasonNumber: f.details["s1e3"].SeasonNumber, EpisodeNumber: &two}
	f.details["s2e2"] = catalogpkg.ItemDetail{ContentID: "s2e2", Type: "episode", SeriesID: "show", SeasonNumber: &two, EpisodeNumber: &two}
	for playing, want := range map[string]string{"s1e2": "s1e3", "s1e3": "s2e1", "s2e2": "", "movie": ""} {
		if got := reg.prepareTarget(context.Background(), handlers.ItemViewer{}, davyflixPrepareJob{itemID: playing, next: true}); got != want {
			t.Errorf("after %s: %q, want %q", playing, got, want)
		}
	}
}

func TestPrepareQueueIsBoundedAndPutsOpenedTitlesFirst(t *testing.T) {
	var d davyflixPreparer
	now := time.Now()
	workers := 0
	for i := range davyflixPrepareQueueMax + 5 {
		if d.push(davyflixPrepareJob{key: string(rune('a' + i))}, now) {
			workers++
		}
	}
	if workers != davyflixPrepareWorkers || len(d.queue) != davyflixPrepareQueueMax {
		t.Fatalf("workers=%d queued=%d", workers, len(d.queue))
	}
	d.push(davyflixPrepareJob{key: "e", opened: true}, now) // already waiting
	d.push(davyflixPrepareJob{key: "new", opened: true}, now)
	if len(d.queue) != davyflixPrepareQueueMax || d.queue[0].key != "new" || d.queue[1].key != "e" {
		t.Fatalf("queue = %+v", d.queue)
	}
	// A dropped title may be asked for again.
	if !now.After(d.until["l"]) {
		t.Fatal("the dropped title stayed claimed")
	}
}

func TestPrepareListingBudgetKeepsRoomForOpenedTitles(t *testing.T) {
	var d davyflixPreparer
	now := time.Now()
	take := func(opened bool) (n int) {
		for d.allowListing(7, opened, now) {
			n++
		}
		return n
	}
	if got := take(false); got != davyflixListingsPerUser-davyflixListingsReserved {
		t.Fatalf("read-ahead listings = %d", got)
	}
	if got := take(true); got != davyflixListingsReserved {
		t.Fatalf("reserved listings = %d", got)
	}
	now = now.Add(davyflixListingsPerUserEvery)
	if got := take(true); got != 1 {
		t.Fatalf("refilled listings = %d", got)
	}
}

// Titles a viewer passes can push an earlier preparation out of memory, so a
// title that is opened later is looked at again.
func TestOpenedTitleIsPreparedAgainAfterItsCard(t *testing.T) {
	var d davyflixPreparer
	now := time.Now()
	card, opened := davyflixPrepareJob{key: "a"}, davyflixPrepareJob{key: "a", opened: true}
	push := func(job davyflixPrepareJob, at time.Time) bool {
		d.push(job, at)
		queued := len(d.queue) > 0
		d.queue = nil
		return queued
	}
	if !push(card, now) || push(card, now.Add(time.Minute)) {
		t.Fatal("a card is prepared once")
	}
	done := d.work("a")
	if push(opened, now.Add(time.Minute)) {
		t.Fatal("prepared twice at the same time")
	}
	done()
	if !push(opened, now.Add(3*time.Minute)) {
		t.Fatal("the opened title was not looked at again")
	}
	if push(opened, now.Add(4*time.Minute)) {
		t.Fatal("every report of an open page prepared it again")
	}
}
