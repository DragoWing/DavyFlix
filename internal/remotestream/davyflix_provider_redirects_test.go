package remotestream

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// A provider playback URL asks the debrid service for a link on every GET.
// The relay must ask once per source and reuse the link, and it must refuse a
// provider error video instead of serving it as the film.
func TestDavyFlixRelayProviderRedirects(t *testing.T) {
	const source = "http://192.168.1.50:3000/api/v1/debrid/playback/abc/movie.mkv"
	const media = "0123456789"

	tests := []struct {
		name         string
		cdnPath      string
		cdnStatus    int
		contentRange string
		wantStatus   int
		wantProvider int32
	}{
		{name: "download link is reused", cdnPath: "/dl/movie.mkv", cdnStatus: http.StatusPartialContent,
			contentRange: "bytes 0-9/4000000000", wantStatus: http.StatusPartialContent, wantProvider: 1},
		{name: "named error video is refused", cdnPath: "/static/429.mp4", cdnStatus: http.StatusPartialContent,
			contentRange: "bytes 0-9/20125", wantStatus: http.StatusBadGateway, wantProvider: 3},
		{name: "small video is refused", cdnPath: "/v/slow_down.mp4", cdnStatus: http.StatusPartialContent,
			contentRange: "bytes 0-9/18000000", wantStatus: http.StatusBadGateway, wantProvider: 3},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var providerHits atomic.Int32
			relay := NewRelay()
			relay.insecureClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
				if strings.Contains(request.URL.Path, "/debrid/playback/") {
					providerHits.Add(1)
					<-time.After(50 * time.Millisecond) // the debrid service makes a link
					return &http.Response{
						StatusCode: http.StatusTemporaryRedirect,
						Header:     http.Header{"Location": []string{"http://192.168.1.60:8080" + tc.cdnPath}},
						Body:       io.NopCloser(strings.NewReader("")),
						Request:    request,
					}, nil
				}
				return &http.Response{
					StatusCode: tc.cdnStatus,
					Header: http.Header{
						"Content-Type":   []string{"video/mp4"},
						"Content-Range":  []string{tc.contentRange},
						"Content-Length": []string{"10"},
					},
					Body:    io.NopCloser(strings.NewReader(media)),
					Request: request,
				}, nil
			})}
			relayURL, release, err := relay.RegisterInsecure(context.Background(), source)
			if err != nil {
				t.Fatalf("RegisterInsecure: %v", err)
			}
			defer release()
			path := strings.TrimPrefix(relayURL, relay.baseURL)
			// A player sends its first requests at the same time.
			var player sync.WaitGroup
			for i, byteRange := range []string{"bytes=0-9", "bytes=10-19", "bytes=20-29"} {
				player.Go(func() {
					if got := fetchRelay(t, relay, path, http.MethodGet, byteRange); got.status != tc.wantStatus {
						t.Errorf("request %d: status %d, want %d (body %q)", i, got.status, tc.wantStatus, got.body)
					}
				})
			}
			player.Wait()
			if hits := providerHits.Load(); hits != tc.wantProvider {
				t.Fatalf("provider asked %d times, want %d", hits, tc.wantProvider)
			}
		})
	}
}

type davyflixBrokenBody struct{ sent bool }

func (b *davyflixBrokenBody) Read(p []byte) (int, error) {
	if b.sent {
		return 0, errors.New("connection reset by peer")
	}
	b.sent = true
	return copy(p, "01234"), nil
}

func (b *davyflixBrokenBody) Close() error { return nil }

// A remembered download link that stops delivering media is forgotten, so the
// next request (the player's retry, a new start) asks the provider again
// instead of hanging on the dead link for 20 minutes.
func TestDavyFlixRelayForgetsBrokenRedirect(t *testing.T) {
	const source = "http://192.168.1.50:3000/api/v1/debrid/playback/abc/movie.mkv"
	var providerHits, cdnHits atomic.Int32
	relay := NewRelay()
	relay.insecureClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		if strings.Contains(request.URL.Path, "/debrid/playback/") {
			providerHits.Add(1)
			return &http.Response{
				StatusCode: http.StatusTemporaryRedirect,
				Header:     http.Header{"Location": []string{"http://192.168.1.60:8080/dl/movie.mkv"}},
				Body:       io.NopCloser(strings.NewReader("")),
				Request:    request,
			}, nil
		}
		body := io.NopCloser(strings.NewReader("0123456789"))
		if cdnHits.Add(1) == 2 {
			body = &davyflixBrokenBody{}
		}
		return &http.Response{
			StatusCode: http.StatusPartialContent,
			Header: http.Header{
				"Content-Type":   []string{"video/x-matroska"},
				"Content-Range":  []string{"bytes 0-9/4000000000"},
				"Content-Length": []string{"10"},
			},
			Body:    body,
			Request: request,
		}, nil
	})}
	relayURL, release, err := relay.RegisterInsecure(context.Background(), source)
	if err != nil {
		t.Fatalf("RegisterInsecure: %v", err)
	}
	defer release()
	path := strings.TrimPrefix(relayURL, relay.baseURL)
	for _, byteRange := range []string{"bytes=0-9", "bytes=10-19", "bytes=20-29"} {
		func() {
			// A failure after the first byte aborts the handler (the client
			// sees a cut connection), like the real server.
			defer func() {
				if recovered := recover(); recovered != nil {
					if err, ok := recovered.(error); !ok || !errors.Is(err, http.ErrAbortHandler) {
						panic(recovered)
					}
				}
			}()
			fetchRelay(t, relay, path, http.MethodGet, byteRange)
		}()
	}
	if hits := providerHits.Load(); hits != 2 {
		t.Fatalf("provider asked %d times, want 2 (once at start, once after the link broke)", hits)
	}
}

// A player closes its connection at every seek. That says nothing about the
// download link, so the next request must not ask the provider for a new one.
func TestDavyFlixRelayKeepsRedirectWhenPlayerHangsUp(t *testing.T) {
	const source = "http://192.168.1.50:3000/playback/movie.mkv"
	relay := NewRelay()
	relay.insecureClient = &http.Client{Transport: roundTripFunc(func(request *http.Request) (*http.Response, error) {
		return nil, request.Context().Err()
	})}
	relayURL, release, err := relay.RegisterInsecure(context.Background(), source)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	relay.redirects.put(source, "http://192.168.1.60:8080/dl/movie.mkv", time.Now())
	hungUp, hangUp := context.WithCancel(context.Background())
	hangUp()
	request := httptest.NewRequestWithContext(hungUp, http.MethodGet, strings.TrimPrefix(relayURL, relay.baseURL), nil)
	relay.handle(httptest.NewRecorder(), request)
	if _, ok := relay.redirects.get(source, time.Now()); !ok {
		t.Fatal("the link was forgotten")
	}
}
