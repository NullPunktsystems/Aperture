package cycles

import (
	"bufio"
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
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/colab"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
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
func ValidateTurntableOptions(opts TurntableOptions) (TurntableOptions, error) {
	out := opts
	if out.Width == 0 {
		out.Width = 1920
	}
	if out.Height == 0 {
		out.Height = 1080
	}
	if out.FPS == 0 {
		out.FPS = 30
	}
	if out.DurationSec == 0 {
		out.DurationSec = 6.0
	}
	if out.Samples == 0 {
		out.Samples = 32
	}
	if out.Preset == "" {
		out.Preset = PresetStudioDark
	}
	if out.Choreography == "" {
		out.Choreography = ChoreographyTurntable360
	}
	if math.IsNaN(out.DurationSec) || math.IsInf(out.DurationSec, 0) || out.DurationSec < 0.25 || out.DurationSec > 60.0 {
		return TurntableOptions{}, fmt.Errorf("%w: DurationSec %.3f out of range [0.25, 60]", ErrInvalidOptions, out.DurationSec)
	}
	if out.FPS < 1 || out.FPS > 60 {
		return TurntableOptions{}, fmt.Errorf("%w: FPS %d out of range [1, 60]", ErrInvalidOptions, out.FPS)
	}
	if out.Width < 64 || out.Width > 3840 || out.Height < 64 || out.Height > 2160 {
		return TurntableOptions{}, fmt.Errorf("%w: resolution %dx%d out of range [64..3840]x[64..2160]", ErrInvalidOptions, out.Width, out.Height)
	}
	// Ensure even dimensions for H.264 yuv420p encoding compatibility.
	out.Width &^= 1
	out.Height &^= 1
	if out.Samples < 1 || out.Samples > 512 {
		return TurntableOptions{}, fmt.Errorf("%w: Samples %d out of range [1, 512]", ErrInvalidOptions, out.Samples)
	}
	if out.OutPath != "" {
		if strings.Contains(out.OutPath, "..") {
			return TurntableOptions{}, fmt.Errorf("%w: path traversal in OutPath %q", ErrInvalidOptions, out.OutPath)
		}
		if !strings.EqualFold(filepath.Ext(out.OutPath), ".mp4") {
			return TurntableOptions{}, fmt.Errorf("%w: OutPath must end with .mp4", ErrInvalidOptions)
		}
	}
	if out.HasBaseCamera {
		if !isFiniteCamera(out.BaseCamera) {
			return TurntableOptions{}, fmt.Errorf("%w: BaseCamera contains non-finite values", ErrInvalidOptions)
		}
	}
	return out, nil
}

func isFiniteCamera(c camera.State) bool {
	vals := []float64{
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
	n := int(math.Round(opts.DurationSec * float64(opts.FPS)))
	if n < 1 {
		return 1
	}
	return n
}

// BuildTurntableCamera computes the camera pose for a single 360-degree turntable frame.
func BuildTurntableCamera(base camera.State, st ShowcaseFrameState) camera.State {
	cam := base
	if !isFiniteCamera(cam) {
		cam = camera.DefaultIso()
	}
	yawRad := st.YawDeg * math.Pi / 180.0
	pitchRad := st.PitchDeg * math.Pi / 180.0
	if !math.IsNaN(yawRad) && !math.IsInf(yawRad, 0) {
		cam.YawRad = base.YawRad + yawRad
	}
	if !math.IsNaN(pitchRad) && !math.IsInf(pitchRad, 0) {
		cam.PitchRad = math.Max(-1.35, math.Min(1.35, pitchRad))
	}
	if st.ZoomMult > 0.1 && st.ZoomMult < 10.0 && !math.IsNaN(st.ZoomMult) && !math.IsInf(st.ZoomMult, 0) {
		cam.Distance = math.Max(0.25, base.Distance*st.ZoomMult)
	}
	if st.FOVDeg >= 10 && st.FOVDeg <= 120 && !math.IsNaN(st.FOVDeg) && !math.IsInf(st.FOVDeg, 0) {
		cam.FOVDeg = st.FOVDeg
	}
	cam.Proj = camera.Perspective
	return cam
}

// GenerateTurntableFrames renders a full 360-degree turntable PNG frame sequence into frameDir.
// If frameDir is empty, a temporary directory is created and returned to the caller.
func GenerateTurntableFrames(
	ctx context.Context,
	sc *scene.Scene,
	frameDir string,
	opts TurntableOptions,
) ([]string, string, error) {
	if err := ctx.Err(); err != nil {
		return nil, "", fmt.Errorf("turntable frames: %w", err)
	}
	norm, err := ValidateTurntableOptions(opts)
	if err != nil {
		return nil, "", err
	}
	if sc == nil && norm.FrameRenderer == nil {
		return nil, "", ErrEmptyScene
	}
	if frameDir == "" {
		tmp, err := os.MkdirTemp("", "aperture-turntable-*")
		if err != nil {
			return nil, "", fmt.Errorf("turntable frames: create dir: %w", err)
		}
		frameDir = tmp
	} else {
		if err := os.MkdirAll(frameDir, 0o755); err != nil {
			return nil, "", fmt.Errorf("turntable frames: mkdir %s: %w", frameDir, err)
		}
	}

	baseCam := norm.BaseCamera
	if !norm.HasBaseCamera {
		baseCam = camera.DefaultIso()
		if sc != nil && sc.Primary != nil {
			baseCam.FitBBoxAspect(sc.Primary.BBox, float64(norm.Width)/float64(norm.Height))
		}
	}

	total := TurntableFrameCount(norm)
	framePaths := make([]string, 0, total)
	var fb *swrast.Framebuffer
	if norm.FrameRenderer == nil {
		fb = acquireTurntableFB(norm.Width, norm.Height)
		defer releaseTurntableFB(fb)
	}

	for i := 0; i < total; i++ {
		if err := ctx.Err(); err != nil {
			return framePaths, frameDir, fmt.Errorf("turntable frames: %w", err)
		}
		tNorm := float64(i) / float64(total)
		st := EvaluateShowcaseFrame(tNorm, norm.Choreography)
		cam := BuildTurntableCamera(baseCam, st)

		var img *image.RGBA
		if norm.FrameRenderer != nil {
			img, err = norm.FrameRenderer(ctx, i, cam, norm.Width, norm.Height)
			if err != nil {
				return framePaths, frameDir, fmt.Errorf("turntable frame %d: %w", i, err)
			}
		} else {
			swrast.Render(fb, sc, swrast.Options{
				Width:       norm.Width,
				Height:      norm.Height,
				Camera:      cam,
				Shading:     swrast.ShadingMatte,
				ShowMarkers: false,
				ShowTriad:   false,
				DarkTheme:   norm.DarkTheme,
				FXAA:        true,
			})
			img = fb.Image
		}
		if img == nil {
			return framePaths, frameDir, fmt.Errorf("turntable frame %d: renderer returned nil image", i)
		}

		framePath := filepath.Join(frameDir, fmt.Sprintf("frame_%04d.png", i+1))
		if err := writeFramePNG(framePath, img); err != nil {
			return framePaths, frameDir, fmt.Errorf("turntable frame %d: %w", i, err)
		}
		framePaths = append(framePaths, framePath)
		if norm.OnProgress != nil {
			norm.OnProgress(i+1, total, "rendering")
		}
	}
	return framePaths, frameDir, nil
}

var (
	turntableFBMu    sync.Mutex
	turntableFBCache *swrast.Framebuffer

	turntablePNGPool = &pngEncoderBufPool{}
	turntableBufPool = sync.Pool{
		New: func() any { return bufio.NewWriterSize(nil, 256*1024) },
	}
)

type pngEncoderBufPool struct {
	pool sync.Pool
}

func (p *pngEncoderBufPool) Get() *png.EncoderBuffer {
	if v := p.pool.Get(); v != nil {
		return v.(*png.EncoderBuffer)
	}
	return nil
}

func (p *pngEncoderBufPool) Put(b *png.EncoderBuffer) {
	if b != nil {
		p.pool.Put(b)
	}
}

func acquireTurntableFB(w, h int) *swrast.Framebuffer {
	turntableFBMu.Lock()
	fb := turntableFBCache
	if fb != nil && fb.Width == w && fb.Height == h {
		turntableFBCache = nil
		turntableFBMu.Unlock()
		return fb
	}
	turntableFBMu.Unlock()
	return swrast.NewFramebuffer(w, h)
}

func releaseTurntableFB(fb *swrast.Framebuffer) {
	if fb == nil {
		return
	}
	turntableFBMu.Lock()
	turntableFBCache = fb
	turntableFBMu.Unlock()
}

func writeFramePNG(path string, img *image.RGBA) error {
	f, err := os.Create(path)
	if err != nil {
		return err
	}
	bw := turntableBufPool.Get().(*bufio.Writer)
	bw.Reset(f)
	enc := png.Encoder{
		CompressionLevel: png.NoCompression,
		BufferPool:       turntablePNGPool,
	}
	encErr := enc.Encode(bw, img)
	flushErr := bw.Flush()
	bw.Reset(nil)
	turntableBufPool.Put(bw)
	closeErr := f.Close()
	if encErr != nil {
		return encErr
	}
	if flushErr != nil {
		return flushErr
	}
	return closeErr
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
