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
//
// A translate request with source_index -1 asks the server to pick that text
// subtitle itself. An embedded track wins over a sidecar or a downloaded
// subtitle in the same language: it is muxed with the video, so a translation
// of it is in sync, while an OpenSubtitles file can be timed for another release.

// textSourceCandidate is one translatable subtitle in the AI service's
// combined source order: external sidecars, then embedded tracks, then
// downloaded subtitles.
type textSourceCandidate struct {
	index    int
	language string
	forced   bool
	embedded bool
}

// preferTextSource rewrites a transcribe_translate request into a translate
// request on the best text subtitle, and reports whether it did.
func (s *Service) preferTextSource(ctx context.Context, req *JobRequest) bool {
	autoTranslate := req.Kind == JobKindTranslate && req.SourceIndex < 0
	if req.Kind != JobKindTranscribeTranslate && !autoTranslate {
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
			out = append(out, textSourceCandidate{index: base + i, language: track.Language, forced: track.Forced, embedded: true})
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
// English first, then any known language, then an unlabelled one; within each,
// an embedded track before a sidecar or download. A track already in the
// target language is never a source; forced tracks only cover foreign-language
// lines, so they are skipped.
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
		rank := 4 // a known language
		switch lang {
		case "en":
			rank = 6
		case "":
			rank = 2
		}
		if c.embedded {
			rank++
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
