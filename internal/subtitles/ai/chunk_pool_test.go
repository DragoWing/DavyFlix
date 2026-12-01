package ai

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

// Background jobs send several chunks to the speech provider at once. The
// pool must cap how many are in flight, return the cues in time order however
// the chunks finish, and stop on the first provider error.
func TestChunkPool(t *testing.T) {
	t.Run("parallel caps in-flight chunks and orders cues", func(t *testing.T) {
		pool := newChunkPool(context.Background(), 3)
		defer pool.stop()
		var inFlight, peak atomic.Int32
		for i := 5; i >= 0; i-- { // later chunks first, finishing out of order
			start := float64(i * 10)
			err := pool.run(func(context.Context) ([]SubtitleCue, string, error) {
				n := inFlight.Add(1)
				for {
					p := peak.Load()
					if n <= p || peak.CompareAndSwap(p, n) {
						break
					}
				}
				time.Sleep(20 * time.Millisecond)
				inFlight.Add(-1)
				return []SubtitleCue{testCue(start, "x")}, "en", nil
			}, nil)
			if err != nil {
				t.Fatalf("run: %v", err)
			}
		}
		cues, lang, err := pool.wait()
		if err != nil || lang != "en" || len(cues) != 6 {
			t.Fatalf("wait = %d cues, %q, %v", len(cues), lang, err)
		}
		for i := 1; i < len(cues); i++ {
			if cues[i].Start < cues[i-1].Start {
				t.Fatalf("cues out of order at %d: %v before %v", i, cues[i-1].Start, cues[i].Start)
			}
		}
		if got := peak.Load(); got < 2 || got > 3 {
			t.Fatalf("peak in-flight chunks = %d, want 2..3", got)
		}
	})

	t.Run("first error stops the job", func(t *testing.T) {
		pool := newChunkPool(context.Background(), 3)
		defer pool.stop()
		boom := errors.New("provider down")
		_ = pool.run(func(context.Context) ([]SubtitleCue, string, error) { return nil, "", boom }, nil)
		deadline := time.Now().Add(2 * time.Second)
		for pool.firstErr() == nil && time.Now().Before(deadline) {
			time.Sleep(time.Millisecond)
		}
		if err := pool.run(func(context.Context) ([]SubtitleCue, string, error) {
			t.Error("chunk ran after a failure")
			return nil, "", nil
		}, nil); !errors.Is(err, boom) {
			t.Fatalf("run after failure = %v, want %v", err, boom)
		}
		if _, _, err := pool.wait(); !errors.Is(err, boom) {
			t.Fatalf("wait = %v, want %v", err, boom)
		}
	})

	t.Run("inline keeps arrival order", func(t *testing.T) {
		pool := newChunkPool(context.Background(), 1)
		defer pool.stop()
		for _, start := range []float64{60, 0, 30} {
			_ = pool.run(func(context.Context) ([]SubtitleCue, string, error) {
				return []SubtitleCue{testCue(start, "x")}, "en", nil
			}, nil)
		}
		cues, _, _ := pool.wait()
		if cues[0].Start != testCue(60, "").Start || cues[2].Start != testCue(30, "").Start {
			t.Fatalf("inline order changed: %v %v %v", cues[0].Start, cues[1].Start, cues[2].Start)
		}
	})
}
