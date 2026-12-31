package handlers

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/dialogue"
	"github.com/Silo-Server/silo-server/internal/logredact"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/subtitles"
)

// DavyFlix: the text of an earlier episode whose subtitles are not known, for
// the Watch Companion. See internal/dialogue/davyflix_online.go.

// onlineTextTries is how many provider subtitles one read downloads at most;
// providers count each against a daily limit.
const onlineTextTries = 2

var errNoOnlineText = errors.New("no subtitle provider offers the episode")

// OnlineTextAvailable implements dialogue.OnlineTexts.
func (h *SubtitleSearchHandler) OnlineTextAvailable() bool {
	return h != nil && h.manager != nil && h.mediaResolver != nil && len(h.manager.ProviderNames()) > 0
}

// OnlineText implements dialogue.OnlineTexts. It stores nothing, so the file
// gains no subtitle track and no synchronization runs.
func (h *SubtitleSearchHandler) OnlineText(ctx context.Context, file *models.MediaFile, language string, try func([]byte, subtitles.SubtitleFormat) error) error {
	meta, err := h.mediaResolver.GetMediaFileWithMetadata(ctx, file.ID)
	if err != nil {
		return fmt.Errorf("read the file's title: %w", err)
	}
	if meta == nil {
		return errNoOnlineText
	}
	found, apiErr := h.searchAuthorizedSubtitles(ctx, file.ID, []string{language}, false)
	if apiErr != nil {
		return apiErr
	}
	results := slices.DeleteFunc(slices.Clone(found.Results), func(r subtitles.SubtitleResult) bool {
		key, err := dialogue.LanguageKey(subtitles.NormalizeProviderLanguage(r.Provider, r.Language))
		return err != nil || key != language
	})
	// The order the players pick in: match, not for the hearing impaired,
	// downloads.
	slices.SortStableFunc(results, func(a, b subtitles.SubtitleResult) int {
		return cmp.Or(cmp.Compare(b.Score, a.Score), cmp.Compare(boolInt(a.HearingImpaired), boolInt(b.HearingImpaired)), cmp.Compare(b.Downloads, a.Downloads))
	})
	target := subtitles.DownloadTarget{Season: meta.Season, Episode: meta.Episode, EndEpisode: meta.EpisodeEnd}
	last := errNoOnlineText
	for _, r := range results[:min(len(results), onlineTextTries)] {
		data, format, err := h.manager.Fetch(ctx, subtitles.DownloadRequest{ProviderName: r.Provider, SubtitleID: r.ID, Target: target})
		if err == nil {
			err = try(data, format)
		}
		if err == nil {
			return nil
		}
		// Provider errors can quote a request URL with its key; the caller logs
		// and stores this one.
		last = errors.New(logredact.SanitizeText(logredact.SanitizeURLError(err).Error()))
		if ctx.Err() != nil {
			return ctx.Err()
		}
	}
	return last
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// offerOnlineText lets the recap of an episode read the earlier ones from a
// subtitle provider when their own subtitles are not known. The playing file is
// left out: its lines are matched to the playhead.
func (h *WatchCompanionHandler) offerOnlineText(ctx context.Context, playing catalog.DialogueFile, files []*models.MediaFile, offered map[int][]string) error {
	if playing.EpisodeID == "" {
		return nil
	}
	earlier := slices.DeleteFunc(slices.Clone(files), func(f *models.MediaFile) bool { return f.ID == playing.File.ID })
	return h.Lister.AddOnlineLanguages(ctx, earlier, offered)
}
