package remotestream

// DavyFlix: the parts of a film a player asks for first, held in memory.
//
// A start reads the head of the file (tracks and first pictures), its index
// (Matroska Cues or an MP4 moov box, usually at the end) and, for a resumed
// title, the place to resume from. Each of those used to be a new round trip to
// the debrid service's CDN after the viewer pressed Play. The preparation of a
// title (internal/api/handlers/davyflix_prepare.go) reads them beforehand, and
// the relay then answers those ranges from memory. For a range that runs on past
// the prepared part it opens the provider for the rest. When the provider served
// this film moments ago (davyflixWarmTrust) the prepared bytes go out right away;
// otherwise nothing is sent until the provider answers, because a response that
// already started can no longer turn to another stream.
//
// A film nothing was prepared for (the server restarted, or the prepared part
// expired) is read the same way at the player's first request
// (davyflixWarmForPlayer), so that only that first request waits.

import (
	"bytes"
	"cmp"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/matroska"
)

const (
	// davyflixWarmTTL is a little longer than the window in which a title is
	// prepared again (20 minutes), so an open detail page stays warm.
	davyflixWarmTTL = 25 * time.Minute
	// davyflixWarmReuse: a second preparation within this time keeps the bytes
	// and only checks the link.
	davyflixWarmReuse = 20 * time.Minute
	// davyflixWarmPiece matches the first read of the Android player
	// (ParallelRange.CHUNK), which then needs no upstream request at all.
	davyflixWarmPiece = 4 << 20
	// davyflixWarmIndexMax bounds the index. The Cues of a long remux with many
	// subtitle tracks are a few megabytes.
	davyflixWarmIndexMax = 6 << 20
	// davyflixWarmTail is the part of the end the Android player always reads
	// (FilmParts.TAIL_BYTES).
	davyflixWarmTail = 128 << 10
	// davyflixWarmTailRead is read beside the head: the index of most films and
	// their tags fit in it, and both are what a check asks for next.
	davyflixWarmTailRead = 1 << 20
	// davyflixWarmMedia is how much of the picture itself is kept when what comes
	// before it (an MP4 index, attachments) fills most of the head.
	davyflixWarmMedia = 3 << 20
	// davyflixWarmHeadMax: a longer header is not kept whole, only the picture after it.
	davyflixWarmHeadMax = 10 << 20
	// davyflixWarmMinServe: fewer warm bytes than this are not worth splitting
	// a request for.
	davyflixWarmMinServe = 64 << 10
	// davyflixWarmTotalMax holds about twenty titles with a place to resume. A
	// viewer who browses on a TV for a few minutes passes more than the seven that
	// 96 MB held, and the title they then opened had been pushed out.
	davyflixWarmTotalMax = 256 << 20
	// davyflixWarmHeadWait bounds how long a check waits for the head, which
	// includes the debrid service making the link. Checking beside it is no
	// faster: that needs the same link, and then several reads of its own.
	davyflixWarmHeadWait = 10 * time.Second
	// davyflixWarmPartWait bounds how long a request waits for the end of the file.
	davyflixWarmPartWait = 4 * time.Second
	// davyflixWarmTrust is how long after the provider served a film its
	// prepared part is sent before the provider answers for what follows.
	davyflixWarmTrust = 10 * time.Minute
	// davyflixWarmRetry: a file that could not be kept is not read for a player
	// again within this time.
	davyflixWarmRetry           = time.Minute
	davyflixWarmForProbeTimeout = 45 * time.Second

	rangeUnitPrefix = "bytes="
)

var errDavyFlixWarmChanged = errors.New("remote stream changed behind its prepared part")

type davyflixWarmSegment struct {
	start int64
	data  []byte
}

func (s davyflixWarmSegment) end() int64 { return s.start + int64(len(s.data)) }

type davyflixWarmFile struct {
	total    int64
	header   http.Header
	segments []davyflixWarmSegment
	at       time.Time
	// served is when the provider last answered for this file.
	served time.Time
	// unproven: no range of this file was served yet, so it is not kept.
	unproven bool
}

// lastUse is when the file was read, or last checked for a viewer.
func (f *davyflixWarmFile) lastUse() time.Time {
	if f.served.After(f.at) {
		return f.served
	}
	return f.at
}

func (f *davyflixWarmFile) size() (n int) {
	for _, segment := range f.segments {
		n += len(segment.data)
	}
	return n
}

// from returns the warm bytes that start at offset, or nil.
func (f *davyflixWarmFile) from(offset int64) []byte {
	var best []byte
	for _, segment := range f.segments {
		if offset >= segment.start && offset < segment.end() && int(segment.end()-offset) > len(best) {
			best = segment.data[offset-segment.start:]
		}
	}
	return best
}

// with returns the file with one more part. A part that follows the head
// becomes one with it, so that a read runs on from one into the other.
func (f *davyflixWarmFile) with(part davyflixWarmSegment) *davyflixWarmFile {
	next := *f
	next.segments = slices.Clone(f.segments)
	if head := next.segments[0]; part.start == head.end() {
		next.segments[0].data = slices.Concat(head.data, part.data)
	} else {
		next.segments = append(next.segments, part)
	}
	return &next
}

// davyflixWarmCache holds the warm parts per relay content key. Files and their
// segments are replaced, never changed, so a reader needs no lock. The zero
// value is ready to use.
type davyflixWarmCache struct {
	mu    sync.Mutex
	files map[string]*davyflixWarmFile
	// filling holds the files whose parts are still coming in. The channel
	// closes at every part that arrives, and once no more will.
	filling map[string]chan struct{}
	// tried is when a player's request last had a file read.
	tried map[string]time.Time
}

// fill marks key as being read until done is called. It reports false when it
// already is.
func (c *davyflixWarmCache) fill(key string) (done func(), started bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.fillLocked(key)
}

func (c *davyflixWarmCache) fillLocked(key string) (done func(), started bool) {
	if _, busy := c.filling[key]; busy || key == "" {
		return func() {}, false
	}
	if c.filling == nil {
		c.filling = make(map[string]chan struct{})
	}
	c.filling[key] = make(chan struct{})
	return sync.OnceFunc(func() {
		c.mu.Lock()
		defer c.mu.Unlock()
		close(c.filling[key])
		delete(c.filling, key)
	}), true
}

// fillOnce is fill for a file that nothing is kept of, once per davyflixWarmRetry:
// a provider without ranges leaves nothing to keep, and must not be asked twice
// at every request.
func (c *davyflixWarmCache) fillOnce(key string, now time.Time) (done func(), started bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if file := c.files[key]; file != nil {
		if now.Sub(file.at) < davyflixWarmTTL {
			return func() {}, false
		}
		delete(c.files, key)
	}
	if last, ok := c.tried[key]; ok && now.Sub(last) < davyflixWarmRetry {
		return func() {}, false
	}
	done, started = c.fillLocked(key)
	if started {
		if c.tried == nil {
			c.tried = make(map[string]time.Time)
		}
		maps.DeleteFunc(c.tried, func(_ string, last time.Time) bool { return now.Sub(last) >= davyflixWarmRetry })
		c.tried[key] = now
	}
	return done, started
}

// await returns the kept parts of key once enough accepts them, no more of them
// are coming in, or limit passed.
func (c *davyflixWarmCache) await(ctx context.Context, key string, limit time.Duration, enough func(*davyflixWarmFile) bool) *davyflixWarmFile {
	timeout := time.NewTimer(limit)
	defer timeout.Stop()
	for {
		c.mu.Lock()
		file, step := c.files[key], c.filling[key]
		c.mu.Unlock()
		if step == nil || (file != nil && enough(file)) {
			return file
		}
		select {
		case <-step:
		case <-timeout.C:
			return file
		case <-ctx.Done():
			return file
		}
	}
}

func (c *davyflixWarmCache) get(key string, now time.Time) *davyflixWarmFile {
	c.mu.Lock()
	defer c.mu.Unlock()
	file := c.files[key]
	if file != nil && now.Sub(file.at) >= davyflixWarmTTL {
		delete(c.files, key)
		return nil
	}
	return file
}

func (c *davyflixWarmCache) drop(key string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.files, key)
}

func (c *davyflixWarmCache) put(key string, file *davyflixWarmFile, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.files == nil {
		c.files = make(map[string]*davyflixWarmFile)
	}
	c.files[key] = file
	if step := c.filling[key]; step != nil {
		close(step)
		c.filling[key] = make(chan struct{})
	}
	total := 0
	for existing, f := range c.files {
		if now.Sub(f.at) >= davyflixWarmTTL {
			delete(c.files, existing)
			continue
		}
		total += f.size()
	}
	for total > davyflixWarmTotalMax && len(c.files) > 1 {
		oldest := ""
		for existing, f := range c.files {
			if existing != key && (oldest == "" || f.lastUse().Before(c.files[oldest].lastUse())) {
				oldest = existing
			}
		}
		total -= c.files[oldest].size()
		delete(c.files, oldest)
	}
}

type davyflixUpstreamOnlyKey struct{}

// davyflixUpstreamOnly marks a request that must read the provider: the
// preparation itself, and the part of a file after its warm bytes.
func davyflixUpstreamOnly(ctx context.Context) context.Context {
	return context.WithValue(ctx, davyflixUpstreamOnlyKey{}, true)
}

// davyflixCheckQuery marks the relay URL a check reads.
const davyflixCheckQuery = "davyflix_check"

// DavyFlixCheckURL is relayURL for a check of the tracks. ffprobe asks for a
// file without an end and hangs up once it knows the tracks, which are in the
// prepared head. For a player the relay first opens the provider for what
// follows; a check gets the head right away, and it waits for the end of the
// file when that is already on its way instead of asking for it again.
func DavyFlixCheckURL(relayURL string) string {
	return relayURL + "?" + davyflixCheckQuery + "=1"
}

// davyflixParseRange reads a single byte range. open reports a range without an end.
func davyflixParseRange(value string, total int64) (start, end int64, open, ok bool) {
	spec, found := strings.CutPrefix(strings.TrimSpace(value), rangeUnitPrefix)
	first, last, dash := strings.Cut(spec, "-")
	if !found || !dash || strings.Contains(last, ",") {
		return 0, 0, false, false
	}
	if first == "" {
		n, err := strconv.ParseInt(last, 10, 64)
		if err != nil || n <= 0 {
			return 0, 0, false, false
		}
		return max(0, total-n), total - 1, true, true
	}
	start, err := strconv.ParseInt(first, 10, 64)
	if err != nil || start < 0 || start >= total {
		return 0, 0, false, false
	}
	if last == "" {
		return start, total - 1, true, true
	}
	end, err = strconv.ParseInt(last, 10, 64)
	if err != nil || end < start {
		return 0, 0, false, false
	}
	return start, min(end, total-1), false, true
}

// davyflixServeWarm answers a range that starts in a warm part. handled is
// false when the request must take the normal route; nothing was written then.
func (r *Relay) davyflixServeWarm(w http.ResponseWriter, request *http.Request, source, relayToken, contentKey string, client *http.Client, extraHeaders map[string]string) (handled bool, err error) {
	ctx := request.Context()
	if contentKey == "" || request.Method != http.MethodGet || davyflixIsRelayReference(ctx) || ctx.Value(davyflixUpstreamOnlyKey{}) != nil {
		return false, nil
	}
	for _, header := range []string{"If-Modified-Since", "If-None-Match", "If-Match", "If-Unmodified-Since"} {
		if request.Header.Get(header) != "" {
			return false, nil
		}
	}
	check := request.URL.Query().Has(davyflixCheckQuery)
	if !check {
		r.davyflixWarmForPlayer(ctx, request, relayToken, contentKey)
	}
	file := r.warm.get(contentKey, time.Now())
	if file == nil {
		return false, nil
	}
	if condition := request.Header.Get("If-Range"); condition != "" && condition != file.header.Get(headerETag) {
		return false, nil
	}
	byteRange := request.Header.Get("Range")
	whole := byteRange == ""
	if whole {
		byteRange = "bytes=0-" // the Android player opens a film without a range
	}
	start, end, open, ok := davyflixParseRange(byteRange, file.total)
	if !ok {
		return false, nil
	}
	length := end - start + 1
	data := file.from(start)
	if len(data) == 0 && (check || start >= file.total-davyflixWarmTailRead) {
		now := r.warm.await(ctx, contentKey, davyflixWarmPartWait, func(f *davyflixWarmFile) bool { return len(f.from(start)) > 0 })
		if now != nil && now.total == file.total {
			data = now.from(start)
		}
	}
	if int64(len(data)) >= length {
		data = data[:length]
	} else if len(data) < davyflixWarmMinServe {
		return false, nil
	}
	header := file.header.Clone()
	header.Set(headerAcceptRanges, "bytes")
	status := http.StatusOK
	if !whole {
		status = http.StatusPartialContent
		header.Set(headerContentRange, fmt.Sprintf("bytes %d-%d/%d", start, end, file.total))
	}
	header.Set(headerContentLength, strconv.FormatInt(length, 10))
	next := start + int64(len(data))
	slog.InfoContext(ctx, "davyflix: relay serves a prepared part", "component", "remotestream",
		"content_key", contentKey, "range", request.Header.Get("Range"), "bytes", len(data), "complete", next > end)
	joined := &davyflixWarmJoin{ResponseWriter: w, warm: data, warmHeader: header, warmStatus: status, header: make(http.Header),
		wantRange: fmt.Sprintf("bytes %d-%d/%d", next, end, file.total)}
	if next > end {
		return true, joined.writeWarm()
	}
	if check {
		if err := joined.writeWarm(); err != nil {
			return true, err
		}
	} else if r.redirects.known(source, time.Now()) && time.Since(file.served) < davyflixWarmTrust {
		joined.writeAhead()
	}

	rest := request.Clone(davyflixUpstreamOnly(ctx))
	rest.Header.Del("If-Range")
	restEnd := ""
	if !open {
		restEnd = strconv.FormatInt(end, 10)
	}
	rest.Header.Set("Range", rangeUnitPrefix+strconv.FormatInt(next, 10)+"-"+restEnd)
	err = r.proxyWithClient(joined, rest, source, relayToken, client, extraHeaders)
	joined.waitSent()
	if joined.continued || ctx.Err() != nil {
		return true, err
	}
	if check {
		return true, err
	}
	// The provider does not serve what follows: the next request asks it.
	r.warm.drop(contentKey)
	if joined.started {
		return true, err
	}
	if errors.Is(err, errDavyFlixWarmChanged) {
		return false, nil // the file is another one now: read it all from the provider
	}
	return true, err
}

// davyflixWarmJoin writes the warm bytes before an upstream response that
// carries on exactly where they end, and refuses any other response.
type davyflixWarmJoin struct {
	http.ResponseWriter
	warm       []byte
	warmHeader http.Header
	warmStatus int
	header     http.Header // of the upstream response
	wantRange  string
	matches    bool
	started    bool // the response to the player started
	continued  bool // the provider's bytes follow
	sent       chan struct{}
	sentErr    error
}

// writeAhead starts to send the warm bytes while the provider is asked for what
// follows them.
func (w *davyflixWarmJoin) writeAhead() {
	w.started = true
	w.sent = make(chan struct{})
	go func() {
		defer close(w.sent)
		w.sentErr = w.sendWarm()
		if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
			flusher.Flush()
		}
	}()
}

func (w *davyflixWarmJoin) waitSent() {
	if w.sent != nil {
		<-w.sent
	}
}

func (w *davyflixWarmJoin) Header() http.Header { return w.header }

func (w *davyflixWarmJoin) WriteHeader(status int) {
	w.matches = status == http.StatusPartialContent && w.header.Get(headerContentRange) == w.wantRange
}

func (w *davyflixWarmJoin) Write(body []byte) (int, error) {
	if !w.matches {
		return 0, errDavyFlixWarmChanged
	}
	if !w.started {
		if err := w.writeWarm(); err != nil {
			return 0, err
		}
	}
	w.continued = true
	if w.waitSent(); w.sentErr != nil {
		return 0, w.sentErr
	}
	return w.ResponseWriter.Write(body)
}

func (w *davyflixWarmJoin) writeWarm() error {
	w.started = true
	return w.sendWarm()
}

func (w *davyflixWarmJoin) sendWarm() error {
	maps.Copy(w.ResponseWriter.Header(), w.warmHeader)
	w.ResponseWriter.WriteHeader(w.warmStatus)
	_, err := w.ResponseWriter.Write(w.warm) //nolint:gosec // G705: film bytes from the provider, sent with its media type.
	return err
}

func (w *davyflixWarmJoin) Flush() {
	w.waitSent()
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok && w.started {
		flusher.Flush()
	}
}

// DavyFlixWarmOnFirstRead makes the relay read the parts a start needs at the
// player's first request for a film that was not prepared.
func (r *Relay) DavyFlixWarmOnFirstRead() { r.warmOnFirstRead = true }

// davyflixWarmForPlayer waits for the head of a file that is being read, and
// starts reading it when a player opens a film nothing is kept of. A start sends
// several requests one after another (the head, the index, the head again), and
// a provider that takes seconds for each made the viewer wait for all of them.
func (r *Relay) davyflixWarmForPlayer(ctx context.Context, request *http.Request, relayToken, contentKey string) {
	byteRange := cmp.Or(strings.TrimSpace(request.Header.Get("Range")), "bytes=0-")
	first, last, ok := strings.Cut(strings.TrimPrefix(byteRange, rangeUnitPrefix), "-")
	at, err := strconv.ParseInt(first, 10, 64)
	if !ok || (first != "" && (err != nil || at >= davyflixWarmPiece)) || (first == "" && last == "") {
		return // it opens no film
	}
	if r.warmOnFirstRead {
		if done, started := r.warm.fillOnce(contentKey, time.Now()); started {
			target := *request.URL
			target.RawQuery = ""
			// The next request of the player needs these parts too, also when this one ends.
			warmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), davyflixWarmForProbeTimeout)
			go func() {
				defer done()
				defer cancel()
				// A source that can't be read fails the player's own request.
				_ = r.davyflixWarmToken(warmCtx, relayToken, &target, nil, davyflixWarmHooks{answered: func() {}, headRead: func() {}})
			}()
		}
	}
	r.warm.await(ctx, contentKey, davyflixWarmHeadWait, func(*davyflixWarmFile) bool { return true })
}

// DavyFlixWarm reads the parts of a registered source a start needs: its head,
// its index and, for a Matroska file, the places in starts (seconds). It also
// makes the provider produce its download link. An error means the provider
// does not serve this source; a file whose parts can't be kept is not an error.
func (r *Relay) DavyFlixWarm(ctx context.Context, relayURL string, starts []float64) error {
	return r.davyflixWarm(ctx, relayURL, starts, davyflixWarmHooks{answered: func() {}, headRead: func() {}})
}

// DavyFlixWarmForProbe reads the head and the index of a registered source and
// returns as soon as the head is in, or could not be read. The probe that
// follows then reads the head from memory, over a download link that is already
// known, and the index arrives while it runs: a player that starts right after
// the probe waits for neither. The registration must stay until done closes.
//
// linked is how long the provider took to answer; zero when the head was
// already there, or never came.
func (r *Relay) DavyFlixWarmForProbe(ctx context.Context, relayURL string) (done <-chan struct{}, linked time.Duration) {
	started := time.Now()
	answered := make(chan time.Duration, 1)
	head, all := make(chan struct{}), make(chan struct{})
	// A probe its caller gave up on still leaves the parts for the next start.
	warmCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), davyflixWarmForProbeTimeout)
	warmCtx, abandoned := DavyFlixUntilAbandoned(warmCtx)
	go func() {
		defer close(all)
		defer cancel()
		defer abandoned()
		headRead := sync.OnceFunc(func() { close(head) })
		defer headRead()
		// The probe reports a source that can't be read.
		_ = r.davyflixWarm(warmCtx, relayURL, nil, davyflixWarmHooks{
			answered: func() { answered <- time.Since(started) }, headRead: headRead,
		})
	}()
	wait := time.NewTimer(davyflixWarmHeadWait)
	defer wait.Stop()
	select {
	case <-head:
	case <-wait.C:
	case <-ctx.Done():
	}
	select {
	case linked = <-answered:
	default:
	}
	return all, linked
}

// davyflixWarmHooks report the progress of davyflixWarm.
type davyflixWarmHooks struct {
	answered func() // the provider answered the request for the head
	headRead func() // the head is in, or could not be read
}

func (r *Relay) davyflixWarm(ctx context.Context, relayURL string, starts []float64, hooks davyflixWarmHooks) error {
	token, ok := relayTokenFromURL(relayURL)
	target, err := url.Parse(relayURL)
	if r == nil || !ok || err != nil {
		return errors.New("not a relay source")
	}
	return r.davyflixWarmToken(ctx, token, target, starts, hooks)
}

func (r *Relay) davyflixWarmToken(ctx context.Context, token string, target *url.URL, starts []float64, hooks davyflixWarmHooks) error {
	r.mu.Lock()
	contentKey := ""
	if entry := r.entries[token]; entry != nil {
		contentKey = entry.contentKey
	}
	r.mu.Unlock()
	ctx = davyflixUpstreamOnly(ctx)

	filled, _ := r.warm.fill(contentKey)
	defer filled()
	// Read the end of a new file beside its head; it takes the same link.
	var end <-chan davyflixWarmSegment
	endCtx, stopEnd := context.WithCancel(ctx)
	defer stopEnd()
	known, err := r.davyflixWarmHead(ctx, target, contentKey, func(header http.Header) {
		hooks.answered()
		end = r.davyflixReadEnd(endCtx, target, davyflixTotalOf(header))
	})
	if err != nil || known == nil {
		return err
	}
	if known.unproven {
		// The provider sent the whole film for its first bytes. Some do that and
		// still serve ranges further on, which a player needs: the end tells.
		if end == nil {
			return nil
		}
		part := <-end
		end = nil
		if len(part.data) == 0 {
			return nil
		}
		known = known.with(part)
		known.unproven = false
		r.warm.put(contentKey, known, time.Now())
	}
	hooks.headRead()
	layout := davyflixReadLayout(known.segments[0].data, known.total)
	media := r.davyflixReadMedia(endCtx, target, known, layout.media)
	for end != nil || media != nil {
		var part davyflixWarmSegment
		select {
		case part = <-end:
			end = nil
		case part = <-media:
			media = nil
		}
		if len(part.data) > 0 {
			known = known.with(part)
			r.warm.put(contentKey, known, time.Now())
		}
	}

	// Parts after the head are a bonus: a failure leaves the start as it was.
	add := func(start, length int64) bool {
		length = min(length, known.total-start)
		if start < 0 || length <= 0 || int64(len(known.from(start))) >= min(length, davyflixWarmPiece/4) {
			return true
		}
		data, _, err := r.davyflixReadPart(ctx, target, start, length)
		if err != nil || int64(len(data)) != length {
			return false
		}
		known = known.with(davyflixWarmSegment{start: start, data: data})
		r.warm.put(contentKey, known, time.Now())
		return true
	}
	tail := max(0, known.total-davyflixWarmTail)
	if layout.index < 0 || known.total-layout.index > davyflixWarmIndexMax {
		if layout.index >= 0 && !add(layout.index, davyflixWarmIndexMax) {
			return nil
		}
		if !add(tail, davyflixWarmTail) {
			return nil
		}
	} else if at := min(layout.index, tail); !add(at, known.total-at) {
		return nil
	}
	for _, seconds := range starts {
		if at, ok := layout.cluster(known, seconds); ok && !add(at, davyflixWarmPiece) {
			return nil
		}
	}
	return nil
}

// davyflixReadEnd reads the last part of a file of total bytes. The channel gets
// one answer, empty when it could not be read.
func (r *Relay) davyflixReadEnd(ctx context.Context, target *url.URL, total int64) <-chan davyflixWarmSegment {
	read := make(chan davyflixWarmSegment, 1)
	start := max(0, total-davyflixWarmTailRead)
	if start < davyflixWarmPiece { // the head holds it, or the size is unknown
		read <- davyflixWarmSegment{}
		return read
	}
	return r.davyflixReadBeside(ctx, target, start, total-start)
}

// davyflixReadMedia reads the first picture of a film whose header, which ends
// at media, leaves too little of it in the head. It returns nil when there is
// enough, or all of that is kept already.
func (r *Relay) davyflixReadMedia(ctx context.Context, target *url.URL, file *davyflixWarmFile, media int64) <-chan davyflixWarmSegment {
	head := file.segments[0].end()
	end := min(media+davyflixWarmMedia, file.total)
	if media <= 0 || head >= end || head >= media+davyflixWarmMedia/2 || len(file.from(media)) >= davyflixWarmMedia/2 {
		return nil
	}
	start := head
	if end > davyflixWarmHeadMax {
		start = max(head, media)
	}
	return r.davyflixReadBeside(ctx, target, start, end-start)
}

// davyflixReadBeside reads a part while other work goes on. The channel gets one
// answer, empty when the part could not be read.
func (r *Relay) davyflixReadBeside(ctx context.Context, target *url.URL, start, length int64) <-chan davyflixWarmSegment {
	read := make(chan davyflixWarmSegment, 1)
	go func() {
		data, _, err := r.davyflixReadPart(ctx, target, start, length)
		if err != nil || int64(len(data)) != length {
			read <- davyflixWarmSegment{}
			return
		}
		read <- davyflixWarmSegment{start: start, data: data}
	}()
	return read
}

// davyflixTotalOf reads the size of the file from a response to a range request.
func davyflixTotalOf(header http.Header) int64 {
	status := http.StatusPartialContent
	if header.Get(headerContentRange) == "" {
		status = http.StatusOK
	}
	return davyflixResponseTotalSize(&http.Response{StatusCode: status, Header: header})
}

type davyflixAbandonKey struct{}

// DavyFlixWithAbandon marks work on a stream that ends when abandoned closes.
// The check of a stream and its reads outlive the request that started them;
// this stops them when another stream was chosen, so that they do not take the
// provider's bandwidth from the film that starts.
func DavyFlixWithAbandon(ctx context.Context, abandoned <-chan struct{}) context.Context {
	return context.WithValue(ctx, davyflixAbandonKey{}, abandoned)
}

// DavyFlixUntilAbandoned cancels ctx when the work it belongs to is abandoned.
func DavyFlixUntilAbandoned(ctx context.Context) (context.Context, context.CancelFunc) {
	ctx, cancel := context.WithCancel(ctx)
	if abandoned, ok := ctx.Value(davyflixAbandonKey{}).(<-chan struct{}); ok {
		go func() {
			select {
			case <-abandoned:
				cancel()
			case <-ctx.Done():
			}
		}()
	}
	return ctx, cancel
}

// davyflixWarmHead returns the kept head of a source after checking that the
// provider still serves it, or reads it. A head that came as the start of the
// whole film is returned unproven, and not kept yet.
//
// answered is called when the provider starts to send a head that was not kept.
func (r *Relay) davyflixWarmHead(ctx context.Context, target *url.URL, contentKey string, answered func(http.Header)) (*davyflixWarmFile, error) {
	if known := r.warm.get(contentKey, time.Now()); known != nil && time.Since(known.at) < davyflixWarmReuse {
		_, _, err := r.davyflixReadPart(ctx, target, 0, 1)
		if err != nil {
			r.warm.drop(contentKey)
			return known, err
		}
		if now := r.warm.get(contentKey, time.Now()); now != nil {
			known = now // parts may have come in meanwhile
		}
		checked := *known
		checked.served = time.Now()
		r.warm.put(contentKey, &checked, time.Now())
		return &checked, nil
	}
	head, header, err := r.davyflixReadPartFrom(ctx, target, 0, davyflixWarmPiece, answered)
	if err != nil {
		return nil, err
	}
	total := davyflixTotalOf(header)
	if contentKey == "" || total <= 0 {
		return nil, nil
	}
	file := &davyflixWarmFile{
		total: total, header: make(http.Header), at: time.Now(), served: time.Now(),
		segments: []davyflixWarmSegment{{data: head}},
	}
	for _, name := range []string{headerContentType, headerETag, headerLastModified} {
		if value := header.Get(name); value != "" {
			file.header.Set(name, value)
		}
	}
	if file.unproven = header.Get(headerContentRange) == ""; !file.unproven {
		r.warm.put(contentKey, file, time.Now())
	}
	return file, nil
}

// davyflixReadPart reads length bytes at start from the provider through the
// relay's own checks. A provider that ignores the range returns no data, except
// for the start of the file: that is where the whole file begins as well.
func (r *Relay) davyflixReadPart(ctx context.Context, target *url.URL, start, length int64) (data []byte, header http.Header, err error) {
	return r.davyflixReadPartFrom(ctx, target, start, length, nil)
}

func (r *Relay) davyflixReadPartFrom(ctx context.Context, target *url.URL, start, length int64, answered func(http.Header)) (data []byte, header http.Header, err error) {
	part := r.davyflixRead(ctx, target, fmt.Sprintf("%s%d-%d", rangeUnitPrefix, start, start+length-1), int(length), answered)
	if (part.status != http.StatusOK && part.status != http.StatusPartialContent) || part.body.Len() == 0 {
		return nil, nil, fmt.Errorf("provider answered HTTP %d with %d bytes", part.status, part.body.Len())
	}
	if part.status == http.StatusOK {
		if start == 0 {
			return part.body.Bytes(), part.header, nil
		}
		return nil, http.Header{}, nil
	}
	if !strings.HasPrefix(part.header.Get(headerContentRange), fmt.Sprintf("bytes %d-", start)) {
		return nil, nil, errDavyFlixWarmChanged
	}
	return part.body.Bytes(), part.header, nil
}

// davyflixRead sends one range request through the relay. answered, which may be
// nil, is called when a successful response starts. The result is named because
// it is also returned when the relay aborts the response with a panic, as it
// does at limit when the provider ignores the range and sends the whole file.
func (r *Relay) davyflixRead(ctx context.Context, target *url.URL, byteRange string, limit int, answered func(http.Header)) (part *davyflixPartWriter) {
	part = &davyflixPartWriter{header: make(http.Header), limit: limit, answered: answered}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil) //nolint:gosec // G704: handed to r.handle, never sent; the token was checked there.
	if err != nil {
		return part
	}
	request.Header.Set("Range", byteRange)
	defer func() {
		// The relay aborts a response it already started; what arrived
		// says enough.
		if recovered := recover(); recovered != nil && recovered != http.ErrAbortHandler { //nolint:errorlint,err113 // a panic value, compared as net/http does.
			panic(recovered)
		}
	}()
	r.handle(part, request)
	return part
}

// davyflixPartWriter collects at most limit bytes of a response.
type davyflixPartWriter struct {
	answered func(http.Header)
	header   http.Header
	status   int
	body     bytes.Buffer
	limit    int
}

func (w *davyflixPartWriter) Header() http.Header { return w.header }

func (w *davyflixPartWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
		if w.answered != nil && (status == http.StatusPartialContent || status == http.StatusOK) {
			w.answered(w.header)
		}
	}
}

func (w *davyflixPartWriter) Write(body []byte) (int, error) {
	if room := w.limit - w.body.Len(); len(body) > room {
		w.body.Write(body[:room])
		return room, io.ErrShortWrite
	}
	return w.body.Write(body)
}

// davyflixLayout says where a file keeps its index. index is -1 when it has
// none after the head, or its format is unknown.
type davyflixLayout struct {
	index int64
	// media is where the picture starts, or 0 when that is not known.
	media int64
	// Matroska only.
	cues       int64
	segment    int64
	nsPerTick  uint64
	videoTrack uint64
}

func davyflixReadLayout(head []byte, total int64) davyflixLayout {
	layout := davyflixLayout{index: -1, cues: -1, nsPerTick: 1_000_000}
	if len(head) >= 8 && string(head[4:8]) == "ftyp" {
		layout.index, layout.media = davyflixMP4Index(head, total)
		return layout
	}
	r := bytes.NewReader(head)
	id, size, headerLen, err := matroska.ReadElementHeader(r, 0)
	if err != nil || id != matroska.IDEBML || size < 0 {
		return layout
	}
	at := headerLen + size
	id, _, headerLen, err = matroska.ReadElementHeader(r, at)
	if err != nil || id != matroska.IDSegment {
		return layout
	}
	layout.segment = at + headerLen
	for at = layout.segment; ; {
		id, size, headerLen, err = matroska.ReadElementHeader(r, at)
		if err != nil || id == matroska.IDCluster || size < 0 {
			if at < total {
				layout.media = at // also where the head ends before the first cluster
			}
			break
		}
		if id == matroska.IDCues {
			layout.cues = at
		}
		data, err := matroska.ReadElementData(r, at+headerLen, size, davyflixWarmPiece)
		at += headerLen + size
		if err != nil {
			continue
		}
		switch id {
		case matroska.IDSeekHead:
			if p, ok := matroska.SeekPosition(data, matroska.IDCues); ok && p < total {
				layout.cues = layout.segment + p
			}
		case matroska.IDInfo:
			matroska.Children(data, func(id uint64, v []byte) {
				if scale := matroska.Uint(v); id == matroska.IDTimestampScale && scale > 0 {
					layout.nsPerTick = scale
				}
			})
		case matroska.IDTracks:
			matroska.Children(data, func(id uint64, v []byte) {
				if id != matroska.IDTrackEntry || layout.videoTrack != 0 {
					return
				}
				if track := matroska.ParseTrackEntry(v); track.Type == matroska.TrackTypeVideo {
					layout.videoTrack = track.Number
				}
			})
		}
	}
	if layout.cues >= int64(len(head)) && layout.cues < total {
		layout.index = layout.cues
	}
	return layout
}

// cluster returns where the picture for a start at seconds begins.
func (l davyflixLayout) cluster(file *davyflixWarmFile, seconds float64) (int64, bool) {
	if l.cues < 0 || l.videoTrack == 0 || seconds <= 0 {
		return 0, false
	}
	data := file.from(l.cues)
	id, size, headerLen, ok := matroska.ParseElementHeader(data)
	if !ok || id != matroska.IDCues || size < 0 {
		return 0, false
	}
	cues := data[headerLen:]
	cues = cues[:min(size, int64(len(cues)))]
	ticks := uint64(seconds * 1e9 / float64(l.nsPerTick))
	best, at := uint64(0), int64(-1)
	matroska.WalkCuePoints(cues, func(t uint64, hasTime bool, pos matroska.CueTrackPosition) {
		if hasTime && t <= ticks && t >= best && pos.Track == l.videoTrack && pos.ClusterPosition >= 0 {
			best, at = t, l.segment+pos.ClusterPosition
		}
	})
	return at, at >= 0 && at < file.total
}

// davyflixMP4Index returns where the moov box of an MP4 file is when it comes
// after the media, or -1, and where the media starts.
func davyflixMP4Index(head []byte, total int64) (index, media int64) {
	for at := int64(0); at >= 0 && at+16 <= int64(len(head)); {
		size := int64(binary.BigEndian.Uint32(head[at:]))
		if size == 1 {
			size = int64(binary.BigEndian.Uint64(head[at+8:])) //nolint:gosec // G115: a wrapped size is negative and refused below.
		}
		next := at + size
		switch kind := string(head[at+4 : at+8]); {
		case size < 8 || next < 0 || next >= total:
			return -1, 0
		case kind == "moov":
			return -1, next
		case kind == "mdat":
			return next, at
		}
		at = next
	}
	return -1, 0
}
