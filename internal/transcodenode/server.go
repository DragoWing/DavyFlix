package transcodenode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prometheus/client_golang/prometheus/promhttp"
	"golang.org/x/sync/singleflight"

	"github.com/Silo-Server/silo-server/internal/buildinfo"
	"github.com/Silo-Server/silo-server/internal/chapterthumbs"
	"github.com/Silo-Server/silo-server/internal/config"
	"github.com/Silo-Server/silo-server/internal/downloadprepare"
	"github.com/Silo-Server/silo-server/internal/downloadstorage"
	"github.com/Silo-Server/silo-server/internal/httpstream"
	"github.com/Silo-Server/silo-server/internal/mediasample"
	"github.com/Silo-Server/silo-server/internal/nodeauth"
	"github.com/Silo-Server/silo-server/internal/nodemetrics"
	"github.com/Silo-Server/silo-server/internal/nodesessions"
	"github.com/Silo-Server/silo-server/internal/playback"
	"github.com/Silo-Server/silo-server/internal/streamtelemetry"
	"github.com/Silo-Server/silo-server/internal/telemetry"
	"github.com/Silo-Server/silo-server/internal/tonemap"
	"github.com/Silo-Server/silo-server/internal/transcodeproxy"
)

// TranscodeStartRequest is the JSON body for POST /transcode/start.
type TranscodeStartRequest struct {
	SessionID string `json:"session_id"`
	// PlaybackSessionID is the playback session the transcode serves, so the
	// node files relay bytes under it.
	PlaybackSessionID          string                 `json:"playback_session_id,omitempty"`
	InputPath                  string                 `json:"input_path"`
	SourceVideoCodec           string                 `json:"source_video_codec"`
	SourceVideoProfile         string                 `json:"source_video_profile,omitempty"`
	SourceVideoBitDepth        int                    `json:"source_video_bit_depth,omitempty"`
	SourceVideoProgressive     bool                   `json:"source_video_progressive,omitempty"`
	SourceVideoWidth           int                    `json:"source_video_width,omitempty"`
	SourceVideoHeight          int                    `json:"source_video_height,omitempty"`
	SourceAudioChannels        int                    `json:"source_audio_channels,omitempty"`
	AudioRecipeVersion         string                 `json:"audio_recipe_version,omitempty"`
	CopyFMP4RecipeVersion      string                 `json:"copy_fmp4_recipe_version,omitempty"`
	SoftwareVideoDecode        bool                   `json:"software_video_decode,omitempty"`
	ToneMapPolicy              tonemap.Policy         `json:"tone_map_policy,omitempty"`
	ToneMapMode                tonemap.Mode           `json:"tone_map_mode,omitempty"`
	ToneMapSourceKind          tonemap.SourceKind     `json:"tone_map_source_kind,omitempty"`
	ToneMapRecipeVersion       string                 `json:"tone_map_recipe_version,omitempty"`
	ToneMapPreflightRequired   bool                   `json:"tone_map_preflight_required,omitempty"`
	ToneMapSourceRevision      tonemap.SourceRevision `json:"tone_map_source_revision,omitzero"`
	ToneMapDVConfigPresent     bool                   `json:"tone_map_dv_config_present,omitempty"`
	ToneMapDVBLCompatIDPresent bool                   `json:"tone_map_dv_bl_compat_id_present,omitempty"`
	ToneMapDVBLPresent         bool                   `json:"tone_map_dv_bl_present,omitempty"`
	ToneMapDVRPUPresent        bool                   `json:"tone_map_dv_rpu_present,omitempty"`
	VideoBitstreamFilter       string                 `json:"video_bitstream_filter,omitempty"`
	VideoSampleEntry           string                 `json:"video_sample_entry,omitempty"`
	VideoRange                 string                 `json:"video_range,omitempty"`
	CopyVideoMPEGTS            bool                   `json:"copy_video_mpegts,omitempty"`
	KeyframePlaylist           bool                   `json:"keyframe_playlist,omitempty"`
	SeekSeconds                float64                `json:"seek_seconds"`
	StreamOriginSeconds        float64                `json:"stream_origin_seconds,omitempty"`
	CopySeekAnchorResolved     bool                   `json:"copy_seek_anchor_resolved,omitempty"`
	StartSegmentNumber         int                    `json:"start_segment_number"`
	TargetResolution           string                 `json:"target_resolution"`
	SourceFrameRate            float64                `json:"source_frame_rate,omitempty"`
	SourceHeight               int                    `json:"source_height,omitempty"`
	TargetCodecVideo           string                 `json:"target_codec_video"`
	TargetCodecAudio           string                 `json:"target_codec_audio"`
	TargetAudioChannels        int                    `json:"target_audio_channels,omitempty"`
	TargetAudioBitrateKbps     int                    `json:"target_audio_bitrate_kbps,omitempty"`
	TargetBitrateKbps          int                    `json:"target_bitrate_kbps"`
	SegmentDuration            int                    `json:"segment_duration"`
	HWAccel                    string                 `json:"hw_accel"`
	AudioTrackIndex            int                    `json:"audio_track_index"`
	RequireAudioTrack          bool                   `json:"require_audio_track,omitempty"`
	SubtitleTrackIndex         int                    `json:"subtitle_track_index"`
	SubtitleBurnIn             bool                   `json:"subtitle_burn_in"`
	SubtitleCodec              string                 `json:"subtitle_codec,omitempty"`
	// SubtitleRendition asks the executor to emit the selected text track as
	// the playlist's WebVTT subtitle rendition. Only nodes advertising
	// playback.HLSSubtitleRenditionTransportFeatureV3 for the video target
	// receive it.
	SubtitleRendition       bool                              `json:"subtitle_rendition,omitempty"`
	SubtitleRenditionTracks []playback.SubtitleRenditionTrack `json:"subtitle_rendition_tracks,omitempty"`
	SubtitleRenditionSource playback.SubtitleRenditionSource  `json:"subtitle_rendition_source,omitzero"`
	TotalDuration           float64                           `json:"total_duration"`
	RequireReady            bool                              `json:"require_ready,omitempty"`
	// AutoFallbackReady asks the node to wait for the first manifest only when
	// its own hw_accel=auto fallback is enabled for this start, so an early
	// hardware failure can move to a safer path. The node decides from its
	// live hardware; any other start is not waited on. RequireReady still
	// forces a wait.
	AutoFallbackReady bool `json:"auto_fallback_ready,omitempty"`
	ThrottleSeconds   int  `json:"throttle_seconds,omitempty"`
	// DavyFlix light nodes: MediaFileID names the catalog file InputPath is,
	// and SourceGrant is the API server's grant for it, which a light node
	// opens through the API server instead of trusting InputPath. Nodes that
	// approve inputs against the catalog ignore both.
	MediaFileID int    `json:"media_file_id,omitempty"`
	SourceGrant string `json:"source_grant,omitempty"`
}

// TranscodeStartResponse is the JSON response for POST /transcode/start.
type TranscodeStartResponse struct {
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
	HWAccel   string `json:"hw_accel,omitempty"`
	// EncoderHWAccel may differ from HWAccel when the GPU tone-maps frames
	// that libx265 encodes on CPU. Older nodes omit it.
	EncoderHWAccel string       `json:"encoder_hw_accel,omitempty"`
	ToneMapMode    tonemap.Mode `json:"tone_map_mode,omitempty"`
	// AudioRecipeVersion attests the exact byte-affecting audio recipe the node
	// understood. An old node omits it, allowing current callers to stop the job
	// before publishing bytes from a silently ignored SourceAudioChannels field.
	AudioRecipeVersion string `json:"audio_recipe_version,omitempty"`
	// RequireAudioTrack confirms that the executor made the selected audio mandatory.
	RequireAudioTrack bool `json:"require_audio_track,omitempty"`
	// CopyFMP4RecipeVersion attests the copy-video HLS timestamp and bitstream
	// recipe. Old nodes omit it and are rejected before their bytes are exposed.
	CopyFMP4RecipeVersion string `json:"copy_fmp4_recipe_version,omitempty"`
	// ThrottleSeconds attests that the executor understood and armed the
	// control plane's resolved forward-buffer policy.
	ThrottleSeconds int `json:"throttle_seconds,omitempty"`
	// SoftwareVideoDecode reports that the executed recipe decodes video on
	// the CPU, as the hw_accel=auto fallback may choose after a hardware
	// decoder failed to start. Older nodes omit it, so callers OR it with the
	// requested value.
	SoftwareVideoDecode bool `json:"software_video_decode,omitempty"`
	// KeyframePlaylist attests that the executor understood a requested
	// keyframe playlist. Older nodes omit it and are rejected before they
	// serve FFmpeg's growing playlist under a recipe that records the planned
	// one.
	KeyframePlaylist bool `json:"keyframe_playlist,omitempty"`
	// SubtitleRendition attests that the executor emits the requested subtitle
	// rendition. Older nodes omit it and are rejected before the plan
	// promises a rendition their playlist does not carry; nodes that predate
	// remux renditions omit it for a copy remux.
	SubtitleRendition       bool `json:"subtitle_rendition,omitempty"`
	SubtitleRenditionTracks int  `json:"subtitle_rendition_tracks,omitempty"`
	// CopyVideoMPEGTS attests that the executor packages the requested copy
	// remux as MPEG-TS. Older nodes omit it and are rejected before an fMP4
	// stream is published under a plan that promises MPEG-TS.
	CopyVideoMPEGTS bool `json:"copy_video_mpegts,omitempty"`
}

var ErrAudioRecipeAttestationMismatch = errors.New("transcode node audio recipe attestation mismatch")
var ErrCopyFMP4RecipeAttestationMismatch = errors.New("transcode node copy-fmp4 recipe attestation mismatch")
var ErrThrottleAttestationMismatch = errors.New("transcode node throttle attestation mismatch")

// ErrKeyframePlaylistAttestationMismatch reports an executor that ignored a
// requested keyframe playlist.
var ErrKeyframePlaylistAttestationMismatch = errors.New("transcode node keyframe playlist attestation mismatch")

func validateAudioRecipeRequest(req TranscodeStartRequest) error {
	if req.SourceAudioChannels == 0 && req.AudioRecipeVersion == "" {
		return nil
	}
	if req.AudioRecipeVersion != playback.TransformationAudioToAACRecipeVersionV3 ||
		!playback.IsAudioToAACStereoDownmixV3(req.SourceAudioChannels, req.TargetCodecAudio, req.TargetAudioChannels) ||
		req.TargetAudioChannels != 2 {
		return fmt.Errorf("%w: source_channels=%d target_codec=%q target_channels=%d recipe_version=%q",
			ErrAudioRecipeAttestationMismatch, req.SourceAudioChannels, req.TargetCodecAudio, req.TargetAudioChannels, req.AudioRecipeVersion)
	}
	return nil
}

// ValidateAudioRecipeAttestation requires confirmation of mandatory audio and
// the v2 stereo-downmix recipe. Optional legacy starts accept empty responses.
func ValidateAudioRecipeAttestation(req TranscodeStartRequest, response TranscodeStartResponse) error {
	if req.RequireAudioTrack && !response.RequireAudioTrack {
		return fmt.Errorf("%w: required audio track was not confirmed", ErrAudioRecipeAttestationMismatch)
	}
	if err := validateAudioRecipeRequest(req); err != nil {
		return err
	}
	if req.AudioRecipeVersion != "" && response.AudioRecipeVersion != req.AudioRecipeVersion {
		return fmt.Errorf("%w: got %q, want %q", ErrAudioRecipeAttestationMismatch, response.AudioRecipeVersion, req.AudioRecipeVersion)
	}
	return nil
}

func validateCopyFMP4RecipeRequest(req TranscodeStartRequest) error {
	isCopy := strings.EqualFold(strings.TrimSpace(req.TargetCodecVideo), "copy")
	if !isCopy && req.CopyFMP4RecipeVersion == "" {
		return nil
	}
	if !isCopy || req.CopyFMP4RecipeVersion != playback.CopyFMP4RecipeVersion {
		return fmt.Errorf("%w: target_codec=%q recipe_version=%q",
			ErrCopyFMP4RecipeAttestationMismatch, req.TargetCodecVideo, req.CopyFMP4RecipeVersion)
	}
	return nil
}

// ValidateCopyFMP4RecipeAttestation requires current copy-video starts to be
// acknowledged by the executor. Encoded starts remain compatible with older
// nodes and their empty responses.
func ValidateCopyFMP4RecipeAttestation(req TranscodeStartRequest, response TranscodeStartResponse) error {
	if err := validateCopyFMP4RecipeRequest(req); err != nil {
		return err
	}
	if req.CopyFMP4RecipeVersion != "" && response.CopyFMP4RecipeVersion != req.CopyFMP4RecipeVersion {
		return fmt.Errorf("%w: got %q, want %q",
			ErrCopyFMP4RecipeAttestationMismatch, response.CopyFMP4RecipeVersion, req.CopyFMP4RecipeVersion)
	}
	return nil
}

// ValidateKeyframePlaylistAttestation rejects an executor that silently
// ignored a requested keyframe playlist. Requests without one stay compatible
// with older nodes, which omit the field.
func ValidateKeyframePlaylistAttestation(req TranscodeStartRequest, response TranscodeStartResponse) error {
	if req.KeyframePlaylist && !response.KeyframePlaylist {
		return ErrKeyframePlaylistAttestationMismatch
	}
	return nil
}

// ErrSubtitleRenditionAttestationMismatch reports an executor that ignored a
// requested subtitle rendition.
var ErrSubtitleRenditionAttestationMismatch = errors.New("transcode node subtitle rendition attestation mismatch")

// ValidateSubtitleRenditionAttestation rejects an executor that silently
// ignored a requested subtitle rendition. Requests without one stay compatible
// with older nodes, which omit the field.
func ValidateSubtitleRenditionAttestation(req TranscodeStartRequest, response TranscodeStartResponse) error {
	if req.SubtitleRendition && !response.SubtitleRendition {
		return ErrSubtitleRenditionAttestationMismatch
	}
	if len(req.SubtitleRenditionTracks) > 0 && response.SubtitleRenditionTracks != len(req.SubtitleRenditionTracks) {
		return ErrSubtitleRenditionAttestationMismatch
	}
	return nil
}

// ValidateThrottleAttestation rejects an executor that silently ignored an
// enabled throttle policy. Disabled requests remain compatible with older
// nodes whose response omits the field.
func ValidateThrottleAttestation(req TranscodeStartRequest, response TranscodeStartResponse) error {
	if req.ThrottleSeconds > 0 && response.ThrottleSeconds != req.ThrottleSeconds {
		return fmt.Errorf("%w: got %d, want %d", ErrThrottleAttestationMismatch, response.ThrottleSeconds, req.ThrottleSeconds)
	}
	return nil
}

// HealthResponse is the JSON response for GET /api/v1/health.
type HealthResponse struct {
	Status     string `json:"status"`
	ActiveJobs int32  `json:"active_jobs"`
	// CapabilitiesHash identifies this node's last computed hardware capability
	// snapshot. It is read from the stored snapshot only — health must stay a
	// cheap liveness answer, so it never triggers a probe — and is empty until
	// the first background snapshot completes.
	CapabilitiesHash string `json:"capabilities_hash,omitempty"`
	// System and GPU are this node's last resource sample. Like the hash above
	// they are read from a snapshot the sampler already published, never
	// measured on the request: health is what the cluster routes on, so it must
	// answer at the same speed whether or not a mount is hung or a GPU query is
	// wedged. Both are omitted on a host that cannot be sampled.
	//
	// This route takes no credential, so the sample is path-free: disk entries
	// carry their role and their fill, never where they are mounted. See
	// nodemetrics.Snapshot.RedactPaths.
	System      *nodemetrics.SystemStats         `json:"system,omitempty"`
	GPU         []nodemetrics.GPUStats           `json:"gpu,omitempty"`
	Attribution *nodemetrics.ResourceAttribution `json:"attribution,omitempty"`
	SampledAt   time.Time                        `json:"sampled_at,omitzero"`
	// Build identifies the binary this node runs, so the API can show whether
	// the fleet is on the same revision as the server. Diagnostic only, like
	// `server_version` on the API's own system route; nothing routes on it.
	Build buildinfo.Info `json:"build"`
	// Artifacts is the last measurement of this node's prepared-download
	// directory, path removed for the same reason as the disk entries. Absent
	// until the first measurement finishes.
	Artifacts *downloadstorage.Usage `json:"artifacts,omitempty"`
}

// sessionIdleTTL is how long a job may go without a manifest or segment
// request before the idle reaper closes it. Reaping is safe because a client
// that comes back later re-presents its still-valid stream token and the job
// reconstructs seeked to the requested segment; without the reaper, a job
// whose audience vanished (e.g. a v3 replan retired its transport id and a
// stale in-flight token resurrected the old one) encodes to end-of-file for
// nobody.
// nodeTypeTranscode is the node-type label a transcode worker reports.
const nodeTypeTranscode = "transcode"

const sessionIdleTTL = 10 * time.Minute

// sessionReapInterval is how often the idle reaper sweeps for stale jobs.
const sessionReapInterval = time.Minute

// Session tracking is monitoring-only and must never make a healthy node's
// control-plane response depend on Redis latency.
const sessionTrackingOperationTimeout = 2 * time.Second

// TranscodeStartReadinessTimeout is the node-side RequireReady manifest budget
// for one FFmpeg attempt.
const TranscodeStartReadinessTimeout = playback.ManifestStartupTimeout

// TranscodeStartReadyMaxDuration bounds how long a RequireReady start can wait
// on manifests across attempts: under hw_accel=auto each early exit moves to a
// safer path with its own TranscodeStartReadinessTimeout. Callers size their
// start deadline to it so a fallback that succeeds on the node is not canceled.
const TranscodeStartReadyMaxDuration = time.Duration(playback.MaxAutoTranscodeStartupAttempts) * TranscodeStartReadinessTimeout

type sessionTracker interface {
	Track(context.Context, nodesessions.SessionInfo)
	Remove(context.Context, string)
	Cleanup(context.Context)
	NodeURL() string
	NodeName() string
}

// Server is the HTTP handler for transcode mode.
type Server struct {
	// runtime is where the configuration and the node's identity come from:
	// the core, through *nodeconfig.Remote.
	runtime RuntimeConfig
	// core resolves lost transports and revokes this node's recipes.
	core Core
	// opener opens every job input through the core with the job's grant.
	opener SourceOpener
	// nodeKey verifies the core's requests and signs relay URLs.
	nodeKey string
	// coreURL is where virtual streams are read (davyflix_virtual_relay.go).
	coreURL string
	// identities maps a registered session id to the playback session it
	// serves (streamtelemetry). Guarded by mu.
	identities      map[string]sessionIdentity
	sourcesMu       sync.Mutex
	sessionSources  map[*playback.TranscodeSession]func()
	tracker         sessionTracker
	ffmpegSink      playback.FFmpegLogSink
	prepareProgress prepareProgressRegistry
	transcodeDir    string
	artifactRoot    string
	// artifactProber measures artifactRoot in the background for health,
	// status, and the artifact listing.
	artifactProber *downloadstorage.Prober
	// artifactLister lists artifactRoot for the API, one read at a time.
	artifactLister downloadstorage.DirGuard
	telemetry      *streamtelemetry.Registry
	sessions       map[string]*playback.TranscodeSession
	// stoppedTranscodes records, per HLS transport id, until when a stream
	// token may still ask this process to rebuild a transport the API stopped.
	// Reconstruction refuses those ids, so a segment request still in flight
	// when the stop lands, or a stale token for a retired transport, cannot
	// restart an encode nobody is watching. Only a fresh start clears an entry;
	// the idle reaper and a release (fence=0) record none, because a client may
	// return to a reaped job and a released id lives on.
	// Guarded by mu.
	stoppedTranscodes map[string]time.Time
	// lastStopFencePrune is when the stop-fence maps were last swept; pruning
	// runs at most once per stopFencePruneInterval. Guarded by mu.
	lastStopFencePrune time.Time
	// lastAccess records, per registered session id, when a manifest or segment
	// request last touched the job (registration counts as the first access).
	// Guarded by mu alongside sessions; the idle reaper closes jobs whose entry
	// is older than sessionIdleTTL.
	lastAccess map[string]time.Time
	reaperOnce sync.Once
	// mediaSamples admits media sampling runs up to the configured per-node
	// capacity, whichever API servers send them.
	mediaSamplesOnce sync.Once
	mediaSamples     *mediasample.Limiter
	// mediaSampleWait overrides mediasample.MaxRemoteAdmissionWait in tests.
	mediaSampleWait time.Duration
	mu              sync.RWMutex
	// reloadMu keeps force-reload teardown atomic with session creation and
	// reconstruction. It is always acquired before lifecycleMu or mu.
	reloadMu   sync.RWMutex
	activeJobs atomic.Int32
	// inFlight counts requests for work activeJobs does not count; see
	// trackInFlight.
	inFlight atomic.Int32
	// shutdownDrain is set by SIGTERM: from then on the node takes no new work
	// while its sessions finish. See draining.
	shutdownDrain atomic.Bool
	// drainAnnouncer tells the API servers the node started or stopped
	// draining; see SetDrainAnnouncer.
	drainAnnouncer atomic.Pointer[func()]
	// drainWatch is set while announceWhenDrained runs.
	drainWatch atomic.Bool
	// drainedReported latches a drained health answer; drainFence orders it
	// against work admission. See healthStatus.
	drainFence      sync.Mutex
	drainedReported atomic.Bool
	// trickplay admits up to playback.trickplay_node_capacity runs at once.
	trickplay trickplayWork
	// shuttingDown is guarded by reloadMu. Once set, no fresh or reconstructed
	// session may register after the shutdown drain has taken its snapshot.
	shuttingDown bool
	// jobCap is the node's own job cap, 0 for none.
	jobCap atomic.Int32

	// startThrottler is a test seam; production falls back to session.StartThrottler.
	startThrottler func(*playback.TranscodeSession, int)

	// reconstructGroup single-flights node-side session reconstruction per session
	// id so a post-restart wave of concurrent manifest/segment requests for the same
	// lost session spawns exactly one ffmpeg, never racing duplicates into the shared
	// output directory.
	reconstructGroup singleflight.Group
	// reconstructSem bounds how many sessions may be reconstructed (ffmpeg
	// re-spawned) at once after a node restart, pacing the cold-start burst instead
	// of stampeding the host. Lazily sized to NumCPU on first use.
	reconstructSemOnce sync.Once
	reconstructSem     chan struct{}
	// resolveToneMapRecipeFn is a package-private execution seam for error and
	// lifecycle tests. Production uses resolveToneMapRecipe.
	resolveToneMapRecipeFn func(context.Context, *playback.TranscodeOpts) error
	// autoTranscodePipelineFn is a package-private seam for the hw_accel=auto
	// fallback pipeline. Production uses playback.NewAutoTranscodePipeline.
	autoTranscodePipelineFn func(context.Context, playback.TranscodeOpts) *playback.AutoTranscodePipeline

	// lifecycleMu guards lifecycleLocks, the per-session locks that serialize
	// every path which spawns ffmpeg into a session's output dir (fresh start and
	// reconstruct). reconstructGroup only single-flights reconstructs against each
	// other; without this a reconstruct racing a fresh /transcode/start could run
	// two ffmpeg writers against the same dir. Artifact readers use the shared side
	// so concurrent relays remain independent while prepare/delete stay exclusive.
	lifecycleMu    sync.Mutex
	lifecycleLocks map[string]*sessionLifecycleLock

	// asyncRestartMu guards asyncRestarts, the per-session coalesced far-seek
	// restart workers. Each entry records the latest requested segment so two
	// far-seeks landing on the same session converge on one restart at the
	// newest target instead of serializing through the lifecycle lock in
	// arrival order (where the older target could win).
	asyncRestartMu sync.Mutex
	asyncRestarts  map[string]*pendingNodeAsyncRestart

	// capabilityHash is the last computed capability snapshot's hash, published
	// by /health without probing. Nil until the first snapshot or capability
	// request completes.
	capabilityHash atomic.Pointer[string]

	// metrics samples host and GPU resources in the background. Nil until
	// StartMetricsSampler runs, which leaves health exactly as it was before.
	metrics *nodemetrics.Sampler

	// gpu keeps a capability re-probe's smoke encode and real transcodes off
	// the encoder at the same time; see gpuGate.
	gpu gpuGate

	// capabilityBuildAdmitted, when set, is called once a capability build has
	// claimed the GPU work slot and is about to wait for the build lock. It is
	// the seam a test uses to observe that ordering rather than sleeping on it;
	// production leaves it nil.
	capabilityBuildAdmitted func()

	// capabilityBuildMu serializes capability assemblies with each other.
	//
	// The gpuGate covers transcodes and downloads, not other capability
	// builders, and the probe caches no longer coalesce a re-probe with work
	// already in flight — bumping the invalidation generation is what makes the
	// re-probe honest. Those two together would otherwise let the scheduled
	// snapshot (or an authenticated /hw-capabilities request) run its smoke
	// matrix beside the operator's, which on session-limited hardware is
	// exactly the collision that publishes a false regression.
	capabilityBuildMu sync.Mutex
}

// storedCapabilityHash returns the last published capability hash, or empty
// when none has been computed yet.
func (s *Server) storedCapabilityHash() string {
	if hash := s.capabilityHash.Load(); hash != nil {
		return *hash
	}
	return ""
}

func (s *Server) storeCapabilityHash(hash string) {
	s.capabilityHash.Store(&hash)
}

func (s *Server) resolveToneMapRecipe(ctx context.Context, opts *playback.TranscodeOpts) error {
	if s.resolveToneMapRecipeFn != nil {
		return s.resolveToneMapRecipeFn(ctx, opts)
	}
	return resolveToneMapRecipe(ctx, opts)
}

func (s *Server) autoTranscodePipeline(ctx context.Context, opts playback.TranscodeOpts) *playback.AutoTranscodePipeline {
	if s.autoTranscodePipelineFn != nil {
		return s.autoTranscodePipelineFn(ctx, opts)
	}
	return playback.NewAutoTranscodePipeline(ctx, opts)
}

// sessionLifecycleLock is a refcounted per-session lock; the refcount lets the
// node drop the map entry once no path holds or waits on it so the map stays
// bounded over the node's lifetime.
type sessionLifecycleLock struct {
	mu   sync.RWMutex
	refs int
}

func (s *Server) retainSessionLifecycleLock(sessionID string) *sessionLifecycleLock {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	if s.lifecycleLocks == nil {
		s.lifecycleLocks = make(map[string]*sessionLifecycleLock)
	}
	lk := s.lifecycleLocks[sessionID]
	if lk == nil {
		lk = &sessionLifecycleLock{}
		s.lifecycleLocks[sessionID] = lk
	}
	lk.refs++
	return lk
}

func (s *Server) releaseSessionLifecycleLock(sessionID string, lk *sessionLifecycleLock) {
	s.lifecycleMu.Lock()
	defer s.lifecycleMu.Unlock()
	lk.refs--
	if lk.refs == 0 {
		delete(s.lifecycleLocks, sessionID)
	}
}

// lockSessionLifecycle acquires the per-session lifecycle mutex and returns a
// release func. Held across "check existing → spawn → register" and coordinated
// teardown so those paths never run concurrent ffmpeg writers in one session dir.
func (s *Server) lockSessionLifecycle(sessionID string) func() {
	lk := s.retainSessionLifecycleLock(sessionID)
	lk.mu.Lock()
	return func() {
		lk.mu.Unlock()
		s.releaseSessionLifecycleLock(sessionID, lk)
	}
}

// lockSessionLifecycleRead holds the shared side of a lifecycle lock. Artifact
// relays can therefore proceed concurrently, while preparation and deletion
// remain exclusive for the full transfer.
func (s *Server) lockSessionLifecycleRead(sessionID string) func() {
	lk := s.retainSessionLifecycleLock(sessionID)
	lk.mu.RLock()
	return func() {
		lk.mu.RUnlock()
		s.releaseSessionLifecycleLock(sessionID, lk)
	}
}

// restartSessionLocked re-spawns session under the per-session lifecycle lock so
// a segment-recovery restart can never race a fresh start, reconstruct, or
// another restart into the same output directory. It holds the lock only across
// the cancel→respawn transition inside Restart and releases it before the caller
// waits on segments. Under the lock it confirms session is still the live mapped
// session; a concurrent teardown or reconstruct that replaced it yields
// ErrSessionSuperseded rather than re-spawning the stale handle.
func (s *Server) restartSessionLocked(ctx context.Context, sessionID string, session *playback.TranscodeSession, seekSeconds float64, startSegment int) error {
	unlock := s.lockSessionLifecycle(sessionID)
	defer unlock()
	s.mu.RLock()
	live, ok := s.sessions[sessionID]
	s.mu.RUnlock()
	if !ok || live != session {
		return playback.ErrSessionSuperseded
	}
	return session.Restart(ctx, seekSeconds, startSegment)
}

// restartSegmentLocked resolves and applies missing-segment recovery while the
// node's lifecycle lock keeps the current manifest and live session stable.
func (s *Server) restartSegmentLocked(
	ctx context.Context,
	sessionID string,
	session *playback.TranscodeSession,
	segNum int,
) (playback.SegmentRecoveryTarget, bool, error) {
	return s.restartSegmentLockedForRecovery(ctx, sessionID, session, segNum, 0)
}

// restartSegmentLockedForRecovery is restartSegmentLocked for a request
// numbered by BeginSegmentRecovery. A newer seek makes it refuse instead of
// moving FFmpeg to the position the viewer left.
func (s *Server) restartSegmentLockedForRecovery(
	ctx context.Context,
	sessionID string,
	session *playback.TranscodeSession,
	segNum int,
	seq uint64,
) (playback.SegmentRecoveryTarget, bool, error) {
	return s.restartSegmentLockedWithTarget(ctx, sessionID, session, func() (int, uint64) { return segNum, seq })
}

// restartSegmentLockedWithTarget is restartSegmentLocked with the segment and
// its recovery sequence read inside the lifecycle critical section. The
// coalescing worker uses it so two queued far-seeks collapse onto the target
// that is current when the lock is actually held, and a target a newer seek
// replaced during that wait is refused instead of applied.
func (s *Server) restartSegmentLockedWithTarget(
	ctx context.Context,
	sessionID string,
	session *playback.TranscodeSession,
	nextTarget func() (segNum int, seq uint64),
) (playback.SegmentRecoveryTarget, bool, error) {
	unlock := s.lockSessionLifecycle(sessionID)
	defer unlock()
	s.mu.RLock()
	live, ok := s.sessions[sessionID]
	s.mu.RUnlock()
	if !ok || live != session {
		return playback.SegmentRecoveryTarget{}, false, playback.ErrSessionSuperseded
	}
	segNum, seq := nextTarget()
	return session.RestartSegmentForRecovery(ctx, segNum, seq)
}

// pendingNodeAsyncRestart coalesces the detached far-seek restarts for one
// node session. A request that arrives while a restart runs records the newest
// segment here instead of starting a competing worker, so the running worker
// re-reads the target after each restart and converges on the latest request.
type pendingNodeAsyncRestart struct {
	session *playback.TranscodeSession
	// mu guards segNum and seq: the latest requested segment and the arrival
	// number of the request that named it. An older request that reaches the
	// coalescer later must not overwrite a newer target.
	mu     sync.Mutex
	segNum int
	seq    uint64
}

// restartSegmentAsync runs restartSegmentLocked on its own goroutine so a
// far-seek segment request is not held for the whole restart and a client
// disconnect cannot cancel it. The triggering request then waits for the
// absolute segment the restart produces (see WaitForRestartContinuationWithin)
// and serves it under the successor generation; the detached worker is what
// keeps the restart alive when that hold expires or the request goes away. The
// context is detached from the request for the same reason: the next request
// depends on the restart even when the trigger is gone.
//
// Concurrent far-seeks to different positions on one session coalesce onto a
// single worker that ends at the latest requested segment, so a burst of seeks
// cannot leave ffmpeg parked at an older position than the player's last one.
// This mirrors the control plane's TranscodeManager.RestartSegmentAsync.
func (s *Server) restartSegmentAsync(sessionID string, session *playback.TranscodeSession, segNum int) {
	if session == nil {
		return
	}
	s.restartSegmentAsyncForRequest(sessionID, session, segNum, session.BeginSegmentRecovery())
}

// restartSegmentAsyncForRequest is restartSegmentAsync for a request numbered
// by BeginSegmentRecovery: the coalesced target is ordered by when the viewer
// asked, not by when a wait expired.
func (s *Server) restartSegmentAsyncForRequest(sessionID string, session *playback.TranscodeSession, segNum int, seq uint64) {
	if session == nil {
		return
	}
	if seq == 0 {
		seq = session.BeginSegmentRecovery()
	}
	s.asyncRestartMu.Lock()
	if s.asyncRestarts == nil {
		s.asyncRestarts = make(map[string]*pendingNodeAsyncRestart)
	}
	if pending := s.asyncRestarts[sessionID]; pending != nil && pending.session == session {
		// A restart for this session is already running: record the newest
		// target and let the worker converge on it. An older request leaves a
		// newer target in place.
		pending.mu.Lock()
		if seq >= pending.seq {
			pending.segNum = segNum
			pending.seq = seq
		}
		pending.mu.Unlock()
		s.asyncRestartMu.Unlock()
		return
	}
	pending := &pendingNodeAsyncRestart{session: session, segNum: segNum, seq: seq}
	s.asyncRestarts[sessionID] = pending
	s.asyncRestartMu.Unlock()

	go s.runRestartSegmentAsync(sessionID, pending)
}

// runRestartSegmentAsync applies far-seek restarts until the coalesced target
// stops moving. The decision to leave the loop and the removal of the
// coalescing entry happen in one critical section (see
// finishNodeAsyncRestart), so a request landing after the "did the target
// move?" read but before the removal cannot record a target into an entry that
// the exiting worker is about to delete.
func (s *Server) runRestartSegmentAsync(sessionID string, pending *pendingNodeAsyncRestart) {
	defer func() {
		s.asyncRestartMu.Lock()
		if s.asyncRestarts[sessionID] == pending {
			delete(s.asyncRestarts, sessionID)
		}
		s.asyncRestartMu.Unlock()
	}()
	for {
		applied := 0
		nextTarget := func() (int, uint64) {
			pending.mu.Lock()
			defer pending.mu.Unlock()
			applied = pending.segNum
			return applied, pending.seq
		}

		ctx, cancel := context.WithTimeout(context.Background(), restartSegmentAsyncTimeout)
		target, ok, err := s.restartSegmentLockedWithTarget(ctx, sessionID, pending.session, nextTarget)
		cancel()
		s.recordRestartSegmentOutcome(sessionID, pending.session, applied, target, ok, err)

		// A superseded target is not a failure: a newer seek owns the session,
		// and the finish check either loops onto the target that request
		// recorded or lets it start its own worker. Every other error is
		// terminal for this generation, so stop rather than loop; the latched
		// verdict is what the next request answers.
		if err != nil && !errors.Is(err, playback.ErrSegmentRecoverySuperseded) {
			return
		}
		if s.finishNodeAsyncRestart(sessionID, pending, applied) {
			return
		}
	}
}

// finishNodeAsyncRestart atomically ends the node's coalescing worker when no
// newer target arrived while it applied applied. It returns true when the
// worker should leave the loop, having removed its entry under asyncRestartMu so
// a request landing immediately after this check starts a fresh worker.
func (s *Server) finishNodeAsyncRestart(sessionID string, pending *pendingNodeAsyncRestart, applied int) bool {
	s.asyncRestartMu.Lock()
	defer s.asyncRestartMu.Unlock()
	pending.mu.Lock()
	advanced := pending.segNum != applied
	pending.mu.Unlock()
	if advanced {
		return false
	}
	if s.asyncRestarts[sessionID] == pending {
		delete(s.asyncRestarts, sessionID)
	}
	return true
}

// recordRestartSegmentOutcome logs one coalesced seek restart and latches a
// terminal failure so the next request surfaces the real verdict instead of a
// second stale_generation.
func (s *Server) recordRestartSegmentOutcome(
	sessionID string,
	session *playback.TranscodeSession,
	segNum int,
	target playback.SegmentRecoveryTarget,
	ok bool,
	err error,
) {
	switch {
	case errors.Is(err, playback.ErrSessionSuperseded):
		// Routine teardown: the session was stopped or replaced while the
		// seek restart waited, so nothing was re-spawned.
		slog.Debug("restart transcode node at missing segment skipped, session superseded (async)",
			"component", "transcodenode", "segment", segNum, "session", sessionID)
	case errors.Is(err, playback.ErrSegmentRecoverySuperseded):
		// A newer seek replaced this target while the worker waited; nothing
		// was re-spawned for the older position.
		slog.Debug("restart transcode node at missing segment skipped, request superseded (async)",
			"component", "transcodenode", "segment", segNum, "session", sessionID)
	case err != nil && !errors.Is(err, playback.ErrManifestNotReady):
		slog.Warn("restart transcode node at missing segment (async)", "component", "transcodenode", "error", err, "segment", segNum, "session", sessionID)
		// The scheduled restart never rotated the generation it promised, so
		// latch the verdict: the next segment request must answer the real
		// failure instead of stale_generation a second time.
		session.RecordAsyncRestartFailure(err)
	case ok:
		slog.Info("transcode node seek restart", "component", "transcodenode", "segment", segNum,
			"seek_seconds", target.SeekSeconds, "stream_origin_seconds", target.StreamOriginSeconds,
			"resolved_start_segment", target.StartSegmentNumber, "session", sessionID)
	}
}

// restartSegmentAsyncTimeout bounds one detached seek restart on the node so a
// wedged resolver cannot leak the goroutine forever.
const restartSegmentAsyncTimeout = 2 * time.Minute

func playbackHWAccel(value string) bool {
	switch strings.ToLower(strings.TrimSpace(value)) {
	case "qsv", "vaapi", "nvenc", "cuda", "videotoolbox", "amf":
		return true
	default:
		return false
	}
}

// NewServer creates a transcode node server. runtime supplies its
// configuration and identity, tracker keeps its sessions for its reports.
func NewServer(runtime RuntimeConfig, tracker sessionTracker) *Server {
	return newServer(runtime, tracker)
}

func newServer(runtime RuntimeConfig, trackerImpl sessionTracker) *Server {
	transcodeDir := config.DefaultTranscodeDir
	artifactDir := ""
	if runtime != nil {
		if cfg := runtime.Config(); cfg != nil {
			if strings.TrimSpace(cfg.Playback.TranscodeDir) != "" {
				transcodeDir = cfg.Playback.TranscodeDir
			}
			artifactDir = cfg.Download.ArtifactDir
		}
	}
	artifactRoot := filepath.Join(transcodeDir, downloadprepare.ArtifactDirectoryName)
	if strings.TrimSpace(artifactDir) != "" {
		artifactRoot = config.EffectiveDownloadArtifactDir(artifactDir, transcodeDir)
	}
	s := &Server{
		runtime:           runtime,
		tracker:           trackerImpl,
		transcodeDir:      transcodeDir,
		artifactRoot:      artifactRoot,
		artifactProber:    downloadstorage.NewProber(0),
		sessions:          make(map[string]*playback.TranscodeSession),
		stoppedTranscodes: make(map[string]time.Time),
		lastAccess:        make(map[string]time.Time),
	}
	return s
}

func (s *Server) armSessionThrottler(session *playback.TranscodeSession, seconds int) {
	if session == nil || seconds <= 0 {
		return
	}
	start := s.startThrottler
	if start == nil {
		start = func(session *playback.TranscodeSession, seconds int) { session.StartThrottler(seconds) }
	}
	session.SetRestartHook(func(context.Context) { start(session, seconds) })
	start(session, seconds)
}

// StartOrphanSweeper runs the age-guarded orphan-transcode sweep immediately and
// then hourly until ctx is canceled. It never blocks (a slow network-filesystem
// delete runs in its own goroutine), so it is safe to call before the node binds
// its listener. This is the node's only filesystem-level reclaimer of dirs left
// behind by a session that was dropped without its output dir being removed — the
// idle reaper only deletes dirs it still tracks in s.sessions, so without this
// periodic pass such orphans would linger until the next process restart. The
// MaxTokenTTL age guard keeps a delete from racing a token-carried reconstruct
// writing into TranscodeDir/<sessionID>: a dir younger than the max token
// lifetime may still be reused, while older dirs are never reconstructable.
func (s *Server) StartOrphanSweeper(ctx context.Context) {
	dir := s.transcodeDir
	playback.StartPeriodicOrphanCleanup(ctx, "transcodenode", dir, func() (int, error) {
		// Spare the live registered jobs by id, not by age alone: now that the
		// sweep runs during live traffic, a long-lived session that re-serves
		// already-written segments stops advancing its dir mtime, so the age
		// guard could misclassify it as orphaned. The live set is authoritative
		// (in-flight reconstructs are covered by their fresh writes + age guard).
		return playback.CleanupOrphanedTranscodeDirs(dir, s.activeSessionIDs(), playback.MaxTokenTTL)
	}, playback.OrphanCleanupInterval)
}

// StartHardwareEncoderWarmup primes the configured hardware encoder behind
// node startup. It is best effort and never delays the health listener. The
// returned channel closes once warmup has settled (including when there was
// nothing to warm), so work that wants a primed encoder — the first capability
// snapshot — can wait for it instead of racing it.
func (s *Server) StartHardwareEncoderWarmup(ctx context.Context) <-chan struct{} {
	done := make(chan struct{})
	if s == nil || s.runtime == nil || ctx == nil {
		close(done)
		return done
	}
	cfg := s.runtime.Config()
	if cfg == nil {
		close(done)
		return done
	}
	playbackCfg := cfg.Playback
	// Claimed here, before the goroutine exists. Warmup is a real smoke encode
	// and the listener opens while it may still be running, so an admin re-probe
	// arriving in a node's first seconds must not see an idle gate — and a claim
	// taken inside the goroutine leaves exactly that window, since the scheduler
	// makes no promise about when it runs. Held rather than requested: warmup is
	// already committed by the time it could be refused.
	s.gpu.holdWork()
	go func() {
		defer close(done)
		defer s.gpu.endWork()
		if err := playback.WarmHardwareEncoder(ctx, playbackCfg.FFmpegPath, playbackCfg.HWAccel, playbackCfg.HWDevice); err != nil {
			slog.DebugContext(ctx, "transcode node hardware encoder warmup failed", "component", "transcodenode", "error", err)
		}
	}()
	return done
}

// activeSessionIDs snapshots the ids of currently registered jobs so the orphan
// sweep spares their output dirs regardless of directory mtime, mirroring the
// central TranscodeManager's live-set snapshot.
func (s *Server) activeSessionIDs() map[string]struct{} {
	s.mu.RLock()
	defer s.mu.RUnlock()
	active := make(map[string]struct{}, len(s.sessions)+1)
	for id := range s.sessions {
		active[id] = struct{}{}
	}
	// Node-local prepared downloads may live under the existing persistent
	// transcode volume. They have their own lifecycle and must never be mistaken
	// for an orphaned HLS session directory.
	if name := s.artifactContainerName(); name != "" {
		active[name] = struct{}{}
	}
	return active
}

// artifactContainerName returns the top-level directory under the transcode
// root that holds prepared downloads, for both the default and an explicitly
// nested artifact directory, or "" when the artifact root lies elsewhere.
func (s *Server) artifactContainerName() string {
	if s.transcodeDir == "" || s.artifactRoot == "" {
		return ""
	}
	rel, err := filepath.Rel(s.transcodeDir, s.artifactRoot)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return ""
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	return first
}

func (s *Server) SetFFmpegLogSink(sink playback.FFmpegLogSink) {
	s.ffmpegSink = sink
}

// noteSessionAccessLocked records an access for a registered job. Callers must
// hold s.mu for writing. Lazily allocates so directly-constructed test servers
// work.
func (s *Server) noteSessionAccessLocked(sessionID string) {
	if s.lastAccess == nil {
		s.lastAccess = make(map[string]time.Time)
	}
	s.lastAccess[sessionID] = time.Now()
}

// touchSession refreshes a registered job's idle clock so the reaper spares
// it. Unknown ids are ignored — a reconstruct records its own first access
// when it registers the rebuilt job.
func (s *Server) touchSession(sessionID string) {
	s.mu.Lock()
	if _, ok := s.sessions[sessionID]; ok {
		s.noteSessionAccessLocked(sessionID)
	}
	s.mu.Unlock()
}

// acquireSessionTouched returns the registered job for sessionID and, when
// found, refreshes its idle clock in the same critical section. Doing both
// under one lock closes the gap where the idle reaper could unregister the
// job between a read-lock lookup and a separate touch, leaving the request
// serving a session whose teardown is already removing its output dir.
func (s *Server) acquireSessionTouched(sessionID string) (*playback.TranscodeSession, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	session, ok := s.sessions[sessionID]
	if ok {
		s.noteSessionAccessLocked(sessionID)
	}
	return session, ok
}

// startIdleReaper launches the background sweep that closes jobs no client has
// touched for sessionIdleTTL. Called once when the node starts serving;
// subsequent calls are no-ops. The goroutine runs for the process lifetime,
// matching the node's own.
func (s *Server) startIdleReaper() {
	s.reaperOnce.Do(func() {
		go func() {
			ticker := time.NewTicker(sessionReapInterval)
			defer ticker.Stop()
			for range ticker.C {
				s.reapIdleSessions(sessionIdleTTL)
			}
		}()
	})
}

// reapIdleSessions closes and unregisters every job whose last manifest or
// segment access is older than ttl. Registration counts as the first access,
// so a job still waiting on its manifest (the RequireReady flow) is never
// reaped mid-wait. Candidates are collected under the map lock, then each is
// re-validated and torn down under its per-session lifecycle lock: Close
// removes the output dir, and without that lock it could race a token
// reconstruct and wipe the segments a fresh ffmpeg is writing. The session's
// recipe is deliberately kept — an idle reap is not a client stop, and a
// still-valid token must be able to reconstruct on the next hit.
func (s *Server) reapIdleSessions(ttl time.Duration) {
	cutoff := time.Now().Add(-ttl)
	type idleJob struct {
		id      string
		session *playback.TranscodeSession
	}
	var candidates []idleJob
	s.mu.Lock()
	for id, session := range s.sessions {
		last, ok := s.lastAccess[id]
		if !ok {
			// Untracked registration (shouldn't happen): start its idle clock
			// now rather than closing a job that may be actively serving.
			s.noteSessionAccessLocked(id)
			continue
		}
		if last.Before(cutoff) {
			candidates = append(candidates, idleJob{id: id, session: session})
		}
	}
	s.mu.Unlock()

	for _, c := range candidates {
		s.reapSession(c.id, c.session, cutoff)
	}
}

// reapSession tears down one idle job under the per-session lifecycle lock so
// its Close can never overlap a start or reconstruct spawning a new ffmpeg
// into the same output dir. Ownership and idleness are re-checked under the
// lock; a job touched or replaced since the sweep scan is spared.
func (s *Server) reapSession(sessionID string, session *playback.TranscodeSession, cutoff time.Time) {
	unlock := s.lockSessionLifecycle(sessionID)
	defer unlock()
	s.mu.Lock()
	live, ok := s.sessions[sessionID]
	if !ok || live != session {
		s.mu.Unlock()
		return
	}
	last, tracked := s.lastAccess[sessionID]
	if tracked && !last.Before(cutoff) {
		s.mu.Unlock()
		return
	}
	delete(s.sessions, sessionID)
	delete(s.identities, sessionID)
	delete(s.lastAccess, sessionID)
	s.mu.Unlock()

	if err := s.closeSessionOffGPU(session); err != nil {
		slog.Error("close idle transcode session", "component", "transcodenode", "error", err, "session", sessionID, "playback_session_id", sessionID)
	}
	if s.tracker != nil {
		s.tracker.Remove(context.Background(), sessionID)
	}
	slog.Info("transcode node reaped idle session", "component", "transcodenode",
		"session", sessionID, "playback_session_id", sessionID, "idle_ms", time.Since(last).Milliseconds())
}

// closeSessionOffGPU retires one session: it drops the node's job count and
// closes the encoder, with the GPU gate holding the session as work for the
// whole teardown.
//
// The two counters have to overlap here, the same way the gate and activeJobs
// overlap when a session starts. Close waits for ffmpeg to exit, so the encoder
// keeps its GPU session for the length of the call, while activeJobs has to drop
// first for a stop to be reflected immediately. Without the hold, that live
// encoder is counted by nothing and a re-probe admitted in the gap smoke-encodes
// beside it.
func (s *Server) closeSessionOffGPU(session *playback.TranscodeSession) error {
	err := s.retireGPUSession(session.Close)
	// DavyFlix light node: the session's granted source ends with it.
	s.releaseSessionSource(session)
	return err
}

// retireGPUSession drops the node's job count and runs one session's teardown
// with the gate holding it as work throughout. The hold discipline is the same
// whatever the teardown is, which is why it is separate from what it closes.
func (s *Server) retireGPUSession(close func() error) error {
	s.gpu.holdWork()
	defer s.gpu.endWork()
	s.activeJobs.Add(-1)
	return close()
}

// SetStreamTelemetry wires local stream observation. A nil registry is a
// complete no-op.
func (s *Server) SetStreamTelemetry(registry *streamtelemetry.Registry) {
	s.telemetry = registry
}

// writeStreamDenied answers a denied session: 410 with no media bytes. The
// session is over; a client that retries keeps hitting this wall until its
// tokens expire.
func writeStreamDenied(w http.ResponseWriter) {
	http.Error(w, "playback session ended", http.StatusGone)
}

// writeSourceDecodeRejected answers a media route whose running decoder has
// rejected the source. It mirrors the API server's verdict so a clustered
// deployment surfaces the same permanent failure through the proxy instead of
// letting the player retry a stream this node cannot decode.
func writeSourceDecodeRejected(w http.ResponseWriter) {
	w.Header().Set(playback.DecodeErrorHeader, playback.DecodeErrorSourceRejectedCode)
	http.Error(w, "the media source could not be decoded", http.StatusUnprocessableEntity)
}

// sealedHandler is what Handler hands out: the finished router behind an
// unexported field and a ServeHTTP method, nothing else, so no assertion or
// type switch recovers a registration surface from it, and the route
// inventory refuses the reflect calls that could (MethodByName, Method,
// NumMethod, NewAt, UnsafePointer, UnsafeAddr, Pointer) and any import of
// unsafe in this package: short of unsafe, nothing gets the router back (see
// docs/architecture/api-contract.md). Do not embed http.Handler here:
// embedding exports the field and promotes its methods.
type sealedHandler struct {
	h http.Handler
}

func (h sealedHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) { h.h.ServeHTTP(w, r) }

// Handler returns the transcode node listener as a sealed http.Handler. The
// route inventory generator requires exactly this shape: seal the unexported
// constructor and nothing else. A test that needs to walk the tree calls
// router directly.
func (s *Server) Handler() http.Handler {
	return sealedHandler{h: s.router()}
}

// router is the transcode node's registration surface. The route inventory
// generator walks this method; every registration must be reachable from it.
func (s *Server) router() chi.Router {
	declareTranscodeNodeMediaRoutes()
	s.startIdleReaper()
	r := chi.NewRouter()
	// Compress the JSON control routes; media routes stay unwrapped
	// (skipTranscodeNodeMediaCompression).
	r.Use(httpstream.CompressExcept(skipTranscodeNodeMediaCompression))
	r.Get("/api/v1/health", s.handleHealth)
	// Unauthenticated, matching the main server's dedicated metrics listener: a
	// scrape target that needs a credential is a scrape target that goes
	// unmonitored, and the exposure is host resource counters, not media.
	r.Method(http.MethodGet, "/metrics", promhttp.Handler())

	r.Group(func(r chi.Router) {
		r.Use(s.requireBearer)
		r.Get("/hw-capabilities", s.handleHWCapabilities)
		r.Post("/chapter-thumbnails/extract", s.handleChapterThumbnailExtract)
		r.Post("/trickplay/extract", s.handleTrickplayExtract)
		r.Post("/media-samples/run", s.handleMediaSample) // mediasample.RemotePath
		r.Post("/downloads/prepare", s.handleDownloadPrepare)
		r.Get("/downloads/prepare/{artifact_id}/progress", s.handleDownloadPrepareProgress)
		r.Head("/downloads/artifacts/{artifact_id}", observeNode(s.telemetry, http.MethodHead, "/downloads/artifacts/{artifact_id}", s.handleDownloadArtifact))
		r.Get("/downloads/artifacts/{artifact_id}", observeNode(s.telemetry, http.MethodGet, "/downloads/artifacts/{artifact_id}", s.handleDownloadArtifact))
		r.Delete("/downloads/artifacts/{artifact_id}", s.handleDeleteDownloadArtifact)
		r.Get("/downloads/artifacts", s.handleListDownloadArtifacts)
		r.Post("/transcode/start", s.handleStart)
		r.Delete("/transcode/{session_id}", s.handleStop)
		r.Get("/transcode/{session_id}/master.m3u8", observeNode(s.telemetry, http.MethodGet, "/transcode/{session_id}/master.m3u8", s.handleManifest))
		r.Get("/transcode/{session_id}/segment/{name}", observeNode(s.telemetry, http.MethodGet, "/transcode/{session_id}/segment/{name}", s.handleSegment))
		r.Post("/transcode/{session_id}/segment/{name}/downloaded", s.handleSegmentDownloaded)
		r.Get("/transcode/{session_id}/output-bound", s.handleOutputBound)
		r.Post("/admin/force-reload", s.handleForceReload)
		r.Post("/admin/reload-config", s.handleReloadConfig)
		r.Post("/admin/reprobe-capabilities", s.handleReprobeCapabilities)
		r.Get("/status", s.handleStatus)
	})
	return r
}

// skipTranscodeNodeMediaCompression leaves media routes unwrapped so their
// bytes keep io.ReaderFrom. That includes WebVTT segments: only a Silo relay
// fetches them, and it encodes for its own client. An encoded hop would cost
// the node an encode and the relay a decode, and lose the length the relay
// forwards.
func skipTranscodeNodeMediaCompression(r *http.Request) bool {
	p := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	switch {
	case len(p) == 3 && p[0] == "downloads" && p[1] == "artifacts":
		return true
	case len(p) == 2 && p[0] == "remux":
		return true
	case len(p) == 4 && p[0] == Mode && p[2] == "segment":
		return true
	default:
		return false
	}
}

// handleDownloadPrepare validates and starts a prepared-download job.
func (s *Server) handleDownloadPrepare(w http.ResponseWriter, r *http.Request) {
	inFlightDone := s.trackInFlight()
	defer inFlightDone()
	var req downloadprepare.Request
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if !downloadprepare.ValidArtifactID(req.ArtifactID) || strings.TrimSpace(req.InputPath) == "" {
		http.Error(w, "a valid artifact_id and input_path are required", http.StatusBadRequest)
		return
	}
	if req.AudioRecipeRequested() && !req.StereoDownmixBoostRequested() {
		http.Error(w, "invalid audio recipe", http.StatusBadRequest)
		return
	}
	if req.PreparedTracksRequested() && !req.ValidPreparedTracks() {
		http.Error(w, "invalid track recipe", http.StatusBadRequest)
		return
	}
	if s.draining() {
		http.Error(w, errNodeDraining, http.StatusServiceUnavailable)
		return
	}

	cfg := s.runtime.Config()
	if cfg == nil {
		http.Error(w, "node not configured", http.StatusServiceUnavailable)
		return
	}
	prepareInput, releasePrepareInput, approved := s.approveRequestInput(w, r, req.InputPath, req.SourceGrant)
	if !approved {
		return
	}
	defer releasePrepareInput()
	opts := req.TranscodeOpts(cfg.Playback.FFmpegPath, cfg.Playback.HWAccel, cfg.Playback.HWDevice, s.ffmpegSink)
	opts.InputPath = prepareInput
	artifactRoot := s.artifactRoot
	if err := os.MkdirAll(artifactRoot, 0o755); err != nil {
		http.Error(w, "artifact directory unavailable", http.StatusInternalServerError)
		return
	}
	outputPath := filepath.Join(artifactRoot, req.ArtifactID+".mp4")
	// The unlocked check is only a hint that avoids making invalid recipes wait
	// behind a long-running encode. A candidate reuse is always rechecked under
	// the lifecycle read lock before its result is returned.
	if _, reusable := existingDownloadPrepareResult(outputPath, req); reusable {
		readUnlock := s.lockSessionLifecycleRead("download-artifact-" + req.ArtifactID)
		result, stillReusable := existingDownloadPrepareResult(outputPath, req)
		readUnlock()
		if stillReusable {
			writeDownloadPrepareResult(w, result)
			return
		}
	}
	// Claimed only once this request is committed to producing something: a
	// prepared download encodes on the GPU like any transcode, and the tone-map
	// recipe resolution just below runs ffmpeg probes on it too. Serving an
	// artifact that already exists touches neither, so a re-probe must not
	// refuse it.
	if !s.gpu.beginWork() {
		http.Error(w, "node is re-probing its hardware; retry shortly", http.StatusServiceUnavailable)
		return
	}
	defer s.gpu.endWork()
	if req.ToneMapRequested() {
		if err := s.resolveToneMapRecipe(r.Context(), &opts); err != nil {
			writeToneMapRecipeError(w, err)
			return
		}
	}
	unlock := s.lockSessionLifecycle("download-artifact-" + req.ArtifactID)
	defer unlock()
	if result, ok := existingDownloadPrepareResult(outputPath, req); ok {
		writeDownloadPrepareResult(w, result)
		return
	}
	if err := invalidateDownloadArtifactReceipt(outputPath); err != nil {
		http.Error(w, "failed to invalidate download artifact receipt", http.StatusInternalServerError)
		return
	}

	jobCtx := r.Context()
	s.activeJobs.Add(1)
	defer s.activeJobs.Add(-1)
	if s.tracker != nil {
		finishTracking := s.trackDownloadPrepare(jobCtx, nodesessions.SessionInfo{
			SessionID:  "download-" + req.ArtifactID,
			NodeURL:    s.tracker.NodeURL(),
			NodeName:   s.tracker.NodeName(),
			Type:       "download_prepare",
			CodecVideo: req.TargetCodecVideo,
			CodecAudio: req.TargetCodecAudio,
			Resolution: req.TargetResolution,
			StartedAt:  time.Now().UTC().Format(time.RFC3339),
		})
		defer finishTracking()
	}

	progress := s.prepareProgress.begin(req.ArtifactID, req.TotalDuration)
	defer s.prepareProgress.end(req.ArtifactID, progress)
	opts.PrepareProgressSink = progress
	if err := playback.PrepareFile(jobCtx, opts, outputPath); err != nil {
		if jobCtx.Err() == nil {
			slog.ErrorContext(jobCtx, "prepare download artifact", "component", "transcodenode", "artifact_id", req.ArtifactID, "error", err)
		}
		if isToneMapRecipeError(err) {
			writeToneMapRecipeError(w, err)
		} else {
			http.Error(w, "failed to prepare download artifact", http.StatusInternalServerError)
		}
		return
	}
	stat, err := os.Stat(outputPath)
	if err != nil || !stat.Mode().IsRegular() {
		http.Error(w, "prepared download artifact unavailable", http.StatusInternalServerError)
		return
	}
	result, validResult := expectedDownloadPrepareResult(req, stat.Size())
	if !validResult {
		_ = os.Remove(outputPath)
		http.Error(w, "prepared download artifact has invalid attestation", http.StatusInternalServerError)
		return
	}
	if downloadPrepareReceiptRequested(req) {
		if err := writeDownloadArtifactReceipt(outputPath, result); err != nil {
			_ = os.Remove(outputPath)
			http.Error(w, "failed to publish download artifact receipt", http.StatusInternalServerError)
			return
		}
	}
	writeDownloadPrepareResult(w, result)
}

func expectedDownloadPrepareResult(req downloadprepare.Request, fileSize int64) (downloadprepare.Result, bool) {
	result := downloadprepare.Result{ArtifactID: req.ArtifactID, FileSize: fileSize}
	if !downloadPrepareReceiptRequested(req) {
		return result, true
	}
	if req.ToneMapRequested() {
		if !req.ValidToneMapAttestation() {
			return downloadprepare.Result{}, false
		}
		result.ToneMapRecipeVersion = req.ToneMapRecipeVersion
		result.ToneMapMode = req.ToneMapMode
		result.ToneMapSourceRevisionFingerprint = req.ToneMapSourceRevision.Fingerprint()
	}
	if req.AudioRecipeRequested() && !req.StereoDownmixBoostRequested() {
		return downloadprepare.Result{}, false
	}
	if req.PreparedTracksRequested() && !req.ValidPreparedTracks() {
		return downloadprepare.Result{}, false
	}
	result.ExecutionFingerprint = req.ExecutionFingerprint()
	return result, result.ExecutionFingerprint != ""
}

func downloadPrepareReceiptRequested(req downloadprepare.Request) bool {
	return req.ExecutionAttestationRequested()
}

func existingDownloadPrepareResult(outputPath string, req downloadprepare.Request) (downloadprepare.Result, bool) {
	stat, err := os.Stat(outputPath)
	if err != nil || !stat.Mode().IsRegular() || stat.Size() <= 0 {
		return downloadprepare.Result{}, false
	}
	want, valid := expectedDownloadPrepareResult(req, stat.Size())
	if !valid {
		return downloadprepare.Result{}, false
	}
	if !downloadPrepareReceiptRequested(req) {
		return want, true
	}
	receipt, err := readDownloadArtifactReceipt(outputPath)
	if err != nil || receipt != want {
		return downloadprepare.Result{}, false
	}
	return receipt, true
}

// toneMapRecipeRequested reports whether any transported field claims that the
// request carries a tone-map recipe, including partial recipes that must fail.
func toneMapRecipeRequested(opts playback.TranscodeOpts) bool {
	return downloadprepare.NewRequest("", opts).ToneMapRequested()
}

// resolveToneMapRecipe validates the frozen selection against this node's live
// executor and replaces environment-specific filter and backend fields.
func resolveToneMapRecipe(ctx context.Context, opts *playback.TranscodeOpts) error {
	if opts == nil {
		return errors.New("missing tone-map recipe")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	resolveCtx, cancel := context.WithTimeout(ctx, playback.CapabilityEndpointTimeout(opts.HWAccel, opts.HWDevice))
	defer cancel()
	if err := resolveCtx.Err(); err != nil {
		return err
	}
	resolved, err := playback.ResolveToneMapExecutor(resolveCtx, *opts)
	if contextErr := resolveCtx.Err(); contextErr != nil {
		return fmt.Errorf("%w: %w", playback.ErrToneMapExecutorUnavailable, contextErr)
	}
	if err != nil {
		return err
	}
	*opts = resolved
	return nil
}

func writeToneMapRecipeError(w http.ResponseWriter, err error) {
	if errors.Is(err, playback.ErrToneMapExecutorUnavailable) {
		w.Header().Set(ToneMapExecutionErrorHeader, ToneMapExecutorUnavailableCode)
		http.Error(w, "tone-map executor unavailable", http.StatusServiceUnavailable)
		return
	}
	if errors.Is(err, playback.ErrToneMapSourceValidationUnavailable) {
		w.Header().Set(ToneMapExecutionErrorHeader, ToneMapSourceValidationUnavailableCode)
		http.Error(w, "tone-map source validation unavailable", http.StatusServiceUnavailable)
		return
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		http.Error(w, "tone-map capability probe unavailable", http.StatusServiceUnavailable)
		return
	}
	if errors.Is(err, tonemap.ErrSourceRevisionChanged) {
		w.Header().Set(ToneMapExecutionErrorHeader, ToneMapSourceRevisionChangedCode)
	} else if errors.Is(err, tonemap.ErrSourcePreflightRejected) {
		w.Header().Set(ToneMapExecutionErrorHeader, ToneMapSourcePreflightRejectedCode)
	}
	http.Error(w, "unsupported or stale tone-map recipe", http.StatusUnprocessableEntity)
}

func isToneMapRecipeError(err error) bool {
	return errors.Is(err, playback.ErrToneMapExecutorUnavailable) ||
		errors.Is(err, playback.ErrToneMapSourceValidationUnavailable) ||
		errors.Is(err, tonemap.ErrSourceRevisionChanged) ||
		errors.Is(err, tonemap.ErrSourcePreflightRejected)
}

func writeDownloadPrepareResult(w http.ResponseWriter, result downloadprepare.Result) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(result)
}

func (s *Server) sessionOutputDir(sessionID string) string {
	return filepath.Join(s.transcodeDir, sessionID)
}

// sessionIDPattern keeps a session id to one plain directory name under the
// transcode root. sessionOutputDir joins it unchecked, stop and the reapers
// RemoveAll that path, and FFmpeg expands % in the segment filename, so "." (the
// root), ".." (its parent), separators and % are all refused.
var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// validSessionID also refuses the directory holding prepared downloads when it
// sits under the same root, as it does by default. The comparison ignores case
// because a macOS node's volume usually does.
func (s *Server) validSessionID(sessionID string) bool {
	if !sessionIDPattern.MatchString(sessionID) {
		return false
	}
	reserved := s.artifactContainerName()
	return reserved == "" || !strings.EqualFold(sessionID, reserved)
}

func (s *Server) handleDownloadArtifact(w http.ResponseWriter, r *http.Request) {
	inFlightDone := s.trackInFlight()
	defer inFlightDone()
	artifactID := chi.URLParam(r, "artifact_id")
	if !downloadprepare.ValidArtifactID(artifactID) {
		http.NotFound(w, r)
		return
	}
	cfg := s.runtime.Config()
	if cfg == nil {
		http.Error(w, "node not configured", http.StatusServiceUnavailable)
		return
	}
	// Share the lock with other readers, but serialize with preparation and
	// deletion. A recovery HEAD must not report a definitive 404 while
	// PrepareFile is still publishing this artifact.
	unlock := s.lockSessionLifecycleRead("download-artifact-" + artifactID)
	defer unlock()
	path := filepath.Join(s.artifactRoot, artifactID+".mp4")
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			http.NotFound(w, r)
			return
		}
		http.Error(w, "artifact unavailable", http.StatusInternalServerError)
		return
	}
	defer func() { _ = f.Close() }()
	stat, err := f.Stat()
	if err != nil || !stat.Mode().IsRegular() {
		http.Error(w, "artifact unavailable", http.StatusInternalServerError)
		return
	}
	streamtelemetry.Attach(r.Context(), streamtelemetry.Attachment{})
	w.Header().Set("Content-Disposition", `attachment; filename="`+artifactID+`.mp4"`)
	w.Header().Set("Content-Type", playback.MimeFromExtension(path))
	w.Header().Set("ETag", `"`+artifactID+`-`+strconv.FormatInt(stat.Size(), 10)+`"`)
	if receipt, err := readDownloadArtifactReceipt(path); err == nil && receipt.ArtifactID == artifactID && receipt.FileSize == stat.Size() {
		downloadprepare.SetResultHeaders(w.Header(), receipt)
	}
	http.ServeContent(w, r, stat.Name(), stat.ModTime(), f)
}

func (s *Server) handleDeleteDownloadArtifact(w http.ResponseWriter, r *http.Request) {
	artifactID := chi.URLParam(r, "artifact_id")
	if !downloadprepare.ValidArtifactID(artifactID) {
		http.NotFound(w, r)
		return
	}
	cfg := s.runtime.Config()
	if cfg == nil {
		http.Error(w, "node not configured", http.StatusServiceUnavailable)
		return
	}
	unlock := s.lockSessionLifecycle("download-artifact-" + artifactID)
	defer unlock()
	path := filepath.Join(s.artifactRoot, artifactID+".mp4")
	if err := invalidateDownloadArtifactReceipt(path); err != nil {
		http.Error(w, "failed to remove artifact receipt", http.StatusInternalServerError)
		return
	}
	for _, candidate := range []string{path, path + ".part"} {
		if err := os.Remove(candidate); err != nil && !os.IsNotExist(err) {
			http.Error(w, "failed to remove artifact", http.StatusInternalServerError)
			return
		}
	}
	w.WriteHeader(http.StatusNoContent)
}

// trackDownloadPrepare runs the monitoring lifecycle off the request path.
// One goroutine owns both operations so Remove can never overtake Track, even
// when the encode completes before Redis responds. finish only signals that
// the job ended; it never waits for either bounded Redis operation.
func (s *Server) trackDownloadPrepare(ctx context.Context, info nodesessions.SessionInfo) func() {
	finished := make(chan struct{})
	var finishOnce sync.Once
	baseCtx := context.WithoutCancel(ctx)
	go func() {
		trackCtx, cancelTrack := context.WithTimeout(baseCtx, sessionTrackingOperationTimeout)
		s.tracker.Track(trackCtx, info)
		cancelTrack()

		<-finished
		removeCtx, cancelRemove := context.WithTimeout(baseCtx, sessionTrackingOperationTimeout)
		s.tracker.Remove(removeCtx, info.SessionID)
		cancelRemove()
	}()
	return func() {
		finishOnce.Do(func() { close(finished) })
	}
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	snapshot := s.metrics.Snapshot().RedactPaths()
	var artifacts *downloadstorage.Usage
	if usage, ok := s.artifactUsage(); ok {
		redacted := usage.RedactPath()
		artifacts = &redacted
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(HealthResponse{
		Status:           s.healthStatus(),
		ActiveJobs:       s.activeJobs.Load(),
		CapabilitiesHash: s.storedCapabilityHash(),
		System:           snapshot.System,
		GPU:              snapshot.GPU,
		Attribution:      snapshot.Attribution,
		SampledAt:        snapshot.SampledAt,
		Build:            buildinfo.Current(),
		Artifacts:        artifacts,
	}); err != nil {
		slog.WarnContext(r.Context(), "writing health response", "component", "transcodenode", "error", err)
	}
}

// artifactUsage answers from the background measurement of the artifact
// directory and starts a new one when the last is due. It never measures on
// the caller's goroutine: health must answer at the same speed whether or not
// the artifact volume is a hung network mount.
func (s *Server) artifactUsage() (downloadstorage.Usage, bool) {
	if s == nil || s.artifactProber == nil || s.artifactRoot == "" {
		return downloadstorage.Usage{}, false
	}
	return s.artifactProber.Current(s.artifactRoot, s.transcodeDir)
}

// StartMetricsSampler begins background resource sampling until ctx is
// canceled, and publishes the readings on /health, /status and /metrics.
//
// The scratch dir is the only mount a transcode node samples: it is the volume
// that silently kills transcodes when it fills, and it is the one path the node
// is guaranteed to be able to see. Media roots are the API host's to report,
// because path visibility varies per node and a node cannot tell "root I cannot
// see" from "root that does not exist".
func (s *Server) StartMetricsSampler(ctx context.Context) {
	if s == nil || ctx == nil {
		return
	}
	s.metrics = nodemetrics.NewSampler(nodemetrics.Options{
		// Fixed for this process: a node writes every session under the
		// directory it resolved at startup, so a later config edit does not move
		// the volume this one is filling.
		ScratchDir:       func() string { return s.transcodeDir },
		DeviceSessions:   playback.HWDeviceLoadSnapshot,
		DeviceIdentities: playback.SamplerDeviceIdentities,
	})
	s.metrics.Start(ctx)
}

// buildCapabilitySnapshot runs the node's full capability detection: hardware
// walk, tone-map probe, and transformation registry, hashed into one identity.
// It is the single assembly used by both the capability endpoint and the
// background snapshot, so the hash a health response advertises always
// describes the payload the endpoint would serve.
//
// The probes behind it are individually cached, so repeating this is cheap once
// the first pass has run.
// ErrCapabilityBuildBusy reports that a capability snapshot was not attempted
// because a re-probe holds the encoder. The previously published hash stands.
var ErrCapabilityBuildBusy = errors.New("capability build refused while the node is re-probing")

func (s *Server) buildCapabilitySnapshot(ctx context.Context) (playback.HWAccelInfo, error) {
	// A snapshot runs ffmpeg on the GPU whenever the probe caches are cold, so
	// it registers as GPU work. That is what stops a manual re-probe from
	// claiming an apparently idle encoder and running its own smoke matrix
	// beside this one.
	//
	// It deliberately does *not* refuse while transcodes are running. A node
	// under sustained load would then never refresh its inventory, and its
	// advertised hash would go stale indefinitely — a worse failure than the
	// cold-start contention this would avoid, which a positive probe result
	// caches away after the first success and which the next snapshot corrects.
	if !s.gpu.beginWork() {
		return playback.HWAccelInfo{}, ErrCapabilityBuildBusy
	}
	defer s.gpu.endWork()
	if s.capabilityBuildAdmitted != nil {
		s.capabilityBuildAdmitted()
	}
	s.capabilityBuildMu.Lock()
	defer s.capabilityBuildMu.Unlock()
	return s.buildCapabilitySnapshotLocked(ctx)
}

// buildCapabilitySnapshotLocked is buildCapabilitySnapshot's body. Callers must
// hold capabilityBuildMu; the re-probe takes it itself so its cache
// invalidation and its rebuild are one step no other builder can interleave
// with.
func (s *Server) buildCapabilitySnapshotLocked(ctx context.Context) (playback.HWAccelInfo, error) {
	ffmpegPath := ""
	configuredHWAccel := playback.HWAccelNone
	hwDevice := ""
	if cfg := s.runtime.Config(); cfg != nil {
		ffmpegPath = cfg.Playback.FFmpegPath
		configuredHWAccel = cfg.Playback.HWAccel
		hwDevice = cfg.Playback.HWDevice
	}
	resolveCtx, cancel := context.WithTimeout(ctx, toneMapCapabilityResolveTimeout(configuredHWAccel, hwDevice))
	defer cancel()
	// One detection walk answers both questions: Resolved honors the configured
	// backend's pass-through contract, and DetectedBackends explains it.
	//
	// A walk that ran out of budget is refused rather than published: it marks
	// unprobed backends Verified=false, which is byte-identical to a real
	// hardware failure, so hashing it would make the API persist a capability
	// regression for hardware that is fine.
	info, err := playback.DetectHWAccelWithFFmpegContextResult(resolveCtx, configuredHWAccel, ffmpegPath, hwDevice)
	if err != nil {
		return playback.HWAccelInfo{}, err
	}
	info.ProbeRequestTimeoutMillis = playback.CapabilityRequestTimeout(configuredHWAccel, hwDevice).Milliseconds()
	capabilities, err := tonemap.Probe(resolveCtx, playback.ResolveFFmpegPath(ffmpegPath), info.Resolved, hwDevice)
	if err != nil {
		return playback.HWAccelInfo{}, err
	}
	info.ToneMapCapabilities = capabilities
	registry, err := playback.ProbeTransformationRegistryWithToneMapV3Result(resolveCtx, ffmpegPath, info.ToneMapCapabilities)
	if err != nil {
		return playback.HWAccelInfo{}, err
	}
	info.Transformations = registry.Advertised()
	info.TransportFeatures = append(info.TransportFeatures, playback.TransportFeaturePreparedTracksV1,
		playback.TransportFeatureTrickplayExtractV1, playback.TransportFeatureTrickplayExtractV2,
		playback.TransportFeatureHLSSubtitleRenditionV1, playback.TransportFeatureHLSRemuxSubtitleRenditionV1)
	info.CapabilityHash = playback.ComputeCapabilityHash(info)
	return info, nil
}

// handleHWCapabilities reports live smoke-tested node capabilities.
func (s *Server) handleHWCapabilities(w http.ResponseWriter, r *http.Request) {
	info, err := s.buildCapabilitySnapshot(r.Context())
	if err != nil {
		http.Error(w, "capability probe unavailable", http.StatusServiceUnavailable)
		return
	}
	// A served report is as authoritative as a scheduled snapshot, so health
	// starts advertising this hash immediately rather than at the next tick.
	s.storeCapabilityHash(info.CapabilityHash)
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(info)
}

// capabilitySnapshotInterval is how often the node recomputes its capability
// snapshot. The probes behind it are cached, so this mostly re-reads sysfs and
// re-hashes; it exists to notice hardware or ffmpeg changing underneath a
// long-running node without waiting for a restart.
const capabilitySnapshotInterval = 15 * time.Minute

// StartCapabilitySnapshots keeps the capability hash published by /health
// current, in the background, until ctx is canceled. ready gates the first
// snapshot so it observes a primed encoder rather than racing warmup; a nil
// channel means snapshot immediately.
func (s *Server) StartCapabilitySnapshots(ctx context.Context, ready <-chan struct{}) {
	if s == nil || ctx == nil {
		return
	}
	go func() {
		if ready != nil {
			select {
			case <-ctx.Done():
				return
			case <-ready:
			}
		}
		s.refreshCapabilitySnapshot(ctx)
		ticker := time.NewTicker(capabilitySnapshotInterval)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				s.refreshCapabilitySnapshot(ctx)
			}
		}
	}()
}

func (s *Server) refreshCapabilitySnapshot(ctx context.Context) {
	info, err := s.buildCapabilitySnapshot(ctx)
	if err != nil {
		// Keep the previous hash: a failed probe is not evidence the hardware
		// changed, and clearing it would look like a downgrade to the API.
		slog.DebugContext(ctx, "transcode node capability snapshot failed", "component", "transcodenode", "error", err)
		return
	}
	if previous := s.storedCapabilityHash(); previous != "" && previous != info.CapabilityHash {
		slog.InfoContext(ctx, "transcode node capabilities changed", "component", "transcodenode",
			"previous_hash", previous, "hash", info.CapabilityHash, "resolved", info.Resolved)
	}
	s.storeCapabilityHash(info.CapabilityHash)
}

func toneMapCapabilityResolveTimeout(hardwareBackend, hardwareDevice string) time.Duration {
	return playback.CapabilityEndpointTimeout(hardwareBackend, hardwareDevice)
}

func (s *Server) handleChapterThumbnailExtract(w http.ResponseWriter, r *http.Request) {
	inFlightDone := s.trackInFlight()
	defer inFlightDone()
	var req chapterthumbs.RemoteExtractRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeChapterThumbnailError(w, http.StatusBadRequest, "invalid_request", "invalid request body")
		return
	}
	if strings.TrimSpace(req.InputPath) == "" {
		writeChapterThumbnailError(w, http.StatusBadRequest, "invalid_request", "input_path is required")
		return
	}
	chapterInput, releaseChapterInput, approved := s.approveRequestInput(w, r, req.InputPath, req.SourceGrant)
	if !approved {
		return
	}
	defer releaseChapterInput()
	req.InputPath = chapterInput
	if s.draining() {
		writeChapterThumbnailError(w, http.StatusServiceUnavailable, "node_unavailable", errNodeDraining)
		return
	}

	cfg := s.runtime.Config()
	if cfg == nil {
		writeChapterThumbnailError(w, http.StatusServiceUnavailable, "node_unavailable", "node not configured")
		return
	}
	// A QSV or VAAPI extraction reserves a render device and runs ffmpeg on it,
	// so it takes the same exclusion a transcode does. Without this the route
	// leaves the gate looking idle — it never touches activeJobs either — and a
	// re-probe could smoke-encode beside a live extraction.
	if !s.gpu.beginWork() {
		writeChapterThumbnailError(w, http.StatusServiceUnavailable, "node_unavailable",
			"node is re-probing its hardware; retry shortly")
		return
	}
	defer s.gpu.endWork()
	frame, reason, err := chapterthumbs.ExtractFrame(r.Context(), chapterthumbs.FrameExtractOptions{
		InputPath:            req.InputPath,
		SeekSeconds:          req.SeekSeconds,
		FFmpegPath:           cfg.Playback.FFmpegPath,
		HWAccel:              cfg.Playback.HWAccel,
		HWDevice:             cfg.Playback.HWDevice,
		ToneMap:              req.ToneMap,
		AllowSoftwareToneMap: req.AllowSoftwareToneMap,
	})
	if err != nil {
		writeChapterThumbnailError(w, http.StatusUnprocessableEntity, reason, err.Error())
		return
	}

	w.Header().Set("Content-Type", "image/jpeg")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(frame)
}

func writeChapterThumbnailError(w http.ResponseWriter, status int, reason string, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(chapterthumbs.RemoteExtractErrorResponse{
		Reason: reason,
		Error:  message,
	})
}

// requireBearer is middleware that admits only API servers and proxies: it
// checks the request's node signature (see nodeauth). The name predates
// signing and is kept because the route inventory classifies by it.
func (s *Server) requireBearer(next http.Handler) http.Handler {
	next = telemetry.TrustedHTTPHandler("worker", next)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cfg := s.runtime.Config()
		if cfg == nil {
			http.Error(w, "node not configured", http.StatusServiceUnavailable)
			return
		}
		if nodeauth.Verify(r, s.nodeKey) != nil {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// handleStart validates and starts a remote HLS transcode.
func (s *Server) handleStart(w http.ResponseWriter, r *http.Request) {
	inFlightDone := s.trackInFlight()
	defer inFlightDone()
	var req TranscodeStartRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if req.SessionID == "" || req.InputPath == "" {
		http.Error(w, "session_id and input_path are required", http.StatusBadRequest)
		return
	}
	if !s.validSessionID(req.SessionID) {
		http.Error(w, "invalid session_id", http.StatusBadRequest)
		return
	}
	if req.ThrottleSeconds < 0 {
		http.Error(w, "throttle_seconds must not be negative", http.StatusBadRequest)
		return
	}
	if err := validateAudioRecipeRequest(req); err != nil {
		http.Error(w, "invalid audio recipe", http.StatusBadRequest)
		return
	}
	if err := validateCopyFMP4RecipeRequest(req); err != nil {
		http.Error(w, "invalid copy-fmp4 recipe", http.StatusBadRequest)
		return
	}
	input, releaseInput, approved := s.approveRequestInput(w, r, req.InputPath, req.SourceGrant)
	if !approved {
		return
	}
	// Until the session is published the start owns the source; afterwards
	// the session does (holdSessionSource).
	inputOwned := true
	defer func() {
		if inputOwned {
			releaseInput()
		}
	}()
	// A draining node starts no new transcode, but it still replaces one it
	// runs: a Jellyfin audio-track switch re-posts the same session id here,
	// and refusing it would end the stream it is meant to keep alive. A start
	// admitted just before the drain began is counted by inFlight and then
	// activeJobs, so the drain waits for it like any other session.
	if s.draining() && !s.hostsSession(req.SessionID) {
		http.Error(w, errNodeDraining, http.StatusServiceUnavailable)
		return
	}
	cfg := s.runtime.Config()
	if cfg == nil {
		http.Error(w, "node not configured", http.StatusServiceUnavailable)
		return
	}
	// Held from here until the handler returns, by which point activeJobs
	// covers the session. Without the overlap a re-probe could start in the gap
	// between admitting this transcode and it becoming visible as an active
	// job, and its smoke encode would then race a live encoder session.
	if !s.gpu.beginWork() {
		http.Error(w, "node is re-probing its hardware; retry shortly", http.StatusServiceUnavailable)
		return
	}
	defer s.gpu.endWork()
	outputDir := s.sessionOutputDir(req.SessionID)

	opts := playback.TranscodeOpts{
		InputPath:                  input,
		OutputDir:                  outputDir,
		SessionID:                  req.SessionID,
		SourceVideoCodec:           req.SourceVideoCodec,
		SourceVideoProfile:         req.SourceVideoProfile,
		SourceVideoBitDepth:        req.SourceVideoBitDepth,
		SourceVideoProgressive:     req.SourceVideoProgressive,
		SourceVideoWidth:           req.SourceVideoWidth,
		SourceVideoHeight:          req.SourceVideoHeight,
		SourceAudioChannels:        req.SourceAudioChannels,
		SoftwareVideoDecode:        req.SoftwareVideoDecode,
		ToneMapPolicy:              req.ToneMapPolicy,
		ToneMapMode:                req.ToneMapMode,
		ToneMapSourceKind:          req.ToneMapSourceKind,
		ToneMapRecipeVersion:       req.ToneMapRecipeVersion,
		ToneMapPreflightRequired:   req.ToneMapPreflightRequired,
		ToneMapSourceRevision:      req.ToneMapSourceRevision,
		ToneMapDVConfigPresent:     req.ToneMapDVConfigPresent,
		ToneMapDVBLCompatIDPresent: req.ToneMapDVBLCompatIDPresent,
		ToneMapDVBLPresent:         req.ToneMapDVBLPresent,
		ToneMapDVRPUPresent:        req.ToneMapDVRPUPresent,
		VideoBitstreamFilter:       req.VideoBitstreamFilter,
		VideoSampleEntry:           req.VideoSampleEntry,
		VideoRange:                 req.VideoRange,
		CopyVideoMPEGTS:            req.CopyVideoMPEGTS,
		KeyframePlaylist:           req.KeyframePlaylist,
		SeekSeconds:                req.SeekSeconds,
		StreamOriginSeconds:        req.StreamOriginSeconds,
		CopySeekAnchorResolved:     req.CopySeekAnchorResolved,
		StartSegmentNumber:         req.StartSegmentNumber,
		TargetResolution:           req.TargetResolution,
		SourceFrameRate:            req.SourceFrameRate,
		SourceHeight:               req.SourceHeight,
		TargetCodecVideo:           req.TargetCodecVideo,
		TargetCodecAudio:           req.TargetCodecAudio,
		TargetAudioChannels:        req.TargetAudioChannels,
		TargetAudioBitrateKbps:     req.TargetAudioBitrateKbps,
		TargetBitrateKbps:          req.TargetBitrateKbps,
		SegmentDuration:            req.SegmentDuration,
		SegmentRetentionSeconds:    cfg.Playback.SegmentRetentionSeconds,
		FFmpegPath:                 cfg.Playback.FFmpegPath,
		HWAccel:                    req.HWAccel,
		// This node's configured device (or device list — StartTranscode
		// resolves it to one GPU), matching what reconstruction uses so fresh
		// and reconstructed sessions balance identically.
		HWDevice:                cfg.Playback.HWDevice,
		AudioTrackIndex:         req.AudioTrackIndex,
		RequireAudioTrack:       req.RequireAudioTrack,
		SubtitleTrackIndex:      req.SubtitleTrackIndex,
		SubtitleBurnIn:          req.SubtitleBurnIn,
		SubtitleCodec:           req.SubtitleCodec,
		SubtitleRendition:       req.SubtitleRendition,
		SubtitleRenditionTracks: req.SubtitleRenditionTracks,
		SubtitleRenditionSource: req.SubtitleRenditionSource,
		TotalDuration:           req.TotalDuration,
		FastStart:               true,
		NodeType:                nodeTypeTranscode,
		ExecutionMode:           "transcode_node",
		FFmpegLogSink:           s.ffmpegSink,
	}

	if opts.HWAccel == "" && cfg.Playback.HWAccel != "" {
		opts.HWAccel = cfg.Playback.HWAccel
	}
	if toneMapRecipeRequested(opts) {
		if err := s.resolveToneMapRecipe(r.Context(), &opts); err != nil {
			writeToneMapRecipeError(w, err)
			return
		}
	}
	s.reloadMu.RLock()
	defer s.reloadMu.RUnlock()
	if s.shuttingDown {
		http.Error(w, "node is shutting down", http.StatusServiceUnavailable)
		return
	}
	if s.runtime.Config() != cfg {
		http.Error(w, "node configuration changed", http.StatusServiceUnavailable)
		return
	}

	// Hold the per-session lifecycle lock across teardown → spawn → register so a
	// concurrent reconstruct cannot run a second ffmpeg writer against this
	// session's output dir while we replace it.
	unlock := s.lockSessionLifecycle(req.SessionID)

	// Start the replacement before touching an existing session. A transient
	s.mu.Lock()
	_, hasExisting := s.sessions[req.SessionID]
	s.mu.Unlock()
	replacementDir := ""
	published := false
	defer func() {
		if replacementDir != "" && !published {
			_ = os.RemoveAll(replacementDir)
		}
	}()
	if hasExisting {
		if tempDir, tempErr := os.MkdirTemp(s.transcodeDir, req.SessionID+"-replacement-"); tempErr == nil {
			opts.OutputDir = tempDir
			replacementDir = tempDir
		} else {
			unlock()
			http.Error(w, "failed to prepare transcode replacement", http.StatusInternalServerError)
			return
		}
	}
	// spawn or validation failure must leave a healthy live session intact.
	var session *playback.TranscodeSession
	var err error
	var startupErr *playback.TranscodeStartupError
	pipeline := s.autoTranscodePipeline(r.Context(), opts)
	readyStart := req.RequireReady || req.AutoFallbackReady && pipeline.Enabled()
	startupStartedAt := time.Now()
	var startupSpawn time.Duration
	if readyStart {
		// Every attempt writes into opts.OutputDir, the replacement directory
		// when a live session exists, and a failed attempt is closed before
		// the next, so the live session is untouched until publication. Under
		// hw_accel=auto an early exit moves to the next safer path; otherwise
		// the legacy retry mirrors the API server's local transport: an early
		// death under VideoToolbox retries once in software (there is no
		// alternate render device to move to), so a hardware encoder session
		// this Mac cannot create does not fail clustered playback while CPU
		// encoding was available.
		session, err = playback.StartReadyTranscode(r.Context(), pipeline, playback.TranscodeStartup{
			Timeout:     TranscodeStartReadinessTimeout,
			LegacyRetry: playback.TranscodeStartupRetryAccelChange,
			// Measure the launch separately from the manifest wait it performs
			// inline. The worker otherwise reports only the total, which is the
			// same misattribution the API transport had: a provider that never
			// answers looks like slow FFmpeg startup.
			Start: func(ctx context.Context, opts playback.TranscodeOpts) (*playback.TranscodeSession, error) {
				spawnStart := time.Now()
				started, startErr := playback.StartTranscode(ctx, opts)
				startupSpawn += time.Since(spawnStart)
				return started, startErr
			},
		})
	} else {
		session, err = playback.StartTranscode(r.Context(), opts)
	}
	if readyStart {
		startupTotal := time.Since(startupStartedAt)
		outcome := "ready"
		switch {
		case err == nil:
		case errors.As(err, &startupErr):
			outcome = "readiness_failed"
		case errors.Is(err, playback.ErrSourceDecodeRejected):
			outcome = "readiness_failed"
		default:
			outcome = "spawn_failed"
		}
		slog.InfoContext(r.Context(), "playback transport startup timing",
			"component", "transcodenode",
			"transport", "worker",
			"session", req.SessionID,
			"spawn_ms", startupSpawn.Milliseconds(),
			"manifest_wait_ms", (startupTotal - startupSpawn).Milliseconds(),
			"readiness_budget_ms", TranscodeStartReadinessTimeout.Milliseconds(),
			"total_ms", startupTotal.Milliseconds(),
			"outcome", outcome,
		)
	}
	if errors.As(err, &startupErr) {
		unlock()
		if r.Context().Err() != nil {
			// The API server abandoned the start; it stops the remote transcode itself.
			slog.InfoContext(r.Context(), "transcode start abandoned by caller", "component", "transcodenode", "error", err, "session", req.SessionID, "playback_session_id", req.SessionID)
			return
		}
		slog.ErrorContext(r.Context(), "transcode failed readiness check", "component", "transcodenode", "error", err, "session", req.SessionID, "playback_session_id", req.SessionID)
		http.Error(w, "transcode did not become ready", http.StatusInternalServerError)
		return

	}
	if err != nil {
		unlock()
		slog.ErrorContext(r.Context(), "start transcode", "component", "transcodenode", "error", err, "session", req.SessionID, "playback_session_id", req.SessionID)
		if isToneMapRecipeError(err) {
			writeToneMapRecipeError(w, err)
		} else {
			http.Error(w, "failed to start transcode", http.StatusInternalServerError)
		}
		return
	}

	// The replacement has successfully spawned, so retire the old session and
	// publish the new one under the same ID.
	s.mu.Lock()
	if old, ok := s.sessions[req.SessionID]; ok {
		delete(s.sessions, req.SessionID)
		delete(s.identities, req.SessionID)
		delete(s.lastAccess, req.SessionID)
		s.mu.Unlock()
		_ = s.closeSessionOffGPU(old)
		staleDir := outputDir + ".stale-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		if err := os.Rename(outputDir, staleDir); err == nil {
			go func() { _ = os.RemoveAll(staleDir) }()
		} else {
			_ = os.RemoveAll(outputDir)
		}
	} else {
		s.mu.Unlock()
	}

	s.holdSessionSource(session, releaseInput)
	inputOwned = false
	s.mu.Lock()
	s.sessions[req.SessionID] = session
	s.setIdentityLocked(req.SessionID, sessionIdentity{playbackSessionID: req.PlaybackSessionID})
	// A start is the API choosing this transport again (a Jellyfin retry or
	// audio switch reuses the id after stopping it), so it lifts the stop fence.
	delete(s.stoppedTranscodes, req.SessionID)
	published = true
	s.noteSessionAccessLocked(req.SessionID)
	s.mu.Unlock()
	unlock()
	s.activeJobs.Add(1)
	s.armSessionThrottler(session, req.ThrottleSeconds)

	// Track session in Redis off the request path — the API server (and
	// behind it the playback client) is blocked on this 202, and the
	// tracking write is monitoring-only.
	effectiveHWAccel := session.Opts().HWAccel
	encoderHWAccel := session.Opts().EffectiveEncoderHWAccel()
	trackCtx := context.WithoutCancel(r.Context())
	go s.tracker.Track(trackCtx, nodesessions.SessionInfo{
		SessionID:   req.SessionID,
		NodeURL:     s.tracker.NodeURL(),
		NodeName:    s.tracker.NodeName(),
		Type:        nodeTypeTranscode,
		CodecVideo:  req.TargetCodecVideo,
		CodecAudio:  req.TargetCodecAudio,
		Resolution:  req.TargetResolution,
		HWAccel:     encoderHWAccel,
		ToneMapMode: string(session.Opts().ToneMapMode),
		StartedAt:   time.Now().UTC().Format(time.RFC3339),
	})

	w.WriteHeader(http.StatusAccepted)
	_ = json.NewEncoder(w).Encode(TranscodeStartResponse{
		SessionID:               req.SessionID,
		Status:                  "started",
		HWAccel:                 effectiveHWAccel,
		EncoderHWAccel:          encoderHWAccel,
		ToneMapMode:             session.Opts().ToneMapMode,
		AudioRecipeVersion:      req.AudioRecipeVersion,
		RequireAudioTrack:       session.Opts().RequireAudioTrack,
		CopyFMP4RecipeVersion:   req.CopyFMP4RecipeVersion,
		ThrottleSeconds:         req.ThrottleSeconds,
		SoftwareVideoDecode:     session.Opts().SoftwareVideoDecode,
		KeyframePlaylist:        session.Opts().KeyframePlaylist,
		CopyVideoMPEGTS:         session.Opts().CopyVideoMPEGTS,
		SubtitleRendition:       session.HasSubtitleRendition(),
		SubtitleRenditionTracks: session.SubtitleRenditionTrackCount(),
	})
}

func softwareFallbackAllowed(value string) bool {
	return !strings.EqualFold(strings.TrimSpace(value), "gpu_only")
}

// recipeServesTransport reports whether a recipe card describes the transcode
// this node serves under transportID — the id in the node-facing URL.
//
// The two writers key that id differently and both shapes are accepted. A native
// v3 remote transcode runs under a plan-scoped transport id (so a prepared
// successor can coexist with its predecessor), recorded on the card as
// TranscodeTransportID; jellycompat runs under the upstream playback session id
// and leaves the field empty, so SessionID is the transport id there. A card
// that matches neither is a forged, stale, or misrouted request. An empty
// PlayMethod counts as a transcode card (back-compat).
func recipeServesTransport(card playback.RecipeCard, transportID string) bool {
	expected := card.SessionID
	if card.TranscodeTransportID != "" {
		expected = card.TranscodeTransportID
	}
	return expected == transportID && card.IsTranscodeRecipe() && playback.ValidateCopyFMP4RecipeCard(card) == nil
}

// recipeIsComplete reports whether a recipe carries the encode parameters
// ffmpeg needs. An identity-only card (the jellycompat node-hop token) is not
// complete and has to be resolved against the control-plane store.
func recipeIsComplete(card playback.RecipeCard) bool {
	return card.SegmentDuration > 0 && card.TargetCodecVideo != ""
}

// spawnReconstruct re-spawns ffmpeg for a lost session from its recipe card and
// registers it in the live map. It is only ever called inside the per-session
// single-flight in reconstructFromToken, so it is the sole writer racing to
// register sessionID. Returns nil if the spawn fails or the slot wait is canceled.
func (s *Server) spawnReconstruct(r *http.Request, sessionID string, requestedSegment int, card playback.RecipeCard, grant string) (*playback.TranscodeSession, error) {
	trackDone := s.trackInFlight()
	defer trackDone()
	if !s.validSessionID(sessionID) {
		slog.WarnContext(r.Context(), "transcode node reconstruct session id rejected", "component", "transcodenode", "session", sessionID)
		return nil, nil
	}
	// The core's grant names the file the recipe reads; the node opens it
	// through the core, never by the path alone.
	input, releaseInput, err := s.approveInput(r.Context(), card.InputPath, grant)
	if err != nil {
		slog.WarnContext(r.Context(), "transcode node reconstruct input rejected", "component", "transcodenode", "session", sessionID, "error", err)
		return nil, nil
	}
	inputOwned := true
	defer func() {
		if inputOwned {
			releaseInput()
		}
	}()
	card.InputPath = input
	s.mu.RLock()
	existing, ok := s.sessions[sessionID]
	s.mu.RUnlock()
	if ok {
		return existing, nil
	}
	cfg := s.runtime.Config()
	if cfg == nil {
		return nil, nil
	}
	// A reconstruct spawns ffmpeg on the GPU exactly as a fresh start does, so
	// it takes the same exclusion against a running capability re-probe. Held
	// until this call returns, by which point activeJobs covers the session.
	if !s.gpu.beginWork() {
		slog.InfoContext(r.Context(), "transcode node reconstruct deferred while re-probing hardware",
			"component", "transcodenode", "session", sessionID)
		return nil, nil
	}
	defer s.gpu.endWork()
	opts, err := s.reconstructOpts(r, sessionID, card, cfg)
	if err != nil {
		return nil, err
	}

	s.reloadMu.RLock()
	defer s.reloadMu.RUnlock()
	// A draining node that has reported itself drained rebuilds no lost
	// session: whoever read that may stop it. The client's next plan puts the
	// session on another node.
	if s.shuttingDown || s.reportedDrained() {
		return nil, nil
	}
	if s.runtime.Config() != cfg {
		return nil, nil
	}

	// Serialize against a concurrent fresh /transcode/start for this session so the
	// two never run ffmpeg writers against the same dir. Re-check under the lock and
	// yield to any live session rather than spawning a duplicate.
	unlock := s.lockSessionLifecycle(sessionID)
	defer unlock()
	s.mu.RLock()
	existing, ok = s.sessions[sessionID]
	s.mu.RUnlock()
	if ok {
		return existing, nil
	}
	// A stop records its fence under this lock, so a request that found no job
	// because the stop was tearing it down sees the fence here.
	if s.transcodeStopped(sessionID) {
		return nil, errTranscodeStopped
	}

	// Pace the cold-start burst only after this session owns its lifecycle lock.
	// A waiter behind an in-flight start must not consume capacity that unrelated
	// sessions need to reconstruct.
	release, ok := s.acquireReconstructSlot(r.Context())
	if !ok {
		return nil, r.Context().Err()
	}
	defer release()

	// Resume near the segment the client is actually requesting. The card records
	// the original start; if the client has played past it, spawning at the old
	// position forces a wait-then-seek stall. A negative requestedSegment (manifest
	// path) carries no segment context, so the card position stands.
	//
	// The fast seg×dur mapping is only valid for ENCODED transcodes, whose forced
	// keyframes make every segment exactly SegmentDuration long. Copy-mode segments
	// have variable durations, so seg×dur points at the wrong source time and causes
	// multi-second A/V desync after a restart. For copy-mode cards leave the card's
	// original start untouched and let the segment-recovery machinery seek forward
	// once the manifest is rebuilt. This mirrors doReconstructTranscode in
	// internal/playback/transcode_manager.go so both reconstruct paths stay consistent.
	if requestedSegment > card.StartSegmentNumber && card.SegmentDuration > 0 &&
		!strings.EqualFold(card.TargetCodecVideo, "copy") {
		opts.StartSegmentNumber = requestedSegment
		opts.SeekSeconds = float64(requestedSegment * card.SegmentDuration)
	}

	// Under hw_accel=auto the reconstruct walks the same safer paths as a
	// fresh start in this output directory, keeping a slow process rather than
	// duplicating it.
	pipeline := s.autoTranscodePipeline(r.Context(), opts)
	adaptive := pipeline.Enabled()
	var session *playback.TranscodeSession
	if adaptive {
		session, err = playback.StartReconstructTranscode(r.Context(), pipeline, playback.TranscodeStartup{Timeout: playback.ManifestStartupTimeout})
	} else {
		session, err = playback.StartTranscode(r.Context(), opts)
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "transcode node reconstruct start failed", "component", "transcodenode", "error", err,
			"session", sessionID, "playback_session_id", sessionID)
		return nil, err
	}

	session, err = s.retryReconstructInSoftware(r, sessionID, cfg, opts, adaptive, session)
	if err != nil {
		return nil, err
	}

	registered, held := s.registerReconstructed(r, sessionID, requestedSegment, opts.StartSegmentNumber, card, session, releaseInput)
	if held {
		inputOwned = false
	}
	return registered, nil
}

// reconstructOpts builds the ffmpeg options for rebuilding a lost session
// from its recipe card, with this node's live encode settings.
func (s *Server) reconstructOpts(r *http.Request, sessionID string, card playback.RecipeCard, cfg *config.Config) (playback.TranscodeOpts, error) {
	outputDir := s.sessionOutputDir(sessionID)
	opts := card.TranscodeOpts(outputDir, cfg.Playback.FFmpegPath, s.ffmpegSink)
	opts.SessionID = sessionID
	opts.Reconstructed = true
	// Recipe cards preserve the original launch tuning, but reconstruction must
	// retain the normal manifest cushion rather than the fresh-start fast path.
	opts.FastStart = false
	// Re-resolve environment-specific encode knobs from this node's live config; the
	// token deliberately omits HWAccel/HWDevice so an operator change applies on
	// rebuild. Run as a transcode node, not integrated (card.TranscodeOpts defaults).
	opts.HWAccel = cfg.Playback.HWAccel
	opts.HWDevice = cfg.Playback.HWDevice
	opts.SegmentRetentionSeconds = cfg.Playback.SegmentRetentionSeconds
	opts.NodeType = nodeTypeTranscode
	opts.ExecutionMode = "transcode_node"
	if toneMapRecipeRequested(opts) {
		err := s.resolveToneMapRecipe(context.WithoutCancel(r.Context()), &opts)
		if err != nil {
			slog.ErrorContext(r.Context(), "transcode node reconstruct tone-map recipe unavailable", "component", "transcodenode", "error", err,
				"session", sessionID, "playback_session_id", sessionID)
			return opts, err
		}
	}
	return opts, nil
}

// retryReconstructInSoftware waits for a rebuilt session's manifest when a
// software retry could change its accel, and restarts it in software when the
// hardware session died during startup. It returns the session to register.
func (s *Server) retryReconstructInSoftware(r *http.Request, sessionID string, cfg *config.Config, opts playback.TranscodeOpts,
	adaptive bool, session *playback.TranscodeSession,
) (*playback.TranscodeSession, error) {
	// Readiness is normally the caller's concern, but a VideoToolbox session
	// can die at encoder init (e.g. a session the hardware cannot create at
	// these dimensions), and registering the dead session would serve this
	// media as permanently missing. Outside the automatic pipeline, mirror
	// handleStart's software retry for the accel StartupRetryHWAccel would
	// change; other accels keep the existing register-immediately behavior.
	retryAccel := opts.HWAccel
	if !adaptive {
		retryAccel = playback.StartupRetryHWAccel(opts)
	}
	if retryAccel != opts.HWAccel {
		if _, waitErr := session.WaitForManifest(playback.ManifestStartupTimeout); waitErr != nil {
			if session.IsRunning() {
				slog.WarnContext(r.Context(), "reconstructed transcode slow to produce a manifest", "component", "transcodenode",
					"error", waitErr, "session", sessionID, "playback_session_id", sessionID)
			} else if !softwareFallbackAllowed(cfg.Playback.SoftwareFallback) {
				// gpu_only forbids the CPU decode+encode retry: close the dead
				// session and surface the failure instead of registering it as
				// a permanently missing source.
				_ = session.Close()
				slog.ErrorContext(r.Context(), "reconstructed transcode crashed during startup and software fallback is disabled",
					"component", "transcodenode", "error", waitErr, "session", sessionID, "playback_session_id", sessionID)
				return nil, waitErr
			} else {
				// Keep the shared output directory: the retry writes into it.
				_ = session.CloseProcess()
				slog.WarnContext(r.Context(), "reconstructed transcode crashed during startup; retrying with software encoding",
					"component", "transcodenode", "error", waitErr, "session", sessionID, "playback_session_id", sessionID)
				retryOpts := opts
				retryOpts.HWAccel = retryAccel
				retried, err := playback.StartTranscode(context.WithoutCancel(r.Context()), retryOpts)
				if err != nil {
					slog.ErrorContext(r.Context(), "transcode node reconstruct retry failed", "component", "transcodenode", "error", err,
						"session", sessionID, "playback_session_id", sessionID)
					return nil, err
				}
				session = retried
				if _, retryErr := session.WaitForManifest(playback.ManifestStartupTimeout); retryErr != nil {
					_ = session.Close()
					slog.ErrorContext(r.Context(), "reconstructed software retry failed readiness check", "component", "transcodenode", "error", retryErr,
						"session", sessionID, "playback_session_id", sessionID)
					return nil, retryErr
				}
			}
		}
	}
	return session, nil
}

// registerReconstructed publishes a rebuilt session, unless another path
// registered one first: then it closes only the duplicate ffmpeg and returns
// the winner. held reports whether the session took over releaseInput.
func (s *Server) registerReconstructed(r *http.Request, sessionID string, requestedSegment, startSegment int, card playback.RecipeCard,
	session *playback.TranscodeSession, releaseInput func(),
) (registered *playback.TranscodeSession, held bool) {
	// Yield to a winner registered by another path; close only the duplicate ffmpeg,
	// never the shared output directory the winner is actively serving.
	s.mu.Lock()
	if existing, ok := s.sessions[sessionID]; ok {
		s.mu.Unlock()
		_ = session.CloseProcess()
		return existing, false
	}
	s.holdSessionSource(session, releaseInput)
	s.sessions[sessionID] = session
	s.setIdentityLocked(sessionID, sessionIdentity{playbackSessionID: card.SessionID})
	s.noteSessionAccessLocked(sessionID)
	s.mu.Unlock()
	s.activeJobs.Add(1)
	s.armSessionThrottler(session, card.ThrottleSeconds)

	trackCtx := context.WithoutCancel(r.Context())
	go s.tracker.Track(trackCtx, nodesessions.SessionInfo{
		SessionID:   sessionID,
		NodeURL:     s.tracker.NodeURL(),
		NodeName:    s.tracker.NodeName(),
		Type:        nodeTypeTranscode,
		CodecVideo:  card.TargetCodecVideo,
		CodecAudio:  card.TargetCodecAudio,
		Resolution:  card.TargetResolution,
		HWAccel:     session.Opts().EffectiveEncoderHWAccel(),
		ToneMapMode: string(session.Opts().ToneMapMode),
		StartedAt:   time.Now().UTC().Format(time.RFC3339),
		AuthUserID:  card.UserID,
		ProfileID:   card.ProfileID,
		MediaFileID: card.MediaFileID,
	})

	slog.InfoContext(r.Context(), "transcode node session reconstructed from token", "component", "transcodenode",
		"session", sessionID, "playback_session_id", sessionID,
		"requested_segment", requestedSegment, "start_segment_number", startSegment)
	return session, true
}

// Shutdown prevents new sessions from registering, then closes every session
// owned by this node. Reconstruction recipes are deliberately retained: after
// the process restarts, a still-authorized client may rebuild its session.
func (s *Server) Shutdown(ctx context.Context) error {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	if s.shuttingDown {
		return nil
	}
	s.shuttingDown = true

	type victim struct {
		id      string
		session *playback.TranscodeSession
	}
	s.mu.Lock()
	victims := make([]victim, 0, len(s.sessions))
	for id, session := range s.sessions {
		victims = append(victims, victim{id: id, session: session})
	}
	clear(s.sessions)
	clear(s.identities)
	clear(s.lastAccess)
	s.mu.Unlock()

	var errs []error
	for _, victim := range victims {
		if err := ctx.Err(); err != nil {
			errs = append(errs, err)
		}
		if err := s.closeSessionOffGPU(victim.session); err != nil {
			errs = append(errs, fmt.Errorf("close session %s: %w", victim.id, err))
		}
		if s.tracker != nil {
			s.tracker.Remove(ctx, victim.id)
		}
	}
	return errors.Join(errs...)
}

// acquireReconstructSlot blocks until a reconstruct slot is free or the request
// context is canceled, returning a release func and true on success. The semaphore
// is lazily sized to NumCPU so a node restart paces its ffmpeg cold starts.
func (s *Server) acquireReconstructSlot(ctx context.Context) (func(), bool) {
	s.reconstructSemOnce.Do(func() {
		n := runtime.NumCPU()
		if n < 1 {
			n = 4
		}
		s.reconstructSem = make(chan struct{}, n)
	})
	select {
	case s.reconstructSem <- struct{}{}:
		return func() { <-s.reconstructSem }, true
	case <-ctx.Done():
		return nil, false
	}
}

// stopFencePruneInterval bounds how often a stop or remux registration sweeps
// the fence maps under mu. Every fence lookup compares its expiry with the
// current time, so an expired entry left until the next sweep is inert.
const stopFencePruneInterval = time.Minute

func (s *Server) pruneStopFencesLocked(now time.Time) {
	if now.Sub(s.lastStopFencePrune) < stopFencePruneInterval {
		return
	}
	s.lastStopFencePrune = now
	for id, expiresAt := range s.stoppedTranscodes {
		if !expiresAt.After(now) {
			delete(s.stoppedTranscodes, id)
		}
	}
}

// errTranscodeStopped is reconstructFromToken refusing a transport the API
// stopped on this node; callers answer it like a denied session.
var errTranscodeStopped = errors.New("transcode transport stopped")

// transcodeStopped reports whether the API stopped transportID on this node
// within the last stream-token lifetime and no start has reused it since.
func (s *Server) transcodeStopped(transportID string) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.stoppedTranscodes[transportID].After(time.Now())
}

func (s *Server) handleStop(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "session_id")

	// Serialize against in-flight starts and reconstructs. A RequireReady
	// start registers its job only after the readiness wait; a stop racing
	// that wait (the API rolling back a timed-out start) would otherwise miss
	// the map and 404, orphaning the just-spawned ffmpeg until the idle
	// reaper finds it. Blocking here until the start registers turns that
	// miss into a normal teardown.
	unlock := s.lockSessionLifecycle(sessionID)
	defer unlock()

	// The core deletes the transport's stored recipe before it calls here;
	// the node keeps only its in-memory fences.
	s.mu.Lock()
	now := time.Now()
	s.pruneStopFencesLocked(now)
	// Fence every stopped transport, found or not: a segment request already in
	// flight, or one carrying a retired transport's token, would otherwise rebuild
	// the job from its stream token after this stop returns. A release (the API
	// moving the transport to another node) keeps the id rebuildable here.
	if r.URL.Query().Get(playback.TranscodeStopFenceQueryParam) != "0" {
		if s.stoppedTranscodes == nil {
			s.stoppedTranscodes = make(map[string]time.Time)
		}
		s.stoppedTranscodes[sessionID] = now.Add(playback.MaxTokenTTL)
	}
	session, ok := s.sessions[sessionID]
	if ok {
		delete(s.sessions, sessionID)
		delete(s.identities, sessionID)
		delete(s.lastAccess, sessionID)
	}
	s.mu.Unlock()

	if ok {
		if err := s.closeSessionOffGPU(session); err != nil {
			slog.ErrorContext(r.Context(), "close transcode session", "component", "transcodenode", "error", err, "session", sessionID, "playback_session_id", sessionID)
		}
		if err := os.RemoveAll(s.sessionOutputDir(sessionID)); err != nil {
			slog.WarnContext(r.Context(), "remove transcode session directory", "component", "transcodenode", "session", sessionID, "error", err)
		}
	}

	if s.tracker != nil {
		// The job has already been stopped, so its record goes even if the
		// caller gave up on this request.
		removeCtx, cancelRemove := context.WithTimeout(context.WithoutCancel(r.Context()), sessionTrackingOperationTimeout)
		s.tracker.Remove(removeCtx, sessionID)
		cancelRemove()
	}
	if !ok {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "session_id")

	// Lookup and liveness refresh happen atomically so the idle reaper can
	// never unregister the job between them and tear down a session this
	// request is about to serve from.
	session, ok := s.acquireSessionTouched(sessionID)
	if !ok {
		// Lost the in-memory session (this node restarted): rebuild it from the
		// stream token the proxy forwarded. The manifest path carries no segment
		// context, so reconstruct at the recipe's original start position.
		var reconstructErr error
		session, reconstructErr = s.reconstructFromToken(r, sessionID, -1)
		if session == nil {
			writeReconstructFailure(w, reconstructErr)
			return
		}
		// A reconstruct that yielded to a concurrently registered winner has
		// not recorded this hit; count it so the reaper sees the liveness.
		s.touchSession(sessionID)
	}
	s.attachTelemetrySession(r, sessionID)

	if session.IsSourceRejected() {
		writeSourceDecodeRejected(w)
		return
	}

	var manifest []byte
	var err error
	if r.URL.Query().Get(playback.SourceTimelineQueryParam) == "1" {
		manifest, err = session.BuildSourceAlignedPlaybackManifest("segment/", r.URL.RawQuery)
	} else {
		manifest, err = session.BuildPlaybackManifest("segment/", r.URL.RawQuery)
	}
	if err == nil && manifest == nil {
		http.NotFound(w, r)
		return
	}
	if errors.Is(err, playback.ErrManifestQueryTooLong) {
		http.Error(w, "playlist request query too long", http.StatusBadRequest)
		return
	}
	if errors.Is(err, playback.ErrSubtitleRenditionNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		slog.ErrorContext(r.Context(), "get manifest", "component", "transcodenode", "error", err, "session", sessionID, "playback_session_id", sessionID)
		http.Error(w, "manifest not ready", http.StatusServiceUnavailable)
		return
	}
	playback.WarnIfPlaylistOversized(r.Context(), "transcodenode", sessionID, manifest)

	// The API relays a playlist requested without a stream token as-is,
	// headers included, so the shared writer sets the length (and gzips a
	// large playlist for a client that accepts it) here.
	playback.WriteHLSManifest(w, r, manifest)
}

func (s *Server) handleSegment(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "session_id")
	name := chi.URLParam(r, "name")

	// Lookup and liveness refresh happen atomically so the idle reaper can
	// never unregister the job between them and tear down a session this
	// request is about to serve from.
	session, ok := s.acquireSessionTouched(sessionID)
	if !ok {
		// Lost the in-memory session (this node restarted): rebuild it from the
		// forwarded stream token, seeked to the segment the client is requesting so
		// playback resumes near its position instead of restarting from the start.
		requestedSegment := -1
		if n, parseErr := playback.ParseSegmentNumber(name); parseErr == nil {
			requestedSegment = n
		} else if n, ok := playback.ParseSubtitleSegmentNumber(name); ok {
			requestedSegment = n
		} else if _, n, ok := playback.ParseSubtitleTrackSegment(name); ok {
			requestedSegment = n
		}
		var reconstructErr error
		session, reconstructErr = s.reconstructFromToken(r, sessionID, requestedSegment)
		if session == nil {
			writeReconstructFailure(w, reconstructErr)
			return
		}
		// A reconstruct that yielded to a concurrently registered winner has
		// not recorded this hit; count it so the reaper sees the liveness.
		s.touchSession(sessionID)
	}
	s.attachTelemetrySession(r, sessionID)

	if _, ok := playback.ParseSubtitleSegmentNumber(name); ok || func() bool { _, _, ok := playback.ParseSubtitleTrackSegment(name); return ok }() {
		// Subtitle rendition segments never wait out or restart the video
		// pipeline: they are answered from the cues already on disk.
		session.ServeSubtitleSegment(w, r, name)
		return
	}
	// A generation whose decoder has rejected the source cannot produce a
	// playable segment; answer permanently so the client replans instead of
	// retrying garbage output.
	if session.IsSourceRejected() {
		writeSourceDecodeRejected(w)
		return
	}

	// A detached far-seek restart that failed without rotating the generation
	// latches its verdict; answer it instead of scheduling a second restart that
	// would return stale_generation again.
	if restartErr := session.AsyncRestartFailure(); restartErr != nil {
		if isToneMapRecipeError(restartErr) {
			writeToneMapRecipeError(w, restartErr)
			return
		}
		if errors.Is(restartErr, playback.ErrSourceDecodeRejected) {
			writeSourceDecodeRejected(w)
			return
		}
		if errors.Is(restartErr, playback.ErrStaleSegmentGeneration) {
			http.Error(w, "segment generation is stale", http.StatusPreconditionFailed)
			return
		}
		http.Error(w, "segment not found", http.StatusNotFound)
		return
	}

	segmentName := name
	requestedGeneration := strings.TrimSpace(r.URL.Query().Get(playback.GenerationQueryParam))
	continuationServe := false
	continuationSuccessorToken := ""
	var segmentLease *playback.SegmentLease
	var err error
	// Route a stale token by the explicit restart predecessor relationship before
	// touching the filesystem. The segment may already exist under the live
	// generation, but that does not make it answerable for an older token:
	// only the generation displaced by the most recent in-place restart (with
	// the same emitted recipe) may be continued from the live generation.
	// Anything else is rejected here, before the missing-segment wait/restart
	// machinery, because that recovery rebuilds the live generation, which is
	// not the generation this request named.
	if requestedGeneration != "" && !session.MatchesGenerationToken(requestedGeneration) {
		if restartStart, successorToken, ok := session.RestartContinuationSegment(requestedGeneration, segmentName); ok {
			slog.InfoContext(r.Context(), "transcode node segment served from the live generation after an in-place restart",
				"component", "transcodenode",
				"segment", segmentName,
				"restart_start_segment", restartStart,
				"session", sessionID,
				"playback_session_id", sessionID,
			)
			continuationServe = true
			continuationSuccessorToken = successorToken
			requestedGeneration = ""
			segmentLease, err = session.OpenSegmentForGeneration(segmentName, "")
		} else {
			err = playback.ErrStaleSegmentGeneration
		}
	} else {
		segmentLease, err = session.OpenSegmentForGeneration(segmentName, requestedGeneration)
	}
	// A name the writer has opened but not finished is not a segment yet. Wait
	// for it within the same budget a missing segment gets rather than entering
	// the restart machinery, which would not make those bytes whole.
	if err != nil && errors.Is(err, playback.ErrSegmentIncomplete) {
		segmentLease, err = session.WaitForOpenSegmentContext(r.Context(), name, session.SegmentCompletionBudget())
	}
	if err != nil && errors.Is(err, playback.ErrSegmentNotFound) {
		segNum, parseErr := playback.ParseSegmentNumber(name)
		if parseErr == nil {
			// The restart clock starts before any stalled-head wait so that
			// wait and the restart continuation share one bounded budget.
			recoveryStarted := time.Now()
			now := time.Now()
			// Arrival order, not wait expiry, decides which overlapping request
			// owns the generation's next restart.
			recoverySeq := session.BeginSegmentRecovery()
			decision := session.SegmentRecoveryDecisionForRequest(segNum, recoverySeq, now)
			if decision.SeekTarget {
				session.MarkSegmentSeek(recoverySeq)
			}
			segmentStalled := false
			lastProducedAgeMS := int64(-1)
			if !decision.Progress.LastProducedAt.IsZero() {
				lastProducedAgeMS = now.Sub(decision.Progress.LastProducedAt).Milliseconds()
			}
			slog.InfoContext(r.Context(), "transcode segment missing", "component", "transcodenode",
				"segment", name,
				"requested_segment", segNum,
				"produced_head", decision.Progress.ProducedHead,
				"last_requested_segment", decision.Progress.LastRequestedSegment,
				"start_segment_number", decision.Progress.StartSegmentNumber,
				"last_produced_age_ms", lastProducedAgeMS,
				"wait_timeout_ms", decision.WaitTimeout.Milliseconds(),
				"reason", decision.Reason,
				"session", sessionID,
				"playback_session_id", sessionID,
			)
			if decision.Wait {
				slog.InfoContext(r.Context(), "transcode segment wait", "component", "transcodenode",
					"segment", name,
					"requested_segment", segNum,
					"produced_head", decision.Progress.ProducedHead,
					"last_requested_segment", decision.Progress.LastRequestedSegment,
					"start_segment_number", decision.Progress.StartSegmentNumber,
					"last_produced_age_ms", lastProducedAgeMS,
					"wait_timeout_ms", decision.WaitTimeout.Milliseconds(),
					"reason", decision.Reason,
					"session", sessionID,
					"playback_session_id", sessionID,
				)
				segmentLease, err = session.WaitForOpenSegmentRecoveryContext(r.Context(), name, "", recoverySeq, decision.WaitTimeout, 0)
				if errors.Is(err, playback.ErrSegmentRecoverySuperseded) {
					// A newer seek replaced this target; answer the fence so
					// this request follows the newest playlist.
					err = playback.ErrStaleSegmentGeneration
				}
				if errors.Is(err, playback.ErrSegmentNotFound) {
					slog.InfoContext(r.Context(), "transcode segment wait timeout", "component", "transcodenode",
						"segment", name,
						"requested_segment", segNum,
						"produced_head", decision.Progress.ProducedHead,
						"last_requested_segment", decision.Progress.LastRequestedSegment,
						"start_segment_number", decision.Progress.StartSegmentNumber,
						"last_produced_age_ms", lastProducedAgeMS,
						"wait_timeout_ms", decision.WaitTimeout.Milliseconds(),
						"reason", decision.Reason,
						"stalled", segmentStalled,
						"session", sessionID,
						"playback_session_id", sessionID,
					)
				}
			}

			// A newer seek that arrived while this request waited owns the
			// generation: restarting here would apply the older target and
			// leave the viewer's position unproduced.
			if errors.Is(err, playback.ErrSegmentNotFound) && decision.RestartOnTimeout &&
				session.SegmentRecoverySuperseded(recoverySeq) {
				err = playback.ErrStaleSegmentGeneration
			}
			if errors.Is(err, playback.ErrSegmentNotFound) && decision.RestartOnTimeout {
				_, ok, restartErr := s.restartSegmentLockedForRecovery(
					r.Context(),
					sessionID,
					session,
					segNum,
					recoverySeq,
				)
				if errors.Is(restartErr, playback.ErrSegmentRecoverySuperseded) {
					err = playback.ErrStaleSegmentGeneration
					restartErr = nil
				}
				// A restart skipped because the request ended is not a failure.
				if restartErr != nil && !errors.Is(restartErr, playback.ErrManifestNotReady) && !errors.Is(restartErr, r.Context().Err()) {
					slog.ErrorContext(r.Context(), "restart transcode node at missing segment", "component", "transcodenode", "error", restartErr, "segment", name, "session", sessionID, "playback_session_id", sessionID)
				}

				if restartErr != nil {
					err = restartErr
				} else if ok {
					slog.InfoContext(r.Context(), "transcode node seek restart", "component", "transcodenode",
						"segment", name,
						"requested_segment", segNum,
						"produced_head", decision.Progress.ProducedHead,
						"start_segment_number", decision.Progress.StartSegmentNumber,
						"reason", decision.Reason,
						"stalled", segmentStalled,
						"session", sessionID,
						"playback_session_id", sessionID,
					)
					// Hold this request through the restart it just scheduled
					// and serve the segment the restart produces. This is the
					// same continuation contract as the API segment handler:
					// cluster deployments must not answer a far seek with a
					// stale-generation verdict while a single-node server
					// serves it. The wait spends only the request's remaining
					// hold budget and still surfaces a failed restart's verdict.
					segmentLease, err = session.WaitForRestartContinuationForRecovery(
						name,
						playback.RestartContinuationRemaining(recoveryStarted),
						recoverySeq,
					)
					if errors.Is(err, playback.ErrSegmentRecoverySuperseded) {
						err = playback.ErrStaleSegmentGeneration
					}
					if err == nil {
						if requestedGeneration != "" {
							if _, successorToken, ok := session.RestartContinuationSegment(requestedGeneration, name); ok {
								continuationSuccessorToken = successorToken
							} else if session.MatchesGenerationToken(requestedGeneration) {
								continuationSuccessorToken = requestedGeneration
							} else {
								_ = segmentLease.Close()
								segmentLease = nil
								err = playback.ErrStaleSegmentGeneration
							}
						}
					}
					if err == nil {
						continuationServe = true
					}
				} else if errors.Is(err, playback.ErrSegmentNotFound) {
					_, _, restartErr := s.restartSegmentLockedForRecovery(
						r.Context(),
						sessionID,
						session,
						segNum,
						recoverySeq,
					)
					if errors.Is(restartErr, playback.ErrSegmentRecoverySuperseded) {
						// A newer seek owns the generation; do not wait here.
						err = playback.ErrStaleSegmentGeneration
					} else {
						if restartErr != nil && !errors.Is(restartErr, playback.ErrManifestNotReady) {
							slog.ErrorContext(r.Context(), "restart transcode node at missing segment", "component", "transcodenode", "error", restartErr, "segment", name, "session", sessionID, "playback_session_id", sessionID)
						}
						segmentLease, err = session.WaitForOpenSegmentRecoveryContext(r.Context(), name, "", recoverySeq, 30*time.Second, 0)
						if errors.Is(err, playback.ErrSegmentRecoverySuperseded) {
							err = playback.ErrStaleSegmentGeneration
						}
					}
				}
				if err == nil && !ok && restartErr == nil && session.IsCopyVideo() {
					err = playback.ErrSegmentNotFound
				}
			}
		} else if session.IsRunning() {
			// Non-numbered segment (e.g., init.mp4 for fMP4 HLS).
			// Wait briefly — the init segment is written almost immediately.
			segmentLease, err = session.WaitForOpenSegmentContext(r.Context(), name, 10*time.Second)
		}
	}
	if err != nil {
		if r.Context().Err() != nil {
			// net/http also ends the context of a client that only
			// half-closed and is still reading. Answer it as a timed-out
			// wait would: writing nothing reaches it as an empty 200.
			err = playback.ErrSegmentNotFound
		}
		if isToneMapRecipeError(err) {
			writeToneMapRecipeError(w, err)
			return
		}
		if errors.Is(err, playback.ErrSourceDecodeRejected) {
			writeSourceDecodeRejected(w)
			return
		}
		if errors.Is(err, playback.ErrStaleSegmentGeneration) {
			http.Error(w, "segment generation is stale", http.StatusPreconditionFailed)
			return
		}
		if errors.Is(err, playback.ErrSegmentIncomplete) {
			// The bytes exist but are not a whole segment. Answer the retry the
			// client already understands instead of a body it cannot decode.
			w.Header().Set("Retry-After", strconv.Itoa(playback.SegmentIncompleteRetryAfterSeconds))
			http.Error(w, "segment is not complete yet", http.StatusServiceUnavailable)
			return
		}
		http.Error(w, "segment not found", http.StatusNotFound)
		return
	}
	// A wait or restart above can hand back a lease from a different generation
	// than the URL named; refuse it rather than serve mixed-generation bytes.
	// A continuation serve is allowed only for the exact successor generation
	// that displaced the request's token. If another restart landed while the
	// request waited, its lease is a later generation and the old token no
	// longer names that timeline.
	if continuationSuccessorToken != "" {
		if segmentLease == nil || segmentLease.GenerationToken != continuationSuccessorToken {
			if segmentLease != nil {
				_ = segmentLease.Close()
			}
			segmentLease = nil
			err = playback.ErrStaleSegmentGeneration
		}
	}
	// The fence above can only produce the stale-generation verdict, and it
	// deliberately clears the lease. Answer it here exactly as the API handler
	// does; falling through would dereference a nil lease below when a second
	// in-place restart lands while this request is held.
	if err != nil {
		http.Error(w, "segment generation is stale", http.StatusPreconditionFailed)
		return
	}
	if !continuationServe {
		if segmentLease, err = playback.FenceSegmentLease(segmentLease, requestedGeneration); err != nil {
			http.Error(w, "segment generation is stale", http.StatusPreconditionFailed)
			return
		}
	}

	w.Header().Set("Cache-Control", "no-store, max-age=0")
	w.Header().Set("Pragma", "no-cache")
	proxied := r.Header.Get(transcodeproxy.RequestHeader) == "1"
	if proxied {
		w.Header().Set(transcodeproxy.GenerationHeader, segmentLease.GenerationToken)
	}
	defer func() { _ = segmentLease.Close() }()
	complete, serveErr := playback.ServeSegmentLease(w, r, segmentLease)
	if serveErr != nil {
		if errors.Is(serveErr, playback.ErrSegmentIncomplete) {
			w.Header().Set("Retry-After", strconv.Itoa(playback.SegmentIncompleteRetryAfterSeconds))
			http.Error(w, "segment is not complete yet", http.StatusServiceUnavailable)
			return
		}
		http.Error(w, "segment not found", http.StatusNotFound)
		return
	}
	if !proxied && r.Method == http.MethodGet && complete {
		if segmentNumber, parseErr := playback.ParseSegmentNumber(name); parseErr == nil {
			session.ReportSegmentDownloadedForGeneration(segmentNumber, segmentLease.Generation)
		}
	}
}

// handleSegmentDownloaded records completion only after the central API has
// delivered the full segment to its downstream playback client. The generation
// returned with the original segment response prevents a delayed acknowledgement
// from advancing a replacement FFmpeg timeline.
func (s *Server) handleSegmentDownloaded(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "session_id")
	name := chi.URLParam(r, "name")
	segmentNumber, err := playback.ParseSegmentNumber(name)
	if err != nil {
		http.Error(w, "invalid segment", http.StatusBadRequest)
		return
	}
	generationToken := r.Header.Get(transcodeproxy.GenerationHeader)
	if generationToken == "" {
		http.Error(w, "invalid segment generation", http.StatusBadRequest)
		return
	}

	session, ok := s.acquireSessionTouched(sessionID)
	if !ok {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	session.ReportSegmentDownloadedForGenerationToken(segmentNumber, generationToken)
	w.WriteHeader(http.StatusNoContent)
}

// outputBoundResponse is the node's answer to whether a transport's client is
// waiting on the encoder.
type outputBoundResponse struct {
	OutputBound bool `json:"output_bound"`
}

// handleOutputBound tells the core whether the client of a transport this node
// runs is waiting on its encoder: a restart is replacing FFmpeg, or the client
// has fetched all produced segments but at most the newest
// (playback.TranscodeSession.OutputBoundsClient). A stall the client reports
// then was paced by this node's encoder, not the link, and the core learns no
// bandwidth limit from it. A transport the node does not run is 404, and the read
// neither reconstructs one nor counts as client activity.
func (s *Server) handleOutputBound(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "session_id")
	s.mu.RLock()
	session, transcoding := s.sessions[sessionID]
	s.mu.RUnlock()
	if !transcoding {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(outputBoundResponse{OutputBound: transcoding && session.OutputBoundsClient()}); err != nil {
		slog.WarnContext(r.Context(), "write output-bound response", "component", "transcodenode", "session", sessionID, "error", err)
	}
}

// handleReloadConfig re-reads this node's configuration and nothing else.
//
// It exists because /admin/force-reload is destructive: it tears down every
// live playback session so a configuration change cannot leave a running ffmpeg
// on stale settings. That is the right answer when an operator asks for it
// explicitly, and the wrong one for the control plane's own housekeeping — the
// API nudges a node after its acceleration overrides change, and a policy edit
// that says it applies to new transcodes must not interrupt the ones already
// playing. Sessions keep the settings they started with, which is exactly what
// the override documentation promises.
func (s *Server) handleReloadConfig(w http.ResponseWriter, r *http.Request) {
	// The same lock the destructive route takes, so a start cannot be admitted
	// against a config this reload is in the middle of replacing.
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	if err := s.runtime.ForceReload(r.Context()); err != nil {
		http.Error(w, "reload failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	slog.InfoContext(r.Context(), "transcode node configuration reloaded", "component", "transcodenode")
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleForceReload(w http.ResponseWriter, r *http.Request) {
	s.reloadMu.Lock()
	defer s.reloadMu.Unlock()
	if err := s.runtime.ForceReload(r.Context()); err != nil {
		http.Error(w, "reload failed: "+err.Error(), http.StatusInternalServerError)
		return
	}
	if err := s.teardownForForceReload(r.Context()); err != nil {
		http.Error(w, "force reload teardown failed: "+err.Error(), http.StatusInternalServerError)
		return
	}

	slog.InfoContext(r.Context(), "transcode force reload completed", slog.String("component", "transcodenode"))
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) teardownForForceReload(ctx context.Context) error {
	var authorityErr error
	if s.core != nil {
		if err := s.core.RevokeRecipes(ctx); err != nil {
			authorityErr = fmt.Errorf("revoke this node's recipes: %w", err)
		}
	}

	type forceReloadVictim struct {
		id      string
		session *playback.TranscodeSession
	}
	s.mu.RLock()
	victims := make([]forceReloadVictim, 0, len(s.sessions))
	for id, session := range s.sessions {
		victims = append(victims, forceReloadVictim{id: id, session: session})
	}
	s.mu.RUnlock()

	for _, victim := range victims {
		unlock := s.lockSessionLifecycle(victim.id)

		s.mu.Lock()
		if current, ok := s.sessions[victim.id]; !ok || current != victim.session {
			s.mu.Unlock()
			unlock()
			continue
		}
		delete(s.sessions, victim.id)
		delete(s.identities, victim.id)
		delete(s.lastAccess, victim.id)
		s.mu.Unlock()

		_ = s.closeSessionOffGPU(victim.session)
		if err := os.RemoveAll(s.sessionOutputDir(victim.id)); err != nil {
			slog.WarnContext(ctx, "remove transcode session directory during reload", "component", "transcodenode", "session", victim.id, "error", err)
		}

		// Drop only this victim from the tracker. A blanket Cleanup here would
		// also wipe unrelated tracker-only work, such as an active download
		// preparation, even though force reload does not stop that job.
		if s.tracker != nil {
			s.tracker.Remove(ctx, victim.id)
		}
		unlock()
	}
	return authorityErr
}

func (s *Server) handleStatus(w http.ResponseWriter, r *http.Request) {
	s.mu.RLock()
	sessionIDs := make([]string, 0, len(s.sessions))
	for id := range s.sessions {
		sessionIDs = append(sessionIDs, id)
	}
	s.mu.RUnlock()

	snapshot := s.metrics.Snapshot()
	var artifacts *downloadstorage.Usage
	if usage, ok := s.artifactUsage(); ok {
		artifacts = &usage
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(statusResponse{
		Status:      "ok",
		ActiveJobs:  s.activeJobs.Load(),
		Sessions:    sessionIDs,
		System:      snapshot.System,
		GPU:         snapshot.GPU,
		Attribution: snapshot.Attribution,
		SampledAt:   snapshot.SampledAt,
		Artifacts:   artifacts,
	})
}

// setIdentityLocked records the playback session transportID serves. The
// caller holds mu.
func (s *Server) setIdentityLocked(transportID string, identity sessionIdentity) {
	if s.identities == nil {
		s.identities = make(map[string]sessionIdentity)
	}
	s.identities[transportID] = identity
}
