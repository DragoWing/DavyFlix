package iptv

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// tsStream makes a transport stream of one H.264 picture every 500 ms, a
// keyframe every fourth, from second start on.
func tsStream(start, seconds int) []byte {
	packet := func(pid int, cc int, payload []byte) []byte {
		p := bytes.Repeat([]byte{0xff}, tsPacket)
		p[0], p[1], p[2] = tsSync, 0x40|byte(pid>>8), byte(pid)
		// Stuffing sits in the adaptation field.
		stuffing := tsPacket - 4 - 1 - len(payload)
		p[3], p[4] = 0x30|byte(cc&0xf), byte(stuffing)
		if stuffing > 0 {
			p[5] = 0
		}
		copy(p[tsPacket-len(payload):], payload)
		return p
	}
	var out bytes.Buffer
	for i := start * 2; i < (start+seconds)*2; i++ {
		if i%4 == 0 {
			out.Write(packet(0, i, []byte{0, 0x00, 0xb0, 13, 0, 1, 0xc1, 0, 0, 0, 1, 0xf0, 0x00, 1, 2, 3, 4}))
			out.Write(packet(0x1000, i, []byte{0, 0x02, 0xb0, 18, 0, 1, 0xc1, 0, 0, 0xe1, 0, 0xf0, 0, 0x1b, 0xe1, 0, 0xf0, 0, 1, 2, 3, 4}))
		}
		pts := int64(i) * ptsClock / 2
		nal := byte(0x41)
		if i%4 == 0 {
			nal = 0x67
		}
		out.Write(packet(0x100, i, []byte{0, 0, 1, 0xe0, 0, 0, 0x80, 0x80, 5,
			0x21 | byte(pts>>29)&0xe, byte(pts >> 22), 1 | byte(pts>>14)&0xfe, byte(pts >> 7), 1 | byte(pts<<1),
			0, 0, 1, nal, byte(i)}))
	}
	return out.Bytes()
}

func TestSplitterCutsAtKeyframesAndKeepsEveryPacket(t *testing.T) {
	in := tsStream(0, 21)
	for _, chunk := range []int{1, 100, 188, 5000} {
		segments := [][]byte{nil}
		var lengths []time.Duration
		s := newTSSplitter()
		for rest := append([]byte("scrap"), in...); len(rest) > 0; {
			n := min(chunk, len(rest))
			err := s.split(rest[:n], func(b []byte) error {
				segments[len(segments)-1] = append(segments[len(segments)-1], b...)
				return nil
			}, func(d time.Duration, jump bool) error {
				if jump {
					t.Fatal("unexpected clock jump")
				}
				lengths = append(lengths, d)
				segments = append(segments, nil)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			rest = rest[n:]
		}
		if fmt.Sprint(lengths) != "[4s 4s 4s 4s 4s]" {
			t.Fatalf("chunk %d: lengths %v", chunk, lengths)
		}
		joined := segments[0]
		for _, seg := range segments[1:] {
			if seg[2] != 0 || seg[tsPacket+1]&0x1f != 0x10 || seg[2*tsPacket+1]&0x1f != 1 {
				t.Fatalf("chunk %d: segment does not start with tables and picture", chunk)
			}
			joined = append(joined, seg[2*tsPacket:]...)
		}
		if !bytes.Equal(joined, in) {
			t.Fatalf("chunk %d: %d bytes in, %d out", chunk, len(in), len(joined))
		}
	}
}

//nolint:funlen // one story: watch, rewind, change channel, stop
func TestTimeshiftBuffersOneProviderConnection(t *testing.T) {
	var opened, active atomic.Int32
	mux := http.NewServeMux()
	mux.HandleFunc("/ch/", func(w http.ResponseWriter, r *http.Request) {
		opened.Add(1)
		active.Add(1)
		defer active.Add(-1)
		w.Header().Set("Content-Type", "video/mp2t")
		for at := 0; ; at += 5 {
			if _, err := w.Write(tsStream(at, 5)); err != nil {
				return
			}
			w.(http.Flusher).Flush()
			select {
			case <-r.Context().Done():
				return
			case <-time.After(20 * time.Millisecond):
			}
		}
	})
	mux.HandleFunc("/list.m3u", func(w http.ResponseWriter, r *http.Request) {
		host := "http://" + r.Host
		_, _ = fmt.Fprintf(w, "#EXTM3U\n#EXTINF:-1,One\n%s/ch/1\n#EXTINF:-1,Two\n%s/ch/2\n", host, host)
	})
	provider := httptest.NewServer(mux)
	defer provider.Close()
	dir := t.TempDir()
	svc := NewService(Config{Store: &memStore{rows: map[Owner]Source{}}, Tokens: testCipher(t), LogoKey: []byte("logo"),
		Client: provider.Client(), TimeshiftWindow: time.Minute, TimeshiftDir: func() string { return dir }})
	svc.noWarm = true
	front := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		svc.ServePlay(w, r, strings.TrimPrefix(r.URL.Path, "/"))
	}))
	defer front.Close()

	ctx := context.Background()
	alice := Owner{UserID: 1, ProfileID: "alice"}
	list := provider.URL + "/list.m3u"
	if _, err := svc.SaveSource(ctx, alice, SourceInput{Kind: KindM3U, M3UURL: &list}); err != nil {
		t.Fatal(err)
	}
	lineup, err := svc.Lineup(ctx, alice)
	if err != nil || len(lineup.Channels) != 2 {
		t.Fatalf("lineup = %+v, %v", lineup, err)
	}
	tune := func(i int, device string) Stream {
		s, err := svc.Tune(ctx, alice, lineup.Channels[i].ID, device)
		if err != nil || s.TSToken == "" || s.ShiftToken == "" {
			t.Fatalf("tune = %+v, %v", s, err)
		}
		return s
	}
	get := func(name string) (int, string) {
		resp, err := http.Get(front.URL + "/" + name)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = resp.Body.Close() }()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	watch := func(s Stream) (*http.Response, []byte) {
		resp, err := http.Get(front.URL + "/" + s.TSToken)
		if err != nil {
			t.Fatal(err)
		}
		head := make([]byte, 3*tsPacket)
		if _, err := io.ReadFull(resp.Body, head); err != nil {
			t.Fatal(err)
		}
		return resp, head
	}
	eventually := func(what string, ok func() bool) {
		t.Helper()
		for deadline := time.Now().Add(20 * time.Second); !ok(); time.Sleep(20 * time.Millisecond) { //nolint:forbidigo // polls observable state
			if time.Now().After(deadline) {
				t.Fatal("never: " + what)
			}
		}
	}

	one := tune(0, "tv")
	if status, _ := get(one.ShiftToken); status != http.StatusNotFound {
		t.Fatalf("playlist before watching = %d", status)
	}
	first, _ := watch(one)
	second, head := watch(tune(0, "phone"))
	if head[0] != tsSync || opened.Load() != 1 {
		t.Fatalf("a second viewer opened connection %d", opened.Load())
	}
	_ = second.Body.Close()

	var playlist string
	eventually("a full window", func() bool {
		_, playlist = get(one.ShiftToken)
		return strings.Contains(playlist, "#EXT-X-MEDIA-SEQUENCE:") && !strings.Contains(playlist, "#EXT-X-MEDIA-SEQUENCE:0\n")
	})
	if strings.Contains(playlist, provider.URL) || strings.Contains(playlist, "ENDLIST") {
		t.Fatalf("playlist = %s", playlist)
	}
	if n := strings.Count(playlist, "#EXTINF"); n < 14 || n > 17 {
		t.Fatalf("a minute of 4 s segments has %d", n)
	}
	lines := strings.Split(strings.TrimSpace(playlist), "\n")
	if status, body := get(lines[len(lines)-1]); status != http.StatusOK || len(body)%tsPacket != 0 || body[0] != tsSync {
		t.Fatalf("segment = %d, %d bytes", status, len(body))
	}

	// The TV goes on in the buffer and then to the other channel: the first
	// is let go at once, for providers that allow one connection.
	_ = first.Body.Close()
	eventually("the live reader leaving", func() bool {
		c := svc.shift.find(shiftKey{owner: alice, url: provider.URL + "/ch/1"})
		c.mu.Lock()
		defer c.mu.Unlock()
		return c.readers == 0
	})
	get(one.ShiftToken)
	other, _ := watch(tune(1, "tv"))
	eventually("one provider connection", func() bool { return active.Load() == 1 })
	if status, _ := get(one.ShiftToken); status != http.StatusNotFound {
		t.Fatalf("the channel that was left still answers %d", status)
	}

	// Removing the source ends what plays from it, and leaves no files.
	if err := svc.DeleteSource(ctx, alice); err != nil {
		t.Fatal(err)
	}
	_, _ = io.Copy(io.Discard, other.Body)
	_ = other.Body.Close()
	eventually("an empty scratch directory", func() bool {
		left, err := os.ReadDir(dir)
		return err == nil && len(left) == 0
	})
}
