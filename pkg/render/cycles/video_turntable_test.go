package cycles

import (
	"context"
	"errors"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

func testTurntableAircraft() *model.AircraftModel {
	return &model.AircraftModel{
		Meta: model.AircraftMetadata{Name: "Turntable-Civil-GA"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fuselage_main",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.12, Height: 0.12},
						{StationX: 3.0, Width: 1.2, Height: 1.1},
						{StationX: 8.0, Width: 0.4, Height: 0.4},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.8, Y: 0.5, Z: 0.1},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.6},
						{SpanY: 5.0, Chord: 0.9},
					},
				},
			},
		},
	}
}

func TestValidateTurntableOptionsValidationAndEvenDims(t *testing.T) {
	t.Parallel()

	opts := DefaultTurntableOptions()
	opts.Width = 641
	opts.Height = 361
	norm, err := ValidateTurntableOptions(opts)
	if err != nil {
		t.Fatalf("ValidateTurntableOptions valid failed: %v", err)
	}
	if norm.Width != 640 || norm.Height != 360 {
		t.Fatalf("expected even H.264 dims 640x360, got %dx%d", norm.Width, norm.Height)
	}

	badDur := DefaultTurntableOptions()
	badDur.DurationSec = math.NaN()
	if _, err := ValidateTurntableOptions(badDur); !errors.Is(err, ErrInvalidOptions) {
		t.Fatalf("expected ErrInvalidOptions for NaN DurationSec, got %v", err)
	}

	badTrav := DefaultTurntableOptions()
	badTrav.OutPath = "../escape/turntable.mp4"
	if _, err := ValidateTurntableOptions(badTrav); !errors.Is(err, ErrInvalidOptions) {
		t.Fatalf("expected ErrInvalidOptions for path traversal, got %v", err)
	}

	badExt := DefaultTurntableOptions()
	badExt.OutPath = filepath.Join(t.TempDir(), "out.mov")
	if _, err := ValidateTurntableOptions(badExt); !errors.Is(err, ErrInvalidOptions) {
		t.Fatalf("expected ErrInvalidOptions for non-mp4 ext, got %v", err)
	}

	badCam := DefaultTurntableOptions()
	badCam.HasBaseCamera = true
	badCam.BaseCamera = camera.DefaultIso()
	badCam.BaseCamera.Distance = math.Inf(1)
	if _, err := ValidateTurntableOptions(badCam); !errors.Is(err, ErrInvalidOptions) {
		t.Fatalf("expected ErrInvalidOptions for Inf camera distance, got %v", err)
	}
}

func TestBuildTurntableCameraFull360Wrap(t *testing.T) {
	t.Parallel()

	base := camera.DefaultIso()
	first := BuildTurntableCamera(base, EvaluateShowcaseFrame(0.0, ChoreographyTurntable360))
	mid := BuildTurntableCamera(base, EvaluateShowcaseFrame(0.5, ChoreographyTurntable360))
	wrap := BuildTurntableCamera(base, EvaluateShowcaseFrame(1.0, ChoreographyTurntable360))

	if !isFiniteCamera(first) || !isFiniteCamera(mid) || !isFiniteCamera(wrap) {
		t.Fatalf("expected finite turntable cameras")
	}
	if math.Abs(wrap.YawRad-first.YawRad) > 1e-6 {
		t.Fatalf("expected seamless 360 yaw wrap: first=%.6f wrap=%.6f", first.YawRad, wrap.YawRad)
	}
	if math.Abs(mid.YawRad-first.YawRad) < 1.0 {
		t.Fatalf("expected mid-orbit yaw to advance substantially, got delta=%.3f", mid.YawRad-first.YawRad)
	}
}

func TestGenerateTurntableFramesAndCancellation(t *testing.T) {
	t.Parallel()

	m := testTurntableAircraft()
	rig := scene.BuildArticulatedAircraftRig(m)
	if rig == nil {
		t.Fatal("BuildArticulatedAircraftRig returned nil")
	}
	sc := &scene.Scene{Primary: rig.Static, CompNames: rig.CompNames}

	dir := t.TempDir()
	var progressCount atomic.Int32
	opts := DefaultTurntableOptions()
	opts.Width = 160
	opts.Height = 90
	opts.FPS = 4
	opts.DurationSec = 1.0 // 4 frames
	opts.OnProgress = func(frame, total int, stage string) {
		progressCount.Add(1)
		if total != 4 || stage != "rendering" {
			t.Errorf("unexpected progress(%d/%d, %q)", frame, total, stage)
		}
	}

	frames, outDir, err := GenerateTurntableFrames(context.Background(), sc, dir, opts)
	if err != nil {
		t.Fatalf("GenerateTurntableFrames failed: %v", err)
	}
	if outDir != dir || len(frames) != 4 || progressCount.Load() != 4 {
		t.Fatalf("expected 4 frames and 4 progress callbacks, got frames=%d progress=%d", len(frames), progressCount.Load())
	}
	f, err := os.Open(frames[0])
	if err != nil {
		t.Fatalf("open frame 0: %v", err)
	}
	cfg, err := png.DecodeConfig(f)
	_ = f.Close()
	if err != nil {
		t.Fatalf("decode frame 0 png: %v", err)
	}
	if cfg.Width != 160 || cfg.Height != 90 {
		t.Fatalf("expected 160x90 frame PNG, got %dx%d", cfg.Width, cfg.Height)
	}

	// Verify mid-flight cancellation stops cleanly.
	ctx, cancel := context.WithCancel(context.Background())
	cancelOpts := opts
	cancelOpts.DurationSec = 3.0 // 12 frames
	cancelOpts.OnProgress = func(frame, _ int, _ string) {
		if frame >= 2 {
			cancel()
		}
	}
	cancelFrames, _, err := GenerateTurntableFrames(ctx, sc, t.TempDir(), cancelOpts)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context.Canceled on mid-flight cancel, got %v", err)
	}
	if len(cancelFrames) >= 12 {
		t.Fatalf("expected cancellation before all 12 frames, got %d", len(cancelFrames))
	}
}

func TestExportTurntableMP4PipelineWithCustomEncoder(t *testing.T) {
	m := testTurntableAircraft()
	outMP4 := filepath.Join(t.TempDir(), "aircraft_360.mp4")

	var encodedFrames int
	var capturedFPS int
	var capturedFrameDir string

	opts := DefaultTurntableOptions()
	opts.Width = 128
	opts.Height = 72
	opts.FPS = 6
	opts.DurationSec = 1.0 // 6 frames
	opts.OutPath = outMP4
	opts.PreferCycles = false
	opts.Encoder = func(ctx context.Context, frameDir string, fps int, outPath string) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		capturedFrameDir = frameDir
		capturedFPS = fps
		entries, err := os.ReadDir(frameDir)
		if err != nil {
			return err
		}
		encodedFrames = len(entries)
		return os.WriteFile(outPath, []byte("mock-mp4-data"), 0o644)
	}

	res, err := ExportTurntableMP4(context.Background(), m, nil, nil, opts)
	if err != nil {
		t.Fatalf("ExportTurntableMP4 failed: %v", err)
	}
	if res.FrameCount != 6 || encodedFrames != 6 || capturedFPS != 6 {
		t.Fatalf("unexpected frame/fps counts: res=%d encoded=%d fps=%d", res.FrameCount, encodedFrames, capturedFPS)
	}
	if res.MP4Path != outMP4 {
		t.Fatalf("expected MP4Path %q, got %q", outMP4, res.MP4Path)
	}
	if _, err := os.Stat(outMP4); err != nil {
		t.Fatalf("expected output MP4 to exist: %v", err)
	}
	if _, err := os.Stat(capturedFrameDir); !os.IsNotExist(err) {
		t.Fatalf("expected temp frame dir %q to be cleaned up after export", capturedFrameDir)
	}
}
