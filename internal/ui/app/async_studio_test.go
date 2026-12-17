package app

import (
	"context"
	"image"
	"math"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

func TestStudioRenderConfigValidation(t *testing.T) {
	t.Parallel()

	cfg, err := ValidateStudioRenderConfig(DefaultStudioRenderConfig())
	if err != nil {
		t.Fatalf("DefaultStudioRenderConfig failed validation: %v", err)
	}
	if cfg.Width != 1920 || cfg.Height != 1080 || cfg.Samples != 64 {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}

	badRes := DefaultStudioRenderConfig()
	badRes.Width = 100
	if _, err := ValidateStudioRenderConfig(badRes); err == nil {
		t.Fatal("expected error for out-of-range width")
	}

	badCam := DefaultStudioRenderConfig()
	badCam.HasCamera = true
	badCam.Camera = camera.DefaultIso()
	badCam.Camera.YawRad = math.NaN()
	if _, err := ValidateStudioRenderConfig(badCam); err == nil {
		t.Fatal("expected error for NaN Studio camera")
	}
}

func TestStudioCyclesRenderAndCancellation(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	evalgate.SetStatus(makeSignedProStatusForUITest(t))

	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}

	started := make(chan struct{}, 2)
	canceled := make(chan struct{}, 2)
	var gotWidth, gotHeight, gotSamples atomic.Int32

	st := ctrl.studioAsync()
	st.mu.Lock()
	st.cyclesRunner = func(ctx context.Context, _ *scene.Scene, opts cycles.Options) (*cycles.Result, error) {
		gotWidth.Store(int32(opts.Width))
		gotHeight.Store(int32(opts.Height))
		gotSamples.Store(int32(opts.Samples))
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		return nil, ctx.Err()
	}
	st.mu.Unlock()

	cfg := DefaultStudioRenderConfig()
	cfg.Width = 1280
	cfg.Height = 720
	cfg.Samples = 128
	cfg.HasCamera = true
	cfg.Camera = camera.DefaultIso()
	cfg.Camera.YawRad = 1.25

	ctrl.StartStudioCyclesRender(cfg)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Studio Cycles render to start")
	}
	if !ctrl.CyclesSnapshot().Running || !ctrl.IsCyclesOverlayOpen() {
		t.Fatalf("expected Cycles render running and overlay open: %+v", ctrl.CyclesSnapshot())
	}
	if gotWidth.Load() != 1280 || gotHeight.Load() != 720 || gotSamples.Load() != 128 {
		t.Fatalf("Studio config not propagated: %dx%d %d spp", gotWidth.Load(), gotHeight.Load(), gotSamples.Load())
	}

	ctrl.CancelCyclesRender()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Studio Cycles render context cancellation")
	}
	if ctrl.CyclesSnapshot().Running {
		t.Fatal("expected Running=false after CancelCyclesRender")
	}

	// Verify successful completion populates preview and result path.
	done := make(chan struct{})
	st.mu.Lock()
	st.cyclesRunner = func(_ context.Context, _ *scene.Scene, _ cycles.Options) (*cycles.Result, error) {
		defer close(done)
		return &cycles.Result{
			Image:      image.NewRGBA(image.Rect(0, 0, 16, 9)),
			PNGPath:    filepath.Join(t.TempDir(), "studio.png"),
			DeviceUsed: "CPU",
			Duration:   150 * time.Millisecond,
		}, nil
	}
	st.mu.Unlock()

	ctrl.StartStudioCyclesRender(cfg)
	select {
	case <-done:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for Studio Cycles render completion")
	}
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		snap := ctrl.CyclesSnapshot()
		if !snap.Running && snap.Preview != nil {
			if snap.Err != "" {
				t.Fatalf("unexpected CyclesErr: %s", snap.Err)
			}
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for Cycles preview snapshot: %+v", ctrl.CyclesSnapshot())
}

func TestStudioTurntableExportProgressAndCancellation(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)
	evalgate.SetStatus(makeSignedProStatusForUITest(t))

	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}

	started := make(chan struct{}, 1)
	canceled := make(chan struct{}, 1)

	st := ctrl.studioAsync()
	st.mu.Lock()
	st.videoRunner = func(ctx context.Context, _ *model.AircraftModel, _ *hardware.HardwareLayout, _ *livery.LiverySpec, opts cycles.TurntableOptions) (*cycles.VideoResult, error) {
		if opts.OnProgress != nil {
			opts.OnProgress(3, 12, "rendering")
		}
		started <- struct{}{}
		<-ctx.Done()
		canceled <- struct{}{}
		return nil, ctx.Err()
	}
	st.mu.Unlock()

	cfg := DefaultStudioTurntableConfig()
	cfg.FPS = 6
	cfg.DurationSec = 2.0
	cfg.OutPath = filepath.Join(t.TempDir(), "spin.mp4")

	ctrl.StartStudioTurntableExport(cfg)
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for turntable export to start")
	}
	snap := ctrl.StudioTurntableSnapshot()
	if !snap.Running || snap.Frame != 3 || snap.TotalFrames != 12 {
		t.Fatalf("unexpected in-flight turntable snapshot: %+v", snap)
	}

	ctrl.CancelStudioTurntableExport()
	select {
	case <-canceled:
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for turntable export cancellation")
	}
	afterCancel := ctrl.StudioTurntableSnapshot()
	if afterCancel.Running || afterCancel.Stage != "cancelled" {
		t.Fatalf("expected cancelled turntable snapshot, got %+v", afterCancel)
	}
}
