// Package davyflixapps finds the newest DavyFlix Android APKs (DavyFlix fork).
//
// The phone and TV apps are released on GitHub (DragoWing/DavyFlix-Android,
// see build-davyflix-apk.yml there). The server reads the latest published
// release through the GitHub Releases API, caches it, and serves:
//
//   - short download routes on the root listener (/app, /tv, /download/phone,
//     /download/tv) that redirect straight to the newest APK, so the address
//     works in a browser and in the Downloader app on Android TV;
//   - GET /api/v2/davyflix/apps for the web download cards (version, size).
//
// No server address is stored here: the web client shows the short routes on
// the host it was opened on.
package davyflixapps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Repo is the GitHub repository the Android apps are released from.
const Repo = "DragoWing/DavyFlix-Android"

// Kind is one of the two apps.
type Kind string

const (
	KindPhone Kind = "phone"
	KindTV    Kind = "tv"
)

// fallbackURL always points at the newest release: the workflow attaches
// DavyFlix-phone.apk and DavyFlix-tv.apk with fixed names to every release.
// Used while the API cannot be reached (rate limit, outage).
func (r *Resolver) fallbackURL(kind Kind) string {
	name := "DavyFlix-" + string(kind) + ".apk"
	if r.Beta {
		return "https://github.com/" + Repo + "/releases/download/" + betaTag + "/" + name
	}
	return "https://github.com/" + Repo + "/releases/latest/download/" + name
}

// betaTag is the rolling prerelease with the test app "DavyFlix Beta".
const betaTag = "beta"

// Asset is one downloadable APK.
type Asset struct {
	Name string `json:"name"`
	Size int64  `json:"size"`
	URL  string `json:"url"`
}

// Release is the newest published release.
type Release struct {
	Version     string    `json:"version"`
	Tag         string    `json:"tag"`
	PublishedAt time.Time `json:"published_at"`
	PageURL     string    `json:"page_url"`
	Phone       *Asset    `json:"phone,omitempty"`
	TV          *Asset    `json:"tv,omitempty"`
}

// Asset returns the APK for kind, or nil.
func (r *Release) Asset(kind Kind) *Asset {
	if r == nil {
		return nil
	}
	if kind == KindTV {
		return r.TV
	}
	return r.Phone
}

const (
	cacheFor      = 10 * time.Minute
	retryAfterErr = time.Minute
)

// Resolver reads and caches the latest release.
type Resolver struct {
	Client  *http.Client
	APIBase string
	// Beta offers the test app "DavyFlix Beta" instead of the normal app. The
	// test server sets it at startup.
	Beta bool

	mu        sync.Mutex
	release   *Release
	fetchedAt time.Time
	failedAt  time.Time
}

// Default is the resolver the routes and the API share, so they share one cache.
var Default = &Resolver{}

// Latest returns the newest release. A failed lookup keeps serving the last
// good answer; without one it returns the error.
func (r *Resolver) Latest(ctx context.Context) (*Release, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	now := time.Now()
	if r.release != nil && now.Sub(r.fetchedAt) < cacheFor {
		return r.release, nil
	}
	if !r.failedAt.IsZero() && now.Sub(r.failedAt) < retryAfterErr {
		if r.release != nil {
			return r.release, nil
		}
		return nil, errors.New("davyflix apps: GitHub releases recently unavailable")
	}
	release, err := r.fetch(ctx)
	if err != nil {
		r.failedAt = now
		slog.WarnContext(ctx, "davyflix apps: read latest release", "repo", Repo, "error", err)
		if r.release != nil {
			return r.release, nil
		}
		return nil, err
	}
	r.release, r.fetchedAt, r.failedAt = release, now, time.Time{}
	return release, nil
}

type githubRelease struct {
	TagName     string    `json:"tag_name"`
	Name        string    `json:"name"`
	HTMLURL     string    `json:"html_url"`
	PublishedAt time.Time `json:"published_at"`
	Draft       bool      `json:"draft"`
	Prerelease  bool      `json:"prerelease"`
	Assets      []struct {
		Name               string `json:"name"`
		Size               int64  `json:"size"`
		BrowserDownloadURL string `json:"browser_download_url"`
	} `json:"assets"`
}

func (r *Resolver) fetch(ctx context.Context) (*Release, error) {
	base := r.APIBase
	if base == "" {
		base = "https://api.github.com"
	}
	client := r.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	path := "/releases/latest"
	if r.Beta {
		path = "/releases/tags/" + betaTag
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/repos/"+Repo+path, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "DavyFlix-Server")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		return nil, fmt.Errorf("GitHub answered %s", resp.Status)
	}
	var gh githubRelease
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&gh); err != nil {
		return nil, err
	}
	return parseRelease(gh), nil
}

func parseRelease(gh githubRelease) *Release {
	out := &Release{
		Tag:         gh.TagName,
		Version:     strings.TrimPrefix(gh.TagName, "v"),
		PublishedAt: gh.PublishedAt,
		PageURL:     gh.HTMLURL,
	}
	if gh.TagName == betaTag {
		// The beta tag never changes; the title names the build ("DavyFlix Beta 1.0.205-beta").
		out.Version = strings.TrimPrefix(gh.Name, "DavyFlix Beta ")
	}
	for _, kind := range []Kind{KindPhone, KindTV} {
		best, bestRank := (*Asset)(nil), 0
		for _, a := range gh.Assets {
			rank := assetRank(kind, a.Name)
			if rank > bestRank && strings.HasPrefix(a.BrowserDownloadURL, "https://") {
				best, bestRank = &Asset{Name: a.Name, Size: a.Size, URL: a.BrowserDownloadURL}, rank
			}
		}
		if kind == KindTV {
			out.TV = best
		} else {
			out.Phone = best
		}
	}
	return out
}

// assetRank prefers the versioned name (DavyFlix-tv-1.0.125.apk, so the saved
// file says which version it is), then the fixed name (DavyFlix-tv.apk).
func assetRank(kind Kind, name string) int {
	lower := strings.ToLower(name)
	if !strings.HasSuffix(lower, ".apk") {
		return 0
	}
	prefix := "davyflix-" + string(kind)
	switch {
	case strings.HasPrefix(lower, prefix+"-"):
		return 3
	case lower == prefix+".apk":
		return 2
	}
	return 0
}

// DownloadURL is where the short route for kind sends the visitor.
func (r *Resolver) DownloadURL(ctx context.Context, kind Kind) string {
	release, err := r.Latest(ctx)
	if err == nil {
		if asset := release.Asset(kind); asset != nil {
			return asset.URL
		}
	}
	return r.fallbackURL(kind)
}

// RedirectHandler sends the visitor to the newest APK of kind. A plain 302
// works in browsers and in the Downloader app on Android TV.
func (r *Resolver) RedirectHandler(kind Kind) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet && req.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Cache-Control", "no-store")
		http.Redirect(w, req, r.DownloadURL(req.Context(), kind), http.StatusFound)
	})
}
