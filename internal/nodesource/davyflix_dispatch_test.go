package nodesource

import (
	"errors"
	"net/url"
	"strings"
	"testing"
	"time"
)

// A light node reads a virtual stream through the API server with a URL it
// signs with its own key; the API server must refuse any other node's key, a
// changed path, an expired URL and a path that escapes the relay.
func TestRelayURLVerification(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	keys := map[int]string{7: "snk1_7_secret", 8: "snk1_8_other"}
	keyFor := func(id int) (string, error) {
		if k, ok := keys[id]; ok {
			return k, nil
		}
		return "", errors.New("unknown node")
	}
	const relayPath = "/source/tok123/movie.mkv"
	signed, err := RelayURL("https://core.example/", 7, keys[7], relayPath, now)
	if err != nil {
		t.Fatal(err)
	}
	u, err := url.Parse(signed)
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimPrefix(u.EscapedPath(), PathVirtualRelay); got != relayPath {
		t.Fatalf("relay path = %q, want %q", got, relayPath)
	}
	query := u.Query()
	withNode := func(id string) url.Values {
		q := url.Values{}
		for k, v := range query {
			q[k] = v
		}
		q.Set(relayParamNode, id)
		return q
	}

	cases := []struct {
		name  string
		path  string
		query url.Values
		at    time.Time
		ok    bool
	}{
		{"valid", relayPath, query, now, true},
		{"other node claims it", relayPath, withNode("8"), now, false},
		{"unknown node", relayPath, withNode("9"), now, false},
		{"changed path", "/source/tok123/other.mkv", query, now, false},
		{"expired", relayPath, query, now.Add(relayURLLifetime + time.Second), false},
		{"dot segment", "/source/tok123/../x", query, now, false},
		{"encoded slash", "/source/tok123%2Fx/y", query, now, false},
		{"not a relay path", "/other/tok123/y", query, now, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			id, ok := VerifyRelayRequest(tc.path, tc.query, keyFor, tc.at)
			if ok != tc.ok || (ok && id != 7) {
				t.Fatalf("VerifyRelayRequest = (%d, %v), want ok=%v", id, ok, tc.ok)
			}
		})
	}
}
