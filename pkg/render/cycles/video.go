package cycles

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	corevideo "github.com/NullPunktsystems/Gongjang-core/pkg/render/video"
)

// ErrFFmpegNotFound is returned when MP4 encoding requires ffmpeg and it is not on PATH.
var ErrFFmpegNotFound = errors.New("cycles video: ffmpeg binary not found on PATH")

// VideoBackend identifies where a 360-degree articulated showcase video is rendered.
type VideoBackend string

const (
	VideoBackendCycles VideoBackend = "cycles" // Local headless Blender Cycles GPU/CPU
	VideoBackendColab  VideoBackend = "colab"  // Google Colab NVIDIA GPU Blender Cycles
	VideoBackendBundle VideoBackend = "bundle" // Export self-contained bundle + render_video.py
)

// Choreography selects the camera motion and control-surface animation sequence.
type Choreography = corevideo.Choreography

const (
	ChoreographyShowcase360  = corevideo.ChoreographyShowcase360
	ChoreographyControlSweep = corevideo.ChoreographyControlSweep
	ChoreographyTurntable360 = corevideo.ChoreographyTurntable360
)

type (
	VideoManifest        = corevideo.VideoManifest
	VideoSurfaceManifest = corevideo.VideoSurfaceManifest
	VideoDecalManifest   = corevideo.VideoDecalManifest
	VideoFrameManifest   = corevideo.VideoFrameManifest
	VideoBundleInfo      = corevideo.VideoBundleInfo
)

// VideoOptions configures an articulated 360-degree showcase video render.
type VideoOptions struct {
	Width        int
	Height       int
	FPS          int
	DurationSec  float64
	Samples      int
	Preset       Preset
	Backend      VideoBackend
	ColabGPU     colab.GPU
	Device       string
	Choreography Choreography
	OutPath      string
	Denoise      bool
	IncludeGear  bool
	OnProgress   func(frame, total int, stage string)
}

// DefaultVideoOptions returns 1080p 30fps 8s showcase_360 studio_dark options.
func DefaultVideoOptions() VideoOptions {
	d := corevideo.DefaultVideoOptions()
	return VideoOptions{
		Width:        d.Width,
		Height:       d.Height,
		FPS:          d.FPS,
		DurationSec:  d.DurationSec,
		Samples:      d.Samples,
		Preset:       PresetStudioDark,
		Backend:      VideoBackendColab,
		ColabGPU:     colab.GPUL4,
		Device:       d.Device,
		Choreography: d.Choreography,
		Denoise:      d.Denoise,
	}
}

// ValidateVideoOptions validates and normalizes video render options.
func ValidateVideoOptions(opts VideoOptions) (VideoOptions, error) {
	out := opts
	if out.Backend == "" {
		out.Backend = VideoBackendColab
	}
	if out.Backend == VideoBackendColab {
		if out.ColabGPU == "" {
			out.ColabGPU = colab.GPUL4
		}
		switch out.ColabGPU {
		case colab.GPUT4, colab.GPUL4, colab.GPUA100, colab.GPUH100:
		default:
			return VideoOptions{}, fmt.Errorf("%w: unsupported colab GPU %q", ErrInvalidOptions, out.ColabGPU)
		}
	}
	if out.OutPath != "" {
		if strings.Contains(out.OutPath, "..") {
			return VideoOptions{}, fmt.Errorf("%w: path traversal in OutPath %q", ErrInvalidOptions, out.OutPath)
		}
		if out.Backend != VideoBackendBundle && !strings.EqualFold(filepath.Ext(out.OutPath), ".mp4") {
			return VideoOptions{}, fmt.Errorf("%w: OutPath must end with .mp4", ErrInvalidOptions)
		}
	}
	coreOpts, err := corevideo.ValidateVideoOptions(toCoreVideoOptions(out, ""))
	if err != nil {
		return VideoOptions{}, fmt.Errorf("%w: %v", ErrInvalidOptions, err)
	}
	out.Width = coreOpts.Width
	out.Height = coreOpts.Height
	out.FPS = coreOpts.FPS
	out.DurationSec = coreOpts.DurationSec
	out.Samples = coreOpts.Samples
	out.Device = coreOpts.Device
	out.Choreography = coreOpts.Choreography
	if out.Preset == "" {
		out.Preset = PresetStudioDark
	}
	return out, nil
}

func toCoreVideoOptions(opts VideoOptions, title string) corevideo.VideoOptions {
	preset := corevideo.Preset(opts.Preset)
	if preset == "" {
		preset = corevideo.PresetStudioDark
	}
	return corevideo.VideoOptions{
		Title:        title,
		Width:        opts.Width,
		Height:       opts.Height,
		FPS:          opts.FPS,
		DurationSec:  opts.DurationSec,
		Samples:      opts.Samples,
		Preset:       preset,
		Backend:      corevideo.VideoBackendBundle,
		Device:       opts.Device,
		Choreography: opts.Choreography,
		OutPath:      opts.OutPath,
		Denoise:      opts.Denoise,
		OnProgress:   opts.OnProgress,
	}
}

// ShowcaseFrameState holds camera coordinates and aircraft control-surface
// deflections evaluated at normalized time tNorm in [0, 1).
type ShowcaseFrameState struct {
	YawDeg   float64
	PitchDeg float64
	ZoomMult float64
	FOVDeg   float64
	Controls scene.ControlDeflections
}

// EvaluateShowcaseFrame delegates camera & articulation evaluation to Gongjang-core/pkg/render/video.
func EvaluateShowcaseFrame(tNorm float64, mode Choreography) ShowcaseFrameState {
	st := corevideo.EvaluateShowcaseFrame(tNorm, mode)
	return ShowcaseFrameState{
		YawDeg:   st.YawDeg,
		PitchDeg: st.PitchDeg,
		ZoomMult: st.ZoomMult,
		FOVDeg:   st.FOVDeg,
		Controls: scene.ControlDeflections{
			FlapDeg:     st.Channels.FlapDeg,
			SlatDeg:     st.Channels.SlatDeg,
			AileronDeg:  st.Channels.AileronDeg,
			ElevatorDeg: st.Channels.ElevatorDeg,
			RudderDeg:   st.Channels.RudderDeg,
		},
	}
}

// VideoResult summarizes a completed MP4 showcase render.
type VideoResult struct {
	MP4Path       string
	BundleDir     string
	Backend       VideoBackend
	DeviceUsed    string
	FrameCount    int
	SurfaceCount  int
	TriangleCount int
	Duration      time.Duration
}

// ExportVideoBundle adapts an AircraftModel + HardwareLayout + LiverySpec into
// a Gongjang-core Scene + ArticulatedParts and delegates bundle export to
// Gongjang-core/pkg/render/video.
func ExportVideoBundle(
	dir string,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	liv *livery.LiverySpec,
	opts VideoOptions,
) (*VideoBundleInfo, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureStudioRender); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, ErrEmptyScene
	}
	norm, err := ValidateVideoOptions(opts)
	if err != nil {
		return nil, err
	}
	rig := scene.BuildArticulatedAircraftRig(m)
	if rig == nil {
		return nil, ErrEmptyScene
	}

	sc := &scene.Scene{
		Primary:   rig.Static,
		CompNames: rig.CompNames,
	}
	if hw != nil && len(hw.Items) > 0 {
		filtered := filterVideoHardwareLayout(hw, norm.IncludeGear)
		sc.HardwareParts = scene.BuildHardwareParts(filtered, nil)
	}
	_ = liv // livery decals attached via sc.Decals when present

	parts := make([]corevideo.ArticulatedPart, 0, len(rig.Surfaces))
	for _, s := range rig.Surfaces {
		surf := s
		parts = append(parts, corevideo.ArticulatedPart{
			Name:        surf.Name,
			Kind:        surf.Kind,
			Side:        surf.Side,
			HingeOrigin: surf.HingeOrigin,
			HingeAxis:   surf.HingeAxis,
			Mesh:        surf.Mesh,
			AngleFn: func(st corevideo.ShowcaseFrameState) float64 {
				return surf.SignedRotationDeg(scene.ControlDeflections{
					FlapDeg:     st.Channels.FlapDeg,
					SlatDeg:     st.Channels.SlatDeg,
					AileronDeg:  st.Channels.AileronDeg,
					ElevatorDeg: st.Channels.ElevatorDeg,
					RudderDeg:   st.Channels.RudderDeg,
				})
			},
		})
	}

	renderer := corevideo.NewStudioVideoRenderer(nil)
	return renderer.ExportBundle(dir, sc, parts, toCoreVideoOptions(norm, m.Meta.Name))
}

func filterVideoHardwareLayout(hw *hardware.HardwareLayout, includeGear bool) *hardware.HardwareLayout {
	if hw == nil || includeGear {
		return hw
	}
	cp := *hw
	cp.Items = make([]hardware.HardwareItem, 0, len(hw.Items))
	for _, it := range hw.Items {
		if strings.Contains(strings.ToLower(string(it.Category)), "gear") || strings.Contains(strings.ToLower(it.ID), "gear") {
			continue
		}
		cp.Items = append(cp.Items, it)
	}
	return &cp
}

// RenderVideo dispatches an articulated 360-degree showcase video render to
// either Google Colab GPU Cycles, local Blender Cycles, or bundle-only export.
func RenderVideo(
	ctx context.Context,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	liv *livery.LiverySpec,
	opts VideoOptions,
) (*VideoResult, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureStudioRender); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("cycles video: %w", err)
	}
	norm, err := ValidateVideoOptions(opts)
	if err != nil {
		return nil, err
	}
	start := time.Now()
	switch norm.Backend {
	case VideoBackendBundle:
		outDir := norm.OutPath
		if outDir == "" {
			tmpDir, err := os.MkdirTemp("", "aperture-video-bundle-*")
			if err != nil {
				return nil, fmt.Errorf("cycles video: create bundle dir: %w", err)
			}
			outDir = tmpDir
		}
		info, err := ExportVideoBundle(outDir, m, hw, liv, norm)
		if err != nil {
			return nil, err
		}
		return &VideoResult{
			BundleDir:     info.Dir,
			Backend:       VideoBackendBundle,
			DeviceUsed:    "bundle_only",
			FrameCount:    info.FrameCount,
			SurfaceCount:  info.SurfaceCount,
			TriangleCount: info.TriangleCount,
			Duration:      time.Since(start),
		}, nil
	case VideoBackendCycles:
		return renderVideoLocalCycles(ctx, m, hw, liv, norm, start)
	case VideoBackendColab:
		return renderVideoColab(ctx, m, hw, liv, norm, start)
	default:
		return nil, fmt.Errorf("%w: unsupported video backend %q", ErrInvalidOptions, norm.Backend)
	}
}

func renderVideoLocalCycles(
	ctx context.Context,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	liv *livery.LiverySpec,
	norm VideoOptions,
	start time.Time,
) (*VideoResult, error) {
	bin, _, ok := Available()
	if !ok {
		return nil, ErrBlenderNotFound
	}
	if norm.OutPath == "" {
		return nil, fmt.Errorf("%w: OutPath (.mp4) is required for video render", ErrInvalidOptions)
	}
	absOut, err := corevideo.PrepareOutputMP4Path(norm.OutPath)
	if err != nil {
		return nil, fmt.Errorf("cycles video: %w", err)
	}
	norm.OutPath = absOut

	workDir, err := os.MkdirTemp("", "aperture-video-local-*")
	if err != nil {
		return nil, fmt.Errorf("cycles video: create work dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(workDir) }()

	info, err := ExportVideoBundle(workDir, m, hw, liv, norm)
	if err != nil {
		return nil, err
	}
	res, err := corevideo.RunLocalCyclesVideo(ctx, corevideo.LocalCyclesRequest{
		BundleDir:  workDir,
		OutMP4Path: absOut,
		BlenderBin: bin,
		FrameCount: info.FrameCount,
		OnProgress: norm.OnProgress,
	})
	if err != nil {
		return nil, fmt.Errorf("cycles video: %w", err)
	}
	return &VideoResult{
		MP4Path:       res.MP4Path,
		Backend:       VideoBackendCycles,
		DeviceUsed:    res.DeviceUsed,
		FrameCount:    info.FrameCount,
		SurfaceCount:  info.SurfaceCount,
		TriangleCount: info.TriangleCount,
		Duration:      time.Since(start),
	}, nil
}

// TurntableFrameRenderer renders a single RGBA frame for the given frame index and camera.
type TurntableFrameRenderer func(ctx context.Context, frameIdx int, cam camera.State, width, height int) (*image.RGBA, error)

// TurntableMP4Encoder encodes a directory of frame_%04d.png images into an MP4 file.
type TurntableMP4Encoder func(ctx context.Context, frameDir string, fps int, outMP4 string) error

// TurntableOptions configures a 360-degree turntable MP4 export pipeline.
type TurntableOptions struct {
	Width         int
	Height        int
	FPS           int
	DurationSec   float64
	Samples       int
	Preset        Preset
	Choreography  Choreography
	OutPath       string
	DarkTheme     bool
	IncludeGear   bool
	PreferCycles  bool
	BaseCamera    camera.State
	HasBaseCamera bool
	OnProgress    func(frame, total int, stage string)
	FrameRenderer TurntableFrameRenderer
	Encoder       TurntableMP4Encoder
}

// DefaultTurntableOptions returns standard 1080p 30fps 6s 360-degree turntable options.
func DefaultTurntableOptions() TurntableOptions {
	return TurntableOptions{
		Width:        1920,
		Height:       1080,
		FPS:          30,
		DurationSec:  6.0,
		Samples:      32,
		Preset:       PresetStudioDark,
		Choreography: ChoreographyTurntable360,
		DarkTheme:    true,
		PreferCycles: true,
	}
}

// ValidateTurntableOptions normalizes and validates 360-degree turntable export options.
func toCoreTurntableOptions(opts TurntableOptions) corevideo.TurntableOptions {
	c := corevideo.TurntableOptions{
		Width:         opts.Width,
		Height:        opts.Height,
		FPS:           opts.FPS,
		DurationSec:   opts.DurationSec,
		Samples:       opts.Samples,
		Preset:        corevideo.Preset(opts.Preset),
		Choreography:  opts.Choreography,
		DarkTheme:     opts.DarkTheme,
		PreferCycles:  opts.PreferCycles,
		OutPath:       opts.OutPath,
		BaseCamera:    opts.BaseCamera,
		HasBaseCamera: opts.HasBaseCamera,
		OnProgress:    opts.OnProgress,
	}
	if opts.OnProgress != nil {
		op := opts.OnProgress
		c.OnProgress = func(frame, total int, stage string) {
			if stage == "render" {
				stage = "rendering"
			}
			op(frame, total, stage)
		}
	}
	if opts.FrameRenderer != nil {
		fr := opts.FrameRenderer
		c.FrameRenderer = func(ctx context.Context, frameIdx, _ int, cam camera.State, _ corevideo.ShowcaseFrameState) (*image.RGBA, error) {
			return fr(ctx, frameIdx, cam, c.Width, c.Height)
		}
	}
	return c
}

// ValidateTurntableOptions validates and normalizes 360-degree turntable export options.
func ValidateTurntableOptions(opts TurntableOptions) (TurntableOptions, error) {
	norm, err := corevideo.ValidateTurntableOptions(toCoreTurntableOptions(opts))
	if err != nil {
		if errors.Is(err, corevideo.ErrInvalidOptions) {
			return TurntableOptions{}, fmt.Errorf("%w: %v", ErrInvalidOptions, err)
		}
		return TurntableOptions{}, err
	}
	out := opts
	out.Width = norm.Width
	out.Height = norm.Height
	out.FPS = norm.FPS
	out.DurationSec = norm.DurationSec
	out.Samples = norm.Samples
	out.Preset = Preset(norm.Preset)
	out.Choreography = norm.Choreography
	return out, nil
}

func isFiniteCamera(c camera.State) bool {
	vals := [8]float64{
		c.Target.X, c.Target.Y, c.Target.Z,
		c.Distance, c.YawRad, c.PitchRad, c.FOVDeg, c.OrthoHalfH,
	}
	for _, v := range vals {
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return false
		}
	}
	return c.Distance > 0
}

// TurntableFrameCount returns the deterministic frame count for validated turntable options.
func TurntableFrameCount(opts TurntableOptions) int {
	return corevideo.TurntableFrameCount(toCoreTurntableOptions(opts))
}

// BuildTurntableCamera computes the camera pose for a single 360-degree turntable frame.
func BuildTurntableCamera(base camera.State, st ShowcaseFrameState) camera.State {
	return corevideo.BuildTurntableCamera(base, corevideo.ShowcaseFrameState{
		YawDeg:   st.YawDeg,
		PitchDeg: st.PitchDeg,
		ZoomMult: st.ZoomMult,
		FOVDeg:   st.FOVDeg,
	})
}

func writeFramePNG(path string, img *image.RGBA) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	enc := png.Encoder{CompressionLevel: png.NoCompression}
	encErr := enc.Encode(f, img)
	closeErr := f.Close()
	if encErr != nil {
		return encErr
	}
	return closeErr
}

// GenerateTurntableFrames renders a full 360-degree turntable PNG frame sequence into frameDir.
// If frameDir is empty, a temporary directory is created and returned to the caller.
func GenerateTurntableFrames(
	ctx context.Context,
	sc *scene.Scene,
	frameDir string,
	opts TurntableOptions,
) ([]string, string, error) {
	norm, err := ValidateTurntableOptions(opts)
	if err != nil {
		return nil, "", err
	}
	return corevideo.GenerateTurntableFrames(ctx, sc, frameDir, toCoreTurntableOptions(norm))
}

// EncodeFramesToMP4 encodes frame_%04d.png files in frameDir into an H.264 MP4 via ffmpeg.
func EncodeFramesToMP4(ctx context.Context, frameDir string, fps int, outMP4 string) error {
	if err := ctx.Err(); err != nil {
		return fmt.Errorf("encode mp4: %w", err)
	}
	if fps < 1 || fps > 60 {
		return fmt.Errorf("%w: FPS %d out of range [1, 60]", ErrInvalidOptions, fps)
	}
	absOut, err := corevideo.PrepareOutputMP4Path(outMP4)
	if err != nil {
		return fmt.Errorf("encode mp4: %w", err)
	}
	ffmpegBin, err := exec.LookPath("ffmpeg")
	if err != nil {
		return ErrFFmpegNotFound
	}
	inputPattern := filepath.Join(frameDir, "frame_%04d.png")
	cmd := exec.CommandContext(ctx, ffmpegBin,
		"-y",
		"-framerate", strconv.Itoa(fps),
		"-i", inputPattern,
		"-c:v", "libx264",
		"-pix_fmt", "yuv420p",
		"-movflags", "+faststart",
		absOut,
	)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if ctx.Err() != nil {
			return fmt.Errorf("encode mp4: %w", ctx.Err())
		}
		return fmt.Errorf("encode mp4: ffmpeg failed: %w (%s)", err, lastLines(string(out), 4))
	}
	return nil
}

// ExportTurntableMP4 renders a 360-degree turntable MP4 for the aircraft model.
// When PreferCycles is true and local Blender Cycles is available (and no custom
// FrameRenderer/Encoder override is provided), it dispatches to local Cycles;
// otherwise it renders the turntable sequence via pure-Go swrast and encodes via ffmpeg.
func ExportTurntableMP4(
	ctx context.Context,
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	liv *livery.LiverySpec,
	opts TurntableOptions,
) (*VideoResult, error) {
	if err := evalgate.CheckFeature(evalgate.FeatureStudioRender); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, fmt.Errorf("turntable mp4: %w", err)
	}
	norm, err := ValidateTurntableOptions(opts)
	if err != nil {
		return nil, err
	}
	if norm.OutPath == "" {
		return nil, fmt.Errorf("%w: OutPath (.mp4) is required for turntable export", ErrInvalidOptions)
	}
	absOut, err := corevideo.PrepareOutputMP4Path(norm.OutPath)
	if err != nil {
		return nil, fmt.Errorf("turntable mp4: %w", err)
	}
	norm.OutPath = absOut

	if norm.PreferCycles && norm.FrameRenderer == nil && norm.Encoder == nil {
		if _, _, ok := Available(); ok {
			return RenderVideo(ctx, m, hw, liv, VideoOptions{
				Width:        norm.Width,
				Height:       norm.Height,
				FPS:          norm.FPS,
				DurationSec:  norm.DurationSec,
				Samples:      norm.Samples,
				Preset:       norm.Preset,
				Backend:      VideoBackendCycles,
				Choreography: norm.Choreography,
				OutPath:      norm.OutPath,
				Denoise:      true,
				IncludeGear:  norm.IncludeGear,
				OnProgress:   norm.OnProgress,
			})
		}
	}

	start := time.Now()
	var sc *scene.Scene
	triCount := 0
	if m != nil {
		rig := scene.BuildArticulatedAircraftRig(m)
		if rig == nil {
			return nil, ErrEmptyScene
		}
		sc = &scene.Scene{
			Primary:   rig.Static,
			CompNames: rig.CompNames,
		}
		if rig.Static != nil {
			triCount = len(rig.Static.Indices) / 3
		}
		if hw != nil && len(hw.Items) > 0 {
			filtered := filterVideoHardwareLayout(hw, norm.IncludeGear)
			sc.HardwareParts = scene.BuildHardwareParts(filtered, nil)
		}
	} else if norm.FrameRenderer == nil {
		return nil, ErrEmptyScene
	}

	frames, frameDir, err := GenerateTurntableFrames(ctx, sc, "", norm)
	if frameDir != "" {
		defer func() { _ = os.RemoveAll(frameDir) }()
	}
	if err != nil {
		return nil, err
	}

	if norm.OnProgress != nil {
		norm.OnProgress(len(frames), len(frames), "encoding")
	}
	encoder := norm.Encoder
	if encoder == nil {
		encoder = EncodeFramesToMP4
	}
	if err := encoder(ctx, frameDir, norm.FPS, norm.OutPath); err != nil {
		return nil, err
	}
	deviceUsed := "swrast+ffmpeg"
	if norm.FrameRenderer != nil {
		deviceUsed = "studio_turntable"
	}
	return &VideoResult{
		MP4Path:       norm.OutPath,
		Backend:       VideoBackendCycles,
		DeviceUsed:    deviceUsed,
		FrameCount:    len(frames),
		TriangleCount: triCount,
		Duration:      time.Since(start),
	}, nil
}
