package panels_test

import (
	"image"
	"image/png"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/gpu/headless"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestWorkstationViewportModesAndOverlays(t *testing.T) {
	arrow, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("refdata.Ref1C172: %v", err)
	}
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	ctrl.SetModel(arrow)
	ctrl.RebuildScene()

	// Verify camera projection toggle preserves positive OrthoHalfH.
	if ctrl.Camera.Proj != camera.Perspective {
		t.Fatalf("expected default Perspective projection, got %v", ctrl.Camera.Proj)
	}
	ctrl.ToggleCameraProjection()
	if ctrl.Camera.Proj != camera.Orthographic || ctrl.Camera.OrthoHalfH <= 0 {
		t.Fatalf("expected Orthographic with OrthoHalfH > 0, got proj=%v halfH=%.3f", ctrl.Camera.Proj, ctrl.Camera.OrthoHalfH)
	}
	ctrl.ToggleCameraProjection()
	if ctrl.Camera.Proj != camera.Perspective {
		t.Fatalf("expected toggle back to Perspective, got %v", ctrl.Camera.Proj)
	}

	// Verify ViewCube preset smooth glide completes cleanly.
	ctrl.SnapCameraPreset(camera.PresetTop, 16.0/9.0)
	if !ctrl.StepViewportCameraGlide(time.Now().Add(50 * time.Millisecond)) {
		t.Fatalf("expected active camera glide at 50ms")
	}
	if ctrl.StepViewportCameraGlide(time.Now().Add(500 * time.Millisecond)) {
		t.Fatalf("expected camera glide to complete by 500ms")
	}

	// Verify airframe axial bounds and part inspection readout.
	minX, maxX := ctrl.AirframeXBounds()
	if maxX-minX < 2.0 {
		t.Fatalf("expected valid airframe X bounds, got [%.2f, %.2f]", minX, maxX)
	}
	ctrl.SelectedComp = 1
	info := ctrl.ResolvePartInspectInfo()
	if !info.Valid || info.Name == "" || info.Material == "" || info.MassKg <= 0 {
		t.Fatalf("expected valid PartInspectInfo for selected component, got %+v", info)
	}

	// Verify all 3 layout modes lay out cleanly in Dark and Light themes without panics.
	vp := panels.NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	th := theme.New()
	modes := []app.ViewportLayoutMode{
		app.ViewModeSingle,
		app.ViewModeSplitCockpit,
		app.ViewModeQuadCAD,
	}
	for _, dark := range []bool{true, false} {
		if th.Dark != dark {
			th.ToggleTheme()
		}
		for _, m := range modes {
			ctrl.SetViewportLayoutMode(m)
			dims := vp.Layout(makeTestContext(1440, 900), th)
			if dims.Size.X != 1440 || dims.Size.Y != 900 {
				t.Fatalf("mode=%v dark=%v unexpected dims %+v", m, dark, dims.Size)
			}
		}
	}
}

func TestWorkstationViewportScreenshots(t *testing.T) {
	outDir := os.Getenv("APERTURE_WAVE_H_PROOF_DIR")
	if outDir == "" {
		t.Skip("set APERTURE_WAVE_H_PROOF_DIR to render Wave H GPU screenshots")
	}
	if err := os.MkdirAll(outDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", outDir, err)
	}

	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("arrow-x1"); err != nil {
		t.Fatalf("LoadReferenceAircraft(arrow-x1): %v", err)
	}
	ctrl.Shading = swrast.ShadingMatte
	ctrl.ViewportShading = gpuvk.ShadingPBRWithEdges
	ctrl.RebuildScene()

	const w, h = 1440, 900
	win, err := headless.NewWindow(w, h)
	if err != nil {
		t.Fatalf("headless.NewWindow: %v", err)
	}
	defer win.Release()

	vp := panels.NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	th := theme.New()
	capture := func(filename string, dark bool) {
		t.Helper()
		if th.Dark != dark {
			th.ToggleTheme()
		}
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, h)),
		}
		vp.Layout(gtx, th)
		if err := win.Frame(&ops); err != nil {
			t.Fatalf("win.Frame(%s): %v", filename, err)
		}
		img := image.NewRGBA(image.Rect(0, 0, w, h))
		if err := win.Screenshot(img); err != nil {
			t.Fatalf("win.Screenshot(%s): %v", filename, err)
		}
		fullPath := filepath.Join(outDir, filename)
		f, err := os.Create(fullPath)
		if err != nil {
			t.Fatalf("create %s: %v", fullPath, err)
		}
		if err := png.Encode(f, img); err != nil {
			_ = f.Close()
			t.Fatalf("png.Encode(%s): %v", fullPath, err)
		}
		_ = f.Close()
	}

	fitIso := func() {
		ctrl.SnapCameraPresetImmediate(camera.PresetIso)
		if sc := ctrl.Scene(); sc != nil && sc.Primary != nil {
			ctrl.Camera.FitBBoxAspect(sc.Primary.BBox, float64(w)/float64(h))
			ctrl.Camera.Zoom(0.92)
		}
	}

	// 1. Arrow-X1 with 3D ViewCube, Transform Gizmo, CG/NP & Thrust/Lift vectors, Hover/Selected Part HUD.
	ctrl.SetViewportLayoutMode(app.ViewModeSingle)
	ctrl.Viewport.ShowCGNP = true
	ctrl.Viewport.ShowVectors = true
	ctrl.Viewport.ShowPipesHarness = false
	ctrl.Viewport.ShowFlightHUD = false
	ctrl.Viewport.ShowSectionBar = true
	ctrl.SliceActive = false
	ctrl.SetGizmoOverlayVisible(true)
	ctrl.SelectedComp = 2 // Main Wing
	ctrl.SelectedHardwareID = ""
	ctrl.RebuildScene()
	fitIso()
	capture("aperture_viewport_overlays_dark.png", true)

	// 2. 3D + Cockpit Live split (Dark) with flaps 30 deg, canopy open, throttle engaged.
	if err := ctrl.VehicleQuickStart(); err != nil {
		t.Fatalf("VehicleQuickStart: %v", err)
	}
	_ = ctrl.SetCockpitDetent("flaps", 2)
	_ = ctrl.SetCockpitAnalog("throttle", 0.82)
	_ = ctrl.SetCockpitAnalog("pitch", 0.20)
	_ = ctrl.SetCockpitAnalog("roll", -0.18)
	for i := 0; i < 6; i++ {
		_, _ = ctrl.StepVehiclePlant(0.15)
	}
	ctrl.SetVehicleAutoSim(false)
	ctrl.SetViewportLayoutMode(app.ViewModeSplitCockpit)
	ctrl.Viewport.ShowCGNP = false
	ctrl.Viewport.ShowVectors = false
	ctrl.Viewport.ShowSectionBar = false
	ctrl.Viewport.ShowFlightHUD = false
	ctrl.SelectedComp = 0
	ctrl.RebuildScene()
	fitIso()
	capture("aperture_split_3d_cockpit_dark.png", true)

	// 5. 3D + Cockpit Live split (Technical Daylight).
	capture("aperture_split_3d_cockpit_light.png", false)

	// 3. Live Fighter Test-Flight HUD over Arrow-X1 (Dark).
	ctrl.SetViewportLayoutMode(app.ViewModeSingle)
	ctrl.Viewport.ShowFlightHUD = true
	ctrl.Viewport.ShowCGNP = false
	ctrl.Viewport.ShowVectors = false
	ctrl.Viewport.ShowSectionBar = false
	ctrl.SelectedComp = 0
	ctrl.RebuildScene()
	fitIso()
	capture("aperture_flight_hud_dark.png", true)

	// 4. Quad CAD 4-pane view (ISO + TOP + PORT + FRONT) (Dark).
	ctrl.SetViewportLayoutMode(app.ViewModeQuadCAD)
	ctrl.Viewport.ShowFlightHUD = false
	ctrl.Viewport.ShowCGNP = true
	ctrl.Viewport.ShowVectors = false
	ctrl.Viewport.ShowSectionBar = false
	ctrl.RebuildScene()
	capture("aperture_quad_cad_dark.png", true)
}
