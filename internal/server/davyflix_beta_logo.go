package server

import (
	"io/fs"
	"net/http"
	"strings"
)

// DavyFlixBetaLogo makes this process serve the logos and icons marked BETA
// (web/public/beta) under their normal names, so nobody mistakes the test
// server for the live one. Set at startup, before the handler serves.
var DavyFlixBetaLogo bool

// davyflixBetaLogoRequest points a request for a logo at its BETA version.
func davyflixBetaLogoRequest(r *http.Request) *http.Request {
	name := strings.TrimPrefix(r.URL.Path, "/")
	if !DavyFlixBetaLogo || name == "" || strings.Contains(name, "/") {
		return r
	}
	if info, err := fs.Stat(WebDistFS, "beta/"+name); err != nil || info.IsDir() {
		return r
	}
	out := r.Clone(r.Context())
	out.URL.Path = "/beta/" + name
	out.URL.RawPath = ""
	return out
}
