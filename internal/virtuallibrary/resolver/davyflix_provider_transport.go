package resolver

import (
	"crypto/tls"
	"net"
	"net/http"
	"time"
)

// DavyFlix: provider listings (AIOStreams and other Stremio addons) and the
// TMDB/TVMaze lookups around them used http.DefaultTransport, which keeps only
// two idle connections per host and drops them after 90 s. Discovery on the
// detail page, the watch read, the start path and the monitor list the same
// addon concurrently, so most listings paid a fresh TCP and TLS handshake
// (one to three extra round trips) before the addon even started its scrapers.
//
// providerTransport is one process-wide pool for every resolver: a settings
// change rebuilds the resolver but keeps the warm connections, and an idle
// window of five minutes covers the gap between opening a page and pressing
// play. Proxy settings from the environment still apply.
var providerTransport = newProviderTransport()

const (
	providerMaxIdleConnsPerHost = 16
	providerIdleConnTimeout     = 5 * time.Minute
)

func newProviderTransport() *http.Transport {
	base, ok := http.DefaultTransport.(*http.Transport)
	if !ok {
		base = &http.Transport{Proxy: http.ProxyFromEnvironment}
	}
	transport := base.Clone()
	transport.DialContext = (&net.Dialer{Timeout: 10 * time.Second, KeepAlive: 30 * time.Second}).DialContext
	transport.ForceAttemptHTTP2 = true
	transport.MaxIdleConns = 64
	transport.MaxIdleConnsPerHost = providerMaxIdleConnsPerHost
	transport.IdleConnTimeout = providerIdleConnTimeout
	transport.TLSHandshakeTimeout = 10 * time.Second
	transport.TLSClientConfig = &tls.Config{MinVersion: tls.VersionTLS12} //nolint:gosec // secure minimum; ServerName is populated by net/http.
	return transport
}
