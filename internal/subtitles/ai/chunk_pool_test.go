package ai

import (
	"context"
	"errors"
	"testing"
)

// Background jobs send several chunks to the speech provider at once. The
// pool must cap how many are in flight, return the cues in time order however
// the chunks finish, and stop on the first provider error.
func TestChunkPool(t *testing.T) {
	t.Run("parallel caps in-flight chunks and orders cues", func(t *testing.T) {
		pool, ctx := newChunkPool(context.Background(), 3)
		defer pool.stop()
		started := make(chan float64, 6)
		release := make(chan struct{})
		fed := make(chan error, 1)
		go func() {
			for i := 5; i >= 0; i-- { // later chunks first, so they finish out of order
				start := float64(i * 10)
				err := pool.run(ctx, func(context.Context) ([]SubtitleCue, string, error) {
					started <- start
					<-release
					return []SubtitleCue{testCue(start, "x")}, "en", nil
				}, nil)
				if err != nil {
					fed <- err
					return
				}
			}
			fed <- nil
		}()
		for range 3 {
			<-started
		}
		select {
		case extra := <-started:
			t.Fatalf("chunk at %v started while three were in flight", extra)
		default:
		}
		close(release)
		if err := <-fed; err != nil {
			t.Fatalf("run: %v", err)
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
	})

	t.Run("first error stops the job", func(t *testing.T) {
		pool, ctx := newChunkPool(context.Background(), 3)
		defer pool.stop()
		boom := errors.New("provider down")
		_ = pool.run(ctx, func(context.Context) ([]SubtitleCue, string, error) { return nil, "", boom }, nil)
		if _, _, err := pool.wait(); !errors.Is(err, boom) {
			t.Fatalf("wait = %v, want %v", err, boom)
		}
		if err := pool.run(ctx, func(context.Context) ([]SubtitleCue, string, error) {
			t.Error("chunk ran after a failure")
			return nil, "", nil
		}, nil); !errors.Is(err, boom) {
			t.Fatalf("run after failure = %v, want %v", err, boom)
		}
	})

	t.Run("inline keeps arrival order", func(t *testing.T) {
		pool, ctx := newChunkPool(context.Background(), 1)
		defer pool.stop()
		for _, start := range []float64{60, 0, 30} {
			_ = pool.run(ctx, func(context.Context) ([]SubtitleCue, string, error) {
				return []SubtitleCue{testCue(start, "x")}, "en", nil
			}, nil)
		}
		cues, _, _ := pool.wait()
		if cues[0].Start != testCue(60, "").Start || cues[2].Start != testCue(30, "").Start {
			t.Fatalf("inline order changed: %v %v %v", cues[0].Start, cues[1].Start, cues[2].Start)
		}
	})
}
