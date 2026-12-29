package remotestream

import (
	"context"
	"encoding/binary"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/Silo-Server/silo-server/internal/matroska"
)

// davyflixFilm builds a Matroska file with its Cues at the end and a cluster
// every 6 MiB, ten seconds apart. clusters holds where each one starts.
func davyflixFilm() (film []byte, clusters []int64) {
	// Over 40 MiB, or the relay takes it for a provider error video.
	const count, clusterSize = 7, 6 << 20
	noise := rand.NewChaCha8([32]byte{1})
	header := matroska.AppendElement(nil, matroska.IDEBML, matroska.AppendString(nil, matroska.IDDocType, "matroska"))
	info := matroska.AppendElement(nil, matroska.IDInfo, matroska.AppendUint(nil, matroska.IDTimestampScale, 1_000_000))
	track := matroska.AppendUint(nil, matroska.IDTrackNumber, 1)
	track = matroska.AppendUint(track, matroska.IDTrackType, matroska.TrackTypeVideo)
	tracks := matroska.AppendElement(nil, matroska.IDTracks, matroska.AppendElement(nil, matroska.IDTrackEntry, track))
	seekHead := func(cuesAt int64) []byte {
		seek := matroska.AppendElement(nil, matroska.IDSeekID, []byte{0x1C, 0x53, 0xBB, 0x6B})
		seek = matroska.AppendElement(seek, matroska.IDSeekPosition, []byte{byte(cuesAt >> 24), byte(cuesAt >> 16), byte(cuesAt >> 8), byte(cuesAt)})
		return matroska.AppendElement(nil, matroska.IDSeekHead, matroska.AppendElement(nil, matroska.IDSeek, seek))
	}
	body := make([]byte, 0, count*clusterSize)
	var cues []byte
	base := int64(len(seekHead(0)) + len(info) + len(tracks))
	for i := range count {
		at := base + int64(len(body))
		clusters = append(clusters, at)
		media := make([]byte, clusterSize)
		_, _ = noise.Read(media)
		body = matroska.AppendElement(body, matroska.IDCluster, media)
		pos := matroska.AppendUint(nil, matroska.IDCueTrack, 1)
		pos = matroska.AppendUint(pos, matroska.IDCueClusterPosition, uint64(at))
		point := matroska.AppendUint(nil, matroska.IDCueTime, uint64(i)*10_000)
		cues = matroska.AppendElement(cues, matroska.IDCuePoint, matroska.AppendElement(point, matroska.IDCueTrackPositions, pos))
	}
	segment := append(seekHead(base+int64(len(body))), info...)
	segment = append(segment, tracks...)
	segment = append(segment, body...)
	segment = matroska.AppendElement(segment, matroska.IDCues, cues)
	film = matroska.AppendElement(header, matroska.IDSegment, segment)
	for i := range clusters {
		clusters[i] += int64(len(film) - len(segment))
	}
	return film, clusters
}

// davyflixCDN serves a film and lists the ranges it was asked for. It sends no
// ETag, as some debrid services do.
type davyflixCDN struct {
	film  []byte
	mu    sync.Mutex
	asked []string
	gone  bool
	// wholeFromStart answers a range at the start with the whole film.
	wholeFromStart bool
}

func (c *davyflixCDN) requests() []string {
	c.mu.Lock()
	defer c.mu.Unlock()
	got := c.asked
	c.asked = nil
	return got
}

func (c *davyflixCDN) returnFilm() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gone = false
}

func (c *davyflixCDN) dropFilm() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.gone = true
}

func (c *davyflixCDN) ServeHTTP(w http.ResponseWriter, req *http.Request) {
	c.mu.Lock()
	c.asked = append(c.asked, req.Header.Get("Range"))
	gone := c.gone
	c.mu.Unlock()
	if gone {
		http.Error(w, "gone", http.StatusNotFound)
		return
	}
	var start, end int
	if last, ok := strings.CutPrefix(req.Header.Get("Range"), "bytes=-"); ok {
		n, _ := strconv.Atoi(last)
		start, end = len(c.film)-n, len(c.film)-1
	} else if n, _ := fmt.Sscanf(req.Header.Get("Range"), "bytes=%d-%d", &start, &end); n < 2 {
		end = len(c.film) - 1
	}
	end = min(end, len(c.film)-1)
	w.Header().Set("Content-Type", "video/x-matroska")
	if c.wholeFromStart && start == 0 {
		w.Header().Set("Content-Length", strconv.Itoa(len(c.film)))
		_, _ = w.Write(c.film)
		return
	}
	w.Header().Set("Content-Range", fmt.Sprintf("bytes %d-%d/%d", start, end, len(c.film)))
	w.Header().Set("Content-Length", strconv.Itoa(end-start+1))
	w.WriteHeader(http.StatusPartialContent)
	_, _ = w.Write(c.film[start : end+1])
}

// davyflixGet reads a relay URL. complete is false for a response cut short.
func davyflixGet(t *testing.T, rawURL, byteRange string) (got relayFetch, complete bool) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, rawURL, nil)
	if err != nil {
		t.Fatal(err)
	}
	if byteRange != "" {
		req.Header.Set("Range", byteRange)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(res.Body)
	return relayFetch{status: res.StatusCode, header: res.Header, body: string(body)}, err == nil
}

// A prepared film answers what a start asks for without the provider, joins
// the rest of a longer read on byte-exactly, and gives up its prepared part
// once the provider no longer serves the film.
func TestDavyFlixWarmStart(t *testing.T) {
	film, clusters := davyflixFilm()
	provider := &davyflixCDN{film: film}
	cdn := httptest.NewServer(provider)
	defer cdn.Close()
	relay := NewRelay()
	defer func() { _ = relay.Close(context.Background()) }()
	relayURL, release, err := relay.RegisterInsecure(context.Background(), cdn.URL+"/movie.mkv")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	probeCtx, probeDone := context.WithCancel(context.Background())
	warmed, _ := relay.DavyFlixWarmForProbe(probeCtx, relayURL)
	probeDone() // a probe that ends early leaves the index coming
	<-warmed
	if got := provider.requests(); len(got) != 2 {
		t.Fatalf("the probe's preparation asked for %q, want the head and the index", got)
	}
	if err := relay.DavyFlixWarm(context.Background(), relayURL, []float64{33}); err != nil {
		t.Fatal(err)
	}
	if got := provider.requests(); len(got) != 2 {
		t.Fatalf("preparation asked for %q, want a check of the link and the resume point", got)
	}

	size := int64(len(film))
	// The check of the tracks gets the head without the provider; a player's
	// request waits until the provider serves what follows.
	provider.dropFilm()
	if got, _ := davyflixGet(t, DavyFlixCheckURL(relayURL), "bytes=0-"); got.status != http.StatusPartialContent || !strings.HasPrefix(got.body, string(film[:davyflixWarmPiece])) {
		t.Fatalf("a check got HTTP %d with %d bytes, want the prepared head", got.status, len(got.body))
	}
	provider.returnFilm()
	provider.requests()
	for _, tc := range []struct {
		name, byteRange string
		start, end      int64
		upstream        string
	}{
		{"opened without a range", "", 0, size, "bytes=4194304-"},
		{"head", "bytes=0-4194303", 0, 4 << 20, ""},
		{"tail", "bytes=-131072", size - 128<<10, size, ""},
		{"resume point", fmt.Sprintf("bytes=%d-%d", clusters[3], clusters[3]+4<<20-1), clusters[3], clusters[3] + 4<<20, ""},
		{"past the head", "bytes=0-5242879", 0, 5 << 20, "bytes=4194304-5242879"},
		{"whole film", "bytes=1000-", 1000, size, "bytes=4194304-"},
		{"not prepared", "bytes=5000000-5000999", 5000000, 5001000, "bytes=5000000-5000999"},
	} {
		res, complete := davyflixGet(t, relayURL, tc.byteRange)
		want, wantRange := http.StatusPartialContent, fmt.Sprintf("bytes %d-%d/%d", tc.start, tc.end-1, size)
		if tc.byteRange == "" {
			want, wantRange = http.StatusOK, ""
		}
		if !complete || res.status != want {
			t.Fatalf("%s: status %d, complete %v", tc.name, res.status, complete)
		}
		if res.body != string(film[tc.start:tc.end]) {
			t.Fatalf("%s: wrong bytes (%d)", tc.name, len(res.body))
		}
		if got := res.header.Get("Content-Range"); got != wantRange {
			t.Fatalf("%s: Content-Range %q, want %q", tc.name, got, wantRange)
		}
		if got := strings.Join(provider.requests(), " "); got != tc.upstream {
			t.Fatalf("%s: provider asked for %q, want %q", tc.name, got, tc.upstream)
		}
		// The provider sent no ETag, so none may be made up: it would let the
		// Android player open several connections for one film, which debrid
		// services refuse.
		if got := res.header.Get("ETag"); got != "" {
			t.Fatalf("%s: ETag %q", tc.name, got)
		}
	}

	provider.dropFilm()
	// The provider served this film a moment ago, so the player does not wait
	// for it to answer; its next request finds out.
	if res, complete := davyflixGet(t, relayURL, "bytes=0-"); complete || res.body != string(film[:davyflixWarmPiece]) {
		t.Fatalf("got HTTP %d with %d bytes, want the prepared head only", res.status, len(res.body))
	}
	if res, _ := davyflixGet(t, relayURL, "bytes=0-"); res.status != http.StatusBadGateway {
		t.Fatalf("status %d after the prepared part was given up, want 502", res.status)
	}

	provider.returnFilm()
	if err := relay.DavyFlixWarm(context.Background(), relayURL, nil); err != nil {
		t.Fatal(err)
	}
	relay.warm.mu.Lock()
	for _, file := range relay.warm.files {
		file.served = file.served.Add(-davyflixWarmTrust)
	}
	relay.warm.mu.Unlock()
	provider.dropFilm()
	// Nothing was sent yet, so the start can still turn to another stream.
	if res, _ := davyflixGet(t, relayURL, "bytes=0-"); res.status != http.StatusBadGateway {
		t.Fatalf("status %d after the provider dropped the film, want 502", res.status)
	}
	if err := relay.DavyFlixWarm(context.Background(), relayURL, nil); err == nil {
		t.Fatal("preparing a dropped film succeeded")
	}
}

// A film nothing was prepared for is read once at the player's first requests;
// the ones that follow are answered from memory.
func TestDavyFlixWarmOnFirstRead(t *testing.T) {
	t.Run("ranges", func(t *testing.T) { testDavyFlixWarmOnFirstRead(t, false) })
	// Some providers send the whole film for its first bytes, yet serve ranges after that.
	t.Run("whole film from the start", func(t *testing.T) { testDavyFlixWarmOnFirstRead(t, true) })
}

func testDavyFlixWarmOnFirstRead(t *testing.T, wholeFromStart bool) {
	film, _ := davyflixFilm()
	provider := &davyflixCDN{film: film, wholeFromStart: wholeFromStart}
	cdn := httptest.NewServer(provider)
	defer cdn.Close()
	relay := NewRelay()
	relay.DavyFlixWarmOnFirstRead()
	defer func() { _ = relay.Close(context.Background()) }()
	relayURL, release, err := relay.RegisterInsecure(context.Background(), cdn.URL+"/movie.mkv")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	size := len(film)
	var start sync.WaitGroup
	for _, part := range []struct {
		byteRange string
		want      string
	}{
		{"bytes=-131072", string(film[size-128<<10:])},
		{"bytes=0-4194303", string(film[:4<<20])},
	} {
		start.Go(func() {
			if got, complete := davyflixGet(t, relayURL, part.byteRange); !complete || got.body != part.want {
				t.Errorf("%s: HTTP %d with %d bytes", part.byteRange, got.status, len(got.body))
			}
		})
	}
	start.Wait()
	if got, complete := davyflixGet(t, relayURL, "bytes=500-999"); !complete || got.body != string(film[500:1000]) {
		t.Errorf("a later read got HTTP %d with %d bytes", got.status, len(got.body))
	}
	if got := provider.requests(); len(got) != 2 {
		t.Errorf("the provider was asked for %q, want the head and the end once", got)
	}
}

// An MP4 index at the start can fill the head. The picture after it is what the
// player reads next, so it is kept too, as one part with the head.
func TestDavyFlixWarmLongHeader(t *testing.T) {
	const media = 3800 << 10
	film := make([]byte, 48<<20)
	_, _ = rand.NewChaCha8([32]byte{2}).Read(film)
	copy(film, "\x00\x00\x00\x10ftypisom\x00\x00\x00\x00")
	binary.BigEndian.PutUint32(film[16:], media-16)
	copy(film[20:], "moov")
	provider := &davyflixCDN{film: film}
	cdn := httptest.NewServer(provider)
	defer cdn.Close()
	relay := NewRelay()
	defer func() { _ = relay.Close(context.Background()) }()
	relayURL, release, err := relay.RegisterInsecure(context.Background(), cdn.URL+"/movie.mp4")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := relay.DavyFlixWarm(context.Background(), relayURL, nil); err != nil {
		t.Fatal(err)
	}
	provider.requests()
	kept := media + davyflixWarmMedia
	if got, complete := davyflixGet(t, relayURL, fmt.Sprintf("bytes=0-%d", kept-1)); !complete || got.body != string(film[:kept]) {
		t.Errorf("HTTP %d with %d bytes", got.status, len(got.body))
	}
	if got := provider.requests(); len(got) != 0 {
		t.Errorf("the provider was asked for %q", got)
	}
}

func TestDavyFlixMP4Index(t *testing.T) {
	box := func(kind string, size uint32) []byte {
		b := make([]byte, 16)
		b[0], b[1], b[2], b[3] = byte(size>>24), byte(size>>16), byte(size>>8), byte(size)
		copy(b[4:], kind)
		return b
	}
	for name, tc := range map[string]struct {
		second []byte
		want   int64
	}{
		"index after the media":  {box("mdat", 1000), 1016},
		"index first":            {box("moov", 1000), -1},
		"media to the end":       {box("mdat", 0), -1},
		"media past the end":     {box("mdat", 9000), -1},
		"a nonsensical box size": {box("free", 3), -1},
	} {
		head := append(box("ftyp", 16), tc.second...)
		if got := davyflixReadLayout(head, 5000).index; got != tc.want {
			t.Errorf("%s: %d, want %d", name, got, tc.want)
		}
	}
}

// A provider that ignores ranges sends the whole film. Reading ahead stops at
// its limit and keeps nothing, and the player still gets the film.
func TestDavyFlixWarmProviderWithoutRanges(t *testing.T) {
	film, _ := davyflixFilm()
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "video/x-matroska")
		w.Header().Set("Content-Length", strconv.Itoa(len(film)))
		_, _ = w.Write(film)
	}))
	defer provider.Close()
	relay := NewRelay()
	relay.DavyFlixWarmOnFirstRead()
	defer func() { _ = relay.Close(context.Background()) }()
	relayURL, release, err := relay.RegisterInsecure(context.Background(), provider.URL+"/film.mkv")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := relay.DavyFlixWarm(context.Background(), relayURL, nil); err != nil {
		t.Fatal(err)
	}
	done, _ := relay.DavyFlixWarmForProbe(context.Background(), relayURL)
	<-done
	if res, complete := davyflixGet(t, relayURL, "bytes=0-"); !complete || res.status != http.StatusOK || res.body != string(film) {
		t.Fatalf("got HTTP %d with %d bytes, want the whole film", res.status, len(res.body))
	}
}
