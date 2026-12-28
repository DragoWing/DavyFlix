package server

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

// The test server must be recognizable, and the live server must never show
// the BETA logo.
func TestDavyFlixBetaLogo(t *testing.T) {
	oldFS, oldBeta := WebDistFS, DavyFlixBetaLogo
	t.Cleanup(func() { WebDistFS, DavyFlixBetaLogo = oldFS, oldBeta })
	WebDistFS = fstest.MapFS{
		"index.html":    {Data: []byte("shell")},
		"logo.png":      {Data: []byte("live")},
		"beta/logo.png": {Data: []byte("beta")},
		"other.png":     {Data: []byte("other")},
	}
	for _, tc := range []struct {
		beta       bool
		path, want string
	}{
		{false, "/logo.png", "live"},
		{true, "/logo.png", "beta"},
		{true, "/other.png", "other"},
	} {
		DavyFlixBetaLogo = tc.beta
		rec := httptest.NewRecorder()
		FrontendHandler().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != tc.want {
			t.Errorf("beta %v %s = %d %q, want %q", tc.beta, tc.path, rec.Code, rec.Body.String(), tc.want)
		}
	}
}
