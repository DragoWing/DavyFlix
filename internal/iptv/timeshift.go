package iptv

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// Timeshift keeps the last half hour of a live channel that somebody watches,
// so a viewer can pause it and go back.
//
// The server reads the provider's MPEG-TS stream once per profile and channel
// and writes it to scratch segments cut at keyframes. Viewers of the live
// stream follow those files as they grow; a viewer who rewinds reads the same
// segments as an HLS playlist. So going back opens no second connection at
// the provider, which many accounts forbid. Nothing outlives the viewing: the
// segments go when the last viewer leaves.
//
// The buffer is on the server that relays the channel. Another server of a
// cluster has none and answers not found, and the player stays live.
const (
	defaultShiftWindow = 30 * time.Minute
	// maxShiftBytes bounds one channel; minShiftFree is what stays free on
	// the scratch disk. Whichever is reached first shortens the window.
	maxShiftBytes = 6 << 30
	minShiftFree  = 2 << 30
	// shiftIdle is how long a channel is read on after its last viewer, so
	// a dropped connection or a switch to the buffer finds it running.
	shiftIdle  = 10 * time.Second
	shiftSweep = 2 * time.Second
	// shiftDVRIdle is the same after a playlist request: a player asks for
	// a live playlist every few seconds, also while paused.
	shiftDVRIdle = 25 * time.Second
	// shiftStartWait bounds how long a viewer waits for the first bytes.
	shiftStartWait = 20 * time.Second
	shiftDirPrefix = "davyflix-live-"
	shiftStaleDir  = 10 * time.Minute
	shiftReadStall = 30 * time.Second
	// kindShift marks the token of a channel's timeshift playlist.
	kindShift = "dvr"
)

// shiftSegment is one scratch file. A segment still being written has done
// unset; epoch changes when the provider connection was replaced.
type shiftSegment struct {
	seq   int64
	epoch int
	// breaks counts the discontinuities up to this segment.
	breaks int
	path   string
	size   int64
	start  time.Time
	dur    time.Duration
	done   bool
}

type shiftKey struct {
	owner Owner
	url   string
}

// timeshift holds the channels being buffered on this server.
type timeshift struct {
	window time.Duration
	dir    func() string
	open   func(ctx context.Context, rawURL string, header http.Header) (*http.Response, error)

	mu       sync.Mutex
	channels map[shiftKey]*shiftChannel
	sweeping bool
}

// TimeshiftWindowFromEnv is how far back a live channel goes: 30 minutes, or
// DAVYFLIX_LIVE_TIMESHIFT_MINUTES (0 turns the buffer off).
func TimeshiftWindowFromEnv() time.Duration {
	raw := strings.TrimSpace(os.Getenv("DAVYFLIX_LIVE_TIMESHIFT_MINUTES"))
	if raw == "" {
		return defaultShiftWindow
	}
	minutes, err := strconv.Atoi(raw)
	if err != nil {
		return defaultShiftWindow
	}
	return time.Duration(min(max(minutes, 0), 120)) * time.Minute
}

func newTimeshift(window time.Duration, dir func() string, fetch *fetcher) *timeshift {
	if window <= 0 || dir == nil {
		return nil
	}
	t := &timeshift{window: window, dir: dir, open: fetch.open, channels: map[shiftKey]*shiftChannel{}}
	go removeStaleShiftDirs(dir())
	return t
}

// removeStaleShiftDirs deletes the buffers a stopped server left behind. A
// running one writes to its own every few seconds.
func removeStaleShiftDirs(root string) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return
	}
	for _, e := range entries {
		info, err := e.Info()
		if err == nil && e.IsDir() && strings.HasPrefix(e.Name(), shiftDirPrefix) && time.Since(info.ModTime()) > shiftStaleDir {
			_ = os.RemoveAll(filepath.Join(root, e.Name()))
		}
	}
}

// shiftChannel is one channel being read.
type shiftChannel struct {
	key    shiftKey
	dir    string
	window time.Duration
	cancel context.CancelFunc

	mu       sync.Mutex
	changed  chan struct{} // closed and replaced at every change
	segments []*shiftSegment
	epoch    int
	readers  int
	// devices holds when each device last asked for the playlist; a device
	// that tuned to another channel is taken out.
	devices    map[string]time.Time
	lastViewer time.Time
	lastMedia  time.Time
	closed     bool
}

func (c *shiftChannel) broadcastLocked() {
	close(c.changed)
	c.changed = make(chan struct{})
}

func (c *shiftChannel) broadcast() {
	c.mu.Lock()
	c.broadcastLocked()
	c.mu.Unlock()
}

// idle reports whether nobody watches the channel any more.
func (c *shiftChannel) idle(now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.readers > 0 {
		return false
	}
	for device, seen := range c.devices {
		if now.Sub(seen) > shiftDVRIdle {
			delete(c.devices, device)
		}
	}
	if len(c.devices) > 0 {
		// A player that only refreshes the playlist is paused. Past the
		// window there is nothing left of what it was paused at.
		return now.Sub(c.lastMedia) > c.window+5*time.Minute
	}
	return now.Sub(c.lastViewer) > shiftIdle
}

func (t *timeshift) find(key shiftKey) *shiftChannel {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.channels[key]
}

// moveTo tells the profile's other channels that device watches key now. One
// nobody else watches stops at once: a provider that allows one connection
// refuses the new channel otherwise.
func (t *timeshift) moveTo(key shiftKey, device string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for other, c := range t.channels {
		if other.owner != key.owner || other == key {
			continue
		}
		c.mu.Lock()
		delete(c.devices, device)
		unwatched := c.readers == 0 && len(c.devices) == 0
		c.lastViewer = time.Time{} // no grace once the last reader goes
		c.mu.Unlock()
		if unwatched {
			delete(t.channels, other)
			c.close()
		}
	}
}

// forget stops everything a profile buffers, when its source changes.
func (t *timeshift) forget(o Owner) {
	if t == nil {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for key, c := range t.channels {
		if key.owner == o {
			delete(t.channels, key)
			c.close()
		}
	}
}

func (t *timeshift) sweep() {
	for {
		time.Sleep(shiftSweep)
		now := time.Now()
		t.mu.Lock()
		for key, c := range t.channels {
			if c.idle(now) {
				delete(t.channels, key)
				c.close()
			}
		}
		if len(t.channels) == 0 {
			t.sweeping = false
			t.mu.Unlock()
			return
		}
		t.mu.Unlock()
	}
}

// adopt starts buffering an opened provider stream. When two viewers opened
// the channel at once the first one's stream is used, and adopt closes resp.
func (t *timeshift) adopt(key shiftKey, resp *http.Response, body *bufio.Reader, cancel context.CancelFunc) (*shiftChannel, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if c := t.channels[key]; c != nil {
		cancel()
		_ = resp.Body.Close()
		return c, nil
	}
	root := t.dir()
	if err := os.MkdirAll(root, 0o750); err != nil {
		return nil, err
	}
	if free, err := freeBytes(root); err == nil && free < minShiftFree {
		return nil, fmt.Errorf("only %d MiB free", free>>20)
	}
	dir, err := os.MkdirTemp(root, shiftDirPrefix)
	if err != nil {
		return nil, err
	}
	ctx, stop := context.WithCancel(context.Background())
	c := &shiftChannel{key: key, dir: dir, window: t.window, changed: make(chan struct{}), devices: map[string]time.Time{},
		lastViewer: time.Now(), lastMedia: time.Now()}
	c.cancel = func() { stop(); cancel() }
	t.channels[key] = c
	go t.run(ctx, c, resp, body, cancel)
	if !t.sweeping {
		t.sweeping = true
		go t.sweep()
	}
	return c, nil
}

func (c *shiftChannel) close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return
	}
	c.closed = true
	c.cancel()
	c.broadcastLocked()
}

// run reads the provider until nobody watches or it stays away.
func (t *timeshift) run(ctx context.Context, c *shiftChannel, resp *http.Response, body io.Reader, cancel context.CancelFunc) {
	defer func() {
		t.mu.Lock()
		if t.channels[c.key] == c {
			delete(t.channels, c.key)
		}
		t.mu.Unlock()
		c.close()
		_ = os.RemoveAll(c.dir)
	}()
	failures := 0
	for {
		started := time.Now()
		err := c.read(resp, body, cancel)
		cancel()
		_ = resp.Body.Close()
		if ctx.Err() != nil {
			return
		}
		if errors.Is(err, errShiftDisk) {
			slog.WarnContext(ctx, "iptv: live buffer stopped", "component", "iptv", "error", err)
			return
		}
		// Viewers of the live stream reconnect at a new epoch, as they do
		// when the provider drops them; a viewer in the buffer notices
		// nothing.
		c.mu.Lock()
		c.epoch++
		c.broadcastLocked()
		c.mu.Unlock()
		if time.Since(started) > time.Minute {
			failures = 0
		}
		for {
			if failures++; failures > 7 {
				return
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(min(500*time.Millisecond<<(failures-1), 10*time.Second)):
			}
			openCtx, openCancel := context.WithCancel(ctx)
			next, err := t.open(openCtx, c.key.url, nil)
			if err != nil {
				openCancel()
				continue
			}
			reader := bufio.NewReaderSize(next.Body, 32<<10)
			if !isTransportStream(reader) {
				_ = next.Body.Close()
				openCancel()
				continue
			}
			resp, body, cancel = next, reader, openCancel
			break
		}
	}
}

var errShiftDisk = errors.New("scratch disk")

// read segments one provider connection.
func (c *shiftChannel) read(resp *http.Response, body io.Reader, cancel context.CancelFunc) (err error) {
	// A provider that keeps the connection open without sending is cut off,
	// so the redial above gets its chance.
	stall := time.AfterFunc(shiftReadStall, cancel)
	defer stall.Stop()

	var file *os.File
	var cur *shiftSegment
	finish := func(dur time.Duration) {
		if file == nil {
			return
		}
		_ = file.Close()
		file = nil
		c.mu.Lock()
		cur.dur, cur.done = dur, true
		c.trimLocked()
		c.broadcastLocked()
		c.mu.Unlock()
	}
	begin := func(discontinuity bool) error {
		c.mu.Lock()
		defer c.mu.Unlock()
		now := time.Now()
		seg := &shiftSegment{epoch: c.epoch, start: now}
		if n := len(c.segments); n > 0 {
			last := c.segments[n-1]
			seg.seq, seg.breaks = last.seq+1, last.breaks
			if discontinuity {
				seg.breaks++
			}
			// The media clock runs evenly; the arrival of a burst does not.
			if end := last.start.Add(last.dur); !discontinuity && now.Sub(end).Abs() < 15*time.Second {
				seg.start = end
			}
		}
		seg.path = filepath.Join(c.dir, strconv.FormatInt(seg.seq, 10)+".ts")
		f, err := os.OpenFile(seg.path, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
		if err != nil {
			return fmt.Errorf("%w: %w", errShiftDisk, err)
		}
		file, cur = f, seg
		c.segments = append(c.segments, seg)
		return nil
	}
	c.mu.Lock()
	resumed := len(c.segments) > 0
	c.mu.Unlock()
	if err := begin(resumed); err != nil {
		return err
	}
	splitter := newTSSplitter()
	defer func() { finish(splitter.elapsed()) }()

	write := func(b []byte) error {
		if len(b) == 0 {
			return nil
		}
		if _, err := file.Write(b); err != nil {
			return fmt.Errorf("%w: %w", errShiftDisk, err)
		}
		c.mu.Lock()
		cur.size += int64(len(b))
		c.mu.Unlock()
		return nil
	}
	buf := make([]byte, 64<<10)
	for {
		n, readErr := body.Read(buf)
		if n > 0 {
			stall.Reset(shiftReadStall)
			err := splitter.split(buf[:n], write, func(dur time.Duration, discontinuity bool) error {
				finish(dur)
				return begin(discontinuity)
			})
			if err != nil {
				return err
			}
			c.broadcast()
		}
		if readErr != nil {
			return readErr
		}
	}
}

// trimLocked drops what is past the window or the disk allows.
func (c *shiftChannel) trimLocked() {
	var length time.Duration
	var size int64
	for _, s := range c.segments {
		length += s.dur
		size += s.size
	}
	limit := int64(maxShiftBytes)
	if free, err := freeBytes(c.dir); err == nil && free < minShiftFree {
		limit = min(limit, size-(minShiftFree-free))
	}
	// Always keep enough for a player at the live edge.
	for len(c.segments) > 6 && (length-c.segments[0].dur >= c.window || size > limit) {
		old := c.segments[0]
		length -= old.dur
		size -= old.size
		_ = os.Remove(old.path)
		c.segments = c.segments[1:]
	}
}

func freeBytes(dir string) (int64, error) {
	var st unix.Statfs_t
	if err := unix.Statfs(dir, &st); err != nil {
		return 0, err
	}
	return int64(st.Bavail) * int64(st.Bsize), nil //nolint:unconvert,gosec // the field types differ per platform; no disk is that large
}

// serveLive relays the channel to one viewer of the live stream: from the
// last keyframe, then as it arrives. It reports false when nothing was sent.
func (c *shiftChannel) serveLive(w http.ResponseWriter, r *http.Request) bool {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return false
	}
	c.readers++
	c.lastViewer, c.lastMedia = time.Now(), time.Now()
	epoch := c.epoch
	c.mu.Unlock()
	defer c.viewerLeft()

	deadline := time.NewTimer(shiftStartWait)
	defer deadline.Stop()
	var (
		file   *os.File
		seq    int64 = -1
		offset int64
		sent   bool
		rc     = http.NewResponseController(w)
		buf    = make([]byte, 64<<10)
	)
	defer func() {
		if file != nil {
			_ = file.Close()
		}
	}()
	for {
		at := c.look(seq, epoch)
		switch {
		case seq >= 0 && !at.found:
			return sent // the viewer fell a whole window behind
		case at.found && offset < at.size:
			n, _ := file.ReadAt(buf[:min(int64(len(buf)), at.size-offset)], offset)
			if n == 0 {
				return sent
			}
			if !sent {
				startTransportStream(w)
				sent = true
			}
			_ = rc.SetWriteDeadline(time.Now().Add(60 * time.Second))
			if _, err := w.Write(buf[:n]); err != nil {
				return true
			}
			_ = rc.Flush()
			offset += int64(n)
			continue
		case at.next != nil && (seq < 0 || at.done):
			if seq >= 0 && at.next.epoch != at.epoch {
				return sent // the provider dropped the stream: reconnect
			}
			if file != nil {
				_ = file.Close()
				file = nil
			}
			f, err := os.Open(at.next.path)
			if err != nil {
				return sent
			}
			file, seq, offset = f, at.next.seq, 0
			continue
		case at.closed, at.done && at.epoch != at.current:
			return sent
		}
		var timeout <-chan time.Time
		if !sent {
			timeout = deadline.C
		}
		select {
		case <-r.Context().Done():
			return true
		case <-timeout:
			return false
		case <-at.changed:
		}
	}
}

// shiftPlace is what a live viewer at one segment can go on with.
type shiftPlace struct {
	// found reports that the segment is still kept; size, done and epoch are
	// its state.
	found bool
	size  int64
	done  bool
	epoch int
	next  *shiftSegment
	// current is the channel's own epoch now.
	current int
	closed  bool
	changed <-chan struct{}
}

// look finds segment seq. A viewer without one (seq < 0) joins at the newest
// segment of the connection it came for.
func (c *shiftChannel) look(seq int64, epoch int) shiftPlace {
	c.mu.Lock()
	defer c.mu.Unlock()
	at := shiftPlace{current: c.epoch, closed: c.closed, changed: c.changed}
	if seq < 0 {
		if n := len(c.segments); n > 0 && c.segments[n-1].epoch >= epoch && c.segments[n-1].size > 0 {
			at.next = c.segments[n-1]
		}
		return at
	}
	for i, s := range c.segments {
		if s.seq != seq {
			continue
		}
		at.found, at.size, at.done, at.epoch = true, s.size, s.done, s.epoch
		if i+1 < len(c.segments) {
			at.next = c.segments[i+1]
		}
	}
	return at
}

func (c *shiftChannel) viewerLeft() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.readers--
	if !c.lastViewer.IsZero() {
		c.lastViewer = time.Now()
	}
}

func startTransportStream(w http.ResponseWriter) {
	setProxyHeaders(w)
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
}

// servePlaylist answers the buffer as a sliding live playlist whose segments
// are addressed with the same token.
func (c *shiftChannel) servePlaylist(w http.ResponseWriter, r *http.Request, token, device string) {
	c.mu.Lock()
	c.devices[device] = time.Now()
	var list []shiftSegment
	for _, s := range c.segments {
		if s.done && s.size > 0 {
			list = append(list, *s)
		}
	}
	c.mu.Unlock()
	setProxyHeaders(w)
	if len(list) == 0 {
		// Nothing complete yet: a player tries again.
		w.Header().Set("Retry-After", "2")
		http.Error(w, "the live buffer is filling", http.StatusServiceUnavailable)
		return
	}
	target := 1
	for _, s := range list {
		target = max(target, int((s.dur+time.Second-1)/time.Second))
	}
	var out bytes.Buffer
	fmt.Fprintf(&out, "#EXTM3U\n#EXT-X-VERSION:6\n#EXT-X-TARGETDURATION:%d\n#EXT-X-MEDIA-SEQUENCE:%d\n#EXT-X-DISCONTINUITY-SEQUENCE:%d\n#EXT-X-INDEPENDENT-SEGMENTS\n",
		target, list[0].seq, list[0].breaks)
	for i, s := range list {
		if i > 0 && s.breaks != list[i-1].breaks {
			out.WriteString("#EXT-X-DISCONTINUITY\n")
		}
		fmt.Fprintf(&out, "#EXT-X-PROGRAM-DATE-TIME:%s\n#EXTINF:%.3f,\n%s.%d.ts\n",
			s.start.UTC().Format("2006-01-02T15:04:05.000Z"), s.dur.Seconds(), token, s.seq)
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodHead {
		_, _ = w.Write(out.Bytes())
	}
}

func (c *shiftChannel) serveSegment(w http.ResponseWriter, r *http.Request, seq int64, device string) {
	var name string
	c.mu.Lock()
	for _, s := range c.segments {
		if s.seq == seq && s.done {
			name = s.path
		}
	}
	now := time.Now()
	c.devices[device], c.lastMedia = now, now
	c.mu.Unlock()
	f, err := os.Open(name) //nolint:gosec // one of our own scratch files
	if name == "" || err != nil {
		http.Error(w, "no longer buffered", http.StatusNotFound)
		return
	}
	defer func() { _ = f.Close() }()
	setProxyHeaders(w)
	w.Header().Set("Content-Type", "video/mp2t")
	w.Header().Set("Cache-Control", "private, max-age=3600")
	http.ServeContent(w, r, "", time.Time{}, f)
}

// serveShift answers a timeshift token: the playlist, or with a number after
// the token one of its segments.
func (s *Service) serveShift(w http.ResponseWriter, r *http.Request, claims playClaims, token, rest string) {
	if s.shift == nil {
		http.Error(w, "nothing is buffered", http.StatusNotFound)
		return
	}
	c := s.shift.find(shiftKey{owner: Owner{UserID: claims.UserID, ProfileID: claims.ProfileID}, url: claims.URL})
	if c == nil {
		http.Error(w, "nothing is buffered", http.StatusNotFound)
		return
	}
	number, _, _ := strings.Cut(rest, ".")
	if seq, err := strconv.ParseInt(number, 10, 64); err == nil {
		c.serveSegment(w, r, seq, claims.Device)
		return
	}
	c.servePlaylist(w, r, token, claims.Device)
}

// serveShifted relays a live TS channel through its buffer. It reports false
// when the caller must relay the stream itself: resp is then the opened
// provider answer, or nil when it was not asked.
func (s *Service) serveShifted(w http.ResponseWriter, r *http.Request, claims playClaims) (handled bool, resp *http.Response, body *bufio.Reader, err error) {
	key := shiftKey{owner: Owner{UserID: claims.UserID, ProfileID: claims.ProfileID}, url: claims.URL}
	s.shift.moveTo(key, claims.Device)
	if c := s.shift.find(key); c != nil {
		if c.serveLive(w, r) {
			return true, nil, nil, nil
		}
		select {
		case <-r.Context().Done():
			return true, nil, nil, nil // the viewer left
		default:
		}
	}
	// The connection outlives this viewer once it is buffered.
	ctx, cancel := context.WithCancel(context.WithoutCancel(r.Context()))
	release := context.AfterFunc(r.Context(), cancel)
	resp, err = s.fetch.open(ctx, claims.URL, nil)
	if err != nil {
		cancel()
		return false, nil, nil, err
	}
	body = bufio.NewReaderSize(resp.Body, 32<<10)
	if !isTransportStream(body) {
		return false, resp, body, nil
	}
	if !release() {
		cancel()
		_ = resp.Body.Close()
		return true, nil, nil, nil
	}
	c, err := s.shift.adopt(key, resp, body, cancel)
	if err != nil {
		slog.WarnContext(r.Context(), "iptv: channel is not buffered", "component", "iptv", "error", err)
		context.AfterFunc(r.Context(), cancel)
		return false, resp, body, nil
	}
	if !c.serveLive(w, r) && r.Context().Err() == nil {
		http.Error(w, "the IPTV provider did not deliver the stream", http.StatusBadGateway)
		return true, nil, nil, nil
	}
	return true, nil, nil, nil
}
