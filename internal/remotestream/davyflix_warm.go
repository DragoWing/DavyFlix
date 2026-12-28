package remotestream

// DavyFlix: the parts of a film a player asks for first, held in memory.
//
// A start reads the head of the file (tracks and first pictures), its index
// (Matroska Cues or an MP4 moov box, usually at the end) and, for a resumed
// title, the place to resume from. Each of those used to be a new round trip to
// the debrid service's CDN after the viewer pressed Play. The preparation of a
// title (internal/api/handlers/davyflix_prepare.go) reads them beforehand, and
// the relay then answers those ranges at once and fetches only what follows
// them, on a request it opens in the same moment.

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"log/slog"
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
	davyflixWarmReuse = 10 * time.Minute
	// davyflixWarmPiece matches the first read of the Android player
	// (ParallelRange.CHUNK), which then needs no upstream request at all.
	davyflixWarmPiece = 4 << 20
	// davyflixWarmIndexMax bounds the index. The Cues of a long remux with many
	// subtitle tracks are a few megabytes.
	davyflixWarmIndexMax = 6 << 20
	// davyflixWarmTail is the part of the end the Android player always reads
	// (FilmParts.TAIL_BYTES).
	davyflixWarmTail = 128 << 10
	// davyflixWarmMinServe: fewer warm bytes than this are not worth splitting
	// a request for.
	davyflixWarmMinServe = 64 << 10
	davyflixWarmTotalMax = 96 << 20

	davyflixETagPrefix = `"dfx-`
	rangeUnitPrefix    = "bytes="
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

// davyflixWarmCache holds the warm parts per relay content key. Files and their
// segments are replaced, never changed, so a reader needs no lock. The zero
// value is ready to use.
type davyflixWarmCache struct {
	mu    sync.Mutex
	files map[string]*davyflixWarmFile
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
			if existing != key && (oldest == "" || f.at.Before(c.files[oldest].at)) {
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

// davyflixEnsureETag gives a media response without a strong ETag one made of
// the file's size. The Android player reads a film in parallel pieces only when
// it can tell that they belong to the same file; without an ETag it threw its
// first response away and asked again.
func davyflixEnsureETag(ctx context.Context, response *http.Response) {
	if davyflixIsRelayReference(ctx) || isHLSPlaylistResponse(response) ||
		(response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent) ||
		strings.HasPrefix(response.Header.Get(headerETag), `"`) {
		return
	}
	if total := davyflixResponseTotalSize(response); total > 0 {
		response.Header.Set(headerETag, davyflixETagPrefix+strconv.FormatInt(total, 16)+`"`)
	}
}

// davyflixOwnETag reports a condition on an ETag the provider never issued.
func davyflixOwnETag(value string) bool { return strings.HasPrefix(value, davyflixETagPrefix) }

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
	file := r.warm.get(contentKey, time.Now())
	if file == nil {
		return false, nil
	}
	if condition := request.Header.Get("If-Range"); condition != "" && condition != file.header.Get(headerETag) {
		return false, nil
	}
	start, end, open, ok := davyflixParseRange(request.Header.Get("Range"), file.total)
	if !ok {
		return false, nil
	}
	length := end - start + 1
	data := file.from(start)
	if int64(len(data)) >= length {
		data = data[:length]
	} else if len(data) < davyflixWarmMinServe {
		return false, nil
	}
	for key, values := range file.header {
		w.Header()[key] = slices.Clone(values)
	}
	w.Header().Set(headerAcceptRanges, "bytes")
	w.Header().Set(headerContentRange, fmt.Sprintf("bytes %d-%d/%d", start, end, file.total))
	w.Header().Set(headerContentLength, strconv.FormatInt(length, 10))
	w.WriteHeader(http.StatusPartialContent)
	slog.InfoContext(ctx, "davyflix: relay served a prepared part", "component", "remotestream",
		"content_key", contentKey, "range", request.Header.Get("Range"), "bytes", len(data), "complete", int64(len(data)) == length)
	next := start + int64(len(data))
	if next > end {
		_, err := w.Write(data)
		return true, err
	}

	restCtx, cancel := context.WithCancel(davyflixUpstreamOnly(ctx))
	defer cancel()
	rest := request.Clone(restCtx)
	rest.Header.Del("If-Range")
	restEnd := ""
	if !open {
		restEnd = strconv.FormatInt(end, 10)
	}
	rest.Header.Set("Range", rangeUnitPrefix+strconv.FormatInt(next, 10)+"-"+restEnd)
	written := make(chan struct{})
	var writeErr error
	go func() {
		defer close(written)
		if _, writeErr = w.Write(data); writeErr != nil {
			cancel()
			return
		}
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
	}()
	follow := &davyflixWarmFollower{ResponseWriter: w, after: written, header: make(http.Header),
		wantRange: fmt.Sprintf("bytes %d-%d/%d", next, end, file.total)}
	err = r.proxyWithClient(follow, rest, source, relayToken, client, extraHeaders)
	<-written
	if writeErr != nil {
		return true, writeErr
	}
	if err != nil && ctx.Err() == nil && !follow.started {
		// The provider no longer has the rest. The next request takes the normal
		// route, where the start can still turn to another stream.
		r.warm.drop(contentKey)
	}
	return true, err
}

// davyflixWarmFollower appends an upstream response to the warm bytes written
// before it.
type davyflixWarmFollower struct {
	http.ResponseWriter
	after     <-chan struct{}
	header    http.Header
	wantRange string
	matches   bool
	started   bool
}

func (w *davyflixWarmFollower) Header() http.Header { return w.header }

func (w *davyflixWarmFollower) WriteHeader(status int) {
	w.matches = status == http.StatusPartialContent && w.header.Get(headerContentRange) == w.wantRange
}

func (w *davyflixWarmFollower) Write(body []byte) (int, error) {
	if !w.matches {
		return 0, errDavyFlixWarmChanged
	}
	<-w.after
	w.started = true
	return w.ResponseWriter.Write(body)
}

func (w *davyflixWarmFollower) Flush() {
	<-w.after
	if flusher, ok := w.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}

// DavyFlixWarm reads the parts of a registered source a start needs: its head,
// its index and, for a Matroska file, the places in starts (seconds). It also
// makes the provider produce its download link. An error means the provider
// does not serve this source; a file whose parts can't be kept is not an error.
func (r *Relay) DavyFlixWarm(ctx context.Context, relayURL string, starts []float64) error {
	token, ok := relayTokenFromURL(relayURL)
	target, err := url.Parse(relayURL)
	if r == nil || !ok || err != nil {
		return errors.New("not a relay source")
	}
	r.mu.Lock()
	contentKey := ""
	if entry := r.entries[token]; entry != nil {
		contentKey = entry.contentKey
	}
	r.mu.Unlock()
	ctx = davyflixUpstreamOnly(ctx)

	known, err := r.davyflixWarmHead(ctx, target, contentKey)
	if err != nil || known == nil {
		return err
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
		next := *known
		next.segments = append(slices.Clone(known.segments), davyflixWarmSegment{start: start, data: data})
		known = &next
		r.warm.put(contentKey, known, time.Now())
		return true
	}
	layout := davyflixReadLayout(known.segments[0].data, known.total)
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

// davyflixWarmHead returns the kept head of a source after checking that the
// provider still serves it, or reads it. It returns nil for a provider that
// ignores ranges: there is nothing to keep then.
func (r *Relay) davyflixWarmHead(ctx context.Context, target *url.URL, contentKey string) (*davyflixWarmFile, error) {
	if known := r.warm.get(contentKey, time.Now()); known != nil && time.Since(known.at) < davyflixWarmReuse {
		_, _, err := r.davyflixReadPart(ctx, target, 0, 1)
		if err != nil {
			r.warm.drop(contentKey)
		}
		return known, err
	}
	head, header, err := r.davyflixReadPart(ctx, target, 0, davyflixWarmPiece)
	if err != nil {
		return nil, err
	}
	total := davyflixResponseTotalSize(&http.Response{StatusCode: http.StatusPartialContent, Header: header})
	if contentKey == "" || total <= 0 {
		return nil, nil
	}
	file := &davyflixWarmFile{
		total: total, header: make(http.Header), at: time.Now(),
		segments: []davyflixWarmSegment{{data: head}},
	}
	for _, name := range []string{headerContentType, headerETag, headerLastModified} {
		if value := header.Get(name); value != "" {
			file.header.Set(name, value)
		}
	}
	r.warm.put(contentKey, file, time.Now())
	return file, nil
}

// davyflixReadPart reads length bytes at start from the provider through the
// relay's own checks. A provider that ignores the range returns no header.
func (r *Relay) davyflixReadPart(ctx context.Context, target *url.URL, start, length int64) (data []byte, header http.Header, err error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, target.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	request.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", start, start+length-1))
	part := &davyflixPartWriter{header: make(http.Header), limit: int(length)}
	func() {
		defer func() {
			// The relay aborts a response it already started; what arrived
			// says enough.
			if recovered := recover(); recovered != nil && recovered != http.ErrAbortHandler { //nolint:errorlint,err113 // a panic value, compared as net/http does.
				panic(recovered)
			}
		}()
		r.handle(part, request)
	}()
	if (part.status != http.StatusOK && part.status != http.StatusPartialContent) || part.body.Len() == 0 {
		return nil, nil, fmt.Errorf("provider answered HTTP %d with %d bytes", part.status, part.body.Len())
	}
	if part.status == http.StatusOK {
		return nil, http.Header{}, nil
	}
	if !strings.HasPrefix(part.header.Get(headerContentRange), fmt.Sprintf("bytes %d-", start)) {
		return nil, nil, errDavyFlixWarmChanged
	}
	return part.body.Bytes(), part.header, nil
}

// davyflixPartWriter collects at most limit bytes of a response.
type davyflixPartWriter struct {
	header http.Header
	status int
	body   bytes.Buffer
	limit  int
}

func (w *davyflixPartWriter) Header() http.Header { return w.header }

func (w *davyflixPartWriter) WriteHeader(status int) {
	if w.status == 0 {
		w.status = status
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
	// Matroska only.
	cues       int64
	segment    int64
	nsPerTick  uint64
	videoTrack uint64
}

func davyflixReadLayout(head []byte, total int64) davyflixLayout {
	layout := davyflixLayout{index: -1, cues: -1, nsPerTick: 1_000_000}
	if len(head) >= 8 && string(head[4:8]) == "ftyp" {
		layout.index = davyflixMP4Index(head, total)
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
// after the media, or -1.
func davyflixMP4Index(head []byte, total int64) int64 {
	for at := int64(0); at >= 0 && at+16 <= int64(len(head)); {
		size := int64(binary.BigEndian.Uint32(head[at:]))
		if size == 1 {
			size = int64(binary.BigEndian.Uint64(head[at+8:])) //nolint:gosec // G115: a wrapped size is negative and refused below.
		}
		switch kind := string(head[at+4 : at+8]); {
		case kind == "moov" || size < 8:
			return -1
		case kind == "mdat":
			if next := at + size; next > 0 && next < total {
				return next
			}
			return -1
		}
		at += size
	}
	return -1
}
