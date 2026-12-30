// Package davyflixstarts keeps how long the latest starts of virtual titles
// took and where that time went, so an administrator can see whether a slow
// start waited for the provider's listing, its download link or the probe.
// DavyFlix fork. The list lives in memory and starts empty after a restart.
package davyflixstarts

import (
	"context"
	"maps"
	"math"
	"slices"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

const keep = 100

// keepRequests is how many film requests of one session are kept: enough for
// what a player reads before its first picture.
const keepRequests = 8

// Start is one start of a virtual title.
type Start struct {
	AttemptID string
	// SessionID is the playback session the start opened.
	SessionID string
	// At is when the server answered with the plan.
	At        time.Time
	UserID    int
	Client    string
	ContentID string
	Title     string
	// Version, Resolution and Size describe the stream that was played.
	Version    string
	Resolution string
	Size       int64
	// Server is the server's whole share: from the request to the plan.
	Server time.Duration
	// Listing, Link and Probe are its provider parts: asking the provider for
	// streams, resolving the chosen one, and reading its tracks.
	Listing time.Duration
	Link    time.Duration
	Probe   time.Duration
	// Delivery and Reason are how the stream is sent and why the planner chose
	// that: as it is, repackaged or transcoded.
	Delivery string
	Reason   string
	// Video is what the picture of the played version is, such as
	// "hevc, dolby vision profile 5".
	Video string
	// Search is set when this version could only be converted for the device.
	Search *VersionSearch
	// Steps are the stages of Server in order, without the ones that took no
	// noticeable time. A stage and its own parts are both listed.
	Steps []Step
	// Requests are the first times the player asked for the film itself. They
	// show whether the time after Server went to the provider or to the player.
	Requests []Request
	// Live marks a title that is on a DavyFlix Live channel.
	Live bool
	// Prepared marks a start that needed no listing and no probe.
	Prepared bool
	// FileID is the version that was played.
	FileID int
	// Preparation is what was done for this title before the viewer pressed Play.
	Preparation []PrepareStep
	// FirstFrame is the client's own measurement from pressing Play to the
	// first picture; zero until it reports.
	FirstFrame time.Duration
}

// VersionSearch is the search for another version that plays as it is.
type VersionSearch struct {
	// Picked means the viewer chose this version, so nothing was searched.
	Picked bool
	// Listed counts the other versions, Eligible those of the same resolution
	// and audio language, and Opened the ones that were opened to check them.
	Listed, Eligible, Opened int
	// Checked are the versions that were considered, with what came of each.
	Checked []CheckedVersion
}

// CheckedVersion is another version and what came of it.
type CheckedVersion struct {
	// Video is the picture, as in Start.Video; empty when it was not read.
	Video  string
	Size   int64
	Result VersionResult
	// Detail is the planner's reason, or why the version could not be read.
	Detail string
}

// VersionResult says whether another version could replace the default one.
type VersionResult string

const (
	VersionPlays         VersionResult = "plays"
	VersionConverts      VersionResult = "converts"
	VersionUnplayable    VersionResult = "unplayable"
	VersionLacksSubtitle VersionResult = "lacks_subtitle"
	VersionWorse         VersionResult = "worse" // resolution or audio language
	VersionUnavailable   VersionResult = "unavailable"
)

// Step is one stage of a start, by its name in the server log.
type Step struct {
	Name string
	Took time.Duration
}

// Request is one read of the film by the player.
type Request struct {
	At time.Time
	// Range is the asked byte range, as in the HTTP header.
	Range string
	// Resolve is the part of Wait before the provider was involved.
	Resolve time.Duration
	// Wait is the time to the first bytes; zero when they never came.
	Wait time.Duration
}

// Store is safe for concurrent use.
type Store struct {
	mu     sync.Mutex
	starts []*Start
	// requests holds the film requests per session, oldest session first in
	// sessions. They can arrive before their start is added.
	requests map[string][]*Request
	sessions []string
	// preparing holds the latest preparation steps per title.
	preparing map[string][]PrepareStep
}

// Default is the process-wide store.
var Default = &Store{}

// Add records a finished start.
func (s *Store) Add(start Start) {
	if start.AttemptID == "" {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	pressed := start.At.Add(-start.Server)
	for _, step := range s.preparing[start.ContentID] {
		if step.At.Before(pressed) && pressed.Sub(step.At) < prepareKeep {
			start.Preparation = append(start.Preparation, step)
		}
	}
	s.starts = append(s.starts, &start)
	if len(s.starts) > keep {
		s.starts = append([]*Start(nil), s.starts[len(s.starts)-keep:]...)
	}
}

const (
	// prepareKeep is a little longer than a prepared title stays ready.
	prepareKeep     = 25 * time.Minute
	prepareSteps    = 12
	prepareTitleMax = 200
)

// PrepareStage is a stage of preparing a title before the viewer presses Play.
type PrepareStage string

const (
	PrepareAsked    PrepareStage = "asked"     // the client opened the title
	PrepareStarted  PrepareStage = "started"   // a worker took it up
	PrepareListed   PrepareStage = "listed"    // the provider's streams are in
	PrepareChecked  PrepareStage = "checked"   // the version known before that was checked
	PrepareReady    PrepareStage = "ready"     // checked, and its link opened
	PrepareFailed   PrepareStage = "failed"    // the provider did not serve it
	PrepareNoBudget PrepareStage = "no_budget" // too many searches lately
)

// PrepareStep is one stage of a preparation.
type PrepareStep struct {
	Stage PrepareStage
	At    time.Time
	// FileID is the version it is about; 0 when that is not told.
	FileID int
	// Reason is why it failed, as the server's log names it.
	Reason string
}

type notPreparedKey struct{}

// WithNotPrepared returns a context that keeps the reason a preparation gives
// for not checking a version, and the func that reads the last one.
func WithNotPrepared(ctx context.Context) (context.Context, func() string) {
	reason := new(atomic.Pointer[string])
	return context.WithValue(ctx, notPreparedKey{}, reason), func() string {
		if last := reason.Load(); last != nil {
			return *last
		}
		return ""
	}
}

// NotPrepared notes why a version was not checked.
func NotPrepared(ctx context.Context, reason string) {
	if kept, ok := ctx.Value(notPreparedKey{}).(*atomic.Pointer[string]); ok {
		kept.Store(&reason)
	}
}

// PreparationFailed notes that preparing a title failed, and why.
func (s *Store) PreparationFailed(contentID, reason string) {
	s.prepared(contentID, PrepareStep{Stage: PrepareFailed, Reason: reason})
}

// Preparing notes a stage of preparing a title. A heartbeat repeats the same
// request; only the first one counts.
func (s *Store) Preparing(contentID string, stage PrepareStage, fileID int) {
	s.prepared(contentID, PrepareStep{Stage: stage, FileID: fileID})
}

func (s *Store) prepared(contentID string, reached PrepareStep) {
	now := time.Now()
	reached.At = now
	s.mu.Lock()
	defer s.mu.Unlock()
	steps := s.preparing[contentID]
	if reached.Stage == PrepareAsked {
		for _, step := range steps {
			if step.Stage == reached.Stage && step.FileID == reached.FileID && now.Sub(step.At) < prepareKeep {
				return
			}
		}
	}
	if s.preparing == nil {
		s.preparing = make(map[string][]PrepareStep)
	}
	if len(steps) == 0 && len(s.preparing) >= prepareTitleMax {
		maps.DeleteFunc(s.preparing, func(_ string, old []PrepareStep) bool {
			return now.Sub(old[len(old)-1].At) >= prepareKeep
		})
		if len(s.preparing) >= prepareTitleMax {
			clear(s.preparing)
		}
	}
	steps = append(steps, reached)
	s.preparing[contentID] = slices.Clone(steps[max(0, len(steps)-prepareSteps):])
}

// Request notes that the player asked for a part of the film at arrived. The
// result is to be called once the first bytes are there.
func (s *Store) Request(sessionID, byteRange string, arrived time.Time) (answered func()) {
	now := time.Now()
	s.mu.Lock()
	defer s.mu.Unlock()
	known, ok := s.requests[sessionID]
	if len(known) >= keepRequests {
		return func() {}
	}
	if !ok {
		if s.requests == nil {
			s.requests = make(map[string][]*Request)
		}
		s.sessions = append(s.sessions, sessionID)
		if len(s.sessions) > keep {
			delete(s.requests, s.sessions[0])
			s.sessions = append([]string(nil), s.sessions[1:]...)
		}
	}
	request := &Request{At: arrived, Range: byteRange, Resolve: now.Sub(arrived)}
	s.requests[sessionID] = append(known, request)
	return func() {
		s.mu.Lock()
		defer s.mu.Unlock()
		if request.Wait == 0 {
			request.Wait = time.Since(arrived)
		}
	}
}

// FirstFrame adds the client's first_frame_ms to the start it belongs to. Only
// the first report counts: a later one is a replan of the same attempt.
func (s *Store) FirstFrame(attemptID, milliseconds string) {
	ms, err := strconv.ParseFloat(milliseconds, 64)
	if err != nil || math.IsNaN(ms) || ms <= 0 || ms > float64(10*time.Minute/time.Millisecond) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, start := range s.starts {
		if start.AttemptID == attemptID && start.FirstFrame == 0 {
			start.FirstFrame = time.Duration(ms * float64(time.Millisecond))
		}
	}
}

// Latest returns the recorded starts, newest first.
func (s *Store) Latest() []Start {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Start, 0, len(s.starts))
	for i := len(s.starts) - 1; i >= 0; i-- {
		start := *s.starts[i]
		for _, request := range s.requests[start.SessionID] {
			start.Requests = append(start.Requests, *request)
		}
		out = append(out, start)
	}
	return out
}

type traceKey struct{}

// Trace collects the provider parts of one start request.
type Trace struct {
	mu       sync.Mutex
	start    Start
	resolved bool
	checks   [3]time.Duration
}

// WithTrace attaches a trace to a start request.
func WithTrace(ctx context.Context) (context.Context, *Trace) {
	t := &Trace{}
	return context.WithValue(ctx, traceKey{}, t), t
}

// Resolved adds one provider resolution. A start that had to try several
// streams or versions adds up.
func Resolved(ctx context.Context, contentID string, listing, link, probe time.Duration, prepared bool) {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.start.ContentID = contentID
	t.start.Listing += listing
	t.start.Link += link
	t.start.Probe += probe
	t.start.Prepared = prepared && (t.start.Prepared || !t.resolved)
	t.resolved = true
}

// Checked adds the parts of one check of a stream: the provider answering with
// the film, reading its first part, and reading the tracks from that. A start
// can check several streams at the same time; the longest of each part counts.
func Checked(ctx context.Context, answer, head, tracks time.Duration) {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i, took := range []time.Duration{answer, head, tracks} {
		t.checks[i] = max(t.checks[i], took)
	}
}

// Checks returns the parts of the checks as steps. A start that joined a check
// that already ran has none.
func (t *Trace) Checks() []Step {
	t.mu.Lock()
	defer t.mu.Unlock()
	var steps []Step
	for i, name := range []string{"check_answer", "check_head", "check_tracks"} {
		if took := t.checks[i]; took > 0 {
			steps = append(steps, Step{Name: name, Took: took})
		}
	}
	return steps
}

// SearchedVersions records the search a start did for another version.
func SearchedVersions(ctx context.Context, search VersionSearch) {
	t, _ := ctx.Value(traceKey{}).(*Trace)
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.start.Search = &search
}

// Finish returns the collected start; ok is false when nothing virtual was
// resolved.
func (t *Trace) Finish() (start Start, ok bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.start, t.resolved
}
