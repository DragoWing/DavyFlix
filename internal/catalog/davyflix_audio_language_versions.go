package catalog

// DavyFlix: the default version of a title with virtual (AIOStreams) versions
// is one in the profile's preferred audio language. Clients play the default
// version unless the viewer picks another, so this is what makes "Auto" choose
// the German dub for a profile that prefers German audio. Local files keep
// their positions; a viewer's own selection still wins (chooseDefaultVariantVersion).

import (
	"context"
	"sort"
	"strings"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/virtuallibrary/stream"
)

// attachAudioLanguageRanks stamps each virtual version with its rank for the
// preferred audio language. Nothing is stamped when the profile has no
// preference or no virtual version carries the language, so the order stays
// as it was and the best original release remains the default.
func (s *DetailService) attachAudioLanguageRanks(ctx context.Context, versions []FileVersion, files []*models.MediaFile, resolver *audioPrefResolver) {
	if len(versions) < 2 || resolver == nil || !resolver.valid {
		return
	}
	byID := make(map[int]*models.MediaFile, len(files))
	for _, f := range files {
		if f != nil {
			byID[f.ID] = f
		}
	}
	ranks := make(map[int]int, len(versions))
	anyMatch := false
	for i := range versions {
		f := byID[versions[i].FileID]
		if f == nil || f.ResolvedVirtualProvenance() == models.VirtualProvenanceLocal {
			continue
		}
		preferred := resolver.audioLanguage(ctx, f.MediaFolderID)
		if strings.TrimSpace(preferred) == "" {
			continue
		}
		original := resolver.originalLanguage(ctx)
		if playback.IsOriginalLanguagePreference(preferred) {
			preferred = original
		}
		if stream.AudioLanguageBase(preferred) == "" {
			continue
		}
		rank := int(stream.PreferredAudioLanguageRank(versionAudioLanguageEvidence(versions[i]), preferred, original))
		ranks[i] = rank
		if rank == int(stream.AudioLanguageMatch) {
			anyMatch = true
		}
	}
	if !anyMatch {
		return
	}
	for i, rank := range ranks {
		r := rank
		versions[i].audioLanguageRank = &r
	}
}

func versionAudioLanguageEvidence(v FileVersion) stream.AudioLanguageEvidence {
	evidence := stream.AudioLanguageEvidence{
		Probed: v.ProbedAt != nil,
		Texts:  []string{v.EditionRaw, v.ReleaseName, v.FileName},
	}
	for _, track := range v.AudioTracks {
		if language := strings.TrimSpace(track.Language); language != "" {
			evidence.Languages = append(evidence.Languages, language)
		}
		evidence.Languages = append(evidence.Languages, track.Languages...)
		if !evidence.Probed {
			evidence.Texts = append(evidence.Texts, track.Title, track.EmbeddedTitle)
		}
	}
	if len(v.AudioTracks) > 1 && evidence.Probed {
		evidence.MultiAudio = true
	}
	return evidence
}

// preferAudioLanguageVersionOrder stably reorders the ranked (virtual)
// versions by audio-language rank, leaving every other version in its slot,
// the same way preserveProviderVersionOrder treats provider rows.
func preferAudioLanguageVersionOrder(versions []FileVersion) {
	var ranked []FileVersion
	for _, version := range versions {
		if version.audioLanguageRank != nil {
			ranked = append(ranked, version)
		}
	}
	if len(ranked) < 2 {
		return
	}
	sort.SliceStable(ranked, func(i, j int) bool { return *ranked[i].audioLanguageRank < *ranked[j].audioLanguageRank })
	next := 0
	for i := range versions {
		if versions[i].audioLanguageRank != nil {
			versions[i] = ranked[next]
			next++
		}
	}
}
