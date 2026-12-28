package davyflixapps

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

// The short routes must always end on an APK: the versioned asset when the
// release lists one, the fixed latest/download name when GitHub cannot be read.
func TestDownloadURL(t *testing.T) {
	release := `{"tag_name":"v1.0.125","html_url":"https://github.com/x/releases/tag/v1.0.125","assets":[
		{"name":"DavyFlix-phone.apk","size":1,"browser_download_url":"https://github.com/x/DavyFlix-phone.apk"},
		{"name":"DavyFlix-phone-1.0.125.apk","size":2,"browser_download_url":"https://github.com/x/DavyFlix-phone-1.0.125.apk"},
		{"name":"DavyFlix-tv.apk","size":3,"browser_download_url":"https://github.com/x/DavyFlix-tv.apk"},
		{"name":"notes.txt","size":4,"browser_download_url":"https://github.com/x/notes.txt"}]}`
	ok := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(release)) }))
	defer ok.Close()
	down := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) }))
	defer down.Close()

	r := &Resolver{APIBase: ok.URL}
	if got := r.DownloadURL(context.Background(), KindPhone); got != "https://github.com/x/DavyFlix-phone-1.0.125.apk" {
		t.Fatalf("phone = %q", got)
	}
	if got := r.DownloadURL(context.Background(), KindTV); got != "https://github.com/x/DavyFlix-tv.apk" {
		t.Fatalf("tv = %q", got)
	}

	failing := &Resolver{APIBase: down.URL}
	if got := failing.DownloadURL(context.Background(), KindTV); got != failing.fallbackURL(KindTV) {
		t.Fatalf("fallback tv = %q", got)
	}

	beta := &Resolver{APIBase: down.URL, Beta: true}
	if got := beta.DownloadURL(context.Background(), KindTV); got != "https://github.com/"+Repo+"/releases/download/beta/DavyFlix-tv.apk" {
		t.Fatalf("beta fallback tv = %q", got)
	}

	rec := httptest.NewRecorder()
	r.RedirectHandler(KindTV).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/tv", nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "https://github.com/x/DavyFlix-tv.apk" {
		t.Fatalf("redirect = %d %q", rec.Code, rec.Header().Get("Location"))
	}
}
