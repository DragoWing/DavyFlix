package ai

import (
	"context"
	"sort"
	"sync"
)

// chunkPool runs incremental ASR chunks. With a limit of 1 or less it runs
// each chunk inline, in arrival order, exactly as before. DavyFlix: with a
// higher limit it keeps up to that many chunks in flight at the speech
// provider while ffmpeg keeps cutting, and returns the cues in time order.
type chunkPool struct {
	cancel context.CancelFunc
	limit  int
	slots  chan struct{}
	wg     sync.WaitGroup

	mu       sync.Mutex
	cues     []SubtitleCue
	detected string
	done     int
	err      error
}

type chunkWork func(ctx context.Context) ([]SubtitleCue, string, error)

// chunkDone receives each finished chunk's cues, its detected language and how
// many chunks have finished. Calls never overlap.
type chunkDone func(cues []SubtitleCue, lang string, done int)

// newChunkPool returns the pool and the context its chunks run under; the
// context ends when a chunk fails or the pool stops.
func newChunkPool(ctx context.Context, limit int) (*chunkPool, context.Context) {
	ctx, cancel := context.WithCancel(ctx)
	p := &chunkPool{cancel: cancel, limit: limit}
	if limit > 1 {
		p.slots = make(chan struct{}, limit)
	}
	return p, ctx
}

// run transcribes one chunk. Inline mode returns that chunk's error; parallel
// mode returns the first error any earlier chunk hit, so the caller stops
// feeding chunks.
func (p *chunkPool) run(ctx context.Context, work chunkWork, onDone chunkDone) error {
	if p.slots == nil {
		cues, lang, err := work(ctx)
		if err != nil {
			p.fail(err)
			return err
		}
		p.finish(cues, lang, onDone)
		return nil
	}
	if err := p.firstErr(); err != nil {
		return err
	}
	select {
	case p.slots <- struct{}{}:
	case <-ctx.Done():
		if err := p.firstErr(); err != nil {
			return err
		}
		return ctx.Err()
	}
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		defer func() { <-p.slots }()
		cues, lang, err := work(ctx)
		if err != nil {
			p.fail(err)
			return
		}
		p.finish(cues, lang, onDone)
	}()
	return nil
}

func (p *chunkPool) finish(cues []SubtitleCue, lang string, onDone chunkDone) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return
	}
	if p.detected == "" {
		p.detected = lang
	}
	p.cues = append(p.cues, cues...)
	p.done++
	if onDone != nil {
		onDone(cues, lang, p.done)
	}
}

func (p *chunkPool) fail(err error) {
	p.mu.Lock()
	if p.err == nil {
		p.err = err
	}
	p.mu.Unlock()
	p.cancel()
}

func (p *chunkPool) firstErr() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.err
}

// wait blocks until every chunk in flight has finished and returns all cues.
func (p *chunkPool) wait() ([]SubtitleCue, string, error) {
	p.wg.Wait()
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.err != nil {
		return nil, "", p.err
	}
	if p.slots != nil {
		sort.SliceStable(p.cues, func(i, j int) bool { return p.cues[i].Start < p.cues[j].Start })
	}
	return p.cues, p.detected, nil
}

// stop cancels chunks still in flight and waits for them; safe after wait.
func (p *chunkPool) stop() {
	p.cancel()
	p.wg.Wait()
}
