package apiv2

import (
	"context"
	"net/http"
	"time"

	"github.com/Silo-Server/silo-server/internal/davyflixapps"
)

// DavyFlix fork: the newest DavyFlix Android apps for the web download cards
// (internal/davyflixapps). Public, so the page also works before signing in.

type davyFlixAppExtrasReader interface {
	DavyFlixAppDownloadExtras(context.Context) (string, string)
}

// DavyFlixAppAsset is one APK of the newest release.
type DavyFlixAppAsset struct {
	Name string `json:"name"`
	Size int64  `json:"size" doc:"Size in bytes."`
	URL  string `json:"url" format:"uri" doc:"Direct GitHub download URL."`
}

// DavyFlixApps describes the newest DavyFlix Android release. The short
// download routes /app, /tv, /download/phone and /download/tv on this server
// redirect to the same APKs.
type DavyFlixApps struct {
	Available      bool              `json:"available" doc:"False while GitHub could not be read; the short routes still work."`
	Version        string            `json:"version,omitempty"`
	PublishedAt    *time.Time        `json:"published_at,omitempty"`
	ReleaseURL     string            `json:"release_url,omitempty" format:"uri"`
	Phone          *DavyFlixAppAsset `json:"phone,omitempty"`
	TV             *DavyFlixAppAsset `json:"tv,omitempty"`
	DownloaderCode string            `json:"downloader_code,omitempty" doc:"Optional Downloader app code for the TV APK, set by the administrator."`
	TVShortURL     string            `json:"tv_short_url,omitempty" format:"uri" doc:"Optional short link to the TV APK, set by the administrator."`
}

type DavyFlixAppsOutput struct{ Body DavyFlixApps }

func registerDavyFlixApps(reg *Registry) {
	Register(reg, Operation{
		Operation: humaOp(http.MethodGet, Prefix+"/davyflix/apps", "getDavyFlixApps", "branding",
			"Read the newest DavyFlix Android apps (DavyFlix)."),
		Class: ClassPublic, ServiceBacked: true,
	}, func(ctx context.Context, _ *struct{}) (*DavyFlixAppsOutput, error) {
		out := DavyFlixApps{}
		if reader, ok := reg.deps.Branding.(davyFlixAppExtrasReader); ok && reader != nil && !davyflixapps.Default.Beta {
			// The administrator's code and short link lead to the normal TV app.
			out.DownloaderCode, out.TVShortURL = reader.DavyFlixAppDownloadExtras(ctx)
		}
		if release, err := davyflixapps.Default.Latest(ctx); err == nil {
			out.Available = true
			out.Version = release.Version
			out.ReleaseURL = release.PageURL
			if !release.PublishedAt.IsZero() {
				published := release.PublishedAt
				out.PublishedAt = &published
			}
			out.Phone = appAsset(release.Phone)
			out.TV = appAsset(release.TV)
		}
		return &DavyFlixAppsOutput{Body: out}, nil
	})
}

func appAsset(a *davyflixapps.Asset) *DavyFlixAppAsset {
	if a == nil {
		return nil
	}
	return &DavyFlixAppAsset{Name: a.Name, Size: a.Size, URL: a.URL}
}
