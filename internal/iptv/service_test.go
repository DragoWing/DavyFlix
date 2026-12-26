package iptv

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"
)

type memStore struct {
	mu   sync.Mutex
	rows map[Owner]Source
}

func (m *memStore) Get(_ context.Context, o Owner) (*Source, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if s, ok := m.rows[o]; ok {
		return &s, nil
	}
	return nil, nil
}

func (m *memStore) Put(_ context.Context, o Owner, s Source) (*Source, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	s.UpdatedAt = time.Now()
	m.rows[o] = s
	return &s, nil
}

func (m *memStore) Delete(_ context.Context, o Owner) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, o)
	return nil
}

// fakePanel is an Xtream Codes panel that knows one user per password and
// serves an HLS stream for channel 7.
func fakePanel(t *testing.T) *httptest.Server {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("/player_api.php", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("password") != "pw-"+q.Get("username") {
			fmt.Fprint(w, `{"user_info":{"auth":0}}`)
			return
		}
		switch q.Get("action") {
		case "":
			fmt.Fprint(w, `{"user_info":{"auth":1,"status":"Active","exp_date":"1893456000","max_connections":"2","active_cons":0}}`)
		case "get_live_categories":
			fmt.Fprint(w, `[{"category_id":"1","category_name":"NL | Sport","parent_id":0}]`)
		case "get_live_streams":
			// Each user sees a channel named after them, to prove isolation.
			fmt.Fprintf(w, `[{"num":1,"name":"Sport %s","stream_type":"live","stream_id":7,"stream_icon":"http://logo.example/a.png","epg_channel_id":"sport.nl","category_id":"1"}]`, q.Get("username"))
		}
	})
	mux.HandleFunc("/live/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, ".m3u8") {
			w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
			fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6.0,\nseg1.ts\n")
			return
		}
		w.Header().Set("Content-Type", "video/mp2t")
		fmt.Fprint(w, "TSDATA")
	})
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	return srv
}

func TestServiceKeepsProfilesApartAndProxiesHLS(t *testing.T) {
	panel := fakePanel(t)
	svc := NewService(Config{
		Store:   &memStore{rows: map[Owner]Source{}},
		Tokens:  testCipher(t),
		LogoKey: []byte("logo"),
		Client:  panel.Client(),
	})
	ctx := context.Background()
	alice, bob := Owner{UserID: 1, ProfileID: "alice"}, Owner{UserID: 1, ProfileID: "bob"}
	for _, o := range []Owner{alice, bob} {
		pw := "pw-" + o.ProfileID
		if _, err := svc.SaveSource(ctx, o, SourceInput{Kind: KindXtream, ServerURL: panel.URL, Username: o.ProfileID, Password: &pw}); err != nil {
			t.Fatal(err)
		}
	}

	res, err := svc.Test(ctx, alice, nil)
	if err != nil || !res.OK || res.ChannelCount != 1 || res.Account == nil || res.Account.MaxConnections != 2 {
		t.Fatalf("test = %+v, %v", res, err)
	}
	wrong := "nope"
	res, err = svc.Test(ctx, alice, &SourceInput{Kind: KindXtream, ServerURL: panel.URL, Username: "alice", Password: &wrong})
	if err != nil || res.OK {
		t.Fatalf("bad password test = %+v, %v", res, err)
	}

	la, err := svc.Lineup(ctx, alice)
	if err != nil {
		t.Fatal(err)
	}
	lb, err := svc.Lineup(ctx, bob)
	if err != nil {
		t.Fatal(err)
	}
	if la.Channels[0].Name != "Sport alice" || lb.Channels[0].Name != "Sport bob" {
		t.Fatalf("lineups leaked between profiles: %q / %q", la.Channels[0].Name, lb.Channels[0].Name)
	}
	if _, err := svc.Lineup(ctx, Owner{UserID: 1, ProfileID: "carol"}); err != ErrNotConfigured {
		t.Fatalf("unconfigured profile: %v", err)
	}

	stream, err := svc.Tune(ctx, alice, "x7", "")
	if err != nil || !strings.HasSuffix(stream.HLSToken, ".m3u8") || !strings.HasSuffix(stream.TSToken, ".ts") {
		t.Fatalf("tune = %+v, %v", stream, err)
	}
	if _, err := svc.Tune(ctx, alice, "x8", ""); !errors.Is(err, ErrChannelNotFound) {
		t.Fatalf("unknown channel: %v", err)
	}

	play := func(token string) (*http.Response, string) {
		rec := httptest.NewRecorder()
		svc.ServePlay(rec, httptest.NewRequest(http.MethodGet, "/api/v2/iptv/play/"+token, nil), token)
		body, _ := io.ReadAll(rec.Result().Body)
		return rec.Result(), string(body)
	}
	resp, body := play(stream.HLSToken)
	if resp.StatusCode != http.StatusOK || !strings.Contains(resp.Header.Get("Content-Type"), "mpegurl") {
		t.Fatalf("playlist: %d %s", resp.StatusCode, body)
	}
	if strings.Contains(body, "pw-alice") || strings.Contains(body, panel.URL) {
		t.Fatalf("playlist leaks provider details:\n%s", body)
	}
	lines := strings.Split(strings.TrimSpace(body), "\n")
	segment := lines[len(lines)-1]
	resp, body = play(segment)
	if resp.StatusCode != http.StatusOK || body != "TSDATA" || resp.Header.Get("Content-Type") != "video/mp2t" {
		t.Fatalf("segment: %d %q %q", resp.StatusCode, body, resp.Header.Get("Content-Type"))
	}
	if resp, _ := play("garbage.ts"); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("garbage token: %d", resp.StatusCode)
	}
}

// A live MPEG-TS relay must outlive the server's ReadTimeout: net/http
// cancels the request context when that deadline fires in its background
// read, which used to end every stream about 30 seconds in.
func TestEntryPlaylistPinsTheProviderRedirect(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/live/u/p/7.m3u8", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/hls/session-1/index.m3u8", http.StatusFound)
	})
	mux.HandleFunc("/hls/session-1/index.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-TARGETDURATION:6\n#EXTINF:6.0,\nseg1.ts\n")
	})
	upstream := httptest.NewServer(mux)
	t.Cleanup(upstream.Close)
	svc := NewService(Config{Store: &memStore{rows: map[Owner]Source{}}, Tokens: testCipher(t), LogoKey: []byte("k"), Client: upstream.Client()})
	entry := playClaims{UserID: 1, ProfileID: "p", URL: upstream.URL + "/live/u/p/7.m3u8", Kind: "m3u8", Expires: time.Now().Add(time.Hour).Unix(), Entry: true}
	play := func(c playClaims) string {
		tok, err := svc.tokens.mintPlay(c)
		if err != nil {
			t.Fatal(err)
		}
		rec := httptest.NewRecorder()
		svc.ServePlay(rec, httptest.NewRequest(http.MethodGet, "/", nil), tok+".m3u8")
		return rec.Body.String()
	}
	master := play(entry)
	lines := strings.Split(strings.TrimSpace(master), "\n")
	if len(lines) != 3 || !strings.HasPrefix(lines[1], "#EXT-X-STREAM-INF") {
		t.Fatalf("entry playlist = %q", master)
	}
	tok, _, _ := strings.Cut(lines[2], ".")
	variant, err := svc.tokens.openPlay(tok, time.Now())
	if err != nil || variant.URL != upstream.URL+"/hls/session-1/index.m3u8" || variant.Entry {
		t.Fatalf("variant = %+v, %v", variant, err)
	}
	// Reloads of the pinned variant are rewritten media playlists, not
	// wrapped again.
	if media := play(variant); !strings.Contains(media, "#EXTINF") {
		t.Fatalf("variant playlist = %q", media)
	}
}

func TestFiniteLivePlaylistKeepsReloading(t *testing.T) {
	mux := http.NewServeMux()
	mux.HandleFunc("/live/u/p/7.m3u8", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/hls/chunk/index.m3u8", http.StatusFound)
	})
	mux.HandleFunc("/hls/chunk/index.m3u8", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
		fmt.Fprint(w, "#EXTM3U\n#EXT-X-PLAYLIST-TYPE:VOD\n#EXT-X-TARGETDURATION:10\n#EXTINF:10.0,\nseg1.ts\n#EXT-X-ENDLIST\n")
	})
	upstream := httptest.NewServer(mux)
	t.Cleanup(upstream.Close)
	svc := NewService(Config{Store: &memStore{rows: map[Owner]Source{}}, Tokens: testCipher(t), LogoKey: []byte("k"), Client: upstream.Client()})
	tok, err := svc.tokens.mintPlay(playClaims{UserID: 1, ProfileID: "p", URL: upstream.URL + "/live/u/p/7.m3u8", Kind: "m3u8", Expires: time.Now().Add(time.Hour).Unix(), Entry: true})
	if err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	svc.ServePlay(rec, httptest.NewRequest(http.MethodGet, "/", nil), tok+".m3u8")
	body := rec.Body.String()
	// Not pinned (the entry address is the one to reload), and no end markers.
	if strings.Contains(body, "#EXT-X-STREAM-INF") || strings.Contains(body, "ENDLIST") || strings.Contains(body, "PLAYLIST-TYPE") || !strings.Contains(body, "#EXTINF") {
		t.Fatalf("playlist = %q", body)
	}
}

type memFavorites struct {
	mu   sync.Mutex
	rows map[Owner][]string
}

func (m *memFavorites) Favorites(_ context.Context, o Owner) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.rows[o]...), nil
}

func (m *memFavorites) AddFavorite(_ context.Context, o Owner, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, have := range m.rows[o] {
		if have == id {
			return nil
		}
	}
	m.rows[o] = append(m.rows[o], id)
	return nil
}

func (m *memFavorites) RemoveFavorite(_ context.Context, o Owner, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := m.rows[o][:0]
	for _, have := range m.rows[o] {
		if have != id {
			kept = append(kept, have)
		}
	}
	m.rows[o] = kept
	return nil
}

func (m *memFavorites) ClearFavorites(_ context.Context, o Owner) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, o)
	return nil
}

// Favourites are per profile, only name channels of the profile's own
// lineup, and go away with the source whose channel ids they name.
func TestServiceFavorites(t *testing.T) {
	panel := fakePanel(t)
	favs := &memFavorites{rows: map[Owner][]string{}}
	svc := NewService(Config{
		Store:     &memStore{rows: map[Owner]Source{}},
		Favorites: favs,
		Tokens:    testCipher(t),
		LogoKey:   []byte("logo"),
		Client:    panel.Client(),
	})
	ctx := context.Background()
	alice, bob := Owner{UserID: 1, ProfileID: "alice"}, Owner{UserID: 1, ProfileID: "bob"}
	pw := "pw-alice"
	if _, err := svc.SaveSource(ctx, alice, SourceInput{Kind: KindXtream, ServerURL: panel.URL, Username: "alice", Password: &pw}); err != nil {
		t.Fatal(err)
	}

	if err := svc.SetFavorite(ctx, alice, "x8", true); err != ErrChannelNotFound {
		t.Fatalf("favorite of a channel outside the lineup: %v", err)
	}
	if err := svc.SetFavorite(ctx, bob, "x7", true); err != ErrNotConfigured {
		t.Fatalf("favorite without a source: %v", err)
	}
	for range 2 {
		if err := svc.SetFavorite(ctx, alice, "x7", true); err != nil {
			t.Fatal(err)
		}
	}
	if got, _ := svc.Favorites(ctx, alice); len(got) != 1 || got[0] != "x7" {
		t.Fatalf("alice favorites = %v", got)
	}
	if got, _ := svc.Favorites(ctx, bob); len(got) != 0 {
		t.Fatalf("bob sees favorites: %v", got)
	}
	// Unmarking needs no lineup, so a channel the provider dropped can go.
	if err := svc.SetFavorite(ctx, bob, "gone", false); err != nil {
		t.Fatalf("unmark without a source: %v", err)
	}

	if err := svc.DeleteSource(ctx, alice); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Favorites(ctx, alice); len(got) != 0 {
		t.Fatalf("favorites outlived the source: %v", got)
	}
}

type memRecents struct {
	mu   sync.Mutex
	rows map[Owner][]string
}

func (m *memRecents) Recents(_ context.Context, o Owner) ([]string, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]string(nil), m.rows[o]...), nil
}

func (m *memRecents) AddRecent(_ context.Context, o Owner, id string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	kept := []string{id}
	for _, have := range m.rows[o] {
		if have != id {
			kept = append(kept, have)
		}
	}
	m.rows[o] = kept
	return nil
}

func (m *memRecents) ClearSourceRecents(ctx context.Context, o Owner) error {
	return m.ClearRecents(ctx, o)
}

func (m *memRecents) ClearRecents(_ context.Context, o Owner) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	delete(m.rows, o)
	return nil
}

// Recently watched channels are per profile, only name channels of the
// profile's own lineup, and go away with the source.
func TestServiceRecents(t *testing.T) {
	panel := fakePanel(t)
	svc := NewService(Config{
		Store:   &memStore{rows: map[Owner]Source{}},
		Recents: &memRecents{rows: map[Owner][]string{}},
		Tokens:  testCipher(t),
		LogoKey: []byte("logo"),
		Client:  panel.Client(),
	})
	svc.noWarm = true
	ctx := context.Background()
	alice, bob := Owner{UserID: 1, ProfileID: "alice"}, Owner{UserID: 1, ProfileID: "bob"}
	pw := "pw-alice"
	if _, err := svc.SaveSource(ctx, alice, SourceInput{Kind: KindXtream, ServerURL: panel.URL, Username: "alice", Password: &pw}); err != nil {
		t.Fatal(err)
	}
	if err := svc.MarkWatched(ctx, alice, "x8"); !errors.Is(err, ErrChannelNotFound) {
		t.Fatalf("recent outside the lineup: %v", err)
	}
	if err := svc.MarkWatched(ctx, bob, "x7"); !errors.Is(err, ErrNotConfigured) {
		t.Fatalf("recent without a source: %v", err)
	}
	if err := svc.MarkWatched(ctx, alice, "x7"); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Recents(ctx, alice); len(got) != 1 || got[0] != "x7" {
		t.Fatalf("alice recents = %v", got)
	}
	if got, _ := svc.Recents(ctx, bob); len(got) != 0 {
		t.Fatalf("bob sees recents: %v", got)
	}
	if err := svc.DeleteSource(ctx, alice); err != nil {
		t.Fatal(err)
	}
	if got, _ := svc.Recents(ctx, alice); len(got) != 0 {
		t.Fatalf("recents outlived the source: %v", got)
	}
}

// A lineup past its fresh period is served at once and rebuilt in the
// background, and a provider that fails the rebuild leaves the old lineup in
// place instead of an error.
func TestLineupServesStaleWhileRebuilding(t *testing.T) {
	var (
		mu     sync.Mutex
		calls  int
		name   = "Old"
		broken bool
	)
	mux := http.NewServeMux()
	mux.HandleFunc("/playlist.m3u", func(w http.ResponseWriter, _ *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		calls++
		if broken {
			http.Error(w, "down", http.StatusBadGateway)
			return
		}
		_, _ = fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1 group-title=\"NL\",%s\nhttp://cdn.example/live/1.ts\n", name)
	})
	provider := httptest.NewServer(mux)
	t.Cleanup(provider.Close)
	clock := time.Now()
	svc := NewService(Config{Store: &memStore{rows: map[Owner]Source{}}, Tokens: testCipher(t), LogoKey: []byte("k"), Client: provider.Client()})
	svc.noWarm = true
	svc.now = func() time.Time { mu.Lock(); defer mu.Unlock(); return clock }
	ctx := context.Background()
	o := Owner{UserID: 1, ProfileID: "p"}
	m3u := provider.URL + "/playlist.m3u"
	if _, err := svc.SaveSource(ctx, o, SourceInput{Kind: KindM3U, M3UURL: &m3u}); err != nil {
		t.Fatal(err)
	}
	lineupName := func() string {
		t.Helper()
		l, err := svc.Lineup(ctx, o)
		if err != nil {
			t.Fatal(err)
		}
		return l.Channels[0].Name
	}
	waitFor := func(want string) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for lineupName() != want {
			if time.Now().After(deadline) {
				t.Fatalf("lineup never became %q", want)
			}
			time.Sleep(10 * time.Millisecond) //nolint:forbidigo // polls a background rebuild, which has no event to wait on
		}
	}
	if got := lineupName(); got != "Old" {
		t.Fatalf("first lineup = %q", got)
	}
	if l, _ := svc.Lineup(ctx, o); l.Channels[0].Number != 1 {
		t.Fatalf("unnumbered playlist got number %d", l.Channels[0].Number)
	}

	mu.Lock()
	name, clock = "New", clock.Add(lineupTTL+time.Minute)
	mu.Unlock()
	// The stale copy comes back at once; the new one follows.
	if got := lineupName(); got != "Old" {
		t.Fatalf("stale read = %q", got)
	}
	waitFor("New")

	mu.Lock()
	broken, clock = true, clock.Add(lineupTTL+time.Minute)
	before := calls
	mu.Unlock()
	if got := lineupName(); got != "New" {
		t.Fatalf("read during a failing rebuild = %q", got)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		mu.Lock()
		tried := calls > before
		mu.Unlock()
		_, busy := svc.refreshing.Load(cacheKey("lineup", o, &Source{Kind: KindM3U, M3UURL: m3u}))
		if tried && !busy {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("rebuild never ran")
		}
		time.Sleep(10 * time.Millisecond) //nolint:forbidigo // polls a background rebuild, which has no event to wait on
	}
	if got := lineupName(); got != "New" {
		t.Fatalf("lineup after a failed rebuild = %q", got)
	}
}
