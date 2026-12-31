package apiv2

import (
	"context"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/api/handlers"
	"github.com/Silo-Server/silo-server/internal/auth"
	catalogpkg "github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/davyflixpresence"
	"github.com/Silo-Server/silo-server/internal/davyflixstarts"
	"github.com/Silo-Server/silo-server/internal/imagesize"
	"github.com/Silo-Server/silo-server/internal/sections"
)

// DavyFlix fork: prepare the titles a viewer is likely to play next, so a
// start does not pay for the provider listing, the debrid link and the probe.
//
// Prepared are the first Continue Watching and Next Up cards of a home read,
// the title somebody opened or rests on (for a series or season its next
// episode), and the episode after the one that is playing. A preparation lists
// the provider's streams, probes the version Play would open, opens its download
// link and keeps the parts a start reads first in memory. A title that is already
// probed only gets the last two again.
//
// A version that an earlier listing stored is probed for an opened title while
// the new listing still runs. A listing can take longer than the viewer looks at
// the page, and a start does not wait for one either.
//
// The version Play would open is the one the client reports, else the version
// the profile played last, else the title's default.
//
// The apps read the detail of every card around the focused one ahead of time,
// so their detail reads say nothing about intent; their presence reports do.
//
// The work is bounded, because every listing is a scrape at the provider and
// every link a debrid request: two workers and two more for opened titles, a
// short queue in which an opened title goes first, one preparation per title and
// profile per davyflixPrepareWindow (davyflixPrepareOpenedWindow once opened), and a listing budget per account and per
// server. It never warms the library at large.

// DavyFlixPrepareService prepares a title's default version
// (*handlers.PlaybackHandler).
type DavyFlixPrepareService interface {
	DavyFlixDefaultVersionProbed(ctx context.Context, contentID string, filter catalogpkg.AccessFilter) (probed, virtual bool)
	DavyFlixPreparedFile(ctx context.Context, contentID string, filter catalogpkg.AccessFilter) int
	DavyFlixProbeStoredVersion(ctx context.Context, contentID string, filter catalogpkg.AccessFilter) bool
	DavyFlixProbeDefaultVersion(ctx context.Context, contentID string, filter catalogpkg.AccessFilter) bool
	DavyFlixOpenDefaultLink(ctx context.Context, contentID string, filter catalogpkg.AccessFilter) error
}

const (
	davyflixPrepareWorkers = 2
	// davyflixPrepareOpenedWorkers are extra, for titles the viewer opened.
	davyflixPrepareOpenedWorkers = 2
	davyflixPrepareQueueMax      = 12
	// davyflixPrepareWindow equals the time the stream relay remembers a
	// download link (remotestream's davyflixRedirectTTL).
	davyflixPrepareWindow = 20 * time.Minute
	// davyflixPrepareRetryWindow applies after a preparation that did not
	// finish: the provider was slow, or had nothing.
	davyflixPrepareRetryWindow = 3 * time.Minute
	// davyflixPrepareOpenedWindow is how soon an opened title is looked at again.
	// What an earlier preparation kept can be gone by then, pushed out by the
	// titles the viewer passed since. When it is still there, this reads one byte.
	davyflixPrepareOpenedWindow = 5 * time.Minute
	davyflixPrepareBudget       = 2 * time.Minute
	davyflixPrepareMemoMax      = 2048
	// davyflixPrepareHomeCards is how many of those cards one home
	// read prepares.
	davyflixPrepareHomeCards = 3
	// The next episode is prepared once the current one really plays, and no
	// longer refreshed for a player somebody left open.
	davyflixPrepareNextAfter = 3 * time.Minute
	davyflixPrepareNextUntil = 4 * time.Hour

	davyflixPrepareTrigger = "davyflix_prepare"

	// Listing budgets: a burst, refilled at one listing per interval.
	davyflixListingsPerUser        = 15
	davyflixListingsPerUserEvery   = 20 * time.Second
	davyflixListingsPerServer      = 40
	davyflixListingsPerServerEvery = 5 * time.Second
	// davyflixListingsReserved stay available for titles that were opened.
	davyflixListingsReserved = 5
)

type davyflixPrepareJob struct {
	ctx    context.Context //nolint:containedctx // the queued job keeps the caller's identity; it is detached from cancellation.
	claims *auth.Claims
	itemID string
	// fileID is the version the client says it would play; 0 when it said nothing.
	fileID int
	// leaf marks an item id that is known to be a movie or an episode.
	leaf bool
	// next prepares the episode after itemID instead of itemID.
	next bool
	// opened marks a title the viewer opened: it goes first in the queue and
	// may use the reserved listings.
	opened bool
	key    string
}

// davyflixPreparer is the queue. The zero value is ready to use.
type davyflixPreparer struct {
	mu      sync.Mutex
	queue   []davyflixPrepareJob
	running int
	// until holds, per account, profile and item, when it may be prepared again.
	until map[string]time.Time
	// working counts the preparations that run now, by the keys above.
	working map[string]int
	buckets map[int]*davyflixBucket
}

type davyflixBucket struct {
	tokens float64
	at     time.Time
}

func (b *davyflixBucket) refill(now time.Time, capacity float64, every time.Duration) {
	b.tokens = min(capacity, b.tokens+now.Sub(b.at).Seconds()/every.Seconds())
	b.at = now
}

// allowListing takes one automatic provider listing from the account's and the
// server's budget.
func (d *davyflixPreparer) allowListing(userID int, opened bool, now time.Time) bool {
	const server = 0
	need := 1.0
	if !opened {
		need += davyflixListingsReserved
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.buckets == nil {
		d.buckets = make(map[int]*davyflixBucket)
	}
	bucket := func(id int, capacity float64, every time.Duration) *davyflixBucket {
		b := d.buckets[id]
		if b == nil {
			b = &davyflixBucket{tokens: capacity, at: now}
			d.buckets[id] = b
		}
		b.refill(now, capacity, every)
		return b
	}
	account := bucket(userID, davyflixListingsPerUser, davyflixListingsPerUserEvery)
	all := bucket(server, davyflixListingsPerServer, davyflixListingsPerServerEvery)
	if account.tokens < need || all.tokens < need {
		return false
	}
	account.tokens--
	all.tokens--
	return true
}

// claim reserves key for a preparation and reports whether it may run now. An
// opened title that was prepared before may be prepared again sooner, unless
// that preparation still runs.
func (d *davyflixPreparer) claim(key string, opened bool, now time.Time) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.claimLocked(key, opened, now)
}

func (d *davyflixPreparer) claimLocked(key string, opened bool, now time.Time) bool {
	first := d.reserveLocked(key, davyflixPrepareWindow, now)
	if !opened || (!first && d.working[key] > 0) {
		return first
	}
	return d.reserveLocked(openedKey(key), davyflixPrepareOpenedWindow, now) || first
}

func openedKey(key string) string { return key + "\x00opened" }

// work marks keys as being prepared until the returned func is called.
func (d *davyflixPreparer) work(keys ...string) (done func()) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.working == nil {
		d.working = make(map[string]int)
	}
	for _, key := range keys {
		d.working[key]++
	}
	return func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		for _, key := range keys {
			if d.working[key]--; d.working[key] == 0 {
				delete(d.working, key)
			}
		}
	}
}

func (d *davyflixPreparer) reserveLocked(key string, window time.Duration, now time.Time) bool {
	if now.Before(d.until[key]) {
		return false
	}
	if d.until == nil || len(d.until) >= davyflixPrepareMemoMax {
		kept := make(map[string]time.Time)
		for existing, until := range d.until {
			if now.Before(until) {
				kept[existing] = until
			}
		}
		if len(kept) >= davyflixPrepareMemoMax {
			kept = make(map[string]time.Time)
		}
		d.until = kept
	}
	d.until[key] = now.Add(window)
	return true
}

// retrySoon shortens the claim of a preparation that did not finish.
func (d *davyflixPreparer) retrySoon(keys ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, key := range keys {
		d.until[key] = time.Now().Add(davyflixPrepareRetryWindow)
	}
}

// release frees claims whose preparation never started, so an opened title is
// not refused because a passing glance ran out of budget.
func (d *davyflixPreparer) release(keys ...string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, key := range keys {
		delete(d.until, key)
		delete(d.until, openedKey(key))
	}
}

// push queues job and reports whether a new worker must start. An opened title
// goes first, also when it already waited; a full queue drops its last job.
func (d *davyflixPreparer) push(job davyflixPrepareJob, now time.Time) (startWorker bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if i := slices.IndexFunc(d.queue, func(q davyflixPrepareJob) bool { return q.key == job.key }); i >= 0 {
		if job.opened {
			d.queue = slices.Insert(slices.Delete(d.queue, i, i+1), 0, job)
		}
		return false
	}
	if !d.claimLocked(job.key, job.opened, now) {
		return false
	}
	if len(d.queue) >= davyflixPrepareQueueMax {
		if !job.opened {
			delete(d.until, job.key)
			return false
		}
		last := len(d.queue) - 1
		delete(d.until, d.queue[last].key)
		d.queue = d.queue[:last]
	}
	if job.opened {
		d.queue = slices.Insert(d.queue, 0, job)
	} else {
		d.queue = append(d.queue, job)
	}
	// An opened title never waits behind cards somebody only scrolled past.
	limit := davyflixPrepareWorkers
	if job.opened {
		limit += davyflixPrepareOpenedWorkers
	}
	if d.running >= limit {
		return false
	}
	d.running++
	return true
}

// pop takes the next job, or ends the calling worker.
func (d *davyflixPreparer) pop() (davyflixPrepareJob, bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if len(d.queue) == 0 || (d.running > davyflixPrepareWorkers && !d.queue[0].opened) {
		d.running--
		return davyflixPrepareJob{}, false
	}
	job := d.queue[0]
	d.queue = d.queue[1:]
	return job, true
}

// prepareTitle queues one title. It never blocks the read that calls it.
func (reg *Registry) prepareTitle(ctx context.Context, job davyflixPrepareJob) {
	if reg == nil || job.itemID == "" || reg.deps.DavyFlixPrepare == nil ||
		reg.deps.VirtualCandidatesDiscovery == nil || reg.deps.CatalogAccess == nil {
		return
	}
	claims := claimsFrom(ctx)
	if claims == nil || claims.ImpersonatorUserID != nil {
		return
	}
	job.claims = claims
	job.ctx = context.WithoutCancel(ctx)
	job.key = strconv.Itoa(claims.UserID) + "\x00" + profileFrom(ctx) + "\x00" + strconv.FormatBool(job.next) + "\x00" + job.itemID +
		"\x00" + strconv.Itoa(job.fileID)
	if job.opened {
		davyflixstarts.Default.Preparing(job.itemID, davyflixstarts.PrepareAsked, job.fileID)
	}
	if reg.davyflixPreparer.push(job, time.Now()) {
		go func() {
			for {
				next, ok := reg.davyflixPreparer.pop()
				if !ok {
					return
				}
				reg.runPrepareJob(next)
			}
		}()
	}
}

func (reg *Registry) runPrepareJob(job davyflixPrepareJob) {
	ctx, cancel := context.WithTimeout(job.ctx, davyflixPrepareBudget)
	defer cancel()
	defer func() {
		if recovered := recover(); recovered != nil {
			slog.ErrorContext(ctx, "davyflix: preparing a title panicked", "component", "apiv2",
				"item_id", job.itemID, "panic", recovered)
		}
	}()
	if reg.deps.PreplayDiscoveryEnabled == nil || !reg.deps.PreplayDiscoveryEnabled(ctx) {
		return
	}
	started := time.Now()
	deviceID := ""
	if r := requestFrom(ctx); r != nil {
		deviceID = r.Header.Get("X-Silo-Device-Id")
	}
	viewer, p := reg.itemViewerOnDevice(ctx, deviceID, imagesize.Request{}, "", "")
	if p != nil {
		return
	}
	contentID := job.itemID
	if job.next || !job.leaf {
		contentID = reg.prepareTarget(ctx, viewer, job)
		if contentID == "" {
			return
		}
	}
	// The same episode is reached from the home card, its series page and the
	// episode before it.
	fileID := job.fileID
	if fileID == 0 {
		fileID = reg.lastPlayedVersion(ctx, viewer, contentID)
	}
	targetKey := strconv.Itoa(job.claims.UserID) + "\x00" + viewer.ProfileID + "\x00false\x00" + contentID + "\x00" + strconv.Itoa(fileID)
	if targetKey != job.key {
		if !reg.davyflixPreparer.claim(targetKey, job.opened, started) {
			return
		}
	}
	done := reg.davyflixPreparer.work(job.key, targetKey)
	defer done()
	if job.opened {
		ctx = handlers.DavyFlixOpenedTitle(ctx)
	}
	davyflixstarts.Default.Preparing(contentID, davyflixstarts.PrepareStarted, 0)
	ctx, whyNot := davyflixstarts.WithNotPrepared(ctx)
	outcome := reg.prepareVersion(ctx, job, viewer.ProfileID, contentID, fileID, viewer.Access)
	switch outcome {
	case davyflixPrepareLink, davyflixPrepareProbed:
		prepared := viewer.Access
		prepared.SelectedFileID = fileID
		davyflixstarts.Default.Preparing(contentID, davyflixstarts.PrepareReady, reg.deps.DavyFlixPrepare.DavyFlixPreparedFile(ctx, contentID, prepared))
	case davyflixPrepareFailed:
		davyflixstarts.Default.PreparationFailed(contentID, whyNot())
	case davyflixPrepareNoBudget:
		davyflixstarts.Default.Preparing(contentID, davyflixstarts.PrepareNoBudget, 0)
	}
	switch outcome {
	case "":
		return
	case davyflixPrepareNoBudget:
		reg.davyflixPreparer.release(job.key, targetKey)
	case davyflixPrepareFailed:
		reg.davyflixPreparer.retrySoon(job.key, targetKey)
	}
	slog.InfoContext(ctx, "davyflix: title prepared before playback", "component", "apiv2", "item_id", contentID,
		"outcome", outcome, "reason", whyNot(), "next_episode", job.next, "duration_ms", time.Since(started).Milliseconds())
}

const (
	davyflixPrepareLink     = "link_opened"
	davyflixPrepareProbed   = "probed"
	davyflixPrepareFailed   = "not_ready"
	davyflixPrepareNoBudget = "listing_budget_spent"
)

// lastPlayedVersion is the version a start without a choice resumes, or 0. The
// detail read already leaves out one that loses to the preferred audio language.
func (reg *Registry) lastPlayedVersion(ctx context.Context, viewer handlers.ItemViewer, contentID string) int {
	svc, p := reg.catalogItems()
	if p != nil {
		return 0
	}
	detail, err := svc.ItemDetail(ctx, viewer, contentID)
	if err != nil || detail == nil || detail.SeasonUserData == nil || detail.SeasonUserData.LastFileID == nil {
		return 0
	}
	return *detail.SeasonUserData.LastFileID
}

// prepareVersion readies version fileID of one movie or episode, or its default
// version when fileID is 0 or no longer offered. The empty outcome means there
// was nothing to prepare.
func (reg *Registry) prepareVersion(ctx context.Context, job davyflixPrepareJob, profileID, contentID string, fileID int, filter catalogpkg.AccessFilter) string {
	svc := reg.deps.DavyFlixPrepare
	version := func() (catalogpkg.AccessFilter, bool) {
		if fileID > 0 {
			picked := filter
			picked.SelectedFileID = fileID
			if probed, virtual := svc.DavyFlixDefaultVersionProbed(ctx, contentID, picked); virtual {
				return picked, probed
			}
		}
		probed, _ := svc.DavyFlixDefaultVersionProbed(ctx, contentID, filter)
		return filter, probed
	}
	virtual, err := reg.deps.VirtualCandidatesDiscovery.HasVirtualSource(ctx, contentID)
	if err != nil || !virtual {
		return ""
	}
	if picked, probed := version(); probed {
		if svc.DavyFlixOpenDefaultLink(ctx, contentID, picked) == nil {
			return davyflixPrepareLink
		}
		// The provider dropped this release: list again.
	}
	stored := func() bool { return false }
	if job.opened {
		picked, _ := version()
		stored = reg.prepareStoredVersion(ctx, contentID, picked)
	}
	key := preplayDiscoveryMemoKey(ctx, contentID, filter)
	if !reg.preplayDiscoveryRecentlyRan(key, preplayDiscoveryCatalogRepeatWindow) {
		owns := reg.beginPreplayDiscovery(key)
		// A listing that already runs is joined and costs nothing extra.
		if owns && !reg.davyflixPreparer.allowListing(job.claims.UserID, job.opened, time.Now()) {
			reg.endPreplayDiscovery(key)
			if stored() {
				return davyflixPrepareProbed
			}
			return davyflixPrepareNoBudget
		}
		if !reg.runDetailDiscovery(ctx, job.claims, profileID, contentID, filter, davyflixPrepareTrigger, key, owns) {
			if stored() {
				return davyflixPrepareProbed
			}
			davyflixstarts.NotPrepared(ctx, "listing_failed")
			return davyflixPrepareFailed
		}
		davyflixstarts.Default.Preparing(contentID, davyflixstarts.PrepareListed, 0)
	}
	picked, _ := version()
	ready := svc.DavyFlixProbeDefaultVersion(ctx, contentID, picked)
	if !ready && job.opened {
		// The listing replaced the row that the stored check was about to write
		// its result to. The relay still holds what that check read, so checking
		// the row that took its place is quick.
		stored()
		picked, _ = version()
		ready = svc.DavyFlixProbeDefaultVersion(ctx, contentID, picked)
	}
	if !ready {
		return davyflixPrepareFailed
	}
	// The probe already opened the link; this keeps what the start reads.
	_ = svc.DavyFlixOpenDefaultLink(ctx, contentID, picked)
	return davyflixPrepareProbed
}

// prepareStoredVersion readies a version that is stored already, beside the
// listing. When the new listing names the same one, the preparation joins this
// check; ctx ends it when that settled on another. The returned func waits for
// the result.
func (reg *Registry) prepareStoredVersion(ctx context.Context, contentID string, filter catalogpkg.AccessFilter) func() bool {
	result := make(chan bool, 1)
	go func() {
		ready := false
		defer func() {
			if recovered := recover(); recovered != nil {
				slog.ErrorContext(ctx, "davyflix: preparing a stored version panicked", "component", "apiv2",
					"item_id", contentID, "panic", recovered)
			}
			result <- ready
		}()
		svc := reg.deps.DavyFlixPrepare
		if svc.DavyFlixProbeStoredVersion(ctx, contentID, filter) {
			davyflixstarts.Default.Preparing(contentID, davyflixstarts.PrepareChecked, 0)
			ready = svc.DavyFlixOpenDefaultLink(ctx, contentID, filter) == nil
		}
	}()
	return func() bool { return <-result }
}

// prepareTarget resolves the movie or episode a job is about: the episode to
// play for a series or season, or the episode after the one that plays.
func (reg *Registry) prepareTarget(ctx context.Context, viewer handlers.ItemViewer, job davyflixPrepareJob) string {
	svc, p := reg.catalogItems()
	if p != nil {
		return ""
	}
	detail, err := svc.ItemDetail(ctx, viewer, job.itemID)
	if err != nil || detail == nil {
		return ""
	}
	if !job.next {
		return prepareTargetOf(detail)
	}
	if detail.Type != themeOwnerEpisode || detail.SeriesID == "" || detail.SeasonNumber == nil || detail.EpisodeNumber == nil {
		return ""
	}
	if id := reg.firstEpisodeAfter(ctx, viewer, detail.SeriesID, *detail.SeasonNumber, *detail.EpisodeNumber); id != "" {
		return id
	}
	if *detail.SeasonNumber == 0 {
		return ""
	}
	seasons, err := svc.SeriesSeasons(ctx, viewer, detail.SeriesID, false)
	if err != nil {
		return ""
	}
	following := 0
	for _, season := range seasons {
		if season.SeasonNumber > *detail.SeasonNumber && (following == 0 || season.SeasonNumber < following) {
			following = season.SeasonNumber
		}
	}
	if following == 0 {
		return ""
	}
	return reg.firstEpisodeAfter(ctx, viewer, detail.SeriesID, following, 0)
}

func (reg *Registry) firstEpisodeAfter(ctx context.Context, viewer handlers.ItemViewer, seriesID string, season, episode int) string {
	svc, p := reg.catalogItems()
	if p != nil {
		return ""
	}
	episodes, err := svc.SeasonEpisodes(ctx, viewer, seriesID, season)
	if err != nil {
		return ""
	}
	found, number := "", 0
	for _, e := range episodes {
		if e.EpisodeNumber > episode && (found == "" || e.EpisodeNumber < number) {
			found, number = e.ContentID, e.EpisodeNumber
		}
	}
	return found
}

// prepareTargetOf is the movie or episode a detail read is about to play.
func prepareTargetOf(detail *catalogpkg.ItemDetail) string {
	if detail == nil {
		return ""
	}
	switch detail.Type {
	case themeOwnerMovie, themeOwnerEpisode:
		return detail.ContentID
	case themeOwnerSeries, themeOwnerSeason:
		if detail.PlayContentID != detail.ContentID {
			return detail.PlayContentID
		}
	}
	return ""
}

// detailReadShowsIntent reports whether this client reads a detail only when
// the viewer opens or points at the title.
func detailReadShowsIntent(ctx context.Context) bool {
	r := requestFrom(ctx)
	return r == nil || !strings.HasPrefix(r.Header.Get("X-Silo-Client"), "DavyFlix Android")
}

// prepareDetail prepares what the title of a detail read would play.
func (reg *Registry) prepareDetail(ctx context.Context, detail *catalogpkg.ItemDetail) {
	if detailReadShowsIntent(ctx) {
		reg.prepareTitle(ctx, davyflixPrepareJob{itemID: prepareTargetOf(detail), leaf: true})
	}
}

// prepareHomeRows prepares the first Continue Watching and Next Up cards of a home read.
func (reg *Registry) prepareHomeRows(ctx context.Context, rows ...handlers.SectionView) {
	left := davyflixPrepareHomeCards
	for _, row := range rows {
		if row.SectionType != string(sections.SectionContinueWatching) && row.SectionType != string(sections.SectionNextUp) {
			continue
		}
		for _, card := range row.Items {
			if left == 0 {
				return
			}
			id := card.PlayContentID
			if id == "" {
				id = card.ContentID
			}
			reg.prepareTitle(ctx, davyflixPrepareJob{itemID: id})
			left--
		}
	}
}

// preplayDiscoveryIsRunning reports whether a listing for key is in flight.
func (reg *Registry) preplayDiscoveryIsRunning(key string) bool {
	reg.preplayDiscoveryMu.Lock()
	defer reg.preplayDiscoveryMu.Unlock()
	_, running := reg.preplayDiscoveryRunning[key]
	return running
}

// prepareFromPresence prepares the title a client reports: the one that is
// open, the card the focus rests on, or the episode after the one that plays.
func (reg *Registry) prepareFromPresence(ctx context.Context, userID int, deviceID, activity, itemID string, fileID int) {
	switch activity {
	case "detail":
		reg.prepareTitle(ctx, davyflixPrepareJob{itemID: itemID, fileID: fileID, opened: true})
	case "home", "browse":
		reg.prepareTitle(ctx, davyflixPrepareJob{itemID: itemID})
	case "watching":
		playing := davyflixpresence.Default.ActiveFor(userID, deviceID)
		if playing >= davyflixPrepareNextAfter && playing <= davyflixPrepareNextUntil {
			reg.prepareTitle(ctx, davyflixPrepareJob{itemID: itemID, next: true})
		}
	}
}

// watchVersionReady reports whether the version this watch read is about is
// already probed. The start then binds it without the provider, so waiting for
// a new listing would only delay the first picture.
func (reg *Registry) watchVersionReady(ctx context.Context, contentID, mediaType string, filter catalogpkg.AccessFilter) bool {
	if reg.deps.DavyFlixPrepare == nil || (mediaType != themeOwnerMovie && mediaType != themeOwnerEpisode) {
		return false
	}
	probed, _ := reg.deps.DavyFlixPrepare.DavyFlixDefaultVersionProbed(ctx, contentID, filter)
	return probed
}
