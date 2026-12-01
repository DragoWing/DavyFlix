package ai

import "context"

// DavyFlix: readiness reasons let the player say which admin setting keeps
// AI subtitles off, instead of one generic "switched off" message.
const (
	ReasonDisabled      = "disabled"       // the Features toggle is off
	ReasonNoProvider    = "no_provider"    // no provider is selected for the capability
	ReasonNoModel       = "no_model"       // the provider is selected but no model is set
	ReasonProviderError = "provider_error" // the provider settings could not be read
)

// TranslateBlocker returns why subtitle translation cannot run, or "" when it can.
func (s *Service) TranslateBlocker(ctx context.Context) string {
	cfg := s.config()
	if !cfg.TranslateEnabled {
		return ReasonDisabled
	}
	if cfg.TextConfigSource == nil {
		if !cfg.Configured {
			return ReasonNoProvider
		}
		if cfg.ChatModel == "" {
			return ReasonNoModel
		}
		return ""
	}
	text, err := cfg.TextConfigSource(ctx)
	switch {
	case err != nil:
		return ReasonProviderError
	case text.ChatModel == "":
		return ReasonNoModel
	case !text.TextConfigured():
		return ReasonNoProvider
	}
	return ""
}

// TranscribeBlocker returns why audio transcription cannot run, or "" when it can.
func (s *Service) TranscribeBlocker() string {
	cfg := s.config()
	switch {
	case !cfg.TranscribeEnabled:
		return ReasonDisabled
	case !cfg.SpeechConfigured || s.transcriber == nil:
		return ReasonNoProvider
	case cfg.ASRModel == "":
		return ReasonNoModel
	}
	return ""
}
