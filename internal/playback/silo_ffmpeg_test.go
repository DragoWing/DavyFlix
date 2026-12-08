package playback

import (
	"context"
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/Silo-Server/silo-server/internal/tonemap"
)

func stubSiloSubtitles(t *testing.T, cuda, vt bool) {
	t.Helper()
	prevCUDA, prevVT := siloSubtitlesCUDASupported, siloSubtitlesVTSupported
	siloSubtitlesCUDASupported = func(context.Context, string, string) bool { return cuda }
	siloSubtitlesVTSupported = func(context.Context, string) bool { return vt }
	t.Cleanup(func() {
		siloSubtitlesCUDASupported, siloSubtitlesVTSupported = prevCUDA, prevVT
	})
}

func siloToneMapOpts(t *testing.T, hwAccel, filter string, kind tonemap.SourceKind) TranscodeOpts {
	t.Helper()
	mode := tonemap.ModeHardware
	policy := tonemap.PolicyHardwareOnly
	if filter == tonemap.SoftwareFilterSilo {
		mode = tonemap.ModeSoftware
		policy = tonemap.PolicyHardwareThenSoftware
	}
	return TranscodeOpts{
		InputPath: "/media/hdr.mkv", OutputDir: t.TempDir(), TargetCodecVideo: "h264", TargetCodecAudio: "aac",
		TargetResolution: "720p", HWAccel: hwAccel, SourceVideoCodec: "hevc", SourceVideoProfile: "Main 10", SourceVideoBitDepth: 10,
		ToneMapPolicy: policy, ToneMapMode: mode, ToneMapSourceKind: kind, ToneMapFilter: filter,
		ToneMapRecipeVersion:  TransformationHDRToSDRToneMapRecipeVersionV3,
		ToneMapSourceRevision: tonemap.SourceRevision{MediaFileID: 1, FileSize: 100, StreamSignature: "stream"},
	}
}

func videoFilterArg(t *testing.T, args []string) string {
	t.Helper()
	for _, flag := range []string{"-vf", "-filter_complex"} {
		if i := slices.Index(args, flag); i >= 0 {
			return args[i+1]
		}
	}
	t.Fatalf("no video filter in %v", args)
	return ""
}

func TestDiscoverAndResolveFFmpegPathPrefersSiloFFmpeg(t *testing.T) {
	hasBoth := func(p string) (string, error) {
		if p == siloFFmpegPath || p == jellyfinFFmpegPath {
			return p, nil
		}
		return "", errors.New("not found")
	}
	if got := discoverFFmpegPath("linux", hasBoth); got != siloFFmpegPath {
		t.Fatalf("discoverFFmpegPath() = %q, want %q", got, siloFFmpegPath)
	}
	onlyJellyfin := func(p string) (string, error) {
		if p == jellyfinFFmpegPath {
			return p, nil
		}
		return "", errors.New("not found")
	}
	if got := discoverFFmpegPath("linux", onlyJellyfin); got != jellyfinFFmpegPath {
		t.Fatalf("fallback discoverFFmpegPath() = %q, want %q", got, jellyfinFFmpegPath)
	}
	missing := func(string) (string, error) { return "", errors.New("not found") }
	discover := func() string { return siloFFmpegPath }
	// A stored Jellyfin default path follows discovery once the image ships
	// Silo FFmpeg instead, so nobody has to change playback.ffmpeg_path.
	if got := resolveFFmpegPath(jellyfinFFmpegPath, missing, discover); got != siloFFmpegPath {
		t.Fatalf("resolveFFmpegPath(jellyfin default) = %q, want %q", got, siloFFmpegPath)
	}
	if got := resolveFFmpegPath("/custom/bin/ffmpeg", missing, discover); got != "/custom/bin/ffmpeg" {
		t.Fatalf("resolveFFmpegPath(custom) = %q, want the custom path", got)
	}
}

func TestValidateToneMapOptsAcceptsSiloFilters(t *testing.T) {
	cases := []struct {
		hwAccel string
		filter  string
		kind    tonemap.SourceKind
	}{
		{HWAccelNone, tonemap.SoftwareFilterSilo, tonemap.SourceDolbyVision},
		{transcodeHWNVENC, tonemap.HardwareFilterSiloCUDA, tonemap.SourcePQFullRange},
		{transcodeHWQSV, tonemap.HardwareFilterSiloOpenCL, tonemap.SourcePQ},
		{transcodeHWVAAPI, tonemap.HardwareFilterSiloOpenCL, tonemap.SourceHLG},
		{transcodeHWVideoToolbox, tonemap.HardwareFilterSiloVideoToolbox, tonemap.SourceDolbyVision},
	}
	for _, tc := range cases {
		t.Run(tc.hwAccel+" "+tc.filter, func(t *testing.T) {
			if err := validateToneMapOpts(siloToneMapOpts(t, tc.hwAccel, tc.filter, tc.kind)); err != nil {
				t.Fatalf("validateToneMapOpts() = %v, want nil", err)
			}
		})
	}
}

// TestSiloFFmpegIntelGraphsToneMapAndScaleInOnePass pins the QSV/VAAPI graphs
// for Intel QuickSync hosts: silo_tonemap_opencl tone maps and downscales in
// one OpenCL pass, and no VAAPI filter reads its output before the encoder.
func TestSiloFFmpegIntelGraphsToneMapAndScaleInOnePass(t *testing.T) {
	stage := "silo_tonemap_opencl=tonemap=bt2390:format=nv12:p=bt709:t=bt709:m=bt709:r=tv:apply_dovi=0:w=-2:h=720"
	for _, hwAccel := range []string{transcodeHWQSV, transcodeHWVAAPI} {
		t.Run(hwAccel, func(t *testing.T) {
			opts := siloToneMapOpts(t, hwAccel, tonemap.HardwareFilterSiloOpenCL, tonemap.SourcePQ)
			args := buildFFmpegArgs(opts)
			if !slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "opencl=ocl@") }) {
				t.Fatalf("args lack the OpenCL device: %v", args)
			}
			graph := videoFilterArg(t, args)
			if !strings.Contains(graph, "scale_vaapi=format=p010,hwmap=derive_device=opencl:mode=read,"+stage+","+tonemap.IntelOpenCLReturnFilter()) {
				t.Fatalf("graph does not fuse tone map and scale: %s", graph)
			}
			if strings.Contains(graph, "scale_vaapi=w=") || strings.Contains(graph, "vpp_qsv") || strings.Contains(graph, "scale_opencl") {
				t.Fatalf("graph scales outside silo_tonemap_opencl: %s", graph)
			}
		})
	}
	dv := buildFFmpegArgs(siloToneMapOpts(t, transcodeHWQSV, tonemap.HardwareFilterSiloOpenCL, tonemap.SourceDolbyVision))
	if graph := videoFilterArg(t, dv); !strings.Contains(graph, ":apply_dovi=1:w=-2:h=720") {
		t.Fatalf("Dolby Vision graph does not fuse RPU reshaping and scale: %s", graph)
	}

	// Text subtitles render after the fused pass, at the target size.
	opts := siloToneMapOpts(t, transcodeHWQSV, tonemap.HardwareFilterSiloOpenCL, tonemap.SourcePQ)
	opts.SubtitleBurnIn, opts.SubtitleTrackIndex, opts.SubtitleCodec = true, 2, "subrip"
	graph := videoFilterArg(t, buildFFmpegArgs(opts))
	if !strings.Contains(graph, stage+","+tonemap.IntelOpenCLReturnFilter()+",hwdownload,format=nv12,subtitles=") || strings.Contains(graph, "scale=-2:720") {
		t.Fatalf("QSV text subtitle graph = %s", graph)
	}
}

func TestSiloFFmpegSoftwareGraphFusesScale(t *testing.T) {
	opts := siloToneMapOpts(t, HWAccelNone, tonemap.SoftwareFilterSilo, tonemap.SourceDolbyVision)
	graph := videoFilterArg(t, buildFFmpegArgs(opts))
	if !strings.Contains(graph, "silo_tonemap=tonemap=bt2390:format=yuv420p:p=bt709:t=bt709:m=bt709:r=tv:apply_dovi=1:w=-2:h=720") ||
		strings.Contains(graph, "zscale") || strings.Contains(graph, "scale=-2:720") {
		t.Fatalf("software graph = %s", graph)
	}
}

func TestSiloFFmpegNVENCGraphs(t *testing.T) {
	stage := "silo_tonemap_cuda=tonemap=bt2390:format=nv12:p=bt709:t=bt709:m=bt709:r=tv:apply_dovi=0:w=-2:h=720"

	stubSiloSubtitles(t, false, false)
	plain := videoFilterArg(t, buildFFmpegArgs(siloToneMapOpts(t, transcodeHWNVENC, tonemap.HardwareFilterSiloCUDA, tonemap.SourcePQ)))
	if !strings.Contains(plain, stage+",sidedata=") || strings.Contains(plain, "scale_cuda") {
		t.Fatalf("NVENC graph = %s", plain)
	}
	sdr := videoFilterArg(t, buildFFmpegArgs(siloToneMapOpts(t, transcodeHWNVENC, tonemap.HardwareFilterSiloCUDA, tonemap.SourceSDRBT2020)))
	if strings.Contains(sdr, "hwdownload") || !strings.Contains(sdr, "silo_tonemap_cuda=") {
		t.Fatalf("SDR base graph leaves CUDA: %s", sdr)
	}

	opts := siloToneMapOpts(t, transcodeHWNVENC, tonemap.HardwareFilterSiloCUDA, tonemap.SourcePQ)
	opts.SubtitleBurnIn, opts.SubtitleTrackIndex, opts.SubtitleCodec = true, 1, "ass"
	cpu := videoFilterArg(t, buildFFmpegArgs(opts))
	if !strings.Contains(cpu, stage+",hwdownload,format=nv12,subtitles=") {
		t.Fatalf("CPU subtitle fallback graph = %s", cpu)
	}

	stubSiloSubtitles(t, true, false)
	gpu := videoFilterArg(t, buildFFmpegArgs(opts))
	if !strings.Contains(gpu, stage+",silo_subtitles_cuda=filename='/media/hdr.mkv':si=1,sidedata=") || strings.Contains(gpu, "hwdownload") {
		t.Fatalf("GPU subtitle graph = %s", gpu)
	}

	// Without a tone map, text subtitles still composite on CUDA.
	sdrOpts := TranscodeOpts{
		InputPath: "/media/sdr.mkv", OutputDir: t.TempDir(), TargetCodecVideo: "h264", TargetCodecAudio: "aac",
		TargetResolution: "1080p", HWAccel: transcodeHWNVENC, SourceVideoBitDepth: 8,
		SubtitleBurnIn: true, SubtitleTrackIndex: 0, SubtitleCodec: "subrip",
	}
	if got := videoFilterArg(t, buildFFmpegArgs(sdrOpts)); got != "scale_cuda=w=-2:h=1080:format=nv12,silo_subtitles_cuda=filename='/media/sdr.mkv':si=0" {
		t.Fatalf("SDR GPU subtitle graph = %s", got)
	}
	// Bitmap subtitles are not text; they keep the existing overlay path.
	sdrOpts.SubtitleCodec = "hdmv_pgs_subtitle"
	if got := strings.Join(buildFFmpegArgs(sdrOpts), " "); strings.Contains(got, "silo_subtitles_cuda") {
		t.Fatalf("bitmap burn-in used silo_subtitles_cuda: %s", got)
	}
}

func TestSiloFFmpegVideoToolboxGraphs(t *testing.T) {
	stage := "silo_tonemap_vt=tonemap=bt2390:format=nv12:p=bt709:t=bt709:m=bt709:r=tv:apply_dovi=0:w=-2:h=720"
	stubSiloSubtitles(t, false, true)
	opts := siloToneMapOpts(t, transcodeHWVideoToolbox, tonemap.HardwareFilterSiloVideoToolbox, tonemap.SourcePQ)
	opts.FFmpegPath = videoToolboxTestFFmpeg(t)
	args := buildFFmpegArgs(opts)
	if !slices.Contains(args, "videotoolbox_vld") || slices.Contains(args, "-pix_fmt") {
		t.Fatalf("VideoToolbox args = %v", args)
	}
	if graph := videoFilterArg(t, args); !strings.Contains(graph, stage+",sidedata=") || strings.Contains(graph, "hwdownload") {
		t.Fatalf("VideoToolbox graph = %s", graph)
	}
	opts.SubtitleBurnIn, opts.SubtitleTrackIndex, opts.SubtitleCodec = true, 0, "subrip"
	if graph := videoFilterArg(t, buildFFmpegArgs(opts)); !strings.Contains(graph, stage+",silo_subtitles_vt=filename='/media/hdr.mkv':si=0,sidedata=") {
		t.Fatalf("VideoToolbox GPU subtitle graph = %s", graph)
	}
}
