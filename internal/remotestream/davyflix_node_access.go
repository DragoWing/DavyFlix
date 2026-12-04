package remotestream

import (
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

// DavyFlix: light transcode nodes cannot reach a relay's loopback listener,
// so the API server serves its relays' /source/ paths to them on its own
// listener (internal/api, nodesource.PathVirtualRelay). Every relay that
// virtual playback registers sources in is exposed here.

var (
	nodeRelaysMu sync.RWMutex
	nodeRelays   []*Relay
)

// ExposeToNodes makes r's sources readable by light transcode nodes through
// the API server's relay route.
func ExposeToNodes(r *Relay) {
	if r == nil {
		return
	}
	nodeRelaysMu.Lock()
	defer nodeRelaysMu.Unlock()
	for _, existing := range nodeRelays {
		if existing == r {
			return
		}
	}
	nodeRelays = append(nodeRelays, r)
}

// ServeToNode serves request for the relay path sourcePath
// (/source/<token>/<name>) from the exposed relay that holds the token, and
// answers 404 when none does. The caller has authenticated the node.
func ServeToNode(w http.ResponseWriter, request *http.Request, sourcePath string) {
	rest, ok := strings.CutPrefix(sourcePath, "/source/")
	token, _, found := strings.Cut(rest, "/")
	if !ok || !found || token == "" {
		http.NotFound(w, request)
		return
	}
	nodeRelaysMu.RLock()
	relays := append([]*Relay(nil), nodeRelays...)
	nodeRelaysMu.RUnlock()
	for _, relay := range relays {
		if !relay.holds(token) {
			continue
		}
		decoded, err := url.PathUnescape(sourcePath)
		if err != nil {
			http.Error(w, "invalid relay path", http.StatusBadRequest)
			return
		}
		forwarded := request.Clone(request.Context())
		forwarded.URL.Path = decoded
		forwarded.URL.RawPath = sourcePath
		forwarded.URL.RawQuery = ""
		relay.handle(w, forwarded)
		return
	}
	http.NotFound(w, request)
}

// holds reports whether token names a live registration of r.
func (r *Relay) holds(token string) bool {
	if r == nil {
		return false
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	entry, ok := r.entries[token]
	return ok && time.Now().Before(entry.expiry())
}
