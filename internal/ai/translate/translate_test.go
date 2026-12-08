package aitranslate

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func segments(n int) []Segment {
	out := make([]Segment, n)
	for i := range out {
		out[i] = Segment{ID: strconv.Itoa(i + 1), Text: fmt.Sprintf("line %d", i+1)}
	}
	return out
}

func TestTranslateRetriesOmittedKeysThenFails(t *testing.T) {
	calls := 0
	chat := func(_ context.Context, _, _ string) (string, error) {
		calls++
		return `{"1":"only one"}`, nil // always omits key "2"
	}
	_, err := Translate(context.Background(), chat, Request{
		Segments:  segments(2),
		BatchSize: 5,
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "omitted") {
		t.Fatalf("err = %v, want omission failure", err)
	}
	if calls != maxFormatRetries+1 {
		t.Errorf("calls = %d, want %d", calls, maxFormatRetries+1)
	}
}

func TestTranslateStopsOnCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	chat := func(_ context.Context, _, _ string) (string, error) {
		calls++
		cancel() // cancel after the first batch completes
		return `{"1":"a"}`, nil
	}
	_, err := Translate(ctx, chat, Request{
		Segments:  segments(3),
		BatchSize: 1,
	}, nil)
	if err == nil || !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("err = %v, want context cancellation", err)
	}
	if calls != 1 {
		t.Errorf("calls = %d, want 1", calls)
	}
}

// echoChat answers every batch by prefixing each value with "T:".
func echoChat(user string) (string, error) {
	_, payload, _ := strings.Cut(user, "{")
	payload = "{" + payload
	var in map[string]string
	if err := json.Unmarshal([]byte(payload), &in); err != nil {
		return "", err
	}
	out := map[string]string{}
	for k, v := range in {
		out[k] = "T:" + v
	}
	b, err := json.Marshal(out)
	return string(b), err
}

func TestTranslateConcurrentSendsFirstBatchAloneThenOverlaps(t *testing.T) {
	var mu sync.Mutex
	inFlight, maxInFlight, calls := 0, 0, 0
	release := make(chan struct{})
	var releaseOnce sync.Once
	chat := func(_ context.Context, _, user string) (string, error) {
		mu.Lock()
		calls++
		first := calls == 1
		inFlight++
		maxInFlight = max(maxInFlight, inFlight)
		if inFlight == 3 {
			releaseOnce.Do(func() { close(release) })
		}
		mu.Unlock()
		if !first {
			<-release // later batches only return once three overlap
		}
		mu.Lock()
		inFlight--
		mu.Unlock()
		return echoChat(user)
	}
	var order []string
	out, err := Translate(context.Background(), chat, Request{
		Segments:    segments(10),
		BatchSize:   2,
		Concurrency: 3,
	}, func(batch []Segment, done, total int) {
		order = append(order, batch[0].ID)
		if total != 10 {
			t.Errorf("total = %d", total)
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	if order[0] != "1" || len(order) != 5 {
		t.Fatalf("batch order = %v, want first batch first and 5 batches", order)
	}
	if maxInFlight != 3 {
		t.Fatalf("max in flight = %d, want 3", maxInFlight)
	}
	for i, seg := range out {
		if seg.Text != fmt.Sprintf("T:line %d", i+1) || seg.ID != strconv.Itoa(i+1) {
			t.Fatalf("segment %d = %+v", i, seg)
		}
	}
}
