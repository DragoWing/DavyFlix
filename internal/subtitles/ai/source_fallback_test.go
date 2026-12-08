package ai

import (
	"context"
	"log/slog"
	"testing"
	"time"
)

func TestExtractWithFallbackUsesStoredSubtitleWhenDemuxIsSlow(t *testing.T) {
	saved := slowEmbeddedExtract
	slowEmbeddedExtract = 10 * time.Millisecond
	t.Cleanup(func() { slowEmbeddedExtract = saved })

	const stored = "1\n00:00:01,000 --> 00:00:02,000\nHello\n"
	newService := func(fallback SourceFallback) *Service {
		return &Service{
			logger: slog.Default(),
			store:  &timedSourceStore{data: []byte(stored)},
			lister: timedSourceLister{
				{ID: 1, Language: "en", Format: "srt", Provider: providerTranslated},
				{ID: 2, Language: "nl", Format: "srt", Provider: "opensubtitles"},
				{ID: 3, Language: "eng", Format: "srt", Provider: "opensubtitles"},
			},
			sourceFallback: fallback,
		}
	}
	slow := func(ctx context.Context) ([]byte, error) {
		<-ctx.Done()
		return nil, ctx.Err()
	}

	for _, tc := range []struct {
		name     string
		language string
		extract  func(context.Context) ([]byte, error)
		fallback SourceFallback
		want     string
	}{
		{name: "fast demux wins", language: "en", extract: func(context.Context) ([]byte, error) { return []byte("demuxed"), nil }, want: "demuxed"},
		{name: "slow demux uses a stored subtitle in the language", language: "eng", extract: slow, want: stored},
		{name: "slow demux without a stored match asks the providers", language: "de", extract: slow,
			fallback: func(_ context.Context, _ int, language string) (int, error) {
				if language != "de" {
					t.Errorf("fallback language = %q", language)
				}
				return 7, nil
			}, want: stored},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			data, err := newService(tc.fallback).extractWithFallback(ctx, 1, tc.language, tc.extract)
			if err != nil || string(data) != tc.want {
				t.Fatalf("got %q, %v; want %q", data, err, tc.want)
			}
		})
	}
}
