package handlers

import (
	"cmp"
	"context"
	"errors"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/Silo-Server/silo-server/internal/catalog"
	"github.com/Silo-Server/silo-server/internal/logredact"
	"github.com/Silo-Server/silo-server/internal/models"
)

// DavyFlix: prepare a title before the viewer presses Play.
//
// A start of a virtual title pays for three things: listing the provider's
// streams, the debrid service's download link, and ffprobe. All three can run
// earlier. The listing is the discovery service's work; this file does the
// other two for the title's default version, the one a neutral start plays.
// The queue that decides which titles are prepared is
// internal/apiv2/davyflix_prepare.go.

// davyflixProbeWaitTurn is how often a preparation retries for a free
// background probe slot.
const davyflixProbeWaitTurn = time.Second

const davyflixPrepareTrigger = "davyflix:prepare"

// davyflixOpenLinkTimeout bounds opening a download link and reading the parts
// a start needs.
const davyflixOpenLinkTimeout = 45 * time.Second

// davyflixDVOnlyProfile is the Dolby Vision profile without a picture other
// devices can show.
const davyflixDVOnlyProfile = 5

// errDavyFlixLinkRefused reports a provider that answered with an error, or
// with an error video, instead of the prepared release.
var errDavyFlixLinkRefused = errors.New("provider refused the prepared stream")

type davyflixOpenedTitleKey struct{}

// DavyFlixOpenedTitle marks the preparation of a title the viewer opened. It
// may also use the check slot of versions that were picked, so it does not wait
// behind the cards of the home screen.
func DavyFlixOpenedTitle(ctx context.Context) context.Context {
	return context.WithValue(ctx, davyflixOpenedTitleKey{}, true)
}

// DavyFlixDefaultVersionProbed reports whether the title's default version is
// virtual and already carries probed tracks, so a start needs no listing and no
// probe. virtual is false for a title whose default version is a local file.
func (h *PlaybackHandler) DavyFlixDefaultVersionProbed(ctx context.Context, contentID string, filter catalog.AccessFilter) (probed, virtual bool) {
	row := h.davyflixDefaultRow(ctx, contentID, filter)
	if row == nil {
		return false, false
	}
	return davyflixRowReady(row), true
}

// DavyFlixProbeStoredVersion probes the title's version as an earlier listing
// stored it, without waiting for a new one: a start does no more than that
// either. It returns false at once when no listing stored a stream yet.
func (h *PlaybackHandler) DavyFlixProbeStoredVersion(ctx context.Context, contentID string, filter catalog.AccessFilter) bool {
	row := h.davyflixDefaultRow(ctx, contentID, filter)
	if row == nil || virtualPersistedSelectedProbeCandidate(row) == nil {
		return false
	}
	filter.SelectedFileID = row.ID
	return h.DavyFlixProbeDefaultVersion(ctx, contentID, filter)
}

// DavyFlixProbeDefaultVersion probes the title's default version and waits for
// the result. It joins a probe the discovery already started for that title and
// otherwise waits for a background slot, so preparations of cards never take the
// slot reserved for a version the viewer just picked.
func (h *PlaybackHandler) DavyFlixProbeDefaultVersion(ctx context.Context, contentID string, filter catalog.AccessFilter) bool {
	if h == nil || h.DefaultProbeTarget == nil ||
		(h.VirtualPlaybackSourceProber == nil && h.VirtualPlaybackSourceProberWithHeaders == nil) {
		return false
	}
	// The discovery's own chain runs under the unselected key.
	h.davyflixWaitForChain(ctx, contentID+"\x000")
	row := h.davyflixDefaultRow(ctx, contentID, filter)
	if row == nil {
		return false
	}
	if davyflixRowReady(row) {
		return true
	}
	filter.SelectedFileID = row.ID
	key := contentID + "\x00" + strconv.Itoa(row.ID)
	for {
		release, refusal, live := h.defaultProbeChains.acquire(key, false)
		if refusal == defaultProbeChainRefusalCapacity && ctx.Value(davyflixOpenedTitleKey{}) != nil {
			release, refusal, live = h.defaultProbeChains.acquire(key, true)
		}
		switch refusal {
		case defaultProbeChainRefusalNone:
			return h.davyflixRunProbe(ctx, contentID, filter, release)
		case defaultProbeChainRefusalLive:
			select {
			case <-live:
				return davyflixRowReady(h.davyflixDefaultRow(ctx, contentID, filter))
			case <-ctx.Done():
				return false
			}
		default:
			select {
			case <-time.After(davyflixProbeWaitTurn):
			case <-ctx.Done():
				return false
			}
		}
	}
}

func (h *PlaybackHandler) davyflixRunProbe(ctx context.Context, contentID string, filter catalog.AccessFilter, release func()) bool {
	defer release()
	// The empty source only satisfies the hand-off: with a selected file the
	// chain probes that row's own stored candidate.
	outcome, _ := h.runFileProbeChain(ctx, contentID, &models.MediaFile{}, nil, filter, davyflixPrepareTrigger, false)
	return outcome == probeOutcomeVerified
}

// DavyFlixOpenDefaultLink makes the provider produce the download link of the
// title's probed version and reads the parts a start needs (the head, the index
// and the place to resume) into the stream relay. The start and its seeks then
// go straight to that link, and its first reads need no provider at all. An
// error means the provider no longer serves this release.
func (h *PlaybackHandler) DavyFlixOpenDefaultLink(ctx context.Context, contentID string, filter catalog.AccessFilter) error {
	row := h.davyflixDefaultRow(ctx, contentID, filter)
	if row == nil || h.RemoteStreamRelay == nil {
		return nil
	}
	if err := h.davyflixOpenLink(ctx, contentID, row, filter); err != nil {
		return err
	}
	h.davyflixPrepareDirectVersion(ctx, contentID, row, filter)
	return nil
}

// davyflixPrepareDirectVersion also readies the version a device without Dolby
// Vision gets, when row is one it can't show (davyflix_direct_version.go). A
// start would otherwise check those versions while the viewer waits.
func (h *PlaybackHandler) davyflixPrepareDirectVersion(ctx context.Context, contentID string, row *models.MediaFile, filter catalog.AccessFilter) {
	if row.PrimaryDVProfile() != davyflixDVOnlyProfile {
		return
	}
	alternates, err := h.findAlternateFiles(ctx, row, filter)
	if err != nil {
		return
	}
	pref := h.virtualAudioLanguagePreferenceFor(ctx, filter.UserID, filter.ProfileID, "", row)
	versions := davyflixDirectVersionOrder(row, alternates, pref)
	for _, version := range versions[:min(len(versions), davyflixDirectVersionAtOnce)] {
		own := filter
		own.SelectedFileID = version.ID
		if !h.DavyFlixProbeDefaultVersion(ctx, contentID, own) {
			continue
		}
		checked := h.davyflixDefaultRow(ctx, contentID, own)
		if checked == nil || checked.ID != version.ID || checked.PrimaryDVProfile() == davyflixDVOnlyProfile ||
			!davyflixReplacesVersion(row, checked, pref) {
			continue
		}
		if h.davyflixOpenLink(ctx, contentID, checked, own) == nil {
			return
		}
	}
}

// davyflixOpenLink opens the link of one version and reads what a start needs.
func (h *PlaybackHandler) davyflixOpenLink(ctx context.Context, contentID string, row *models.MediaFile, filter catalog.AccessFilter) error {
	cand := virtualPersistedSelectedProbeCandidate(row)
	if cand == nil {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, davyflixOpenLinkTimeout)
	defer cancel()
	source, headers, ok := h.virtualChainProbeURL(ctx, row, *cand, filter)
	if !ok {
		return errDavyFlixLinkRefused
	}
	register := h.RemoteStreamRelay.RegisterWithHeaders
	if h.AllowPrivateStreams != nil && h.AllowPrivateStreams(effectiveVirtualOwner(0, row.VirtualOwnerInstallationID)) {
		register = h.RemoteStreamRelay.RegisterInsecureWithHeaders
	}
	relayURL, release, err := register(ctx, source, headers)
	if err != nil {
		return err
	}
	defer release()
	if err := h.RemoteStreamRelay.DavyFlixWarm(ctx, relayURL, h.davyflixResumeStarts(ctx, contentID, filter)); err != nil {
		slog.DebugContext(ctx, "davyflix: prepared link could not be opened", "component", "api",
			contentIDKey, contentID, "error", logredact.SanitizeURLError(err))
		return errDavyFlixLinkRefused
	}
	return nil
}

// davyflixResumeRewind is how far before the resume point the apps start
// (DefaultResumeRewindSeconds), for positions from davyflixResumeRewindFrom on.
const (
	davyflixResumeRewind     = 7
	davyflixResumeRewindFrom = 30
)

// davyflixResumeStarts are the positions, in seconds, a resumed start may open:
// the apps go back a few seconds, the website does not.
func (h *PlaybackHandler) davyflixResumeStarts(ctx context.Context, contentID string, filter catalog.AccessFilter) []float64 {
	if h.StoreProvider == nil || filter.UserID == 0 || filter.ProfileID == "" {
		return nil
	}
	store, err := h.StoreProvider.ForUser(ctx, filter.UserID)
	if err != nil {
		return nil
	}
	progress, err := store.GetProgress(ctx, filter.ProfileID, contentID)
	if err != nil || progress == nil || progress.Completed || progress.PositionSeconds <= 0 {
		return nil
	}
	at := progress.PositionSeconds
	if at < davyflixResumeRewindFrom {
		return []float64{at}
	}
	return []float64{at - davyflixResumeRewind, at}
}

// davyflixDefaultRow reads the version a neutral start plays, or nil when the
// title has none or it is a local file.
func (h *PlaybackHandler) davyflixDefaultRow(ctx context.Context, contentID string, filter catalog.AccessFilter) *models.MediaFile {
	if h == nil || h.DefaultProbeTarget == nil || contentID == "" {
		return nil
	}
	ctx = context.WithValue(ctx, davyflixListedVersionKey{}, true)
	row, err := h.DefaultProbeTarget.DefaultVirtualProbeTarget(ctx, contentID, filter)
	if err != nil || row == nil || !isVirtualPlaybackFile(row) {
		return nil
	}
	return row
}

type davyflixListedVersionKey struct{}

// davyflixListedVersion returns the listed release that selected stands for. A
// title whose streams were never searched only has placeholders, one per
// quality, and a client that opened it then keeps naming the placeholder after
// the search. It holds no stream to check; a start plays the first release
// listed under it. Only the preparation asks for this.
func davyflixListedVersion(ctx context.Context, versions []catalog.FileVersion, selected int) int {
	if ctx.Value(davyflixListedVersionKey{}) == nil {
		return selected
	}
	at := slices.IndexFunc(versions, func(v catalog.FileVersion) bool { return v.FileID == selected })
	if at < 0 || !strings.HasPrefix(versions[at].FilePath, "virtual:") || virtualResultCandidateID(versions[at].FilePath) != "" {
		return selected
	}
	placeholder, first := virtualPlaybackNeutralKey(versions[at].FilePath), 0
	for _, version := range versions {
		if version.Failed || virtualResultCandidateID(version.FilePath) == "" {
			continue
		}
		if virtualPlaybackNeutralKey(version.FilePath) == placeholder {
			return version.FileID
		}
		if first == 0 {
			first = version.FileID
		}
	}
	return cmp.Or(first, selected)
}

// DavyFlixPreparedFile is the version that filter's title is prepared with, or 0.
func (h *PlaybackHandler) DavyFlixPreparedFile(ctx context.Context, contentID string, filter catalog.AccessFilter) int {
	if row := h.davyflixDefaultRow(ctx, contentID, filter); row != nil {
		return row.ID
	}
	return 0
}

// davyflixRowReady mirrors the gate of the start's fast path: complete probe
// evidence and no active failure verdict.
func davyflixRowReady(row *models.MediaFile) bool {
	return row != nil && row.ProbeUpdatedAt != nil &&
		virtualResultCandidateID(strings.TrimSpace(row.FilePath)) != "" &&
		completeVirtualVideoEvidenceV3(row) &&
		completeVirtualAudioEvidenceV3(row) &&
		completeVirtualContainerEvidenceV3(row) &&
		p0PinSuspectReason(row, time.Now()) == ""
}

func (h *PlaybackHandler) davyflixWaitForChain(ctx context.Context, key string) {
	for h.defaultProbeChains.isLive(key) {
		select {
		case <-time.After(davyflixProbeWaitTurn / 4):
		case <-ctx.Done():
			return
		}
	}
}
