// Package davyflixpresence keeps the live online and browsing status of every
// signed-in DavyFlix client (DavyFlix fork, see CLAUDE.md "Live online- en
// bladerstatus").
//
// The web client and the Android apps send a small heartbeat every 15 seconds
// while they are open and on every screen change. The store keeps the latest
// report per account and device in memory: presence is live state, and after a
// restart every open client reports again within one heartbeat. "Last seen"
// for an account that has not reported since falls back to its
// last_active_at in the admin UI.
package davyflixpresence

import (
	"sort"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	// OnlineWindow is how long a device counts as online after its last
	// heartbeat: a bit more than two missed 15 s heartbeats.
	OnlineWindow = 45 * time.Second
	// retention is how long an offline device stays listed for "last seen".
	retention = 30 * 24 * time.Hour
	// maxEntries bounds the store; the oldest entries go first.
	maxEntries = 5000
)

// Report is one heartbeat.
type Report struct {
	UserID         int
	ProfileID      string
	ProfileName    string
	DeviceID       string
	DeviceName     string
	DevicePlatform string
	Client         string
	ClientVersion  string
	// Activity is a machine-readable kind (home, detail, search, browse,
	// watching, live_tv, settings, profiles, admin, other).
	Activity string
	// Label is the readable status the client composed, for example
	// "Bekijkt details van: American Horror Story".
	Label  string
	Title  string
	Path   string
	ItemID string
}

// Entry is the latest report of one device.
type Entry struct {
	Report
	// LastSeen is the time of the latest heartbeat.
	LastSeen time.Time
	// Since is when the device entered its current activity and label.
	Since time.Time
	// Left marks a device that said goodbye (app to the background, tab
	// closed, sign-out): it is offline at once instead of after OnlineWindow.
	Left bool
}

// Online reports whether the device counts as online at now.
func (e Entry) Online(now time.Time) bool {
	return !e.Left && now.Sub(e.LastSeen) <= OnlineWindow
}

type key struct {
	userID   int
	deviceID string
}

// Store is safe for concurrent use.
type Store struct {
	mu      sync.Mutex
	entries map[key]*Entry
	now     func() time.Time
	// onChange receives each heartbeat and goodbye this server handled.
	onChange func(Entry)
}

// New returns an empty store.
func New() *Store {
	return &Store{entries: map[key]*Entry{}, now: time.Now}
}

// Default is the process-wide store the API uses.
var Default = New()

// OnChange registers the function that passes this server's heartbeats and
// goodbyes on to other servers. It is called with the store locked, so it must
// return at once and not call the store.
func (s *Store) OnChange(fn func(Entry)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onChange = fn
}

// Merge records an entry another server handled. An entry no newer than the
// one here is ignored, which also drops this server's own echo and a goodbye
// that overtook a later heartbeat.
func (s *Store) Merge(e Entry) {
	e.Report = clean(e.Report)
	now := s.now()
	if e.UserID <= 0 || e.DeviceID == "" || e.LastSeen.After(now.Add(OnlineWindow)) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	k := key{e.UserID, e.DeviceID}
	if prev := s.entries[k]; prev != nil && !e.LastSeen.After(prev.LastSeen) {
		return
	}
	s.entries[k] = &e
	s.pruneLocked(now)
}

func (s *Store) changedLocked(e Entry) {
	if s.onChange != nil {
		s.onChange(e)
	}
}

// Touch records a heartbeat.
func (s *Store) Touch(r Report) {
	r = clean(r)
	if r.UserID <= 0 || r.DeviceID == "" {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	k := key{r.UserID, r.DeviceID}
	prev := s.entries[k]
	since := now
	if prev != nil && !prev.Left && prev.Online(now) && prev.Activity == r.Activity && prev.Label == r.Label {
		since = prev.Since
	}
	if r.ProfileName == "" && prev != nil && prev.ProfileID == r.ProfileID {
		r.ProfileName = prev.ProfileName
	}
	s.entries[k] = &Entry{Report: r, LastSeen: now, Since: since}
	s.changedLocked(*s.entries[k])
	s.pruneLocked(now)
}

// ActiveFor returns how long a device has been in its current activity.
func (s *Store) ActiveFor(userID int, deviceID string) time.Duration {
	s.mu.Lock()
	defer s.mu.Unlock()
	e := s.entries[key{userID, deviceID}]
	if e == nil {
		return 0
	}
	return e.LastSeen.Sub(e.Since)
}

// ProfileName returns the profile name already known for a device, so the
// caller can skip a lookup on every heartbeat.
func (s *Store) ProfileName(userID int, deviceID, profileID string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.entries[key{userID, strings.TrimSpace(deviceID)}]; e != nil && e.ProfileID == profileID {
		return e.ProfileName
	}
	return ""
}

// Leave marks a device offline now, keeping it for "last seen".
func (s *Store) Leave(userID int, deviceID string) {
	deviceID = truncate(strings.TrimSpace(deviceID), 128)
	if userID <= 0 || deviceID == "" {
		return
	}
	now := s.now()
	s.mu.Lock()
	defer s.mu.Unlock()
	if e := s.entries[key{userID, deviceID}]; e != nil {
		e.Left = true
		e.LastSeen = now
		s.changedLocked(*e)
	}
}

// Snapshot lists every device, most recently seen first.
func (s *Store) Snapshot() []Entry {
	now := s.now()
	s.mu.Lock()
	s.pruneLocked(now)
	out := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, *e)
	}
	s.mu.Unlock()
	sort.Slice(out, func(i, j int) bool {
		if !out[i].LastSeen.Equal(out[j].LastSeen) {
			return out[i].LastSeen.After(out[j].LastSeen)
		}
		if out[i].UserID != out[j].UserID {
			return out[i].UserID < out[j].UserID
		}
		return out[i].DeviceID < out[j].DeviceID
	})
	return out
}

// Now is the store's clock, for callers that judge Online.
func (s *Store) Now() time.Time { return s.now() }

func (s *Store) pruneLocked(now time.Time) {
	for k, e := range s.entries {
		if now.Sub(e.LastSeen) > retention {
			delete(s.entries, k)
		}
	}
	if len(s.entries) <= maxEntries {
		return
	}
	all := make([]key, 0, len(s.entries))
	for k := range s.entries {
		all = append(all, k)
	}
	sort.Slice(all, func(i, j int) bool {
		return s.entries[all[i]].LastSeen.Before(s.entries[all[j]].LastSeen)
	})
	for _, k := range all[:len(all)-maxEntries] {
		delete(s.entries, k)
	}
}

func clean(r Report) Report {
	r.ProfileID = truncate(strings.TrimSpace(r.ProfileID), 64)
	r.ProfileName = truncate(strings.TrimSpace(r.ProfileName), 80)
	r.DeviceID = truncate(strings.TrimSpace(r.DeviceID), 128)
	r.DeviceName = truncate(strings.TrimSpace(r.DeviceName), 120)
	r.DevicePlatform = truncate(strings.TrimSpace(r.DevicePlatform), 40)
	r.Client = truncate(strings.TrimSpace(r.Client), 64)
	r.ClientVersion = truncate(strings.TrimSpace(r.ClientVersion), 40)
	r.Activity = normalizeActivity(r.Activity)
	r.Label = truncate(strings.TrimSpace(r.Label), 200)
	r.Title = truncate(strings.TrimSpace(r.Title), 200)
	r.Path = truncate(strings.TrimSpace(r.Path), 300)
	r.ItemID = truncate(strings.TrimSpace(r.ItemID), 128)
	return r
}

// Activities is the closed set of activity kinds.
var Activities = []string{"home", "browse", "detail", "search", "watching", "live_tv", "settings", "profiles", "admin", "other"}

func normalizeActivity(v string) string {
	v = strings.ToLower(strings.TrimSpace(v))
	for _, a := range Activities {
		if v == a {
			return v
		}
	}
	return "other"
}

func truncate(v string, limit int) string {
	if len(v) <= limit {
		return v
	}
	v = v[:limit]
	for !utf8.ValidString(v) {
		v = v[:len(v)-1]
	}
	return v
}
