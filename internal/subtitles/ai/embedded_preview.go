package ai

import (
	"bufio"
	"bytes"
	"context"
	"io"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Silo-Server/silo-server/internal/fspath"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// DavyFlix: the first lines of a live translation of an embedded track.
//
// Demuxing a whole embedded track out of a remote stream (AIOStreams, relayed
// or remuxed) reads the entire file and can take minutes. A live job therefore
// also reads the track from the viewer's playhead with a second ffmpeg, which
// only has to read a few minutes of the stream, and translates those cues in
// small batches as they arrive. They come from the file itself, so they are in
// sync. When the full track is loaded the preview stops; cues it already
// translated are reused, and only the rest is sent to the model.

const (
	// previewSeconds is how much of the track the preview reads.
	previewSeconds = 15 * 60
	// previewLeadSeconds starts the preview a little before the playhead, so a
	// line that is on screen when the job starts is included.
	previewLeadSeconds = 5
	// previewFirstFlush sends the first batch this long after its first cue
	// arrived, even when it has fewer than a full batch.
	previewFirstFlush = 2 * time.Second
	previewBatchCues  = 40
	previewParallel   = 3
)

// cueKey identifies a source cue across the preview and the full load.
type cueKey struct {
	start time.Duration
	text  string
}

func keyOf(c SubtitleCue) cueKey {
	return cueKey{start: c.Start.Round(100 * time.Millisecond), text: strings.Join(c.Lines, "\n")}
}

// embeddedPreview runs one preview; stop ends it and returns the cues it
// translated, keyed by source cue.
type embeddedPreview struct {
	cancel context.CancelFunc
	done   chan struct{}

	mu         sync.Mutex
	translated map[cueKey][]string
}

func (p *embeddedPreview) stop() map[cueKey][]string {
	if p == nil {
		return nil
	}
	p.cancel()
	<-p.done
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.translated
}

// startEmbeddedPreview starts a preview when the job translates an embedded
// text track that is not already extracted. It reports whether one started.
func (s *Service) startEmbeddedPreview(ctx context.Context, job *Job, trackKey string) *embeddedPreview {
	if !s.liveJob(job) || s.files == nil {
		return nil
	}
	file, err := s.files.GetByID(ctx, job.MediaFileID)
	if err != nil || file == nil {
		return nil
	}
	embeddedIndex := job.SourceIndex - len(file.ExternalSubtitles)
	if job.SourceIndex < 0 || embeddedIndex < 0 || embeddedIndex >= len(file.SubtitleTracks) {
		return nil
	}
	track := file.SubtitleTracks[embeddedIndex]
	if playback.NeedsBurnIn(track.Codec) {
		return nil
	}
	if _, ok := s.subtitleCache.LookupWebVTT(file.FilePath, embeddedIndex); ok {
		return nil
	}
	sourceLang := job.SourceLanguage
	if sourceLang == "" {
		sourceLang = normalizeOptionalLanguageCode(track.Language)
	}

	pctx, cancel := context.WithCancel(ctx)
	p := &embeddedPreview{cancel: cancel, done: make(chan struct{}), translated: map[cueKey][]string{}}
	go func() {
		defer close(p.done)
		s.runEmbeddedPreview(pctx, job, file, embeddedIndex, sourceLang, trackKey, p)
	}()
	return p
}

func (s *Service) runEmbeddedPreview(
	ctx context.Context,
	job *Job,
	file *models.MediaFile,
	embeddedIndex int,
	sourceLang, trackKey string,
	p *embeddedPreview,
) {
	input, release, err := s.mediaInput(ctx, file)
	if err != nil {
		return
	}
	defer release()
	seek := max(0, job.StartPosition-previewLeadSeconds)
	cues := make(chan SubtitleCue, 256)
	go func() {
		defer close(cues)
		if err := streamEmbeddedCues(ctx, s.ffmpegPath, input, embeddedIndex, seek, cues); err != nil && ctx.Err() == nil {
			s.logger.DebugContext(ctx, "subtitle ai: embedded preview ended", "job", job.ID, "error", err)
		}
	}()

	slots := make(chan struct{}, previewParallel)
	var wg sync.WaitGroup
	translate := func(batch []SubtitleCue) {
		select {
		case slots <- struct{}{}:
		case <-ctx.Done():
			return
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer func() { <-slots }()
			out, err := s.translator.Translate(ctx, TranslateRequest{
				Cues:           batch,
				SourceLanguage: sourceLang,
				TargetLanguage: job.TargetLanguage,
			}, nil)
			if err != nil || ctx.Err() != nil {
				return
			}
			p.mu.Lock()
			for i, c := range out {
				p.translated[keyOf(batch[i])] = c.Lines
			}
			p.mu.Unlock()
			s.emitLiveCues(ctx, job, trackKey, out, 0, 0)
		}()
	}

	var pending []SubtitleCue
	timer := time.NewTimer(time.Hour)
	timer.Stop()
	first := true
	flush := func() {
		if len(pending) == 0 {
			return
		}
		translate(pending)
		pending = nil
		first = false
	}
loop:
	for {
		select {
		case c, ok := <-cues:
			if !ok {
				break loop
			}
			pending = append(pending, c)
			if first && len(pending) == 1 {
				timer.Reset(previewFirstFlush)
			}
			if len(pending) >= previewBatchCues {
				timer.Stop()
				flush()
			}
		case <-timer.C:
			flush()
		case <-ctx.Done():
			break loop
		}
	}
	timer.Stop()
	if ctx.Err() == nil {
		flush()
	}
	wg.Wait()
}

// streamEmbeddedCues reads embedded subtitle stream ordinal of input from
// seek seconds for previewSeconds and sends each cue, with absolute times, as
// ffmpeg writes it.
func streamEmbeddedCues(ctx context.Context, ffmpegPath, input string, ordinal int, seek float64, out chan<- SubtitleCue) error {
	args := []string{"-hide_banner", "-loglevel", "error", "-nostdin"}
	if seek > 0 {
		args = append(args, "-ss", strconv.FormatFloat(seek, 'f', 3, 64))
	}
	args = append(args, playback.HTTPInputArgs(input)...)
	args = append(args,
		"-i", input,
		"-t", strconv.Itoa(previewSeconds),
		"-map", "0:s:"+strconv.Itoa(ordinal),
		"-c:s", "srt",
		"-flush_packets", "1",
		"-f", "srt", "pipe:1",
	)
	bin := ffmpegPath
	if bin == "" {
		bin = "ffmpeg"
	}
	cmd := fspath.CommandContext(ctx, bin, args...)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	offset := time.Duration(seek * float64(time.Second))
	readErr := readSRTBlocks(stdout, func(block []byte) bool {
		parsed, err := ParseCues(block)
		if err != nil {
			return true
		}
		for _, c := range parsed {
			c.Start += offset
			c.End += offset
			select {
			case out <- c:
			case <-ctx.Done():
				return false
			}
		}
		return true
	})
	waitErr := cmd.Wait()
	if readErr != nil {
		return readErr
	}
	return waitErr
}

// readSRTBlocks calls emit with each blank-line separated SRT block as soon as
// it is complete; emit returning false stops reading.
func readSRTBlocks(r io.Reader, emit func([]byte) bool) error {
	reader := bufio.NewReader(r)
	var block bytes.Buffer
	for {
		line, err := reader.ReadBytes('\n')
		blank := len(line) > 0 && len(bytes.TrimSpace(line)) == 0
		switch {
		case !blank:
			block.Write(line)
		case block.Len() > 0:
			if !emit(append([]byte(nil), block.Bytes()...)) {
				return nil
			}
			block.Reset()
		}
		if err != nil {
			if block.Len() > 0 {
				emit(block.Bytes())
			}
			if err == io.EOF {
				return nil
			}
			return err
		}
	}
}

// splitPreviewed fills in cues the embedded preview translated and returns
// them with the cues still to translate, in the given order.
func splitPreviewed(cues []SubtitleCue, previewed map[cueKey][]string) (done, remaining []SubtitleCue) {
	if len(previewed) == 0 {
		return nil, cues
	}
	for _, c := range cues {
		if lines, ok := previewed[keyOf(c)]; ok {
			c.Lines = lines
			done = append(done, c)
			continue
		}
		remaining = append(remaining, c)
	}
	return done, remaining
}
