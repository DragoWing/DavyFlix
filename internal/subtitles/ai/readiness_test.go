package ai

import (
	"context"
	"errors"
	"testing"

	"github.com/Silo-Server/silo-server/internal/ai/llm"
)

// The status probe must name the setting that keeps each feature off, so the
// player can tell an admin what to fix instead of a generic "switched off".
func TestReadinessBlockers(t *testing.T) {
	text := func(cfg llm.Config, err error) func(context.Context) (llm.Config, error) {
		return func(context.Context) (llm.Config, error) { return cfg, err }
	}
	gemini := llm.Config{BaseURL: "https://example.invalid/v1beta/openai", ChatModel: "gemini-flash"}
	cases := []struct {
		name           string
		cfg            Config
		noTranscriber  bool
		wantTranslate  string
		wantTranscribe string
	}{
		{name: "both off", cfg: Config{}, wantTranslate: ReasonDisabled, wantTranscribe: ReasonDisabled},
		{name: "ready", cfg: Config{TranslateEnabled: true, TranscribeEnabled: true, SpeechConfigured: true, ASRModel: "whisper-1", TextConfigSource: text(gemini, nil)}},
		{name: "no text provider", cfg: Config{TranslateEnabled: true, TextConfigSource: text(llm.Config{ChatModel: "m"}, nil)}, wantTranslate: ReasonNoProvider, wantTranscribe: ReasonDisabled},
		{name: "no chat model", cfg: Config{TranslateEnabled: true, TextConfigSource: text(llm.Config{BaseURL: "x"}, nil)}, wantTranslate: ReasonNoModel, wantTranscribe: ReasonDisabled},
		{name: "text settings unreadable", cfg: Config{TranslateEnabled: true, TextConfigSource: text(llm.Config{}, errors.New("boom"))}, wantTranslate: ReasonProviderError, wantTranscribe: ReasonDisabled},
		{name: "no speech provider", cfg: Config{TranscribeEnabled: true, ASRModel: "whisper-1"}, wantTranslate: ReasonDisabled, wantTranscribe: ReasonNoProvider},
		{name: "no speech model", cfg: Config{TranscribeEnabled: true, SpeechConfigured: true}, wantTranslate: ReasonDisabled, wantTranscribe: ReasonNoModel},
		{name: "no transcriber wired", cfg: Config{TranscribeEnabled: true, SpeechConfigured: true, ASRModel: "whisper-1"}, noTranscriber: true, wantTranslate: ReasonDisabled, wantTranscribe: ReasonNoProvider},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			svc := &Service{}
			if !tc.noTranscriber {
				svc.transcriber = &chunkedTranscriber{}
			}
			svc.UpdateConfig(tc.cfg)
			ctx := context.Background()
			if got := svc.TranslateBlocker(ctx); got != tc.wantTranslate {
				t.Errorf("TranslateBlocker = %q, want %q", got, tc.wantTranslate)
			}
			if got := svc.TranscribeBlocker(); got != tc.wantTranscribe {
				t.Errorf("TranscribeBlocker = %q, want %q", got, tc.wantTranscribe)
			}
			// A feature with no blocker must be the one the status reports as ready.
			if (tc.wantTranslate == "") != svc.Enabled(ctx) || (tc.wantTranscribe == "") != svc.TranscribeEnabled() {
				t.Errorf("blockers disagree with Enabled=%v TranscribeEnabled=%v", svc.Enabled(ctx), svc.TranscribeEnabled())
			}
		})
	}
}
