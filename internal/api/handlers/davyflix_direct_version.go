package handlers

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	apimw "github.com/Silo-Server/silo-server/internal/api/middleware"
	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/davyflixstarts"
	"github.com/Silo-Server/silo-server/internal/logredact"
	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/remotestream"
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
	// davyflixDirectVersionTries bounds how many versions are opened,
	// davyflixDirectVersionAtOnce of them at the same time, and
	// davyflixDirectVersionBudget how long that may take together. After that
	// the conversion plays.
	davyflixDirectVersionTries  = 6
	davyflixDirectVersionAtOnce = 3
	davyflixDirectVersionBudget = 8 * time.Second
)

type davyflixOnlyThisVersionKey struct{}

// davyflixOnlyThisVersion reports a resolve that checks one version to see
// whether it may replace another. It reads the tracks of that version and no
// other. Upstream allows one check per start, which the default version has
// used by then, and plans every other version on what its listing says; for a
// listing that names no codec that is never a version the device plays as it
// is. It also leaves the title's sticky choice alone, because most of the
// checked versions are not the one that plays.
func davyflixOnlyThisVersion(ctx context.Context) bool {
	return ctx.Value(davyflixOnlyThisVersionKey{}) != nil
}

// davyflixOpenedVersion is a version whose tracks were read.
type davyflixOpenedVersion struct {
	version    *models.MediaFile
	file       *models.MediaFile
	provenance ProbeProvenance
	err        error
}

// davyflixOpenVersions reads the tracks of a few versions at the same time and
// hands each to the caller as soon as it is in. The channel holds them all, so
// the caller may leave early; abandonOthers then stops every version but one.
func (h *PlaybackHandler) davyflixOpenVersions(ctx context.Context, r *http.Request, versions []*models.MediaFile, profileID string) (opened <-chan davyflixOpenedVersion, abandonOthers func(keep *models.MediaFile)) {
	results := make(chan davyflixOpenedVersion, len(versions))
	abandons := make([]func(), len(versions))
	for i, version := range versions {
		abandoned := make(chan struct{})
		abandons[i] = sync.OnceFunc(func() { close(abandoned) })
		go func() {
			own := context.WithValue(remotestream.DavyFlixWithAbandon(ctx, abandoned), davyflixOnlyThisVersionKey{}, true)
			o := davyflixOpenedVersion{version: version}
			o.file, o.provenance, o.err = h.prepareVirtualAlternateFileV3(r.WithContext(withFreshVirtualPlayProbeBudget(own)), version, profileID, true)
			if o.err == nil && (o.file == nil || o.provenance != ProbeProvenanceVerified) {
				o.err = errDavyflixVersionUnchecked
			}
			results <- o
		}()
	}
	return results, func(keep *models.MediaFile) {
		for i, abandon := range abandons {
			if versions[i] != keep {
				abandon()
			}
		}
	}
}

var errDavyflixVersionUnchecked = errors.New("the tracks of this version could not be read")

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

	// planAs plans file alone and records in the search what came of it.
	planAs := func(file *models.MediaFile, provenance ProbeProvenance) (alternateCandidateV3, bool) {
		checked := davyflixstarts.CheckedVersion{Video: davyflixVideoFacts(playback.SourceDescriptorFromFileV3(file, -1)), Size: file.FileSize}
		defer func() { search.Checked = append(search.Checked, checked) }()
		candidateReq := req
		// Another release may not have the subtitle the viewer picked.
		if dropped, err := h.remapSubtitleSelectionV3(r.Context(), requestedFile, file, &candidateReq); err != nil || dropped {
			checked.Result = davyflixstarts.VersionLacksSubtitle
			return alternateCandidateV3{}, false
		}
		never := false
		candidateReq.AllowAlternateVersions = &never // only this version
		candidate, warnings := h.planStartV3(r, candidateReq, requestedFile, alternateBase, file, remapAudioIndexV3(requestedFile, file, audioIndex), settings, nil, profileID, provenance)
		candidate.request.AllowAlternateVersions = req.AllowAlternateVersions
		candidate.substitutionReason = substitutionReasonVersionNotPlayableV3
		switch result := candidate.result; {
		case result.Terminal != nil:
			checked.Result, checked.Detail = davyflixstarts.VersionUnplayable, result.Terminal.Reason
		case result.Plan == nil || len(warnings) > 0:
			checked.Result = davyflixstarts.VersionUnplayable
		case result.PlayMethod == playback.PlayTranscode:
			checked.Result, checked.Detail = davyflixstarts.VersionConverts, result.Plan.DecisionReason
		default:
			checked.Result = davyflixstarts.VersionPlays
			return candidate, true
		}
		return candidate, false
	}

	versions := davyflixDirectVersionOrder(planned.file, alternates, pref)
	search.Listed, search.Eligible = len(alternates), len(versions)
	ready, versions := h.davyflixCheckedVersion(r.Context(), versions, filter, planAs)
	if ready != nil {
		slog.InfoContext(r.Context(), "davyflix: start plays another checked version instead of converting", "component", "api",
			"file_id", planned.file.ID, "alternate_file_id", ready.file.ID, "duration_ms", time.Since(started).Milliseconds())
		return *ready
	}
	versions = versions[:min(len(versions), davyflixDirectVersionTries)]
	for batch := range slices.Chunk(versions, davyflixDirectVersionAtOnce) {
		if ctx.Err() != nil {
			break
		}
		search.Opened += len(batch)
		results, abandonOthers := h.davyflixOpenVersions(ctx, r, batch, profileID)
		for range batch {
			opened := <-results
			file, err := opened.file, opened.err
			if err == nil {
				err = preflightPlaybackFile(r.Context(), file, h.MissingMarker, h.EventsHub)
			}
			if err != nil {
				search.Checked = append(search.Checked, davyflixstarts.CheckedVersion{
					Size: opened.version.FileSize, Result: davyflixstarts.VersionUnavailable, Detail: davyflixVersionFailure(err),
				})
				slog.WarnContext(r.Context(), "davyflix: another version could not be checked", "component", "api",
					"file_id", opened.version.ID, "error", logredact.SanitizeURLError(err))
				continue
			}
			if !catalog.FileAllowedByAccess(file, filter) || !davyflixReplacesVersion(planned.file, file, pref) {
				search.Checked = append(search.Checked, davyflixstarts.CheckedVersion{
					Video: davyflixVideoFacts(playback.SourceDescriptorFromFileV3(file, -1)), Size: file.FileSize, Result: davyflixstarts.VersionWorse,
				})
				continue
			}
			if candidate, ok := planAs(file, opened.provenance); ok {
				abandonOthers(opened.version)
				slog.InfoContext(r.Context(), "davyflix: start plays another version instead of converting", "component", "api",
					"file_id", planned.file.ID, "alternate_file_id", file.ID, "opened", search.Opened,
					"video", davyflixVideoFacts(planned.result.Plan.Source), "duration_ms", time.Since(started).Milliseconds())
				return candidate
			}
		}
	}
	slog.InfoContext(r.Context(), "davyflix: start converts, no other version plays as it is", "component", "api",
		"file_id", planned.file.ID, "versions", search.Listed, "eligible", search.Eligible, "opened", search.Opened,
		"checked", search.Checked,
		"video", davyflixVideoFacts(planned.result.Plan.Source), "duration_ms", time.Since(started).Milliseconds())
	return planned
}

// davyflixCheckedVersion returns the first version whose tracks are known and
// that plays as it is: it starts at once, as a checked default version does.
// unknown are the versions still to be opened; a checked one that converts too
// is not among them.
func (h *PlaybackHandler) davyflixCheckedVersion(ctx context.Context, versions []*models.MediaFile, filter catalog.AccessFilter, planAs func(*models.MediaFile, ProbeProvenance) (alternateCandidateV3, bool)) (ready *alternateCandidateV3, unknown []*models.MediaFile) {
	for _, version := range versions {
		if version.ProbeUpdatedAt != nil {
			candidate, ok := planAs(version, ProbeProvenanceVerified)
			if !ok {
				continue
			}
			if davyflixRowReady(version) && catalog.FileAllowedByAccess(version, filter) &&
				preflightPlaybackFile(ctx, version, h.MissingMarker, h.EventsHub) == nil {
				return &candidate, nil
			}
		}
		unknown = append(unknown, version)
	}
	return nil, unknown
}

// davyflixVersionFailure names why a version could not be checked.
func davyflixVersionFailure(err error) string {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, errDavyflixVersionUnchecked):
		return "unreadable"
	}
	return "no_link"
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
