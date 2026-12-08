package tonemap

// Probe candidate selection: which tone-map filters the probe tries, in what
// order, and how it ranks a partial result against the next candidate. Split
// from probe.go to keep that file under the size ratchet.

import (
	"context"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"
)

// softwareFilterCandidates returns the listed software tone-map filters in
// preference order: silo_tonemap > tonemapx > tonemap. silo_tonemap writes
// BT.709 directly and needs no zscale; the other two do.
func softwareFilterCandidates(filters []byte) []string {
	if !FilterListingHas(filters, "sidedata") {
		return nil
	}
	var candidates []string
	if FilterListingHas(filters, SoftwareFilterSilo) {
		candidates = append(candidates, SoftwareFilterSilo)
	}
	if FilterListingHas(filters, "zscale") {
		if FilterListingHas(filters, SoftwareFilterBT2390) {
			candidates = append(candidates, SoftwareFilterBT2390)
		}
		if FilterListingHas(filters, SoftwareFilterHable) {
			candidates = append(candidates, SoftwareFilterHable)
		}
	}
	return candidates
}

// hardwareFilterCandidates returns the hardware tone-map filters a backend can
// run on the configured devices, in preference order (Silo FFmpeg filter
// first, then the Jellyfin / stock FFmpeg fallback).
func hardwareFilterCandidates(backend, hardwareDevice string) []string {
	switch backend {
	case BackendQSV:
		return []string{HardwareFilterSiloOpenCL, HardwareFilterOpenCL}
	case BackendNVENC:
		return []string{HardwareFilterSiloCUDA, HardwareFilterCUDA}
	case BackendVideoToolbox:
		return []string{HardwareFilterSiloVideoToolbox, HardwareFilterVideoToolbox}
	case BackendVAAPI:
		if vaapiFilter(hardwareDevice) == HardwareFilterOpenCL {
			return []string{HardwareFilterSiloOpenCL, HardwareFilterOpenCL}
		}
		return []string{HardwareFilterVAAPI}
	default:
		return nil
	}
}

// betterProbeCandidate reports whether candidate's passing kinds beat the best
// filter found so far. Candidates are ranked by standard HDR coverage first
// (so software-fallback SDR smokes on legacy NVENC can never displace working
// hardware HDR), then total standard-kind coverage, then Dolby Vision support,
// then total source-kind count, then completeness against their own required
// source kinds; ties keep the earlier (preferred) filter.
func betterProbeCandidate(bestFilter string, bestKinds []SourceKind, candFilter string, candKinds []SourceKind) bool {
	if bestFilter == "" {
		return true
	}
	if candHDR, bestHDR := countStandardHDRSourceKinds(candKinds), countStandardHDRSourceKinds(bestKinds); candHDR != bestHDR {
		return candHDR > bestHDR
	}
	if candStd, bestStd := countStandardSourceKinds(candKinds), countStandardSourceKinds(bestKinds); candStd != bestStd {
		return candStd > bestStd
	}
	if candDV, bestDV := slices.Contains(candKinds, SourceDolbyVision), slices.Contains(bestKinds, SourceDolbyVision); candDV != bestDV {
		return candDV
	}
	if len(candKinds) != len(bestKinds) {
		return len(candKinds) > len(bestKinds)
	}
	candComplete := coversAllRequiredKinds(candFilter, candKinds)
	bestComplete := coversAllRequiredKinds(bestFilter, bestKinds)
	return candComplete && !bestComplete
}

func countStandardHDRSourceKinds(kinds []SourceKind) int {
	count := 0
	for _, standard := range StandardSourceKinds() {
		if !IsSDRSource(standard) && slices.Contains(kinds, standard) {
			count++
		}
	}
	return count
}

func countStandardSourceKinds(kinds []SourceKind) int {
	count := 0
	for _, standard := range StandardSourceKinds() {
		if slices.Contains(kinds, standard) {
			count++
		}
	}
	return count
}

func coversAllRequiredKinds(filter string, kinds []SourceKind) bool {
	return !slices.ContainsFunc(requiredSourceKinds(filter), func(kind SourceKind) bool {
		return !slices.Contains(kinds, kind)
	})
}

func warnIfDRMVendorUnreadable(ctx context.Context, filter, device string) {
	if filter == HardwareFilterVAAPI && drmVendorUnreadable(device) {
		if _, warned := unreadableVendorWarned.LoadOrStore(device, true); !warned {
			slog.WarnContext(ctx, "could not read the VAAPI device's GPU vendor, so HDR is tone mapped with tonemap_vaapi, which gives wrong colors on Intel GPUs",
				"component", "tonemap", "device", device)
		}
	}
}

// hardwareSmokeSourceKinds returns only source kinds converted successfully on
// every configured device so the advertised union is safe for later selection,
// and the first failed conversion's error line.
func hardwareSmokeSourceKinds(ctx context.Context, run CommandRunner, ffmpegPath, fixturePath, backend, filter string, devices []string, shortCircuitOnFirstFailure bool) ([]SourceKind, string) {
	if len(devices) == 0 {
		return nil, "configured hardware device is not accessible on this node"
	}
	validated := smokeKindsForFilter(filter)
	if shortCircuitOnFirstFailure && len(devices) > 1 && len(validated) > 0 {
		// Test the opening SourcePQ kind across every device first so a mixed
		// multi-GPU node short-circuits to the fallback in at most len(devices)
		// commands instead of smoking the whole matrix on earlier devices first.
		opening := validated[0]
		for _, device := range devices {
			warnIfDRMVendorUnreadable(ctx, filter, device)
			supported, failure := smokeSourceKinds(ctx, run, ffmpegPath, hardwareProbeCommandTimeout(backend), []SourceKind{opening}, true, func(kind SourceKind) []string {
				return hardwareSmokeArgs(fixturePath, backend, filter, device, kind)
			})
			if len(supported) == 0 {
				return nil, failure
			}
		}
		remaining, firstFailure := hardwareSmokeAcrossDevices(ctx, run, ffmpegPath, fixturePath, backend, filter, devices, validated[1:], false)
		return append([]SourceKind{opening}, remaining...), firstFailure
	}
	return hardwareSmokeAcrossDevices(ctx, run, ffmpegPath, fixturePath, backend, filter, devices, validated, shortCircuitOnFirstFailure)
}

func hardwareSmokeAcrossDevices(ctx context.Context, run CommandRunner, ffmpegPath, fixturePath, backend, filter string, devices []string, validated []SourceKind, shortCircuitOnFirstFailure bool) ([]SourceKind, string) {
	firstFailure := ""
	for _, device := range devices {
		warnIfDRMVendorUnreadable(ctx, filter, device)
		supported, failure := smokeSourceKinds(ctx, run, ffmpegPath, hardwareProbeCommandTimeout(backend), validated, shortCircuitOnFirstFailure, func(kind SourceKind) []string {
			return hardwareSmokeArgs(fixturePath, backend, filter, device, kind)
		})
		if firstFailure == "" {
			firstFailure = failure
		}
		validated = intersectSourceKinds(validated, supported)
		if len(validated) == 0 {
			break
		}
	}
	return validated, firstFailure
}

// hardwareProbeCommandTimeout allows CUDA and NVENC to finish cold driver
// initialization without widening the command deadline for other backends.
func hardwareProbeCommandTimeout(backend string) time.Duration {
	if strings.EqualFold(strings.TrimSpace(backend), BackendNVENC) {
		return nvencProbeCommandTimeout
	}
	return probeCommandTimeout
}

// probeDevices parses the configured device list and supplies the backend's
// deterministic default when the setting is empty.
func probeDevices(value, backend string) []string {
	parts := strings.Split(value, ",")
	devices := make([]string, 0, len(parts))
	for _, part := range parts {
		if device := strings.TrimSpace(part); device != "" {
			devices = append(devices, device)
		}
	}
	if len(devices) == 0 {
		if backend == BackendNVENC {
			return []string{"0"}
		}
		if backend == BackendVideoToolbox {
			return []string{""}
		}
		return []string{defaultDRIRenderDevice}
	}
	if len(devices) > MaxProbedDevices {
		// Past the cap the budget every caller allows stops covering the matrix,
		// so probing further would guarantee the request is canceled rather
		// than finished. Truncating is the honest failure: the devices that are
		// probed get real verdicts, and the omission is logged rather than
		// silently folded into a shorter answer.
		noteProbeDevicesTruncated(len(devices))
		devices = devices[:MaxProbedDevices]
	}
	return devices
}

// probeDevicesTruncatedLogged latches the truncation warning to one line per
// process: a device list is a standing configuration, not an event.
var probeDevicesTruncatedLogged sync.Once

func noteProbeDevicesTruncated(configured int) {
	probeDevicesTruncatedLogged.Do(func() {
		slog.Warn("tone-map probe covers only the first configured devices; the rest are not verified",
			"component", "tonemap", "configured", configured, "probed", MaxProbedDevices)
	})
}

// intersectSourceKinds preserves the left-hand ordering while retaining source
// kinds supported by both sets.
func intersectSourceKinds(left, right []SourceKind) []SourceKind {
	result := make([]SourceKind, 0, len(left))
	for _, kind := range left {
		for _, candidate := range right {
			if candidate == kind {
				result = append(result, kind)
				break
			}
		}
	}
	return result
}

// hardwareFilter returns the FFmpeg tone-map filter a backend uses on the
// configured devices.
func hardwareFilter(backend, hardwareDevice string) string {
	switch backend {
	case BackendQSV:
		return HardwareFilterOpenCL
	case BackendNVENC:
		return HardwareFilterCUDA
	case BackendVideoToolbox:
		return HardwareFilterVideoToolbox
	case BackendVAAPI:
		return vaapiFilter(hardwareDevice)
	default:
		return HardwareFilterVAAPI
	}
}
