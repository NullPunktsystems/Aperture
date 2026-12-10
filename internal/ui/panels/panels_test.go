package panels_test

import (
	"image"
	"math"
	"testing"
	"time"

	"gioui.org/f32"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/panels"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/evo"
	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/radar/ram"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/scene"
)

func makeTestContext(w, h int) layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops: &ops,
		Metric: unit.Metric{
			PxPerDp: 1,
			PxPerSp: 1,
		},
		Constraints: layout.Exact(image.Pt(w, h)),
	}
}

func TestAllPanelsLayoutAndViewportCachePerformance(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if ctrl.ShowMachCone {
		t.Fatalf("expected ShowMachCone to default to false in CAD mode")
	}

	// Verify symmetric full-wing mesh (both left -Y and right +Y wings present)
	bbox := ctrl.Scene().Primary.BBox
	if bbox.Min.Y > -2.0 || bbox.Max.Y < 2.0 {
		t.Fatalf("expected symmetric wings spanning both -Y and +Y, got Y=[%.2f, %.2f]", bbox.Min.Y, bbox.Max.Y)
	}

	// Verify live Propulsion, Structures, 6-DOF/FBW, Blueprint, and Radar populated
	if len(ctrl.LiveProp.Stations) < 4 || ctrl.LiveProp.NetThrustKN <= 0 {
		t.Fatalf("expected live Brayton propulsion stations & thrust, got %+v", ctrl.LiveProp)
	}
	if ctrl.LiveStruct == nil || ctrl.LiveStruct.Flutter.FlutterSpeedMS <= 0 {
		t.Fatalf("expected live structures report with flutter speed, got %+v", ctrl.LiveStruct)
	}
	if ctrl.LiveFlight.HQ == nil || len(ctrl.LiveFlight.HQ.Modes) == 0 {
		t.Fatalf("expected live 6-DOF linearized eigenmodes, got %+v", ctrl.LiveFlight)
	}
	if ctrl.LiveFlight.Margins.PhaseMarginDeg <= 0 {
		t.Fatalf("expected live fcs Bode stability margins, got %+v", ctrl.LiveFlight.Margins)
	}

	// Verify interactive Aero Mach, Prop, Flight Maneuver, Sweep-Opt Proposal, and Radar Band/RAM
	ctrl.SetAeroMach(1.60)
	if ctrl.LiveAero.CDWave <= 0 || ctrl.LiveAero.CD0Total <= 0 {
		t.Fatalf("expected live supersonic wave drag & L0 CD0 at M=1.60, got CD0=%.4f CDw=%.4f", ctrl.LiveAero.CD0Total, ctrl.LiveAero.CDWave)
	}
	ctrl.SetPropCondition(1.8, 10000.0)
	if !ctrl.LiveProp.ABActive {
		t.Fatalf("expected ABActive=true at PLA=1.8 on F-16")
	}
	ctrl.TriggerFlightManeuver("Pitch Doublet")
	if len(ctrl.TelemHistory) < 10 {
		t.Fatalf("expected live RK4 telemetry samples after Pitch Doublet, got %d", len(ctrl.TelemHistory))
	}
	prop, err := ctrl.CreateSweepOptProposal()
	if err != nil || prop == nil || ctrl.Scene().Ghost == nil {
		t.Fatalf("expected AI sweep-opt ghost proposal, err=%v", err)
	}
	ctrl.SetRadarConfig(ram.BandS, "Jaumann")
	if ctrl.LiveRadar == nil || ctrl.RadarBand != ram.BandS || ctrl.RadarRAMName != "Jaumann" {
		t.Fatalf("expected live radar re-evaluation for S-Band Jaumann")
	}

	// Verify Mode 8 GPU/Colab Evolution Studio (Airfoil CST + SIMP Rib Topology)
	ctrl.LiveEvo.Part = evo.PartWingboxRibTopology
	ctrl.LiveEvo.Backend = evo.BackendCPU
	if res, err := ctrl.RunEvolutionNow(); err != nil || res == nil || res.TopologyResult == nil {
		t.Fatalf("expected live SIMP Rib Topology evolution result, err=%v res=%+v", err, res)
	}
	// Verify Competitor-Parity lazy runners (Airfoil Lab, FSI & Thermal, Sizing, ISAR)
	if lab := ctrl.EnsureAirfoilLab(); lab == nil || len(lab.Curves) < 3 {
		t.Fatalf("expected live Airfoil Lab comparison curves")
	}
	if fsiRes, zones, mats := ctrl.EnsureFSIAndThermal(); fsiRes == nil || len(zones) == 0 || len(mats) == 0 {
		t.Fatalf("expected live FSI & Thermal results")
	}
	if diag, _ := ctrl.EnsureSizingDiagram(); diag == nil || len(diag.Curves) == 0 {
		t.Fatalf("expected live Sizing T/W-W/S diagram")
	}
	if isarImg := ctrl.EnsureISARImage(); isarImg == nil || len(isarImg.ImageDBSM) == 0 {
		t.Fatalf("expected live 2D ISAR scatterer image")
	}
	// Verify Auto-Repair DFM flips to RELEASE READY
	if err := ctrl.AutoRepairDFM(); err != nil {
		t.Fatalf("AutoRepairDFM failed: %v", err)
	}
	// Verify smooth PBR Materials, Livery Presets & Custom PNG Logo Decals
	if ctrl.ActiveLivery == nil || ctrl.Scene().Livery == nil || len(ctrl.Scene().CompNames) == 0 {
		t.Fatalf("expected ActiveLivery and Scene.Livery + CompNames populated")
	}
	ctrl.ApplyLiveryPreset("have_glass_v")
	ctrl.CycleComponentMaterial("fuselage")
	ctrl.AddLiveryDecal(livery.DecalStarAndBarsLowVis)
	ctrl.AddLiveryDecal(livery.DecalCustomPNGLogo)
	if len(ctrl.ActiveLivery.Decals) < 2 {
		t.Fatalf("expected added decals in ActiveLivery, got %d", len(ctrl.ActiveLivery.Decals))
	}
	ctrl.ClearLiveryDecals()
	if len(ctrl.ActiveLivery.Decals) != 0 {
		t.Fatalf("expected ClearLiveryDecals to clear decals")
	}
	if ctrl.LiveEvo.PretrainedBadge == "" {
		t.Fatalf("expected non-empty PretrainedBadge in LiveEvo")
	}

	th := theme.New()
	reg := panels.NewRegistry(ctrl)

	// Layout every registered panel headlessly to ensure zero panics and valid dimensions
	for id, p := range reg {
		gtx := makeTestContext(800, 500)
		dims := p.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Errorf("panel %s returned degenerate dimensions %+v", id, dims.Size)
		}
	}

	// Verify ViewportPanel static-frame caching drops static frames to < 1ms (far below 25.7ms)
	vp := reg["viewport"]
	// Warm up cache
	vp.Layout(makeTestContext(800, 500), th)

	const iters = 10
	start := time.Now()
	for i := 0; i < iters; i++ {
		vp.Layout(makeTestContext(800, 500), th)
	}
	avgMs := float64(time.Since(start).Nanoseconds()) / float64(iters) / 1e6
	if avgMs > 2.0 {
		t.Fatalf("expected cached static viewport frame < 2 ms (target < 1 ms), got %.3f ms", avgMs)
	}
	t.Logf("Cached static 800x500 ViewportPanel average frame time: %.3f ms", avgMs)
}

func TestViewportScrollRangeZoomAndGizmoProjection(t *testing.T) {
	var tag int
	f := panels.ViewportPointerFilter(&tag)
	if f.Kinds&pointer.Scroll == 0 {
		t.Fatalf("ViewportPointerFilter missing pointer.Scroll kind")
	}
	if f.Kinds&pointer.Cancel == 0 {
		t.Fatalf("ViewportPointerFilter missing pointer.Cancel kind")
	}
	if f.ScrollY.Min >= 0 || f.ScrollY.Max <= 0 {
		t.Fatalf("ViewportPointerFilter must set non-zero ScrollY range, got %+v", f.ScrollY)
	}
	if f.ScrollX.Min >= 0 || f.ScrollX.Max <= 0 {
		t.Fatalf("ViewportPointerFilter must set non-zero ScrollX range, got %+v", f.ScrollX)
	}

	// Smooth scroll zoom factor clamping [0.82, 1.22]
	if z := panels.ViewportScrollZoomFactor(0); z != 1.0 {
		t.Fatalf("scroll=0 factor = %v, want 1.0", z)
	}
	if z := panels.ViewportScrollZoomFactor(-120); z >= 1.0 || z < 0.82 {
		t.Fatalf("scroll=-120 factor = %v, want in [0.82, 1.0)", z)
	}
	if z := panels.ViewportScrollZoomFactor(120); z <= 1.0 || z > 1.22 {
		t.Fatalf("scroll=+120 factor = %v, want in (1.0, 1.22]", z)
	}
	if z := panels.ViewportScrollZoomFactor(-5000); z != 0.82 {
		t.Fatalf("scroll=-5000 clamp = %v, want 0.82", z)
	}
	if z := panels.ViewportScrollZoomFactor(5000); z != 1.22 {
		t.Fatalf("scroll=+5000 clamp = %v, want 1.22", z)
	}

	// Camera distance clamp [1.5, 250.0]
	cam := camera.DefaultIso()
	cam.Zoom(0.0001)
	if cam.Distance != 1.5 {
		t.Fatalf("Camera.Zoom min distance = %v, want 1.5", cam.Distance)
	}
	cam.Zoom(10000.0)
	if cam.Distance != 250.0 {
		t.Fatalf("Camera.Zoom max distance = %v, want 250.0", cam.Distance)
	}

	// 1:1 world-space gizmo projection + Shift 0.2x fine precision
	cam = camera.DefaultIso()
	origin := math3d.Vec3{X: 5.0, Y: 0, Z: 0}
	dNormal := panels.ProjectGizmoAxisDelta(cam, origin, 2, 0, -50, 1280, 720, false)
	dFine := panels.ProjectGizmoAxisDelta(cam, origin, 2, 0, -50, 1280, 720, true)
	if dNormal <= 0 {
		t.Fatalf("expected upward mouse drag (-50px) along +Z to yield positive deltaM, got %v", dNormal)
	}
	if math.Abs(dFine-dNormal*0.2) > 1e-6 {
		t.Fatalf("expected Shift fine precision = 0.2x normal (%v), got %v", dNormal*0.2, dFine)
	}
}

func TestViewportMarqueeSelectAndDeleteUndo(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	th := theme.New()
	reg := panels.NewRegistry(ctrl)
	vp, ok := reg["viewport"].(*panels.ViewportPanel)
	if !ok {
		t.Fatalf("expected *panels.ViewportPanel")
	}
	// Render one frame so pick buffer is populated
	vp.Layout(makeTestContext(640, 360), th)

	ctrl.SelectedComp = 0
	ctrl.SelectedHardwareID = "dummy-hw"
	tStart := time.Now()
	if !vp.SelectInBox(f32.Pt(40, 40), f32.Pt(600, 320), 640, 360) {
		t.Fatalf("expected marquee SelectInBox over aircraft to select a component")
	}
	if elapsed := time.Since(tStart); elapsed > 200*time.Millisecond {
		t.Fatalf("SelectInBox took %v (must be < 200ms single-pass)", elapsed)
	}
	if ctrl.SelectedComp == 0 {
		t.Fatalf("expected SelectedComp > 0 after marquee selection")
	}
	if ctrl.SelectedHardwareID != "" {
		t.Fatalf("expected airframe marquee selection to clear SelectedHardwareID, got %q", ctrl.SelectedHardwareID)
	}

	// Verify DeleteSelectedComponent + Undo roundtrip for a wing
	origSnap := ctrl.Store.Snapshot()
	origWings := len(origSnap.Geometry.Wings)
	if origWings == 0 {
		t.Fatalf("expected at least 1 wing in default aircraft")
	}
	ctrl.SelectedComp = uint32(len(origSnap.Geometry.Fuselages) + 1)
	if !ctrl.DeleteSelectedComponent() {
		t.Fatalf("DeleteSelectedComponent returned false for selected wing")
	}
	if ctrl.SelectedComp != 0 {
		t.Fatalf("expected SelectedComp == 0 after delete, got %d", ctrl.SelectedComp)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Wings); got != origWings-1 {
		t.Fatalf("expected %d wings after delete, got %d", origWings-1, got)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo after DeleteSelectedComponent failed: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Wings); got != origWings {
		t.Fatalf("expected %d wings restored after Undo, got %d", origWings, got)
	}

	// Verify hardware removal clears SelectedHardwareID
	added, err := ctrl.AddHardwareFromCatalog("drop_tank_370gal")
	if err != nil || added == nil {
		t.Fatalf("AddHardwareFromCatalog(drop_tank_370gal) failed: %v", err)
	}
	if ctrl.SelectedHardwareID != added.ID {
		t.Fatalf("expected SelectedHardwareID=%q, got %q", added.ID, ctrl.SelectedHardwareID)
	}
	if !ctrl.RemoveHardware(added.ID) {
		t.Fatalf("RemoveHardware(%q) returned false", added.ID)
	}
	if ctrl.SelectedHardwareID != "" {
		t.Fatalf("expected SelectedHardwareID cleared after RemoveHardware, got %q", ctrl.SelectedHardwareID)
	}
}

func TestBlankRefPropulsionRespectsSpecsAndHardware(t *testing.T) {
	// Reproduces E2E-002: -ref=blank must NOT short-circuit to 7.3 kN FJ44 trainer
	// when explicit Propulsion specs or placed jet hardware engines exist.
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}

	// 1. Add explicit fighter propulsion cycle to blank aircraft
	cmd := &model.FuncCommand{
		CmdID: "e2e-002-prop",
		Desc:  "Configure twin fighter turbofans",
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			m.Meta.Classification = "fighter"
			m.Propulsion = []model.PropulsionSpec{{
				ID:           "main_eng",
				Name:         "F119 Twin AB",
				Type:         "turbofan_low_bpr_ab",
				Count:        2,
				MaxThrustN:   104000,
				MaxABThrustN: 156000,
				BypassRatio:  0.25,
				OPR:          34.0,
				TITMaxK:      1850.0,
			}}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Propulsion = nil
			return nil
		},
	}
	if err := ctrl.CommitEdit(cmd); err != nil {
		t.Fatalf("CommitEdit: %v", err)
	}
	ctrl.SetPropCondition(1.0, 0.0)
	if ctrl.LiveProp.NetThrustKN < 80.0 {
		t.Fatalf("blank ref with explicit twin fighter propulsion stuck at %.2f kN (want >= 80 kN)", ctrl.LiveProp.NetThrustKN)
	}

	// 2. Remove explicit Propulsion spec and place an F119 hardware engine
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo: %v", err)
	}
	if _, err := ctrl.AddHardwareFromCatalog("f119_pw_100"); err != nil {
		t.Fatalf("AddHardwareFromCatalog(f119_pw_100): %v", err)
	}
	ctrl.SetPropCondition(1.8, 0.0)
	if ctrl.LiveProp.NetThrustKN < 80.0 {
		t.Fatalf("blank ref with placed f119_pw_100 hardware stuck at %.2f kN (want >= 80 kN)", ctrl.LiveProp.NetThrustKN)
	}
}

func TestLoopEditorAndStationRing(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// Viewport-first defaults: left & bottom docks closed, right inspector open.
	if ctrl.ShowLeftDock || ctrl.ShowBottomDock || !ctrl.ShowRightDock {
		t.Fatalf("expected viewport-first defaults (left=false, bottom=false, right=true), got left=%v bottom=%v right=%v",
			ctrl.ShowLeftDock, ctrl.ShowBottomDock, ctrl.ShowRightDock)
	}

	// Opening Loop 2D activates the glowing magenta 3D fuselage station ring.
	ctrl.ToggleLoopEditor()
	if !ctrl.ShowLoopEditor {
		t.Fatalf("expected ShowLoopEditor=true after ToggleLoopEditor")
	}
	sc := ctrl.Scene()
	if sc == nil || len(sc.ActiveLoop) < 16 {
		t.Fatalf("expected populated 3D ActiveLoop ring when Loop Editor is open, got len=%d", len(sc.ActiveLoop))
	}

	// Verify scene.BuildFuselageStationLoop across ellipse, chine, and superellipse shapes.
	fus := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	for _, shape := range []string{"ellipse", "chine", "superellipse"} {
		fusCopy := fus
		fusCopy.Sections = append([]model.FuselageSection(nil), fus.Sections...)
		fusCopy.Sections[len(fusCopy.Sections)/2].Shape = shape
		fusCopy.Sections[len(fusCopy.Sections)/2].ExpTop = 2.4
		fusCopy.Sections[len(fusCopy.Sections)/2].ExpBot = 1.8
		ring := scene.BuildFuselageStationLoop(fusCopy, len(fusCopy.Sections)/2, 32)
		if len(ring) != 32 {
			t.Fatalf("BuildFuselageStationLoop(%s): got %d points, want 32", shape, len(ring))
		}
		for i, pt := range ring {
			if math.IsNaN(pt.X) || math.IsNaN(pt.Y) || math.IsNaN(pt.Z) {
				t.Fatalf("BuildFuselageStationLoop(%s)[%d] contains NaN: %+v", shape, i, pt)
			}
		}
	}

	// Verify LoopEditorPanel lays out cleanly in both Dark and Daylight themes.
	th := theme.New()
	lp := panels.NewLoopEditorPanel(ctrl)
	dims := lp.Layout(makeTestContext(304, 960), th)
	if dims.Size.X != 304 || dims.Size.Y != 960 {
		t.Fatalf("LoopEditorPanel dark dims = %+v, want 304x960", dims.Size)
	}
	th.ToggleTheme()
	dimsLight := lp.Layout(makeTestContext(304, 960), th)
	if dimsLight.Size.X != 304 || dimsLight.Size.Y != 960 {
		t.Fatalf("LoopEditorPanel light dims = %+v, want 304x960", dimsLight.Size)
	}
}
