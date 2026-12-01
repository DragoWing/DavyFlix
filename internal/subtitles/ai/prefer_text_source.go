package ai

import (
	"context"
	"strings"

	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/subtitles"
)

// DavyFlix: a transcribe-and-translate request (audio → Whisper → text model)
// is answered from an existing text subtitle when the file has one. Translating
// text takes seconds and is more accurate than transcribing the audio first, so
// every client (web, Android TV) gets the fast route without choosing it.

// textSourceCandidate is one translatable subtitle in the AI service's
// combined source order: external sidecars, then embedded tracks, then
// downloaded subtitles.
type textSourceCandidate struct {
	index    int
	language string
	forced   bool
}

// preferTextSource rewrites a transcribe_translate request into a translate
// request on the best text subtitle, and reports whether it did.
func (s *Service) preferTextSource(ctx context.Context, req *JobRequest) bool {
	if req.Kind != JobKindTranscribeTranslate {
		return false
	}
	candidates := s.textSourceCandidates(ctx, req.MediaFileID)
	best, ok := pickTextSource(candidates, req.TargetLanguage)
	if !ok {
		return false
	}
	req.Kind = JobKindTranslate
	req.SourceIndex = best.index
	req.SourceLanguage = normalizeOptionalLanguageCode(best.language)
	return true
}

func (s *Service) textSourceCandidates(ctx context.Context, mediaFileID int) []textSourceCandidate {
	if s.files == nil {
		return nil
	}
	file, err := s.files.GetByID(ctx, mediaFileID)
	if err != nil || file == nil {
		return nil
	}
	var out []textSourceCandidate
	for i, ext := range file.ExternalSubtitles {
		if isParsableTextFormat(ext.Format) {
			out = append(out, textSourceCandidate{index: i, language: ext.Language, forced: ext.Forced})
		}
	}
	base := len(file.ExternalSubtitles)
	for i, track := range file.SubtitleTracks {
		if !playback.NeedsBurnIn(track.Codec) {
			out = append(out, textSourceCandidate{index: base + i, language: track.Language, forced: track.Forced})
		}
	}
	if s.lister == nil {
		return out
	}
	base += len(file.SubtitleTracks)
	downloaded, err := s.lister.ListDownloadedSubtitles(ctx, mediaFileID)
	if err != nil {
		return out
	}
	for i, dl := range downloaded {
		if isParsableTextFormat(string(dl.Format)) {
			out = append(out, textSourceCandidate{index: base + i, language: dl.Language})
		}
	}
	return out
}

// pickTextSource chooses the subtitle to translate: a full (not forced) track,
// English first, then any known language, then an unlabelled one. A track
// already in the target language is never a source; forced tracks only cover
// foreign-language lines, so they are skipped.
func pickTextSource(candidates []textSourceCandidate, targetLanguage string) (textSourceCandidate, bool) {
	target := languageKey(targetLanguage)
	best, bestRank := textSourceCandidate{}, -1
	for _, c := range candidates {
		if c.forced {
			continue
		}
		lang := languageKey(c.language)
		if target != "" && lang == target {
			continue
		}
		rank := 2 // a known language
		switch lang {
		case "en":
			rank = 3
		case "":
			rank = 1
		}
		if rank > bestRank {
			best, bestRank = c, rank
		}
	}
	return best, bestRank > 0
}

func languageKey(language string) string {
	language = strings.TrimSpace(language)
	if language == "" || strings.EqualFold(language, "und") {
		return ""
	}
	if code, err := subtitles.NormalizeLanguageCode(language); err == nil {
		return code
	}
	return strings.ToLower(language)
}
