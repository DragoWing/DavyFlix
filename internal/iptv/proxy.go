package iptv

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"time"
)

// maxPlaylistBytes bounds an HLS playlist read for rewriting.
const maxPlaylistBytes = 4 << 20

// uriAttr matches the URI="..." attribute of HLS tags (EXT-X-KEY, EXT-X-MAP,
// EXT-X-MEDIA, EXT-X-I-FRAME-STREAM-INF, EXT-X-SESSION-KEY, ...).
var uriAttr = regexp.MustCompile(`URI="([^"]*)"`)

// ServePlay answers GET /iptv/play/{token}: it opens the sealed provider URL,
// rewrites HLS playlists so every child playlist, key and segment goes back
// through this route, and streams media bytes as they arrive. The browser
// only ever talks to the server's own HTTPS origin, so http:// providers do
// not cause mixed-content blocking, and the provider's credentials never
// reach the client.
func (s *Service) ServePlay(w http.ResponseWriter, r *http.Request, token string) {
	token, rest, _ := strings.Cut(token, ".")
	claims, err := s.tokens.openPlay(token, s.now())
	if err != nil {
		http.Error(w, "stream link expired", http.StatusNotFound)
		return
	}
	if claims.Kind == kindShift {
		s.serveShift(w, r, claims, token, rest)
		return
	}
	header := http.Header{}
	if rng := r.Header.Get("Range"); rng != "" && claims.Kind != "m3u8" {
		header.Set("Range", rng)
	}
	var (
		resp *http.Response
		body *bufio.Reader
	)
	if s.shift != nil && claims.Entry && claims.Kind != "m3u8" && r.Method == http.MethodGet {
		var handled bool
		if handled, resp, body, err = s.serveShifted(w, r, claims); handled {
			return
		}
	} else {
		resp, err = s.fetch.open(r.Context(), claims.URL, header)
	}
	if err != nil {
		if r.Context().Err() != nil {
			return
		}
		status := http.StatusBadGateway
		var se *statusError
		if errors.As(err, &se) && (se.status == http.StatusNotFound || se.status == http.StatusGone) {
			status = http.StatusNotFound
		}
		http.Error(w, "the IPTV provider did not deliver the stream", status)
		return
	}
	defer func() { _ = resp.Body.Close() }()

	setProxyHeaders(w)
	contentType := resp.Header.Get("Content-Type")
	if body == nil {
		body = bufio.NewReaderSize(resp.Body, 32<<10)
	}
	if isPlaylist(claims.Kind, contentType, body) {
		s.servePlaylist(w, r, claims, resp.Request.URL, body)
		return
	}
	if mediaType, _, _ := mime.ParseMediaType(contentType); mediaType == "" || mediaType == "application/octet-stream" || mediaType == "text/html" || mediaType == "text/plain" {
		contentType = mediaTypeFor(claims.Kind, resp.Request.URL)
	}
	w.Header().Set("Content-Type", contentType)
	for _, h := range []string{"Content-Length", "Content-Range", "Accept-Ranges"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(resp.StatusCode)
	if r.Method == http.MethodHead {
		return
	}
	copyFlushing(w, body)
}

func setProxyHeaders(w http.ResponseWriter) {
	// The token is the credential, so any origin (a cast receiver, an
	// external web player) may read the stream.
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Expose-Headers", "Content-Length, Content-Range")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
}

func isPlaylist(kind, contentType string, body *bufio.Reader) bool {
	ct := strings.ToLower(contentType)
	if strings.Contains(ct, "mpegurl") {
		return true
	}
	if strings.HasPrefix(ct, "video/") || strings.HasPrefix(ct, "audio/") {
		return false
	}
	head, _ := body.Peek(7)
	if bytes.HasPrefix(bytes.TrimPrefix(head, []byte("\xef\xbb\xbf")), []byte("#EXTM3U")) {
		return true
	}
	return kind == "m3u8" && len(head) == 0
}

func (s *Service) servePlaylist(w http.ResponseWriter, r *http.Request, claims playClaims, base *url.URL, body io.Reader) {
	raw, err := io.ReadAll(io.LimitReader(body, maxPlaylistBytes))
	if err != nil {
		http.Error(w, "the IPTV provider did not deliver the playlist", http.StatusBadGateway)
		return
	}
	// Some panels serve a live channel as a short fixed playlist (a handful
	// of segments plus #EXT-X-ENDLIST) and expect the player to fetch it
	// again. Players read that as a finished video of about a minute, so
	// the end markers are dropped and the player keeps reloading. Such a
	// playlist is never pinned: its address is the one to reload.
	finite := isFinitePlaylist(raw)
	var out []byte
	if claims.Entry && !finite && base.String() != claims.URL && !isMasterPlaylist(raw) {
		out, err = s.pinRedirect(base, claims)
	} else {
		out, err = s.rewritePlaylist(raw, base, claims)
	}
	if err != nil {
		http.Error(w, "could not prepare the stream", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Cache-Control", "no-store")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(out)
}

// isMasterPlaylist reports whether an HLS playlist lists variants rather
// than segments.
func isMasterPlaylist(raw []byte) bool {
	return bytes.Contains(raw, []byte("#EXT-X-STREAM-INF"))
}

// isFinitePlaylist reports whether a media playlist declares itself
// complete, which a live channel never is.
func isFinitePlaylist(raw []byte) bool {
	upper := bytes.ToUpper(raw)
	return bytes.Contains(upper, []byte("#EXT-X-ENDLIST")) || bytes.Contains(upper, []byte("#EXT-X-PLAYLIST-TYPE:VOD"))
}

// pinRedirect answers a tune-in whose media playlist the provider served
// from a redirect. Xtream panels redirect /live/<user>/<pass>/<id>.m3u8 to a
// per-session address; a player reloading the original address every few
// seconds opens a new provider session each time, which the panel counts
// against the connection limit and ends the earlier one after a while. A
// one-variant master playlist pointing at the redirected address makes every
// reload hit that session instead.
func (s *Service) pinRedirect(target *url.URL, parent playClaims) ([]byte, error) {
	tok, err := s.tokens.mintPlay(playClaims{
		UserID: parent.UserID, ProfileID: parent.ProfileID,
		URL: target.String(), Kind: "m3u8", Expires: parent.Expires,
	})
	if err != nil {
		return nil, err
	}
	return []byte("#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=4000000\n" + tok + ".m3u8\n"), nil
}

// rewritePlaylist points every URI of an HLS playlist at the play route.
// Children are written relative ("<token>.ts"), so they resolve against the
// playlist's own /iptv/play/ URL whatever host or path prefix the client used.
func (s *Service) rewritePlaylist(raw []byte, base *url.URL, parent playClaims) ([]byte, error) {
	var (
		out         bytes.Buffer
		nextIsChild bool
		firstErr    error
	)
	mint := func(ref string, playlist bool) string {
		target, err := base.Parse(strings.TrimSpace(ref))
		if err != nil || (target.Scheme != "http" && target.Scheme != "https") {
			return ref
		}
		kind := extOf(target.String())
		if playlist {
			kind = "m3u8"
		}
		tok, err := s.tokens.mintPlay(playClaims{
			UserID: parent.UserID, ProfileID: parent.ProfileID,
			URL: target.String(), Kind: kind, Expires: parent.Expires,
		})
		if err != nil {
			if firstErr == nil {
				firstErr = err
			}
			return ref
		}
		return tok + "." + suffixFor(kind, target)
	}
	scanner := bufio.NewScanner(bytes.NewReader(raw))
	scanner.Buffer(make([]byte, 0, 64<<10), maxM3ULine)
	for scanner.Scan() {
		line := strings.TrimRight(scanner.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "":
		case strings.HasPrefix(trimmed, "#"):
			upper := strings.ToUpper(trimmed)
			// Every play-route stream is a live channel: drop the markers
			// that would make a player treat it as a finished video.
			if upper == "#EXT-X-ENDLIST" || strings.HasPrefix(upper, "#EXT-X-PLAYLIST-TYPE:") {
				continue
			}
			if strings.HasPrefix(upper, "#EXT-X-STREAM-INF") {
				nextIsChild = true
			}
			playlistTag := strings.HasPrefix(upper, "#EXT-X-MEDIA:") || strings.HasPrefix(upper, "#EXT-X-I-FRAME-STREAM-INF")
			line = uriAttr.ReplaceAllStringFunc(line, func(m string) string {
				ref := uriAttr.FindStringSubmatch(m)[1]
				if strings.HasPrefix(ref, "data:") || strings.HasPrefix(ref, "skd:") {
					return m
				}
				return `URI="` + mint(ref, playlistTag) + `"`
			})
		default:
			line = mint(trimmed, nextIsChild || extOf(trimmed) == "m3u8")
			nextIsChild = false
		}
		out.WriteString(line)
		out.WriteByte('\n')
	}
	if err := scanner.Err(); err != nil {
		return nil, err
	}
	return out.Bytes(), firstErr
}

// suffixFor is the file extension appended to a token so players that sniff
// the URL (ExoPlayer, MPV, Safari) pick the right demuxer.
func suffixFor(kind string, target *url.URL) string {
	if kind == "m3u8" {
		return "m3u8"
	}
	ext := strings.ToLower(strings.TrimPrefix(path.Ext(target.Path), "."))
	if ext != "" && len(ext) <= 5 && isAlnum(ext) {
		return ext
	}
	return "ts"
}

func isAlnum(s string) bool {
	for _, r := range s {
		if (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
	}
	return true
}

func mediaTypeFor(kind string, u *url.URL) string {
	switch strings.ToLower(strings.TrimPrefix(path.Ext(u.Path), ".")) {
	case "aac":
		return "audio/aac"
	case "mp4", "m4s", "fmp4":
		return "video/mp4"
	case "vtt", "webvtt":
		return "text/vtt"
	case "key":
		return "application/octet-stream"
	}
	if kind == "m3u8" {
		return "application/vnd.apple.mpegurl"
	}
	return "video/mp2t"
}

// copyFlushing relays a live body, flushing each chunk so playback starts at
// once and a stalled provider shows up as a stall, not a buffered burst.
func copyFlushing(w http.ResponseWriter, body io.Reader) {
	flusher, _ := w.(http.Flusher)
	rc := http.NewResponseController(w)
	buf := make([]byte, 64<<10)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			// A live stream runs for hours; give each write its own deadline
			// instead of the server's request-wide one.
			_ = rc.SetWriteDeadline(time.Now().Add(60 * time.Second))
			if _, werr := w.Write(buf[:n]); werr != nil {
				return
			}
			if flusher != nil {
				flusher.Flush()
			}
		}
		if err != nil {
			return
		}
	}
}

// ServeLogo answers GET /iptv/logos/{token} with the channel logo, fetched
// from the provider through the safe client. Logos are small public images,
// cached by browsers for a day.
func (s *Service) ServeLogo(w http.ResponseWriter, r *http.Request, token string) {
	logoURL, err := s.tokens.openLogo(token)
	if err != nil {
		http.Error(w, "logo not found", http.StatusNotFound)
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 20*time.Second)
	defer cancel()
	resp, err := s.fetch.open(ctx, logoURL, nil)
	if err != nil {
		http.Error(w, "logo not available", http.StatusNotFound)
		return
	}
	defer func() { _ = resp.Body.Close() }()
	ct, _, _ := mime.ParseMediaType(resp.Header.Get("Content-Type"))
	data, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20+1))
	if err != nil || len(data) > 2<<20 {
		http.Error(w, "logo not available", http.StatusNotFound)
		return
	}
	// SVG is served under a sandbox CSP, so scripts in it never run.
	if !strings.HasPrefix(ct, "image/") {
		ct = http.DetectContentType(data)
		if !strings.HasPrefix(ct, "image/") {
			http.Error(w, "logo not available", http.StatusNotFound)
			return
		}
	}
	setProxyHeaders(w)
	w.Header().Set("Content-Type", ct)
	w.Header().Set("Content-Security-Policy", "default-src 'none'; sandbox")
	w.Header().Set("Cache-Control", "public, max-age=86400")
	if r.Method == http.MethodHead {
		return
	}
	_, _ = w.Write(data)
}
