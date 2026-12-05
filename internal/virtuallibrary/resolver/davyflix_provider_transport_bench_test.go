package resolver

import (
	"crypto/tls"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// BenchmarkDavyFlixProviderTransport measures new TLS connections per listing
// for the default transport and the provider pool under four concurrent
// listings against one addon (a detail page, the watch read, the start path
// and the monitor). Run with:
//
//	go test ./internal/virtuallibrary/resolver -run '^$' -bench DavyFlixProviderTransport
func BenchmarkDavyFlixProviderTransport(b *testing.B) {
	for _, tc := range []struct {
		name      string
		transport func() *http.Transport
	}{
		{"default", func() *http.Transport { return http.DefaultTransport.(*http.Transport).Clone() }},
		{"provider_pool", newProviderTransport},
	} {
		b.Run(tc.name, func(b *testing.B) {
			var conns atomic.Int64
			server := httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				time.Sleep(2 * time.Millisecond) //nolint:forbidigo // simulated addon latency so the listings overlap
				_, _ = io.WriteString(w, `{"streams":[]}`)
			}))
			server.Config.ConnState = func(_ net.Conn, state http.ConnState) {
				if state == http.StateNew {
					conns.Add(1)
				}
			}
			server.StartTLS()
			defer server.Close()
			transport := tc.transport()
			transport.TLSClientConfig = &tls.Config{InsecureSkipVerify: true}
			transport.ForceAttemptHTTP2 = false // httptest TLS server speaks HTTP/1.1 here
			client := &http.Client{Transport: transport}
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				var wg sync.WaitGroup
				for j := 0; j < 4; j++ {
					wg.Add(1)
					go func() {
						defer wg.Done()
						resp, err := client.Get(server.URL)
						if err != nil {
							b.Error(err)
							return
						}
						_, _ = io.Copy(io.Discard, resp.Body)
						_ = resp.Body.Close()
					}()
				}
				wg.Wait()
			}
			b.ReportMetric(float64(conns.Load())/float64(b.N*4), "handshakes/listing")
		})
	}
}
