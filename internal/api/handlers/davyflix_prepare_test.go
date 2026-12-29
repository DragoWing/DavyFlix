package handlers

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/remotestream"
)

// Opening the link before Play must leave the start nothing to ask the
// provider: the relay goes straight to the download link it learned.
func TestDavyFlixOpenDefaultLinkSparesTheStartAProviderRequest(t *testing.T) {
	var asked, refused atomic.Int32
	mux := http.NewServeMux()
	server := httptest.NewServer(mux)
	defer server.Close()
	mux.HandleFunc("/play", func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		target := "/film.mkv"
		if refused.Load() > 0 {
			target = "/static/429.mp4"
		}
		http.Redirect(w, r, target, http.StatusFound)
	})
	media := func(w http.ResponseWriter, r *http.Request) {
		http.ServeContent(w, r, "film.mkv", time.Time{}, &zeroReader{size: 1 << 30})
	}
	mux.HandleFunc("/film.mkv", media)
	mux.HandleFunc("/static/429.mp4", media)

	relay := remotestream.NewRelay()
	defer func() { _ = relay.Close(context.Background()) }()
	row := &models.MediaFile{ID: 5, FilePath: "virtual://movie/tt1?result=abc", ResolvedURL: server.URL + "/play", UpdatedAt: time.Now()}
	h := &PlaybackHandler{
		RemoteStreamRelay:   relay,
		AllowPrivateStreams: func(int) bool { return true },
		DefaultProbeTarget: VirtualDefaultProbeTargetFunc(func(context.Context, string, catalog.AccessFilter) (*models.MediaFile, error) {
			return row, nil
		}),
	}
	ctx := context.Background()
	if err := h.DavyFlixOpenDefaultLink(ctx, "movie", catalog.AccessFilter{}); err != nil {
		t.Fatal(err)
	}
	if asked.Load() != 1 {
		t.Fatalf("provider requests = %d, want 1", asked.Load())
	}

	relayURL, release, err := relay.RegisterInsecureWithHeaders(ctx, row.ResolvedURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	request, _ := http.NewRequest(http.MethodGet, relayURL, nil)
	request.Header.Set("Range", "bytes=1000-1999")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	_ = response.Body.Close()
	if response.StatusCode != http.StatusPartialContent || asked.Load() != 1 {
		t.Fatalf("start: status %d, provider requests %d, want 206 and still 1", response.StatusCode, asked.Load())
	}

	refused.Store(1)
	row.ResolvedURL = server.URL + "/play?other"
	if err := h.DavyFlixOpenDefaultLink(ctx, "movie", catalog.AccessFilter{}); err == nil {
		t.Fatal("a provider error video counts as prepared")
	}
}

// zeroReader is a seekable run of zero bytes, large enough to pass as a film.
type zeroReader struct{ size, at int64 }

func (z *zeroReader) Read(p []byte) (int, error) {
	n := min(int64(len(p)), z.size-z.at)
	clear(p[:n])
	z.at += n
	return int(n), nil
}

func (z *zeroReader) Seek(offset int64, whence int) (int64, error) {
	switch whence {
	case 1:
		offset += z.at
	case 2:
		offset += z.size
	}
	z.at = offset
	return offset, nil
}

// A client that opened a title before its streams were searched names the
// placeholder of a quality. The preparation is about a stream listed under it.
func TestDavyFlixListedVersionReplacesAPlaceholder(t *testing.T) {
	const hd, uhd = "virtual://movie/tt1?profile=1080p", "virtual://movie/tt1?profile=4k"
	versions := []catalog.FileVersion{
		{FileID: 1, FilePath: uhd},
		{FileID: 2, FilePath: hd},
		{FileID: 3, FilePath: uhd + "&result=dead", Failed: true},
		{FileID: 4, FilePath: uhd + "&result=a"},
		{FileID: 5, FilePath: hd + "&result=b"},
		{FileID: 6, FilePath: "virtual://movie/tt1?profile=720p"},
		{FileID: 7, FilePath: "/media/film.mkv"},
	}
	ctx := context.WithValue(t.Context(), davyflixListedVersionKey{}, true)
	for selected, want := range map[int]int{1: 4, 2: 5, 5: 5, 6: 4, 7: 7, 99: 99} {
		if got := davyflixListedVersion(ctx, versions, selected); got != want {
			t.Errorf("version %d: got %d, want %d", selected, got, want)
		}
	}
	if got := davyflixListedVersion(t.Context(), versions, 1); got != 1 {
		t.Errorf("another caller got %d, want its own version", got)
	}
	if got := davyflixListedVersion(ctx, versions[:2], 1); got != 1 {
		t.Errorf("nothing listed yet: got %d", got)
	}
}
