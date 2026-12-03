package handlers

// DavyFlix: helpers the upstream Insights handlers (admin_insights*.go, ported
// from Silo-Server/silo-server #5269 and #5279) need but that live in
// upstream's rewritten playback/history layer, which this fork does not adopt
// (see docs/architecture/fork-divergence.md). Insights reads the fork's own
// admin_playback_history rows, including plays merged by
// playback_history_merge.go, so nothing here writes history.

import (
	"slices"
	"strings"

	"github.com/Silo-Server/silo-server/internal/playback"
)

const (
	insightsUnknownKey = "unknown"

	// Resolution labels Insights uses beyond the transcode ladder's.
	insightsResolution4320p = "4320p"
	insightsResolutionUHD   = "uhd"

	// Recorded play methods, including the legacy spellings older rows carry.
	legacyPlayMethodDirect = "direct_play"
	legacyPlayMethodRemux  = "direct_stream"

	effectivePlayMethodDirect = "direct"
	effectivePlayMethodRemux  = "remux"
)

// canonicalPlayMethod folds a recorded play method to direct, remux or
// transcode; "" for others.
func canonicalPlayMethod(method string) string {
	switch strings.ToLower(strings.TrimSpace(method)) {
	case string(playback.PlayDirect), legacyPlayMethodDirect:
		return string(playback.PlayDirect)
	case string(playback.PlayRemux), legacyPlayMethodRemux:
		return string(playback.PlayRemux)
	case string(playback.PlayTranscode):
		return string(playback.PlayTranscode)
	default:
		return ""
	}
}

// insightsAdaptationReasons is upstream's closed adaptation-reason vocabulary
// (internal/playback/adaptation_reasons_v3.go upstream), in report order. The
// fork's planner does not record reasons yet, so rows carry none; the list
// keeps a value a newer writer stores from showing raw.
var insightsAdaptationReasons = []string{
	"video_codec_unsupported",
	"video_capability_unconfirmed",
	"dynamic_range_unsupported",
	"resolution_limit",
	"bandwidth_limit",
	"buffering",
	"bandwidth_cap",
	"server_bitrate_limit",
	"quality_selected",
	"subtitle_burn_in",
	"direct_play_failed",
	"audio_codec_unsupported",
	"audio_channels_unsupported",
	"device_workaround",
	"audio_track_selection",
	"container_unsupported",
	"subtitle_unsupported",
}

// normalizeAdaptationReasons keeps the known reasons, once each, in
// vocabulary order.
func normalizeAdaptationReasons(reasons []string) []string {
	var out []string
	for _, reason := range insightsAdaptationReasons {
		if slices.Contains(reasons, reason) {
			out = append(out, reason)
		}
	}
	return out
}

// insightsResolutionLabel converts video dimensions to the label stored on
// media_files.resolution (upstream scanner.ResolutionLabel).
func insightsResolutionLabel(width, height int) string {
	switch {
	case width <= 0 && height <= 0:
		return ""
	case width <= 854 && height <= 480:
		return transcodeResolution480p
	case width <= 1280 && height <= 962:
		return transcodeResolution720p
	case width <= 2560 && height <= 1440:
		return transcodeResolution1080p
	case width <= 4096 && height <= 3072:
		return transcodeResolution2160p
	case width <= 8192 && height <= 6144:
		return insightsResolution4320p
	default:
		return transcodeResolution2160p
	}
}
