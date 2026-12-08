package handlers

import (
	"context"
	"errors"
	"sort"
	"strings"

	"github.com/Silo-Server/silo-server/internal/subtitles"
)

// DavyFlix: FetchAISourceSubtitle downloads the best provider subtitle in
// language for a media file and returns its stored ID. The AI subtitle service
// uses it as a translation source when extracting an embedded track from a
// remote stream is slow. The download is stored like any other, so the next
// translation and the subtitle menu find it.
func (h *SubtitleSearchHandler) FetchAISourceSubtitle(ctx context.Context, fileID int, language string) (int, error) {
	if h == nil || h.manager == nil || h.mediaResolver == nil {
		return 0, errors.New("subtitle search is not configured")
	}
	resp, apiErr := h.searchAuthorizedSubtitles(ctx, fileID, []string{language}, false)
	if apiErr != nil {
		return 0, apiErr
	}
	results := aiSourceCandidates(resp, language)
	if len(results) == 0 {
		return 0, errors.New("no subtitle found")
	}
	var lastErr error
	for _, r := range results[:min(2, len(results))] {
		sub, err := h.downloadAuthorizedSubtitle(ctx, subtitles.DownloadRequest{
			ProviderName:    r.Provider,
			SubtitleID:      r.ID,
			MediaFileID:     fileID,
			Language:        r.Language,
			ReleaseName:     r.ReleaseName,
			Score:           r.Score,
			HearingImpaired: r.HearingImpaired,
		})
		if err == nil && sub != nil {
			return sub.ID, nil
		}
		lastErr = err
	}
	if lastErr == nil {
		lastErr = errors.New("subtitle download failed")
	}
	return 0, lastErr
}

// aiSourceCandidates orders text results like the clients' automatic pick:
// best match score, then not SDH, then most downloads.
func aiSourceCandidates(resp *subtitles.SearchResponse, language string) []subtitles.SubtitleResult {
	if resp == nil {
		return nil
	}
	want, _ := subtitles.NormalizeLanguageCode(language)
	var out []subtitles.SubtitleResult
	for _, r := range resp.Results {
		if got, _ := subtitles.NormalizeLanguageCode(r.Language); want != "" && got != want {
			continue
		}
		if !aiSourceTextFormat(r.Format) {
			continue
		}
		out = append(out, r)
	}
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Score != b.Score {
			return a.Score > b.Score
		}
		if a.HearingImpaired != b.HearingImpaired {
			return !a.HearingImpaired
		}
		return a.Downloads > b.Downloads
	})
	return out
}

func aiSourceTextFormat(format subtitles.SubtitleFormat) bool {
	switch strings.ToLower(string(format)) {
	case "", string(subtitles.FormatSRT), "subrip", subtitleFormatVTTV3, "webvtt":
		return true
	default:
		return false
	}
}
