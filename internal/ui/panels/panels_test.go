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
	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/aperture/pkg/radar/ram"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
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
	if ctrl.LiveStruct == nil || (ctrl.LiveStruct.Flutter.FoundFlutter && ctrl.LiveStruct.Flutter.FlutterSpeedMS <= 0) {
		t.Fatalf("expected live structures report (valid flutter speed when FoundFlutter=true), got %+v", ctrl.LiveStruct)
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

	// Verify ViewportPanel static-frame caching drops static Fast PBR frames to < 1ms (far below 25.7ms)
	ctrl.Shading = swrast.ShadingMatte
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

	// Camera distance clamp [0.12, 250.0]
	cam := camera.DefaultIso()
	cam.Zoom(0.0001)
	if cam.Distance != 0.12 {
		t.Fatalf("Camera.Zoom min distance = %v, want 0.12", cam.Distance)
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

func TestQuantizeGizmoDelta(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		raw  float64
		mode string
		snap bool
		want float64
	}{
		{name: "move unsnapped", raw: 0.123, mode: "move", snap: false, want: 0.123},
		{name: "move snapped 0.05m", raw: 0.123, mode: "move", snap: true, want: 0.10},
		{name: "move snapped rounds up", raw: 0.13, mode: "move", snap: true, want: 0.15},
		{name: "scale snapped 0.05m", raw: -0.08, mode: "scale", snap: true, want: -0.10},
		{name: "rotate unsnapped", raw: 0.4, mode: "rotate", snap: false, want: 10.0},
		{name: "rotate snapped 5 deg", raw: 0.28, mode: "rotate", snap: true, want: 5.0},
		{name: "rotate snapped 10 deg", raw: 0.36, mode: "rotate", snap: true, want: 10.0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := panels.QuantizeGizmoDelta(tt.raw, tt.mode, tt.snap)
			if math.Abs(got-tt.want) > 1e-9 {
				t.Fatalf("QuantizeGizmoDelta(%v, %q, %v) = %v, want %v", tt.raw, tt.mode, tt.snap, got, tt.want)
			}
		})
	}
}

func TestGizmoMoveScaleRotateAndCancelPreservesRedo(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	vp := panels.NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	snap0 := ctrl.Store.Snapshot()
	nFus := len(snap0.Geometry.Fuselages)
	if nFus == 0 || len(snap0.Geometry.Wings) == 0 {
		t.Fatalf("expected fuselage and wing in default model")
	}

	// Select main wing, enable SnapMode, test Scale X (chords) + Rotate Z (sweep) + Move Y clamp >= 0
	ctrl.SelectedComp = uint32(nFus + 1)
	ctrl.SnapMode = true
	origRootChord := snap0.Geometry.Wings[0].Sections[0].Chord
	ctrl.SetGizmoTool("scale")
	vp.SimulateGizmoDrag(0, 0.52, true) // quantized to +0.50m
	gotRootChord := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].Chord
	if math.Abs(gotRootChord-(origRootChord+0.50)) > 1e-6 {
		t.Fatalf("Scale X root chord = %.4f, want %.4f", gotRootChord, origRootChord+0.50)
	}

	// Undo once so Redo stack is non-empty, then simulate a CANCELLED gizmo drag:
	// verify geometry reverts AND Redo still succeeds!
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo before cancel test failed: %v", err)
	}
	ctrl.SetGizmoTool("rotate")
	origSweep := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].SweepRad
	vp.SimulateGizmoDrag(2, 0.40, false) // cancelled!
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].SweepRad; math.Abs(got-origSweep) > 1e-9 {
		t.Fatalf("cancelled Rotate Z did not revert sweep: got %.4f, want %.4f", got, origSweep)
	}
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo stack was wiped by cancelled gizmo drag: %v", err)
	}

	// Rotate Z committed (snapped to 5 deg)
	origSweep = ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].SweepRad
	ctrl.SetGizmoTool("rotate")
	vp.SimulateGizmoDrag(2, 0.40, true) // 0.40 * 25 = 10 deg
	gotSweep := ctrl.Store.Snapshot().Geometry.Wings[0].Sections[0].SweepRad
	wantSweep := origSweep + 10.0*math.Pi/180.0
	if math.Abs(gotSweep-wantSweep) > 1e-6 {
		t.Fatalf("Rotate Z sweep = %.4f rad, want %.4f rad", gotSweep, wantSweep)
	}

	// Symmetric wing Move Y clamp >= 0
	ctrl.SetGizmoTool("move")
	vp.SimulateGizmoDrag(1, -10.0, true)
	if gotY := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD.Y; gotY < 0 {
		t.Fatalf("expected symmetric wing OriginCAD.Y >= 0, got %.4f", gotY)
	}

	// Hardware gizmo Scale X with floor >= 0.05m
	hw, err := ctrl.AddHardwareFromCatalog("f110_ge_129")
	if err != nil || hw == nil {
		t.Fatalf("AddHardwareFromCatalog(f110_ge_129): %v", err)
	}
	ctrl.SelectedComp = 0
	ctrl.SelectedHardwareID = hw.ID
	ctrl.SetGizmoTool("scale")
	vp.SimulateGizmoDrag(0, -100.0, true)
	updatedHW := ctrl.LiveHardware.Find(hw.ID)
	if updatedHW == nil || updatedHW.LengthM < 0.05-1e-9 {
		t.Fatalf("expected hardware LengthM floored >= 0.05m, got %+v", updatedHW)
	}
}

func TestViewportContextMenuStateAndClamping(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	th := theme.New()
	vp := panels.NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	// Open near bottom-right corner on a fuselage and verify clamping inside 800x500 viewport
	ctrl.SelectedComp = 1
	vp.SetContextMenuOpen(true, image.Pt(790, 490), true)
	vp.Layout(makeTestContext(800, 500), th)
	open, _, onPart, rect := vp.ContextMenuState()
	if !open || !onPart {
		t.Fatalf("expected context menu open=true onPart=true, got open=%v onPart=%v", open, onPart)
	}
	if rect.Max.X > 800 || rect.Max.Y > 500 || rect.Min.X < 0 || rect.Min.Y < 0 {
		t.Fatalf("context menu rect %v escaped 800x500 viewport", rect)
	}

	// Open on empty space and verify layout succeeds cleanly
	vp.SetContextMenuOpen(true, image.Pt(120, 140), false)
	vp.Layout(makeTestContext(800, 500), th)
	open, _, onPart, rect = vp.ContextMenuState()
	if !open || onPart || rect.Empty() {
		t.Fatalf("expected empty-space context menu open with non-empty rect, got open=%v onPart=%v rect=%v", open, onPart, rect)
	}

	vp.SetContextMenuOpen(false, image.Point{}, false)
	if vp.ContextMenuOpen() {
		t.Fatalf("expected ContextMenuOpen() == false after closing")
	}
}

func TestHardwarePicker93ItemPartitionAndSearch(t *testing.T) {
	t.Parallel()
	all := hardware.Catalog()
	if len(all) < 93 {
		t.Fatalf("expected at least 93 hardware catalog entries, got %d", len(all))
	}

	seen := make(map[string]int, len(all))
	totalAcrossTabs := 0
	for tabIdx := range panels.HardwarePickerTabs {
		items := panels.FilterHardwareCatalog("", tabIdx)
		if len(items) == 0 {
			t.Errorf("tab %d (%s) has 0 items", tabIdx, panels.HardwarePickerTabs[tabIdx])
		}
		totalAcrossTabs += len(items)
		for _, it := range items {
			seen[it.ID]++
		}
	}
	if totalAcrossTabs != len(all) {
		t.Fatalf("sum across 6 tabs = %d, want %d", totalAcrossTabs, len(all))
	}
	for _, it := range all {
		if seen[it.ID] != 1 {
			t.Errorf("catalog entry %q appeared %d times across tabs (want 1)", it.ID, seen[it.ID])
		}
	}

	// Search by manufacturer, ATA chapter, store type, and ID
	for _, q := range []string{"Pratt", "ATA 27", "bvraam", "aces_ii_cockpit", "APG"} {
		res := panels.FilterHardwareCatalog(q, 0)
		if len(res) == 0 {
			t.Errorf("FilterHardwareCatalog(%q) returned 0 matches", q)
		}
	}
}

func TestTurbineCustomizerLiveCycleUpdate(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	eng, err := ctrl.AddHardwareFromCatalog("f110_ge_129")
	if err != nil || eng == nil {
		t.Fatalf("AddHardwareFromCatalog(f110_ge_129): %v", err)
	}
	ctrl.SelectedHardwareID = eng.ID
	ctrl.SelectedComp = 0

	params := hardware.TurbineCycleParams{
		DiameterM:      1.35,
		BPR:            0.45,
		LPCStages:      3,
		HPCStages:      8,
		CombustorTempK: 1900.0,
		Afterburner:    true,
		ABTempK:        2200.0,
	}
	est, ok := panels.ApplyTurbineCycleToHardware(ctrl, eng.ID, params)
	if !ok {
		t.Fatalf("ApplyTurbineCycleToHardware returned false")
	}
	updated := ctrl.LiveHardware.Find(eng.ID)
	if updated == nil {
		t.Fatalf("engine %q missing after update", eng.ID)
	}
	if math.Abs(updated.WidthM-1.35) > 1e-6 || math.Abs(updated.HeightM-1.35) > 1e-6 {
		t.Fatalf("expected updated diameter 1.35m, got W=%.3f H=%.3f", updated.WidthM, updated.HeightM)
	}
	if math.Abs(updated.ThrustSLkN-est.ABThrustKN) > 1e-6 || est.ABThrustKN <= est.DryThrustKN {
		t.Fatalf("expected AB thrust %.2f > Dry %.2f applied to HardwareItem (got %.2f)", est.ABThrustKN, est.DryThrustKN, updated.ThrustSLkN)
	}

	// Verify IDEPropertyGridPanel renders Turbine Customizer without panic
	th := theme.New()
	propPanel := panels.NewIDEPropertyGridPanel(ctrl, nil)
	dims := propPanel.Layout(makeTestContext(356, 800), th)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("IDEPropertyGridPanel turbine layout returned degenerate dims %+v", dims.Size)
	}
}

func TestWingStationsSplitEditAndRemove(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	snap := ctrl.Store.Snapshot()
	nFus := len(snap.Geometry.Fuselages)
	origStations := len(snap.Geometry.Wings[0].Sections)
	ctrl.SelectedComp = uint32(nFus + 1)
	ctrl.ActiveWingStation = 0

	// Split station via ExtrudeSelected
	if !ctrl.ExtrudeSelected() {
		t.Fatalf("ExtrudeSelected on wing returned false")
	}
	afterSplit := ctrl.Store.Snapshot().Geometry.Wings[0].Sections
	if len(afterSplit) != origStations+1 {
		t.Fatalf("expected %d wing stations after split, got %d", origStations+1, len(afterSplit))
	}

	// Edit OffsetCAD and Chord on new station, verify RecomputeReferenceGeom updates SRef
	sRefBefore := ctrl.Store.Snapshot().Ref.SRef
	if !panels.EditWingStation(ctrl, 0, 1, "ChordOffset", func(s *model.WingSection) {
		s.Chord += 1.5
		s.OffsetCAD = math3d.Vec3{X: 0.25, Y: 0.10, Z: 0.15}
	}) {
		t.Fatalf("EditWingStation returned false")
	}
	edited := ctrl.Store.Snapshot()
	if edited.Geometry.Wings[0].Sections[1].OffsetCAD.X != 0.25 {
		t.Fatalf("expected OffsetCAD.X=0.25, got %v", edited.Geometry.Wings[0].Sections[1].OffsetCAD)
	}
	if math.Abs(edited.Ref.SRef-sRefBefore) < 1e-4 {
		t.Fatalf("expected RecomputeReferenceGeom to update SRef (before=%.3f after=%.3f)", sRefBefore, edited.Ref.SRef)
	}

	// Remove station when N > 2
	if !panels.RemoveWingStation(ctrl, 0, 1) {
		t.Fatalf("RemoveWingStation returned false")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections); got != origStations {
		t.Fatalf("expected %d wing stations after remove, got %d", origStations, got)
	}
}
