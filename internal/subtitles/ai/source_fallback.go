package ai

import (
	"context"
	"fmt"
	"time"

	"github.com/Silo-Server/silo-server/internal/subtitles"
)

// DavyFlix: an embedded track of a remote stream (AIOStreams, relayed or
// remuxed) is read by demuxing the stream, which can take minutes on a large
// MKV. When that has not finished within slowEmbeddedExtract, the translation
// starts from a text subtitle in the same language instead: one already stored
// for the file, or the best match the subtitle providers have. The demux keeps
// running and wins if it finishes before the fallback.

var slowEmbeddedExtract = 2 * time.Second

// SourceFallback downloads the best provider subtitle in language for a media
// file and returns the stored subtitle's ID.
type SourceFallback func(ctx context.Context, mediaFileID int, language string) (int, error)

// SetSourceFallback sets the provider search used when an embedded source is
// slow to extract. Call it before Recover.
func (s *Service) SetSourceFallback(fallback SourceFallback) {
	s.sourceFallback = fallback
}

type extractResult struct {
	data []byte
	err  error
}

// extractWithFallback runs extract and, when it is still busy after
// slowEmbeddedExtract, races it against a text subtitle in language.
func (s *Service) extractWithFallback(
	ctx context.Context,
	mediaFileID int,
	language string,
	extract func(context.Context) ([]byte, error),
) ([]byte, error) {
	if s.sourceFallback == nil && s.lister == nil {
		return extract(ctx)
	}
	extracted := make(chan extractResult, 1)
	go func() {
		data, err := extract(ctx)
		extracted <- extractResult{data: data, err: err}
	}()
	timer := time.NewTimer(slowEmbeddedExtract)
	defer timer.Stop()
	select {
	case r := <-extracted:
		return r.data, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
	}

	fallback := make(chan extractResult, 1)
	go func() {
		data, err := s.fallbackSource(ctx, mediaFileID, language)
		fallback <- extractResult{data: data, err: err}
	}()
	select {
	case r := <-extracted:
		return r.data, r.err
	case r := <-fallback:
		if r.err == nil && len(r.data) > 0 {
			s.logger.InfoContext(ctx, "subtitle ai: slow embedded source, translating a text subtitle instead",
				"media_file", mediaFileID, "language", language)
			return r.data, nil
		}
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case r := <-extracted:
		return r.data, r.err
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}

// fallbackSource returns a stored text subtitle in language that is not AI
// output, or else downloads one from the providers.
func (s *Service) fallbackSource(ctx context.Context, mediaFileID int, language string) ([]byte, error) {
	want := normalizeOptionalLanguageCode(language)
	if want == "" {
		return nil, fmt.Errorf("source language unknown")
	}
	if s.lister != nil {
		list, err := s.lister.ListDownloadedSubtitles(ctx, mediaFileID)
		if err == nil {
			for _, dl := range list {
				if dl.Provider == providerTranslated || dl.Provider == providerTranscribed {
					continue
				}
				if normalizeOptionalLanguageCode(dl.Language) != want || !isParsableTextFormat(string(dl.Format)) {
					continue
				}
				if data, err := s.storedSubtitleBytes(ctx, dl.ID); err == nil {
					return data, nil
				}
			}
		}
	}
	if s.sourceFallback == nil {
		return nil, fmt.Errorf("no subtitle providers")
	}
	id, err := s.sourceFallback(ctx, mediaFileID, want)
	if err != nil {
		return nil, err
	}
	return s.storedSubtitleBytes(ctx, id)
}

func (s *Service) storedSubtitleBytes(ctx context.Context, id int) ([]byte, error) {
	source, data, err := s.store.GetSubtitleContent(ctx, id)
	if err != nil {
		return nil, err
	}
	return subtitles.DeliveryBytes(source, data)
}
