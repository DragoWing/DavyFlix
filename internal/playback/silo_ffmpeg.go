package playback

import (
	"context"
	"fmt"
	"strings"

	"github.com/Silo-Server/silo-server/internal/tonemap"
)

// GPU text subtitle burn-in with Silo FFmpeg (github.com/Silo-Server/silo-ffmpeg),
// ported from Silo-Server/silo-server#5972. silo_subtitles_cuda and
// silo_subtitles_vt render libass subtitles straight onto CUDA and VideoToolbox
// surfaces, so an NVENC or VideoToolbox transcode no longer downloads every
// frame for the CPU subtitles filter. Intel QSV/VAAPI have no GPU subtitle
// filter in Silo FFmpeg and keep the CPU subtitles path.
//
// Upstream retries a generation whose GPU subtitle filter fails with CPU
// subtitles (gpuCompositeFailed). The fork's engine has no such flag; its
// automatic transcode pipeline moves a failed NVENC start to the mixed stage
// (CPU decode), which is never eligible here, so the retry lands on CPU
// subtitles as well.

const (
	gpuTextSubtitleUnset    uint8 = 0
	gpuTextSubtitleDisabled uint8 = 1
	gpuTextSubtitleEnabled  uint8 = 2
)

var (
	// siloSubtitlesCUDASupported and siloSubtitlesVTSupported are the probes
	// text subtitle burn-in consults before compositing directly on CUDA or
	// VideoToolbox GPU surfaces; tests replace them for fake paths.
	siloSubtitlesCUDASupported = supportsSiloSubtitlesCUDA
	siloSubtitlesVTSupported   = supportsSiloSubtitlesVT
)

// resolveGPUTextSubtitleContext decides once per start whether text subtitle
// burn-in composites directly on CUDA (silo_subtitles_cuda) or VideoToolbox
// Metal (silo_subtitles_vt).
func resolveGPUTextSubtitleContext(ctx context.Context, opts TranscodeOpts) (TranscodeOpts, error) {
	opts.gpuTextSubtitleState = gpuTextSubtitleDisabled
	switch {
	case nvencGPUTextSubtitleEligible(opts):
		supported := siloSubtitlesCUDASupported(ctx, ResolveFFmpegPath(opts.FFmpegPath), opts.HWDevice)
		if err := ctx.Err(); err != nil {
			return opts, err
		}
		if supported {
			opts.gpuTextSubtitleState = gpuTextSubtitleEnabled
		}
	case vtGPUTextSubtitleEligible(opts):
		supported := siloSubtitlesVTSupported(ctx, ResolveFFmpegPath(opts.FFmpegPath))
		if err := ctx.Err(); err != nil {
			return opts, err
		}
		if supported {
			opts.gpuTextSubtitleState = gpuTextSubtitleEnabled
		}
	}
	return opts, nil
}

// resolveGPUTextSubtitle snapshots GPU text subtitle availability once per
// command build so appendHWAccelArgs, appendVideoArgs, and the filter builders
// always agree.
func resolveGPUTextSubtitle(opts TranscodeOpts) TranscodeOpts {
	if gpuTextSubtitleActive(opts) {
		opts.gpuTextSubtitleState = gpuTextSubtitleEnabled
	} else {
		opts.gpuTextSubtitleState = gpuTextSubtitleDisabled
	}
	return opts
}

func gpuTextSubtitleActive(opts TranscodeOpts) bool {
	return nvencGPUTextSubtitleActive(opts) || vtGPUTextSubtitleActive(opts)
}

func nvencGPUTextSubtitleActive(opts TranscodeOpts) bool {
	if opts.HWAccel != transcodeHWNVENC {
		return false
	}
	switch opts.gpuTextSubtitleState {
	case gpuTextSubtitleEnabled:
		return nvencGPUTextSubtitleEligible(opts)
	case gpuTextSubtitleDisabled:
		return false
	}
	return nvencGPUTextSubtitleEligible(opts) &&
		siloSubtitlesCUDASupported(context.Background(), ResolveFFmpegPath(opts.FFmpegPath), opts.HWDevice)
}

func vtGPUTextSubtitleActive(opts TranscodeOpts) bool {
	if opts.HWAccel != transcodeHWVideoToolbox {
		return false
	}
	switch opts.gpuTextSubtitleState {
	case gpuTextSubtitleEnabled:
		return vtGPUTextSubtitleEligible(opts)
	case gpuTextSubtitleDisabled:
		return false
	}
	return vtGPUTextSubtitleEligible(opts) &&
		siloSubtitlesVTSupported(context.Background(), ResolveFFmpegPath(opts.FFmpegPath))
}

func textSubtitleBurnInActive(opts TranscodeOpts) bool {
	return opts.SubtitleBurnIn && opts.SubtitleTrackIndex >= 0 && !bitmapBurnInActive(opts) &&
		!strings.EqualFold(opts.TargetCodecVideo, "copy")
}

// nvencGPUTextSubtitleEligible holds for a CUDA-decoded NVENC transcode that
// burns in a text subtitle and keeps its frames on CUDA: no tone map, or a
// hardware tone map that ends on CUDA. A software encode keeps the CPU path
// when no tone map runs, because the plain graph has no download step.
func nvencGPUTextSubtitleEligible(opts TranscodeOpts) bool {
	if opts.HWAccel != transcodeHWNVENC || opts.SoftwareVideoDecode || !textSubtitleBurnInActive(opts) {
		return false
	}
	if opts.ToneMapMode == "" {
		return !opts.softwareEncode
	}
	return opts.ToneMapMode == tonemap.ModeHardware &&
		(tonemap.CUDASupportsSDR(opts.ToneMapFilter) || !tonemap.IsSDRSource(opts.ToneMapSourceKind))
}

// vtGPUTextSubtitleEligible holds for a VideoToolbox transcode tone mapped by
// silo_tonemap_vt, whose NV12 IOSurface silo_subtitles_vt composites onto.
// Upstream also uses it for progressive 8-bit SDR sources; the fork does not
// track progressive scan, so those keep the CPU subtitles filter.
func vtGPUTextSubtitleEligible(opts TranscodeOpts) bool {
	if opts.HWAccel != transcodeHWVideoToolbox || !textSubtitleBurnInActive(opts) {
		return false
	}
	return opts.ToneMapMode == tonemap.ModeHardware && tonemap.VideoToolboxOutputsHardwareNV12(opts.ToneMapFilter)
}

// siloTextSubtitleFilter builds a silo_subtitles_cuda or silo_subtitles_vt
// stage for the same track the libass subtitles filter would read: the staged
// subtitle input when one was prepared, otherwise the media file, by stream
// index.
func siloTextSubtitleFilter(filterName string, opts TranscodeOpts) string {
	subtitleInputPath := opts.InputPath
	if opts.subtitleFilterInputPath != "" {
		subtitleInputPath = opts.subtitleFilterInputPath
	}
	return fmt.Sprintf("%s=filename='%s':si=%d", filterName, escapeFilterPath(subtitleInputPath), opts.SubtitleTrackIndex)
}
