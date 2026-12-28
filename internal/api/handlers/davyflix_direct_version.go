package handlers

import (
	"cmp"
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/davyflixstarts"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/virtuallibrary/stream"
)

// DavyFlix: an automatic start does not convert a film when the provider also
// offers it in a form the device plays as it is.
//
// A provider lists several releases of one resolution. The default can be one
// the device can't show, such as Dolby Vision without an HDR10 base layer on a
// phone without Dolby Vision. Upstream then converts the picture: the first
// picture of a 4K film takes long to arrive, and the quality is lower. Another
// version is only tried when the first can't be played at all.
//
// The replacement has the same resolution and is no worse for the preferred
// audio language. A version the viewer picked is never replaced.

const (
	// davyflixDirectVersionTries bounds how many versions are opened, and
	// davyflixDirectVersionBudget how long that may take together. After that
	// the conversion plays.
	davyflixDirectVersionTries  = 5
	davyflixDirectVersionBudget = 8 * time.Second
)

// davyflixPreferDirectVersion returns a plan for another version when planned
// would convert the picture only because of the version, else planned.
func (h *PlaybackHandler) davyflixPreferDirectVersion(r *http.Request, req playback.StartRequestV3, planned alternateCandidateV3, requestedFile, alternateBase *models.MediaFile, audioIndex int, settings playback.PlannerSettingsV3, profileID string) alternateCandidateV3 {
	if !h.DavyFlixProbeBeforeStart || !isVirtualPlaybackFile(planned.file) || !davyflixConvertsForDevice(req, planned.result) {
		return planned
	}
	// Admin shows why a start converted.
	search := davyflixstarts.VersionSearch{}
	defer func() { davyflixstarts.SearchedVersions(r.Context(), search) }()
	if !startAllowsAlternateFileV3(req) {
		search.Picked = true
		return planned
	}
	filter := requestAccessFilter(r)
	alternates, err := h.findAlternateFilesOrdered(r.Context(), alternateBase, filter, alternateOrderingForClient(req.Capabilities))
	if err != nil {
		return planned
	}
	pref := h.virtualAudioLanguagePreferenceFor(r.Context(), apimw.GetUserID(r.Context()), profileID, requestDeviceID(r), planned.file)
	started := time.Now()
	ctx, cancel := context.WithTimeout(r.Context(), davyflixDirectVersionBudget)
	defer cancel()

	planAs := func(file *models.MediaFile, provenance ProbeProvenance) (alternateCandidateV3, bool) {
		candidateReq := req
		// Another release may not have the subtitle the viewer picked.
		if dropped, err := h.remapSubtitleSelectionV3(r.Context(), requestedFile, file, &candidateReq); err != nil || dropped {
			return alternateCandidateV3{}, false
		}
		never := false
		candidateReq.AllowAlternateVersions = &never // only this version
		candidate, warnings := h.planStartV3(r, candidateReq, requestedFile, alternateBase, file, remapAudioIndexV3(requestedFile, file, audioIndex), settings, nil, profileID, provenance)
		candidate.request.AllowAlternateVersions = req.AllowAlternateVersions
		candidate.substitutionReason = substitutionReasonVersionNotPlayableV3
		return candidate, candidate.result.Terminal == nil && candidate.result.Plan != nil && len(warnings) == 0 &&
			candidate.result.PlayMethod != playback.PlayTranscode
	}

	versions := davyflixDirectVersionOrder(planned.file, alternates, pref)
	search.Listed, search.Eligible = len(alternates), len(versions)
	tries := 0
	for _, alternate := range versions {
		if alternate.ProbeUpdatedAt != nil {
			// Its tracks are known: don't open a version that converts too.
			if _, ok := planAs(alternate, ProbeProvenanceVerified); !ok {
				continue
			}
		}
		if tries == davyflixDirectVersionTries || ctx.Err() != nil {
			break
		}
		tries++
		search.Opened = tries
		file, provenance, err := h.prepareVirtualAlternateFileV3(r.WithContext(ctx), alternate, profileID, true)
		if err != nil || file == nil || !catalog.FileAllowedByAccess(file, filter) ||
			!davyflixReplacesVersion(planned.file, file, pref) ||
			preflightPlaybackFile(r.Context(), file, h.MissingMarker, h.EventsHub) != nil {
			continue
		}
		if candidate, ok := planAs(file, provenance); ok {
			slog.InfoContext(r.Context(), "davyflix: start plays another version instead of converting", "component", "api",
				"file_id", planned.file.ID, "alternate_file_id", file.ID, "tries", tries,
				"video", davyflixVideoFacts(planned.result.Plan.Source), "duration_ms", time.Since(started).Milliseconds())
			return candidate
		}
	}
	slog.InfoContext(r.Context(), "davyflix: start converts, no other version plays as it is", "component", "api",
		"file_id", planned.file.ID, "versions", len(alternates), "eligible", len(versions), "tries", tries,
		"video", davyflixVideoFacts(planned.result.Plan.Source), "duration_ms", time.Since(started).Milliseconds())
	return planned
}

// davyflixConvertsForDevice reports a plan that re-encodes the picture because
// the device can't play this version. A lower quality the viewer or the
// connection asked for, and a subtitle drawn into the picture, are other
// reasons: another version would be converted as well.
func davyflixConvertsForDevice(req playback.StartRequestV3, result playback.PlannerResultV3) bool {
	return result.Terminal == nil && result.Plan != nil && result.PlayMethod == playback.PlayTranscode &&
		!strings.EqualFold(result.TargetVideoCodec, "copy") && !result.SubtitleBurnIn &&
		!playback.ResolveQualityPolicyV3(req, result.Plan.Source).RequiresTranscode
}

// davyflixDirectVersionOrder lists the versions that may replace current. Those
// with known tracks come first, because they need no check, then the ones that
// name the preferred audio language, then the ones closest in size. A release
// that names Dolby Vision but no HDR10 comes last.
func davyflixDirectVersionOrder(current *models.MediaFile, alternates []*models.MediaFile, pref virtualAudioLanguagePreference) []*models.MediaFile {
	versions := slices.DeleteFunc(slices.Clone(alternates), func(f *models.MediaFile) bool {
		return f == nil || f.ID == current.ID || !isVirtualPlaybackFile(f) || f.FailedAt != nil || !davyflixReplacesVersion(current, f, pref)
	})
	group := func(f *models.MediaFile) int {
		switch {
		case f.ProbeUpdatedAt != nil:
			return 0
		case davyflixNamesOnlyDolbyVision(f):
			return 2
		}
		return 1
	}
	distance := func(f *models.MediaFile) int64 {
		if f.FileSize < current.FileSize {
			return current.FileSize - f.FileSize
		}
		return f.FileSize - current.FileSize
	}
	slices.SortStableFunc(versions, func(a, b *models.MediaFile) int {
		return cmp.Or(cmp.Compare(group(a), group(b)),
			cmp.Compare(davyflixFileAudioLanguageRank(a, pref), davyflixFileAudioLanguageRank(b, pref)),
			cmp.Compare(distance(a), distance(b)))
	})
	return versions
}

// davyflixReplacesVersion keeps the resolution and the audio language. The
// listing often names no language, so a version whose tracks are not known yet
// stays in unless it names only other languages; its check decides.
func davyflixReplacesVersion(current, candidate *models.MediaFile, pref virtualAudioLanguagePreference) bool {
	if resolutionRank(candidate.Resolution) != resolutionRank(current.Resolution) {
		return false
	}
	if !pref.active() {
		return true
	}
	rank := davyflixFileAudioLanguageRank(candidate, pref)
	return rank <= davyflixFileAudioLanguageRank(current, pref) ||
		candidate.ProbeUpdatedAt == nil && rank != stream.AudioLanguageOther
}

func davyflixFileAudioLanguageRank(f *models.MediaFile, pref virtualAudioLanguagePreference) stream.AudioLanguageRank {
	evidence := stream.AudioLanguageEvidence{
		Probed: f.ProbeUpdatedAt != nil,
		Texts:  []string{f.EditionRaw, f.ProviderReleaseName, f.ReleaseName},
	}
	for _, track := range f.AudioTracks {
		if track.Language != "" {
			evidence.Languages = append(evidence.Languages, track.Language)
		}
	}
	evidence.MultiAudio = evidence.Probed && len(f.AudioTracks) > 1
	return stream.PreferredAudioLanguageRank(evidence, pref.preferred, pref.original)
}

var (
	davyflixDolbyVisionName = regexp.MustCompile(`(?i)\b(dv|dovi|dolby[ ._-]?vision)\b`)
	davyflixHDRName         = regexp.MustCompile(`(?i)\bhdr(10)?(\+|plus)?`)
)

func davyflixNamesOnlyDolbyVision(f *models.MediaFile) bool {
	names := f.EditionRaw + "\n" + f.ProviderReleaseName + "\n" + f.ReleaseName
	return davyflixDolbyVisionName.MatchString(names) && !davyflixHDRName.MatchString(names)
}
