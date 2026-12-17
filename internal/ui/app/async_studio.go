package app

import (
	"context"
	"errors"
	"fmt"
	"math"
	"path/filepath"
	"strings"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

const asyncTaskStudioTurntable = "studio_turntable"

// StudioRenderConfig configures a Studio-tab Blender Cycles still render.
type StudioRenderConfig struct {
	Preset    cycles.Preset
	Width     int
	Height    int
	Samples   int
	Camera    camera.State
	HasCamera bool
	Denoise   bool
}

// DefaultStudioRenderConfig returns 1080p 64-sample Studio Dark Cycles settings.
func DefaultStudioRenderConfig() StudioRenderConfig {
	return StudioRenderConfig{
		Preset:  cycles.PresetStudioDark,
		Width:   1920,
		Height:  1080,
		Samples: 64,
		Denoise: true,
	}
}

// ValidateStudioRenderConfig normalizes and validates Studio Cycles still render settings.
func ValidateStudioRenderConfig(cfg StudioRenderConfig) (StudioRenderConfig, error) {
	out := cfg
	if out.Preset == "" {
		out.Preset = cycles.PresetStudioDark
	}
	if out.Width == 0 {
		out.Width = 1920
	}
	if out.Height == 0 {
		out.Height = 1080
	}
	if out.Samples == 0 {
		out.Samples = 64
	}
	if out.Width < 320 || out.Width > 3840 || out.Height < 240 || out.Height > 2160 {
		return StudioRenderConfig{}, fmt.Errorf("studio render: resolution %dx%d out of bounds [320..3840]x[240..2160]", out.Width, out.Height)
	}
	if out.Samples < 4 || out.Samples > 512 {
		return StudioRenderConfig{}, fmt.Errorf("studio render: samples %d out of bounds [4..512]", out.Samples)
	}
	if out.HasCamera && !isFiniteStudioCamera(out.Camera) {
		return StudioRenderConfig{}, errors.New("studio render: camera contains non-finite values")
	}
	return out, nil
}

// StudioTurntableConfig configures an asynchronous 360-degree MP4 turntable export.
type StudioTurntableConfig struct {
	Width        int
	Height       int
	FPS          int
	DurationSec  float64
	Samples      int
	Preset       cycles.Preset
	Choreography cycles.Choreography
	OutPath      string
	DarkTheme    bool
	Camera       camera.State
	HasCamera    bool
	PreferCycles bool
}

// DefaultStudioTurntableConfig returns 1080p 30fps 6s 360-degree turntable settings.
func DefaultStudioTurntableConfig() StudioTurntableConfig {
	return StudioTurntableConfig{
		Width:        1920,
		Height:       1080,
		FPS:          30,
		DurationSec:  6.0,
		Samples:      32,
		Preset:       cycles.PresetStudioDark,
		Choreography: cycles.ChoreographyTurntable360,
		DarkTheme:    true,
		PreferCycles: true,
	}
}

// ValidateStudioTurntableConfig normalizes and validates 360-degree turntable export settings.
func ValidateStudioTurntableConfig(cfg StudioTurntableConfig) (StudioTurntableConfig, error) {
	out := cfg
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
		out.Preset = cycles.PresetStudioDark
	}
	if out.Choreography == "" {
		out.Choreography = cycles.ChoreographyTurntable360
	}
	if math.IsNaN(out.DurationSec) || math.IsInf(out.DurationSec, 0) || out.DurationSec < 0.25 || out.DurationSec > 60.0 {
		return StudioTurntableConfig{}, fmt.Errorf("studio turntable: duration %.2fs out of bounds [0.25..60]", out.DurationSec)
	}
	if out.FPS < 1 || out.FPS > 60 {
		return StudioTurntableConfig{}, fmt.Errorf("studio turntable: FPS %d out of bounds [1..60]", out.FPS)
	}
	if out.Width < 64 || out.Width > 3840 || out.Height < 64 || out.Height > 2160 {
		return StudioTurntableConfig{}, fmt.Errorf("studio turntable: resolution %dx%d out of bounds", out.Width, out.Height)
	}
	out.Width &^= 1
	out.Height &^= 1
	if out.Samples < 1 || out.Samples > 512 {
		return StudioTurntableConfig{}, fmt.Errorf("studio turntable: samples %d out of bounds [1..512]", out.Samples)
	}
	if out.OutPath != "" {
		if strings.Contains(out.OutPath, "..") {
			return StudioTurntableConfig{}, fmt.Errorf("studio turntable: path traversal in %q", out.OutPath)
		}
		if !strings.EqualFold(filepath.Ext(out.OutPath), ".mp4") {
			return StudioTurntableConfig{}, errors.New("studio turntable: OutPath must end with .mp4")
		}
	}
	if out.HasCamera && !isFiniteStudioCamera(out.Camera) {
		return StudioTurntableConfig{}, errors.New("studio turntable: camera contains non-finite values")
	}
	return out, nil
}

func isFiniteStudioCamera(c camera.State) bool {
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

// StudioTurntableSnapshot is a race-free snapshot of async 360-degree turntable export progress.
type StudioTurntableSnapshot struct {
	Running     bool
	Frame       int
	TotalFrames int
	Stage       string
	Status      string
	OutPath     string
	Err         string
}

type studioAsyncState struct {
	mu           sync.Mutex
	seq          uint64
	snap         StudioTurntableSnapshot
	cyclesRunner func(ctx context.Context, sc *scene.Scene, opts cycles.Options) (*cycles.Result, error)
	videoRunner  func(ctx context.Context, m *model.AircraftModel, hw *hardware.HardwareLayout, liv *livery.LiverySpec, opts cycles.TurntableOptions) (*cycles.VideoResult, error)
}

var (
	studioStateMu  sync.Mutex
	studioStateMap = make(map[*Controller]*studioAsyncState)
)

func (c *Controller) studioAsync() *studioAsyncState {
	studioStateMu.Lock()
	defer studioStateMu.Unlock()
	st, ok := studioStateMap[c]
	if !ok {
		st = &studioAsyncState{}
		studioStateMap[c] = st
	}
	return st
}

// StudioTurntableSnapshot returns a thread-safe snapshot of the active 360-degree turntable export.
func (c *Controller) StudioTurntableSnapshot() StudioTurntableSnapshot {
	if c == nil {
		return StudioTurntableSnapshot{}
	}
	st := c.studioAsync()
	st.mu.Lock()
	snap := st.snap
	st.mu.Unlock()
	return snap
}

// StartStudioCyclesRender launches a non-blocking Cycles Studio render using the
// caller-provided Studio camera, resolution, sample count, and lighting preset.
// Any prior in-flight Cycles job is cancelled cleanly before starting.
func (c *Controller) StartStudioCyclesRender(cfg StudioRenderConfig) {
	if c == nil {
		return
	}
	if err := evalgate.CheckFeature(evalgate.FeatureStudioRender); err != nil {
		c.NotifyLicenseRequired("STUDIO", "Studio Cycles rendering & video export require an offline .nplic license.")
		return
	}
	norm, err := ValidateStudioRenderConfig(cfg)
	if err != nil {
		c.mu.Lock()
		c.CyclesRunning = false
		c.CyclesOverlayOpen = true
		c.CyclesErr = err.Error()
		c.CyclesStatus = "Invalid Cycles settings"
		c.mu.Unlock()
		c.MarkDirty(DirtyLayout)
		return
	}

	sc := c.Scene()
	st := c.studioAsync()
	st.mu.Lock()
	runnerFn := st.cyclesRunner
	st.mu.Unlock()
	if runnerFn == nil {
		runnerFn = cycles.RenderScene
	}

	c.mu.Lock()
	cam := c.Camera
	if norm.HasCamera {
		cam = norm.Camera
	}
	c.cyclesSeq++
	seq := c.cyclesSeq
	c.CyclesRunning = true
	c.CyclesOverlayOpen = true
	c.CyclesPreset = norm.Preset
	c.CyclesErr = ""
	c.CyclesStatus = fmt.Sprintf("Rendering %s (%dx%d, %d spp)...", norm.Preset, norm.Width, norm.Height, norm.Samples)
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)

	var renderRes *cycles.Result
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskCycles,
		Label: "Studio Cycles Render",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			opts := cycles.DefaultOptions()
			opts.Preset = norm.Preset
			opts.Camera = cam
			opts.Width = norm.Width
			opts.Height = norm.Height
			opts.Samples = norm.Samples
			opts.Denoise = norm.Denoise
			res, err := runnerFn(ctx, sc, opts)
			if err != nil {
				return err
			}
			renderRes = res
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			c.mu.Lock()
			if c.cyclesSeq != seq {
				c.mu.Unlock()
				return
			}
			c.CyclesRunning = false
			if err != nil {
				if errors.Is(err, context.Canceled) {
					c.CyclesStatus = "Render cancelled"
					c.CyclesErr = ""
				} else {
					c.CyclesErr = err.Error()
					c.CyclesStatus = "Cycles render failed"
				}
				c.mu.Unlock()
				c.MarkDirty(DirtyLayout)
				return
			}
			if renderRes != nil {
				c.CyclesPreview = renderRes.Image
				c.CyclesResultPath = renderRes.PNGPath
				c.CyclesStatus = fmt.Sprintf(
					"%s | %dx%d | %d spp | %s | %.1fs",
					norm.Preset,
					norm.Width,
					norm.Height,
					norm.Samples,
					renderRes.DeviceUsed,
					renderRes.Duration.Seconds(),
				)
			} else {
				c.CyclesStatus = fmt.Sprintf("%s complete", norm.Preset)
			}
			c.CyclesErr = ""
			c.mu.Unlock()
			if renderRes != nil {
				c.LogConsole("CYCLES", "Studio render %s (%dx%d, %d spp, %s) -> %s",
					norm.Preset, norm.Width, norm.Height, norm.Samples, renderRes.DeviceUsed, renderRes.PNGPath)
			}
			c.MarkDirty(DirtyLayout)
		},
	})
}

// StartStudioTurntableExport launches a non-blocking 360-degree MP4 turntable export,
// cancelling any prior turntable export job cleanly.
func (c *Controller) StartStudioTurntableExport(cfg StudioTurntableConfig) {
	if c == nil {
		return
	}
	if err := evalgate.CheckFeature(evalgate.FeatureStudioRender); err != nil {
		c.NotifyLicenseRequired("STUDIO", "Studio 360-deg MP4 turntable export requires an offline .nplic license.")
		return
	}
	norm, err := ValidateStudioTurntableConfig(cfg)
	if err != nil {
		st := c.studioAsync()
		st.mu.Lock()
		st.snap = StudioTurntableSnapshot{
			Running: false,
			Status:  "Invalid turntable settings",
			Err:     err.Error(),
		}
		st.mu.Unlock()
		c.MarkDirty(DirtyLayout)
		return
	}

	curModel := c.Store.Snapshot()
	c.mu.RLock()
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	livSnap := c.ActiveLivery
	cam := c.Camera
	c.mu.RUnlock()
	if norm.HasCamera {
		cam = norm.Camera
	}

	totalFrames := cycles.TurntableFrameCount(cycles.TurntableOptions{
		DurationSec: norm.DurationSec,
		FPS:         norm.FPS,
	})

	st := c.studioAsync()
	st.mu.Lock()
	st.seq++
	seq := st.seq
	videoFn := st.videoRunner
	st.snap = StudioTurntableSnapshot{
		Running:     true,
		Frame:       0,
		TotalFrames: totalFrames,
		Stage:       "preparing",
		Status:      fmt.Sprintf("Turntable 0/%d...", totalFrames),
		OutPath:     norm.OutPath,
	}
	st.mu.Unlock()
	if videoFn == nil {
		videoFn = cycles.ExportTurntableMP4
	}
	c.MarkDirty(DirtyLayout)

	var videoRes *cycles.VideoResult
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskStudioTurntable,
		Label: "Studio 360 Turntable Export",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			opts := cycles.TurntableOptions{
				Width:         norm.Width,
				Height:        norm.Height,
				FPS:           norm.FPS,
				DurationSec:   norm.DurationSec,
				Samples:       norm.Samples,
				Preset:        norm.Preset,
				Choreography:  norm.Choreography,
				OutPath:       norm.OutPath,
				DarkTheme:     norm.DarkTheme,
				PreferCycles:  norm.PreferCycles,
				BaseCamera:    cam,
				HasBaseCamera: true,
				OnProgress: func(frame, total int, stage string) {
					st.mu.Lock()
					if st.seq == seq {
						st.snap.Frame = frame
						st.snap.TotalFrames = total
						st.snap.Stage = stage
						st.snap.Status = fmt.Sprintf("Turntable %d/%d (%s)", frame, total, stage)
					}
					st.mu.Unlock()
					c.MarkDirty(DirtyLayout)
				},
			}
			res, err := videoFn(ctx, curModel, hwSnap, livSnap, opts)
			if err != nil {
				return err
			}
			videoRes = res
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			st.mu.Lock()
			if st.seq != seq {
				st.mu.Unlock()
				return
			}
			st.snap.Running = false
			if err != nil {
				if errors.Is(err, context.Canceled) {
					st.snap.Stage = "cancelled"
					st.snap.Status = "Turntable cancelled"
					st.snap.Err = ""
				} else {
					st.snap.Stage = "error"
					st.snap.Status = "Turntable export failed"
					st.snap.Err = err.Error()
				}
				st.mu.Unlock()
				c.MarkDirty(DirtyLayout)
				return
			}
			st.snap.Stage = "done"
			st.snap.Err = ""
			if videoRes != nil {
				st.snap.Frame = videoRes.FrameCount
				st.snap.TotalFrames = videoRes.FrameCount
				st.snap.OutPath = videoRes.MP4Path
				st.snap.Status = fmt.Sprintf("Saved 360 MP4 (%d frames, %.1fs)", videoRes.FrameCount, videoRes.Duration.Seconds())
			} else {
				st.snap.Status = "Saved 360 MP4"
			}
			st.mu.Unlock()
			if videoRes != nil {
				c.LogConsole("STUDIO", "Exported 360 turntable MP4 (%d frames, %s) -> %s",
					videoRes.FrameCount, videoRes.DeviceUsed, videoRes.MP4Path)
			}
			c.MarkDirty(DirtyLayout)
		},
	})
}

// CancelStudioTurntableExport cancels any in-flight 360-degree turntable MP4 export.
func (c *Controller) CancelStudioTurntableExport() {
	if c == nil {
		return
	}
	c.asyncRunner().Cancel(asyncTaskStudioTurntable)
	st := c.studioAsync()
	st.mu.Lock()
	st.seq++
	st.snap.Running = false
	st.snap.Stage = "cancelled"
	st.snap.Status = "Turntable cancelled"
	st.snap.Err = ""
	st.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}
