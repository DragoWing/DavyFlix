package branding

import "context"

// DavyFlix fork: the optional extras an administrator sets for the Android TV
// download card (Admin → General → DavyFlix apps). Keys and validation live in
// internal/config/davyflix_apps_settings.go.
const (
	keyDavyFlixDownloaderCode = "branding.davyflix_downloader_code"
	keyDavyFlixTVShortURL     = "branding.davyflix_tv_short_url"
)

// DavyFlixAppDownloadExtras returns the Downloader code and the short link for
// the TV app, each empty when unset. A read error counts as unset.
func (s *Service) DavyFlixAppDownloadExtras(ctx context.Context) (downloaderCode, tvShortURL string) {
	if s == nil || s.settings == nil {
		return "", ""
	}
	if v, err := s.settings.Get(ctx, keyDavyFlixDownloaderCode); err == nil {
		downloaderCode = v
	}
	if v, err := s.settings.Get(ctx, keyDavyFlixTVShortURL); err == nil {
		tvShortURL = v
	}
	return downloaderCode, tvShortURL
}
