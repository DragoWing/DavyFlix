package iptv

import (
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/secret"
)

func testCipher(t *testing.T) *secret.Cipher {
	t.Helper()
	c, err := secret.New([]byte("0123456789abcdef0123456789abcdef"))
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func TestParseM3UKeepsLiveChannelsOnly(t *testing.T) {
	playlist := "\ufeff#EXTM3U url-tvg=\"https://epg.example/guide.xml.gz\"\n" +
		`#EXTINF:-1 tvg-id="npo1.nl" tvg-name="NPO 1" tvg-logo="http://logo.example/npo1.png" group-title="NL | Algemeen",NPO 1 HD` + "\n" +
		"http://p.example/live/u/p/1.ts\n" +
		`#EXTINF:-1 tvg-id="" group-title="NL | Sport",ESPN 1, NL` + "\n" +
		"#EXTVLCOPT:http-user-agent=x\n" +
		"http://p.example/live/u/p/2.m3u8\n" +
		`#EXTINF:-1 group-title="NL | Films",Some Movie (2024)` + "\n" +
		"http://p.example/movie/u/p/9.mkv\n" +
		`#EXTINF:-1 group-title="DE: Sport",Sky Sport` + "\n" +
		"http://p.example/series/u/p/10.mp4\n" +
		`#EXTINF:-1 group-title="NL | Algemeen",NPO 1 duplicate` + "\n" +
		"http://p.example/live/u/p/1.ts\n"
	res, err := parseM3U(strings.NewReader(playlist))
	if err != nil {
		t.Fatal(err)
	}
	if res.GuideURL != "https://epg.example/guide.xml.gz" {
		t.Fatalf("guide url = %q", res.GuideURL)
	}
	if len(res.Lineup.Channels) != 2 {
		t.Fatalf("channels = %+v", res.Lineup.Channels)
	}
	first, second := res.Lineup.Channels[0], res.Lineup.Channels[1]
	if first.Name != "NPO 1 HD" || first.EPGChannelID != "npo1.nl" || first.Ext != "ts" || first.LogoURL == "" {
		t.Fatalf("first = %+v", first)
	}
	if second.Name != "ESPN 1, NL" || second.Ext != "m3u8" {
		t.Fatalf("second = %+v", second)
	}
	if len(res.Lineup.Categories) != 2 || res.Lineup.Categories[0].Region != "NL" || res.Lineup.Categories[0].Count != 1 {
		t.Fatalf("categories = %+v", res.Lineup.Categories)
	}
}

func TestRegionOf(t *testing.T) {
	for name, want := range map[string]string{
		"NL | Sport": "NL", "DE: Kino": "DE", "[UK] News": "UK", "|BE| Algemeen": "BE",
		"NL - Regionaal": "NL", "HD Sport": "", "Entertainment": "", "TV 1": "",
	} {
		if got := regionOf(name); got != want {
			t.Errorf("regionOf(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestParseXMLTVMatchesByIDAndNameWithinWindow(t *testing.T) {
	now := time.Date(2026, 11, 29, 20, 10, 0, 0, time.UTC)
	lineup := &Lineup{Channels: []Channel{
		{ID: "a", Name: "NPO 1 HD", EPGChannelID: "NPO1.nl"},
		{ID: "b", Name: "NL | RTL 4 FHD"},
	}}
	doc := `<?xml version="1.0" encoding="ISO-8859-1"?>
<tv>
 <channel id="rtl4"><display-name>RTL 4</display-name></channel>
 <programme start="20261129200000 +0000" stop="20261129203000 +0000" channel="npo1.nl"><title lang="nl">Journaal</title><desc>Nieuws</desc></programme>
 <programme start="20261129203000 +0000" stop="20261129210000 +0000" channel="npo1.nl"><title>Sport</title></programme>
 <programme start="20261201200000 +0000" stop="20261201210000 +0000" channel="npo1.nl"><title>Too late</title></programme>
 <programme start="20261129210000 +0100" stop="20261129220000 +0100" channel="rtl4"><title>Boulevard</title></programme>
 <programme start="20261129200000 +0000" stop="20261129210000 +0000" channel="unknown"><title>Other</title></programme>
</tv>`
	g, err := parseXMLTV(strings.NewReader(doc), lineup, now, "nl")
	if err != nil {
		t.Fatal(err)
	}
	if len(g["a"]) != 2 || len(g["b"]) != 1 || len(g) != 2 {
		t.Fatalf("guide = %+v", g)
	}
	cur, next := NowNext(g["a"], now)
	if cur == nil || cur.Title != "Journaal" || next == nil || next.Title != "Sport" {
		t.Fatalf("now/next = %+v / %+v", cur, next)
	}
	if !g["b"][0].Start.Equal(time.Date(2026, 11, 29, 20, 0, 0, 0, time.UTC)) {
		t.Fatalf("offset not applied: %v", g["b"][0].Start)
	}
}

func TestPlayTokenIsSealedAndExpires(t *testing.T) {
	codec := tokenCodec{cipher: testCipher(t), logoKey: []byte("k")}
	now := time.Now()
	claims := playClaims{UserID: 1, ProfileID: "p", URL: "http://p.example/live/user/secret/1.ts", Kind: "ts", Expires: now.Add(time.Minute).Unix()}
	tok, err := codec.mintPlay(claims)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(tok, "secret") || strings.ContainsAny(tok, "/:.") {
		t.Fatalf("token leaks or is not path-safe: %q", tok)
	}
	got, err := codec.openPlay(tok, now)
	if err != nil || got != claims {
		t.Fatalf("open = %+v, %v", got, err)
	}
	if _, err := codec.openPlay(tok, now.Add(2*time.Minute)); err == nil {
		t.Fatal("expired token accepted")
	}
	tampered := tok[:len(tok)-2] + "AA"
	if _, err := codec.openPlay(tampered, now); err == nil {
		t.Fatal("tampered token accepted")
	}
	logo := codec.mintLogo("http://logo.example/a.png")
	if u, err := codec.openLogo(logo); err != nil || u != "http://logo.example/a.png" {
		t.Fatalf("logo = %q, %v", u, err)
	}
	if _, err := (tokenCodec{cipher: codec.cipher, logoKey: []byte("other")}).openLogo(logo); err == nil {
		t.Fatal("logo token accepted under another key")
	}
}

func TestRewritePlaylistRoutesEveryURIThroughThePlayRoute(t *testing.T) {
	svc := &Service{tokens: tokenCodec{cipher: testCipher(t)}, now: time.Now}
	base, _ := url.Parse("http://cdn.example/hls/u/p/1/index.m3u8?token=abc")
	parent := playClaims{UserID: 1, ProfileID: "p", Expires: time.Now().Add(time.Hour).Unix()}
	master := "#EXTM3U\n#EXT-X-STREAM-INF:BANDWIDTH=800000\nlow/index.m3u8\n" +
		"#EXT-X-MEDIA:TYPE=AUDIO,GROUP-ID=\"a\",URI=\"audio/nl.m3u8\"\n" +
		"#EXT-X-KEY:METHOD=AES-128,URI=\"https://keys.example/k1\"\n" +
		"#EXTINF:6.0,\nseg-001.ts\n#EXTINF:6.0,\n/abs/seg-002.aac\n"
	out, err := svc.rewritePlaylist([]byte(master), base, parent)
	if err != nil {
		t.Fatal(err)
	}
	text := string(out)
	if strings.Contains(text, "cdn.example") || strings.Contains(text, "keys.example") || strings.Contains(text, "seg-001") {
		t.Fatalf("provider URL left in playlist:\n%s", text)
	}
	lines := strings.Split(strings.TrimSpace(text), "\n")
	want := map[int]string{2: ".m3u8", 6: ".ts", 8: ".aac"}
	for i, suffix := range want {
		if !strings.HasSuffix(lines[i], suffix) {
			t.Fatalf("line %d = %q, want suffix %s", i, lines[i], suffix)
		}
		tok, _, _ := strings.Cut(lines[i], ".")
		claims, err := svc.tokens.openPlay(tok, time.Now())
		if err != nil || claims.ProfileID != "p" || claims.Expires != parent.Expires {
			t.Fatalf("child token %d: %+v, %v", i, claims, err)
		}
		if i == 2 && claims.URL != "http://cdn.example/hls/u/p/1/low/index.m3u8" {
			t.Fatalf("variant resolved to %q", claims.URL)
		}
		if i == 8 && claims.URL != "http://cdn.example/abs/seg-002.aac" {
			t.Fatalf("segment resolved to %q", claims.URL)
		}
	}
	if !strings.Contains(lines[3], `URI="`) || strings.Contains(lines[3], "audio/nl") || !strings.Contains(lines[3], `.m3u8"`) {
		t.Fatalf("media URI not rewritten: %q", lines[3])
	}
}

func TestMergeKeepsSecretsUnlessReplaced(t *testing.T) {
	stored := &Source{Kind: KindXtream, ServerURL: "http://p.example:8080", Username: "u", Password: "old"}
	got, err := merge(stored, SourceInput{Kind: KindXtream, ServerURL: "p.example:8080/player_api.php", Username: "u"})
	if err != nil || got.Password != "old" || got.ServerURL != "http://p.example:8080" {
		t.Fatalf("merge = %+v, %v", got, err)
	}
	if _, err := merge(stored, SourceInput{Kind: KindM3U}); err == nil {
		t.Fatal("m3u without url accepted")
	}
	empty := ""
	if _, err := merge(stored, SourceInput{Kind: KindXtream, ServerURL: "http://p.example", Username: "u", Password: &empty}); err == nil {
		t.Fatal("cleared password accepted")
	}
	m3u := "ftp://lists.example/a.m3u"
	if _, err := merge(nil, SourceInput{Kind: KindM3U, M3UURL: &m3u}); err == nil {
		t.Fatal("non-http m3u url accepted")
	}
	if v := (&Source{Kind: KindM3U, M3UURL: "http://lists.example/get.php?username=u&password=secret"}).View(); v.M3UHost != "lists.example" {
		t.Fatalf("view = %+v", v)
	}
}
