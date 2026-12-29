package remotestream

// DavyFlix: provider redirects and provider error videos.
//
// An AIOStreams (or StremThru) playback URL does not hold media: every GET
// asks the debrid service for a download link and answers with a redirect to
// it. The relay used to follow that redirect for every request, and one start
// sends many (ffprobe, the player's range reads and seeks, subtitle extraction,
// subtitle sync, the AI subtitle readers). Each one was a debrid API call, so a
// single click could exceed Real-Debrid's request limit. The provider then
// redirects to a short "Too many requests" video instead of the film, and the
// player shows that video full screen.
//
// The relay now remembers where a source redirected to and sends the following
// requests straight there, and it refuses a provider error video so the start
// tries another stream instead of playing it.

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"path"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	// davyflixRedirectTTL bounds how long a resolved download link is reused.
	// Debrid links stay valid for hours; a failure on a remembered link drops
	// it and asks the provider again.
	davyflixRedirectTTL = 20 * time.Minute
	// davyflixRedirectMax caps the remembered sources.
	davyflixRedirectMax = 512
	// davyflixErrorVideoMaxBytes: a provider error video is at most a few
	// megabytes (a short animated card), while a film or episode is hundreds of
	// megabytes. davyflixErrorVideoMinBytes keeps byte-sized test fixtures and
	// empty bodies out of the rule.
	davyflixErrorVideoMaxBytes = 40 << 20
	davyflixErrorVideoMinBytes = 4 << 10

	davyflixMP4Ext = ".mp4"

	// davyflixOpeningWait bounds how long a request waits for the link another
	// one already asked for, before it asks the provider itself.
	davyflixOpeningWait = 6 * time.Second

	// davyflixCachedTargetFirstByteTimeout bounds the wait for the first media
	// byte from a remembered download link. A healthy debrid link answers in a
	// second or two; one that stopped serving (after many seeks the debrid
	// service can stop answering on that link) must be forgotten well before the
	// player's own 30 s read timeout, so its retry asks the provider again.
	davyflixCachedTargetFirstByteTimeout = 12 * time.Second
	// davyflixCachedTargetSlowWait: a remembered link that kept a client
	// waiting this long for bytes before it hung up counts as stalled.
	davyflixCachedTargetSlowWait = 3 * time.Second
)

// errProviderErrorVideo reports that the provider answered with one of its
// error videos ("too many requests", "download failed", ...) instead of media.
var errProviderErrorVideo = errors.New("remote stream provider served an error video instead of media")

// davyflixProviderErrorVideos are the error video names AIOStreams and StremThru
// redirect to (under /static/ or /_/static/).
var davyflixProviderErrorVideos = map[string]bool{
	"200": true, "401": true, "403": true, "404": true, "429": true, "451": true,
	"500": true, "502": true, "503": true,
	"download_failed": true, "downloading": true, "no_matching_file": true,
	"payment_required": true, "store_limit_exceeded": true,
	"content_proxy_limit_reached": true, "unavailable_for_legal_reasons": true,
}

type davyflixRedirect struct {
	target    string
	expiresAt time.Time
}

// davyflixRedirectCache maps a provider source URL to the download link it
// redirected to; an empty target is a source that did not redirect. The zero value is ready to use.
type davyflixRedirectCache struct {
	mu      sync.Mutex
	entries map[string]davyflixRedirect
	// opening holds the sources whose first request is still on its way.
	opening map[string]chan struct{}
}

// open returns the remembered download link of a source. When there is none,
// the first request asks the provider and the ones that arrive meanwhile wait
// for its link: a start sends several at once, and each used to make the debrid
// service produce a link of its own. opened must be called once the response
// headers are in, or the request failed.
func (c *davyflixRedirectCache) open(ctx context.Context, source string) (target string, ok bool, opened func()) {
	nothing := func() {}
	c.mu.Lock()
	if entry, known := c.entries[source]; known && time.Now().Before(entry.expiresAt) {
		c.mu.Unlock()
		return entry.target, entry.target != "", nothing
	}
	if first, busy := c.opening[source]; busy {
		c.mu.Unlock()
		wait := time.NewTimer(davyflixOpeningWait)
		defer wait.Stop()
		select {
		case <-first:
		case <-wait.C:
		case <-ctx.Done():
		}
		target, ok = c.get(source, time.Now())
		return target, ok, nothing
	}
	if c.opening == nil {
		c.opening = make(map[string]chan struct{})
	}
	done := make(chan struct{})
	c.opening[source] = done
	c.mu.Unlock()
	return "", false, sync.OnceFunc(func() {
		c.mu.Lock()
		delete(c.opening, source)
		c.mu.Unlock()
		close(done)
	})
}

func (c *davyflixRedirectCache) get(source string, now time.Time) (string, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[source]
	if !ok {
		return "", false
	}
	if !now.Before(entry.expiresAt) {
		delete(c.entries, source)
		return "", false
	}
	return entry.target, entry.target != ""
}

// known reports whether a source is remembered, also one that holds the media itself.
func (c *davyflixRedirectCache) known(source string, now time.Time) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	entry, ok := c.entries[source]
	return ok && now.Before(entry.expiresAt)
}

func (c *davyflixRedirectCache) put(source, target string, now time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil {
		c.entries = make(map[string]davyflixRedirect)
	}
	if len(c.entries) >= davyflixRedirectMax {
		for key, entry := range c.entries {
			if !now.Before(entry.expiresAt) {
				delete(c.entries, key)
			}
		}
		for key := range c.entries {
			if len(c.entries) < davyflixRedirectMax {
				break
			}
			delete(c.entries, key)
		}
	}
	c.entries[source] = davyflixRedirect{target: target, expiresAt: now.Add(davyflixRedirectTTL)}
}

func (c *davyflixRedirectCache) drop(source string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.entries, source)
}

// davyflixRememberRedirect stores the final URL of a successful media response
// that arrived through a redirect.
func (r *Relay) davyflixRememberRedirect(source string, response *http.Response) {
	if r == nil || response == nil || response.Request == nil || response.Request.URL == nil {
		return
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		return
	}
	final := response.Request.URL.String()
	if final == "" || isHLSPlaylistResponse(response) {
		return
	}
	if final == source {
		final = "" // it holds the media itself: nothing to wait for
	}
	r.redirects.put(source, final, time.Now())
}

type davyflixRelayReferenceKey struct{}

// davyflixWithRelayReference marks a request for a playlist reference (an HLS
// segment or child playlist). Segments are small by nature, so the error video
// size rule does not apply to them.
func davyflixWithRelayReference(ctx context.Context) context.Context {
	return context.WithValue(ctx, davyflixRelayReferenceKey{}, true)
}

func davyflixIsRelayReference(ctx context.Context) bool {
	v, _ := ctx.Value(davyflixRelayReferenceKey{}).(bool)
	return v
}

// davyflixIsProviderErrorVideo reports whether a successful upstream response
// is a provider error video rather than the requested media: a known error
// video name, or a video far too small to be a film or episode. The relay
// only carries virtual films and episodes, so a small top-level video is
// always a provider's error card, whether it was redirected to or streamed
// straight from the playback URL.
func davyflixIsProviderErrorVideo(ctx context.Context, _ string, response *http.Response) bool {
	if response == nil || response.Request == nil || response.Request.URL == nil {
		return false
	}
	if response.StatusCode != http.StatusOK && response.StatusCode != http.StatusPartialContent {
		return false
	}
	finalPath := response.Request.URL.Path
	base := strings.ToLower(path.Base(finalPath))
	if ext := path.Ext(base); ext == davyflixMP4Ext && strings.Contains(strings.ToLower(finalPath), "/static/") &&
		davyflixProviderErrorVideos[strings.TrimSuffix(base, ext)] {
		return true
	}
	if davyflixIsRelayReference(ctx) || isHLSPlaylistResponse(response) || !davyflixLooksLikeVideo(response, base) {
		return false
	}
	total := davyflixResponseTotalSize(response)
	return total >= davyflixErrorVideoMinBytes && total < davyflixErrorVideoMaxBytes
}

func davyflixLooksLikeVideo(response *http.Response, base string) bool {
	if strings.HasPrefix(strings.ToLower(strings.TrimSpace(response.Header.Get(headerContentType))), "video/") {
		return true
	}
	switch path.Ext(base) {
	case davyflixMP4Ext, ".mkv", ".webm", ".avi", ".m4v", ".mov":
		return true
	}
	return false
}

// davyflixResponseTotalSize returns the full resource size of a 200 or 206
// response, or 0 when the response does not say.
func davyflixResponseTotalSize(response *http.Response) int64 {
	if response.StatusCode == http.StatusPartialContent {
		raw := strings.TrimSpace(response.Header.Get(headerContentRange))
		_, total, found := strings.Cut(raw, "/")
		if !found || total == "*" {
			return 0
		}
		n, err := strconv.ParseInt(strings.TrimSpace(total), 10, 64)
		if err != nil || n < 0 {
			return 0
		}
		return n
	}
	n, err := strconv.ParseInt(strings.TrimSpace(response.Header.Get(headerContentLength)), 10, 64)
	if err != nil || n < 0 {
		return 0
	}
	return n
}

// davyflixErrorVideoName is a log-safe name for the error video URL: host and
// file name only, never the provider's query or path secrets.
func davyflixErrorVideoName(response *http.Response) string {
	if response == nil || response.Request == nil || response.Request.URL == nil {
		return ""
	}
	u := response.Request.URL
	return (&url.URL{Scheme: u.Scheme, Host: u.Host, Path: "/" + path.Base(u.Path)}).String()
}

// davyflixForgetStalledRedirect forgets a remembered download link that
// stopped delivering media: no first byte in time, a stall mid-stream, or a
// read error. Without this the relay kept sending every request (each seek,
// the seek-position probe of a resume, and every new start of the same title)
// to the dead link, and the player kept loading.
//
// A client that hung up says nothing about the link when the relay was not
// waiting on it (a seek closes a flowing stream). A client that hung up after
// waiting longer than davyflixCachedTargetSlowWait for the link's next bytes
// does: the seek-position probe gives up after a few seconds, well before the
// relay's own timeouts, and that was the only request a resume sent.
// waitedSince is when the relay started waiting on the link; zero means the
// link itself failed.
func (r *Relay) davyflixForgetStalledRedirect(ctx context.Context, source string, waitedSince time.Time) {
	if r == nil {
		return
	}
	if ctx.Err() != nil && (waitedSince.IsZero() || time.Since(waitedSince) < davyflixCachedTargetSlowWait) {
		return
	}
	r.redirects.drop(source)
}
