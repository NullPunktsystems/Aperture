package cycles

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	corevideo "github.com/NullPunktsystems/Gongjang-core/pkg/render/video"
)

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
	absOut, err := filepath.Abs(norm.OutPath)
	if err != nil {
		return nil, fmt.Errorf("cycles video: resolve output path: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(absOut), 0o755); err != nil {
		return nil, fmt.Errorf("cycles video: create output dir: %w", err)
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
