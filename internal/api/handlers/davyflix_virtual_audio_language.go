package handlers

// DavyFlix: automatic virtual (AIOStreams) stream selection follows the
// profile's preferred audio language. See CLAUDE.md "Audiotaal bij
// AIOStreams-streams" and stream.PreferredAudioLanguageRank.

import (
	"context"
	"log/slog"
	"sort"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/settingsresolve"
	"github.com/Silo-Server/silo-server/internal/virtuallibrary/stream"
)

// virtualAudioLanguagePreference is the preferred audio language for one
// start and the title's original language.
type virtualAudioLanguagePreference struct {
	preferred string
	original  string
}

func (p virtualAudioLanguagePreference) active() bool {
	return stream.AudioLanguageBase(p.preferred) != ""
}

// virtualAudioLanguagePreferenceFor resolves playback.audio_language the way
// the start's audio track selection does (series, library, device and profile
// scopes; the "original" sentinel becomes the title's original language).
// Lookup failures return no preference: ordering then stays as it was.
func (h *PlaybackHandler) virtualAudioLanguagePreferenceFor(ctx context.Context, userID int, profileID, deviceID string, file *models.MediaFile) virtualAudioLanguagePreference {
	if h == nil || file == nil || h.StoreProvider == nil || profileID == "" || userID == 0 {
		return virtualAudioLanguagePreference{}
	}
	store, err := h.StoreProvider.ForUser(ctx, userID)
	if err != nil || store == nil {
		return virtualAudioLanguagePreference{}
	}
	rc := settingsresolve.Context{ProfileID: profileID, DeviceID: deviceID, LibraryIDs: []int{file.MediaFolderID}}
	if seriesID := h.playbackPreferenceKey(ctx, file); seriesID != "" {
		rc.SeriesIDs = []string{seriesID}
	}
	preferred, err := resolvedPlaybackAudioLanguage(ctx, store, rc)
	if err != nil {
		slog.WarnContext(ctx, "davyflix: audio language preference lookup failed; keeping stream order", "component", "api", "error", err)
		return virtualAudioLanguagePreference{}
	}
	original := h.resolveOriginalLanguage(ctx, file)
	if playback.IsOriginalLanguagePreference(preferred) {
		preferred = original
	}
	return virtualAudioLanguagePreference{preferred: preferred, original: original}
}

// virtualStreamAudioLanguageRank ranks one candidate for the preference.
func virtualStreamAudioLanguageRank(s VirtualPlaybackStream, pref virtualAudioLanguagePreference) stream.AudioLanguageRank {
	return stream.PreferredAudioLanguageRank(stream.AudioLanguageEvidence{
		Languages:  s.AudioLanguages,
		MultiAudio: s.IsMultiAudio,
		Texts:      []string{s.Label, s.ProviderReleaseName},
	}, pref.preferred, pref.original)
}

// preferVirtualStreamsByAudioLanguage stably moves candidates carrying the
// preferred audio language to the front, then MULTI releases that do not name
// their languages, then releases without language information, then releases
// in other languages only. Within a rank the incoming order (quality, device
// fit, probe evidence, accepted before rejected) is kept. When no candidate
// carries the language the order is unchanged: the best original release
// plays and the clients' automatic subtitles in the profile's language take
// over.
func preferVirtualStreamsByAudioLanguage(streams []VirtualPlaybackStream, pref virtualAudioLanguagePreference) []VirtualPlaybackStream {
	if len(streams) < 2 || !pref.active() {
		return streams
	}
	ranks := make([]stream.AudioLanguageRank, len(streams))
	anyMatch := false
	for i, candidate := range streams {
		ranks[i] = virtualStreamAudioLanguageRank(candidate, pref)
		if ranks[i] == stream.AudioLanguageMatch {
			anyMatch = true
		}
	}
	if !anyMatch {
		return streams
	}
	type ranked struct {
		stream VirtualPlaybackStream
		rank   stream.AudioLanguageRank
		// rejected keeps custom-format rejects behind accepted candidates of
		// the same language rank.
		rejected bool
	}
	ordered := make([]ranked, len(streams))
	for i, candidate := range streams {
		ordered[i] = ranked{stream: candidate, rank: ranks[i], rejected: candidate.Rejected}
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		if ordered[i].rank != ordered[j].rank {
			return ordered[i].rank < ordered[j].rank
		}
		return !ordered[i].rejected && ordered[j].rejected
	})
	out := make([]VirtualPlaybackStream, len(ordered))
	for i := range ordered {
		out[i] = ordered[i].stream
	}
	return out
}

// preferVirtualAudioLanguageForStart applies the preference to a fresh
// automatic start's candidate list.
//
// The start only tries the first maxAttempts candidates. When the preferred
// language fills that window, the best original candidate is kept as the last
// attempt, so a dead dub never leaves the start without a working stream.
func (h *PlaybackHandler) preferVirtualAudioLanguageForStart(ctx context.Context, userID int, profileID string, deviceID string, file *models.MediaFile, candidates []VirtualPlaybackStream, maxAttempts int) []VirtualPlaybackStream {
	if len(candidates) < 2 {
		return candidates
	}
	pref := h.virtualAudioLanguagePreferenceFor(ctx, userID, profileID, deviceID, file)
	ordered := keepOriginalVirtualCandidateWithinAttempts(preferVirtualStreamsByAudioLanguage(candidates, pref), candidates[0], maxAttempts)
	if pref.active() && len(ordered) > 0 && ordered[0].URI != candidates[0].URI {
		slog.InfoContext(ctx, "davyflix: virtual start prefers the profile's audio language",
			"component", "api", "file_id", file.ID, "audio_language", pref.preferred)
	}
	return ordered
}

// keepOriginalVirtualCandidateWithinAttempts makes sure original (the
// candidate that led before the language preference) is among the first
// maxAttempts entries of ordered. If it fell outside that window, it takes the
// last slot of the window and the rest keeps its order.
func keepOriginalVirtualCandidateWithinAttempts(ordered []VirtualPlaybackStream, original VirtualPlaybackStream, maxAttempts int) []VirtualPlaybackStream {
	if maxAttempts < 2 || len(ordered) <= maxAttempts {
		return ordered
	}
	at := -1
	for i := range ordered {
		if ordered[i].URI == original.URI {
			at = i
			break
		}
	}
	if at < maxAttempts {
		return ordered
	}
	out := make([]VirtualPlaybackStream, 0, len(ordered))
	out = append(out, ordered[:maxAttempts-1]...)
	out = append(out, ordered[at])
	out = append(out, ordered[maxAttempts-1:at]...)
	out = append(out, ordered[at+1:]...)
	return out
}
