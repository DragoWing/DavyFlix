package handlers

import (
	"strconv"
	"strings"

	"github.com/Silo-Server/silo-server/internal/buildinfo"
)

// DavyFlix: the live session overview names the first-party apps DavyFlix.
// Older Android builds and the web client still send "Silo Android TV",
// "Vio Web" and so on in X-Silo-Client, and Android APKs report the channel
// "sideload". The stored identity stays exactly as the client sent it (route
// events, decision logs and metrics read it); only the admin labels change.

// davyflixClientName turns a "Silo …" or "Vio …" app name into "DavyFlix …".
// Other names (Infuse, Jellyfin clients, third-party apps) pass through.
func davyflixClientName(name string) string {
	name = strings.TrimSpace(name)
	lower := strings.ToLower(name)
	for _, prefix := range []string{"silo ", "vio "} {
		if strings.HasPrefix(lower, prefix) {
			if rest := strings.TrimSpace(name[len(prefix):]); rest != "" {
				return "DavyFlix " + rest
			}
		}
	}
	return name
}

// davyflixIsWebClient reports whether name is the DavyFlix web player.
func davyflixIsWebClient(name string) bool {
	return strings.EqualFold(strings.TrimSpace(name), "DavyFlix Web")
}

// davyflixClientVersion is the version the admin label shows. The web player
// is served by this server, and its package version (0.0.1) says nothing, so
// it shows the server's build number, the same number the admin sidebar shows.
func davyflixClientVersion(name, version string) string {
	if davyflixIsWebClient(davyflixClientName(name)) {
		if build := buildinfo.Current().BuildNumber; build > 0 {
			return strconv.FormatUint(build, 10)
		}
	}
	return strings.TrimSpace(version)
}

// davyflixClientChannel drops "sideload": every DavyFlix Android app is an
// APK from the DavyFlix releases, so the label would always say it.
func davyflixClientChannel(channel string) string {
	if strings.EqualFold(strings.TrimSpace(channel), "sideload") {
		return ""
	}
	return channel
}
