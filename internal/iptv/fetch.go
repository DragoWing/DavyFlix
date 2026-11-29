package iptv

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/Silo-Server/silo-server/internal/remotestream"
)

// userAgent is sent to providers. Many IPTV panels refuse unknown clients,
// so DavyFlix presents itself the way common IPTV players do.
const userAgent = "VLC/3.0.21 LibVLC/3.0.21"

// fetcher talks to providers through the SSRF-safe remote stream client:
// only public addresses are dialed, redirects included, and DNS answers are
// pinned so a provider host cannot rebind to the server's own network.
type fetcher struct {
	client *http.Client
}

func newFetcher(client *http.Client) *fetcher {
	if client == nil {
		client = remotestream.NewSafeClient()
	}
	return &fetcher{client: client}
}

// open issues a GET and returns the response when it is 2xx. The caller
// closes the body.
func (f *fetcher) open(ctx context.Context, rawURL string, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, fmt.Errorf("%w: bad provider address", ErrUpstream)
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	for k, v := range header {
		req.Header[k] = v
	}
	resp, err := f.client.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		// The error text can carry the URL and with it the credentials.
		return nil, fmt.Errorf("%w: could not reach the provider", ErrUpstream)
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 64<<10))
		_ = resp.Body.Close()
		return nil, &statusError{status: resp.StatusCode}
	}
	return resp, nil
}

// statusError is a provider answer outside 2xx.
type statusError struct{ status int }

func (e *statusError) Error() string {
	switch e.status {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Sprintf("iptv: provider refused access (HTTP %d)", e.status)
	}
	return fmt.Sprintf("iptv: provider answered HTTP %d", e.status)
}

func (e *statusError) Unwrap() error { return ErrUpstream }

// getJSON fetches and decodes a JSON document of at most limit bytes.
func (f *fetcher) getJSON(ctx context.Context, rawURL string, limit int64, dst any) error {
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	resp, err := f.open(ctx, rawURL, nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if err := json.NewDecoder(io.LimitReader(resp.Body, limit)).Decode(dst); err != nil {
		return fmt.Errorf("%w: unexpected answer from the provider", ErrUpstream)
	}
	return nil
}
