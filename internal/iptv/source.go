// Package iptv is DavyFlix's Live TV: each profile brings its own IPTV
// provider (an Xtream Codes login, or an M3U playlist with an XMLTV guide),
// and the server turns it into a channel lineup, a programme guide, and a
// stream proxy that serves the provider's HLS and MPEG-TS streams from the
// server's own origin.
//
// Isolation is per profile: every read is keyed by (user_id, profile_id), the
// lineup and guide caches carry the same key, and a stream token names the
// profile it was minted for. Profiles on one account never see each other's
// channels, credentials, or upstream connections.
//
// This package is fork-only (see CLAUDE.md, "Live TV / IPTV").
package iptv

import (
	"errors"
	"net/url"
	"strings"
	"time"
)

// Kind is the type of provider a source connects to.
type Kind string

const (
	// KindXtream is an Xtream Codes compatible panel (player_api.php).
	KindXtream Kind = "xtream"
	// KindM3U is a plain M3U/M3U8 playlist, optionally with an XMLTV guide.
	KindM3U Kind = "m3u"
)

// Owner names the profile a source, lineup, or stream belongs to.
type Owner struct {
	UserID    int
	ProfileID string
}

func (o Owner) valid() bool { return o.UserID > 0 && o.ProfileID != "" }

// Source is a profile's provider configuration with credentials decrypted.
// It never leaves the server: API responses use SourceView.
type Source struct {
	Kind      Kind
	ServerURL string
	Username  string
	Password  string
	M3UURL    string
	XMLTVURL  string
	UpdatedAt time.Time
}

// SourceView is the safe description of a source: no password, and the M3U
// and XMLTV URLs (which commonly embed credentials) reduced to their host.
type SourceView struct {
	Configured  bool
	Kind        Kind
	ServerURL   string
	Username    string
	HasPassword bool
	M3UHost     string
	XMLTVHost   string
	HasM3UURL   bool
	HasXMLTVURL bool
	UpdatedAt   time.Time
}

// View describes the source without its secrets.
func (s *Source) View() SourceView {
	if s == nil {
		return SourceView{}
	}
	return SourceView{
		Configured:  true,
		Kind:        s.Kind,
		ServerURL:   s.ServerURL,
		Username:    s.Username,
		HasPassword: s.Password != "",
		M3UHost:     hostOf(s.M3UURL),
		XMLTVHost:   hostOf(s.XMLTVURL),
		HasM3UURL:   s.M3UURL != "",
		HasXMLTVURL: s.XMLTVURL != "",
		UpdatedAt:   s.UpdatedAt,
	}
}

// SourceInput is a requested change to a profile's source. A nil Password,
// M3UURL, or XMLTVURL keeps the stored value, so a client can edit the server
// URL without re-entering the password; an empty string clears it.
type SourceInput struct {
	Kind      Kind
	ServerURL string
	Username  string
	Password  *string
	M3UURL    *string
	XMLTVURL  *string
}

// ErrInvalidSource reports a source that cannot be saved or tested as given.
var ErrInvalidSource = errors.New("iptv: invalid source")

// ErrNotConfigured reports a profile without a source.
var ErrNotConfigured = errors.New("iptv: no source configured")

// ErrChannelNotFound reports a channel id that is not in the profile's lineup.
var ErrChannelNotFound = errors.New("iptv: channel not found")

// ErrTooManyFavorites reports a profile that already has MaxFavorites.
var ErrTooManyFavorites = errors.New("iptv: too many favorite channels")

// ErrUpstream reports a provider that could not be reached or answered badly.
var ErrUpstream = errors.New("iptv: provider unavailable")

type invalidError struct{ reason string }

func (e invalidError) Error() string { return "iptv: " + e.reason }
func (e invalidError) Unwrap() error { return ErrInvalidSource }

func invalid(reason string) error { return invalidError{reason: reason} }

// merge applies in over the stored source (nil when none) and validates the
// result.
func merge(stored *Source, in SourceInput) (Source, error) {
	out := Source{Kind: in.Kind}
	if stored != nil {
		out.Password, out.M3UURL, out.XMLTVURL = stored.Password, stored.M3UURL, stored.XMLTVURL
		if stored.Kind != in.Kind {
			// Switching kind does not carry the other kind's secrets over.
			out.Password, out.M3UURL = "", ""
		}
	}
	if in.Password != nil {
		out.Password = *in.Password
	}
	if in.M3UURL != nil {
		out.M3UURL = strings.TrimSpace(*in.M3UURL)
	}
	if in.XMLTVURL != nil {
		out.XMLTVURL = strings.TrimSpace(*in.XMLTVURL)
	}
	switch in.Kind {
	case KindXtream:
		server, err := normalizeServerURL(in.ServerURL)
		if err != nil {
			return Source{}, err
		}
		out.ServerURL = server
		out.Username = strings.TrimSpace(in.Username)
		if out.Username == "" {
			return Source{}, invalid("username is required")
		}
		if out.Password == "" {
			return Source{}, invalid("password is required")
		}
		out.M3UURL = ""
	case KindM3U:
		if err := checkHTTPURL(out.M3UURL, "m3u_url"); err != nil {
			return Source{}, err
		}
		out.ServerURL, out.Username, out.Password = "", "", ""
	default:
		return Source{}, invalid("kind must be xtream or m3u")
	}
	if out.XMLTVURL != "" {
		if err := checkHTTPURL(out.XMLTVURL, "xmltv_url"); err != nil {
			return Source{}, err
		}
	}
	return out, nil
}

// normalizeServerURL accepts "host:port", "http://host:port/" or a URL
// pasted with player_api.php or get.php, and returns scheme://host[:port][/base].
func normalizeServerURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", invalid("server_url is required")
	}
	if !strings.Contains(raw, "://") {
		raw = "http://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", invalid("server_url must be an http or https address")
	}
	path := strings.TrimRight(u.Path, "/")
	for _, suffix := range []string{"/player_api.php", "/get.php", "/xmltv.php"} {
		path = strings.TrimSuffix(path, suffix)
	}
	return u.Scheme + "://" + u.Host + path, nil
}

func checkHTTPURL(raw, field string) error {
	if raw == "" {
		return invalid(field + " is required")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return invalid(field + " must be an http or https address")
	}
	return nil
}

func hostOf(raw string) string {
	if raw == "" {
		return ""
	}
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	return u.Host
}

// guideURL is the panel's XMLTV export unless the profile set its own.
func (s *Source) guideURL() string {
	if s.XMLTVURL != "" {
		return s.XMLTVURL
	}
	if s.Kind == KindXtream {
		return s.ServerURL + "/xmltv.php?" + url.Values{"username": {s.Username}, "password": {s.Password}}.Encode()
	}
	return ""
}

// fingerprint changes whenever anything that shapes the lineup changes, so a
// cache entry built from an older source is never served for a newer one.
func (s *Source) fingerprint() string {
	return s.UpdatedAt.UTC().Format(time.RFC3339Nano)
}
