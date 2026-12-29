package handlers

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Silo-Server/silo-server/internal/models"
	"github.com/Silo-Server/silo-server/internal/playback"
)

// readsVersionByURL reads the tracks of the version whose ID ends the URL; the
// stuck one never answers.
func readsVersionByURL(versions map[string]*models.MediaFile, stuck int) func(context.Context, string, *models.MediaFile) (*models.MediaFile, error) {
	return func(ctx context.Context, url string, _ *models.MediaFile) (*models.MediaFile, error) {
		for _, file := range versions {
			if !strings.HasSuffix(url, "?"+strconv.Itoa(file.ID)) {
				continue
			}
			if file.ID == stuck {
				<-ctx.Done()
				return nil, ctx.Err()
			}
			read := *file
			return &read, nil
		}
		return nil, errors.New("unknown stream")
	}
}

// davyflixListedVersions indexes versions by URI as they really are and as the
// provider lists them. An unchecked version, other than source, names no tracks.
func davyflixListedVersions(versions []*models.MediaFile, source *models.MediaFile, unchecked bool) (all []*models.MediaFile, byURI, listed map[string]*models.MediaFile) {
	byURI, listed = map[string]*models.MediaFile{}, map[string]*models.MediaFile{}
	all = slices.Clone(versions)
	for i, file := range all {
		byURI[file.FilePath] = file
		if unchecked && file != source {
			bare := *file
			bare.CodecVideo, bare.CodecAudio, bare.VideoTracks, bare.AudioTracks, bare.ProbeUpdatedAt = "", "", nil, nil, nil
			all[i] = &bare
		}
		listed[file.FilePath] = all[i]
	}
	return all, byURI, listed
}

// The device plays H.264 but not the default version's HEVC. An automatic start
// takes another version of the same resolution over converting, and nothing else.
func TestDavyFlixStartPrefersAVersionThatPlaysAsItIs(t *testing.T) {
	version := func(id int, result, codec, resolution string, width, height int) *models.MediaFile {
		file := *v3HandlerFixtureFile(t)
		probed := time.Now()
		file.ID, file.FilePath, file.CodecVideo, file.Resolution = id, "virtual://movie/tt-direct?result="+result, codec, resolution
		file.VirtualOwnerInstallationID, file.ProbeUpdatedAt = 5, &probed
		profile := "high"
		if codec == "hevc" {
			profile = "main"
		}
		file.VideoTracks = []models.VideoTrack{{
			Codec: codec, Profile: profile, Level: 51, Width: width, Height: height,
			FrameRate: "24000/1001", Bitrate: 12_000, BitDepth: 8,
			VideoRange: videoRangeSDR, VideoRangeType: videoRangeSDR,
		}}
		return &file
	}
	source := version(91, "a", "hevc", "2160p", 3840, 2160)
	hevc := version(92, "b", "hevc", "2160p", 3840, 2160)
	direct := version(93, "c", "h264", "2160p", 3840, 2160)
	small := version(94, "d", "h264", "1080p", 1920, 1080)

	for _, tc := range []struct {
		name     string
		versions []*models.MediaFile
		picked   bool
		// unchecked versions have no known tracks; reading them finds the real ones.
		unchecked bool
		// stuck never answers; the start may not wait for it.
		stuck int
		want  int
	}{
		{name: "same resolution plays directly", versions: []*models.MediaFile{source, hevc, small, direct}, want: direct.ID},
		{name: "found by reading unchecked versions", versions: []*models.MediaFile{source, hevc, direct}, unchecked: true, want: direct.ID},
		{name: "another version never answers", versions: []*models.MediaFile{source, hevc, direct}, unchecked: true, stuck: hevc.ID, want: direct.ID},
		{name: "only a lower resolution plays directly", versions: []*models.MediaFile{source, hevc, small}, want: source.ID},
		{name: "viewer picked the version", versions: []*models.MediaFile{source, direct}, picked: true, want: source.ID},
	} {
		t.Run(tc.name, func(t *testing.T) {
			versions, byURI, listed := davyflixListedVersions(tc.versions, source, tc.unchecked)
			h := newKeyedPlaybackHandler(playback.NewSessionManager(0, 0), testPlaybackFileResolver{file: source})
			h.DavyFlixProbeBeforeStart = true
			presetLocalRegistryV3(h, playback.NewTransformationRegistryV3([]playback.TransformationSpecV3{
				{Name: playback.TransformationAudioToAACV3, RecipeVersion: playback.TransformationAudioToAACRecipeVersionV3, Available: true},
				{Name: playback.TransformationVideoToH264V3, RecipeVersion: playback.TransformationVideoToH264RecipeVersionV3, Available: true},
			}))
			h.FileVersionFetcher = testPlaybackFileVersionFetcher{byContent: map[string][]*models.MediaFile{source.ContentID: versions}}
			h.VirtualFileLookup = func(_ context.Context, uri string) (*models.MediaFile, error) { return listed[uri], nil }
			var asked atomic.Int32
			h.VirtualMediaDetailedResolver = VirtualMediaDetailedResolverFunc(func(_ context.Context, uri string, _ int, _ int, _ string, _ bool, _ []string, _ string) (ResolvedVirtualMedia, error) {
				asked.Add(1)
				return ResolvedVirtualMedia{URL: "https://93.184.216.34/stream?" + strconv.Itoa(byURI[uri].ID), URI: uri, OwnerID: 5}, nil
			})
			h.VirtualPlaybackResolver = VirtualPlaybackResolverFunc(func(context.Context, string, int, string, int) (string, error) {
				return "https://93.184.216.34/stream", nil
			})
			h.VirtualPlaybackSourceProber = readsVersionByURL(byURI, tc.stuck)

			start := v3HandlerStartRequest()
			start.QualityPreference = "auto"
			start.Capabilities.MaxResolution = "2160p"
			start.Capabilities.VideoDecode[0].Levels = []int{52}
			start.Capabilities.VideoDecode[0].MaxWidth = 3840
			start.Capabilities.VideoDecode[0].MaxHeight = 2160
			start.Capabilities.VideoDecode[0].MaxBitrateKbps = 50_000
			start.ClientPlaybackContext.Deliveries[playback.DeliveryClassHLSV3] = playback.DeliveryCapabilityV3{
				Enabled: true, SupportedOnDevice: true, Containers: []string{"hls"},
				VideoCodecs: []string{"h264"}, AudioDecodeCodecs: []string{"aac"},
			}
			if tc.picked {
				start.AllowAlternateVersions = new(false)
			}
			settings := playback.PlannerSettingsV3{TranscodeEnabled: true, Allow4KTranscode: true}
			r := httptest.NewRequest(http.MethodPost, "/api/v2/playback/start", nil)
			// The default version has used the start's one check.
			r = r.WithContext(withVirtualPlayProbeBudget(r.Context()))
			claimVirtualPlayProbeBudget(r.Context())
			planned, _ := h.planStartV3(r, start, source, source, source, 0, settings, nil, "profile-1", ProbeProvenanceVerified)
			if planned.result.PlayMethod != playback.PlayTranscode {
				t.Fatalf("default version plans %q (%+v), want a transcode", planned.result.PlayMethod, planned.result.Terminal)
			}
			began := time.Now()
			got := h.davyflixPreferDirectVersion(r, start, planned, source, source, 0, settings, "profile-1")
			if got.file.ID != tc.want {
				t.Fatalf("plays version %d, want %d", got.file.ID, tc.want)
			}
			if time.Since(began) >= davyflixDirectVersionBudget {
				t.Fatal("the start waited for a version that never answered")
			}
			// Once the provider counts a checked release as finished, asking for it
			// again yields no tracks, and the version was refused.
			if n := asked.Load(); !tc.unchecked && n > 0 {
				t.Fatalf("asked the provider %d times about versions it already checked", n)
			}
			if tc.want == direct.ID && got.result.PlayMethod == playback.PlayTranscode {
				t.Fatal("the replacement is converted too")
			}
		})
	}
}

// A listing often names no audio language. Such a version may be opened to find
// out, but only one with the preferred language replaces a match.
func TestDavyFlixReplacementKeepsTheAudioLanguage(t *testing.T) {
	probed := time.Now()
	pref := virtualAudioLanguagePreference{preferred: "en", original: "ja"}
	current := &models.MediaFile{Resolution: "2160p", ProbeUpdatedAt: &probed, AudioTracks: []models.AudioTrack{{Language: "eng"}}}
	for _, tc := range []struct {
		name string
		file models.MediaFile
		want bool
	}{
		{name: "unchecked, no language named", file: models.MediaFile{Resolution: "4k"}, want: true},
		{name: "unchecked, another language named", file: models.MediaFile{Resolution: "4k", AudioTracks: []models.AudioTrack{{Language: "ita"}}}},
		{name: "checked, no language named", file: models.MediaFile{Resolution: "4k", ProbeUpdatedAt: &probed, AudioTracks: []models.AudioTrack{{}}}},
		{name: "checked, preferred language", file: models.MediaFile{Resolution: "4k", ProbeUpdatedAt: &probed, AudioTracks: []models.AudioTrack{{Language: "eng"}}}, want: true},
	} {
		if got := davyflixReplacesVersion(current, &tc.file, pref); got != tc.want {
			t.Errorf("%s: replaces = %v, want %v", tc.name, got, tc.want)
		}
	}
}
