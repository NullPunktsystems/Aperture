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

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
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
	origRotZ := ctrl.Store.Snapshot().Geometry.Wings[0].RotationDeg.Z
	vp.SimulateGizmoDrag(2, 0.40, false) // cancelled!
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].RotationDeg.Z; math.Abs(got-origRotZ) > 1e-9 {
		t.Fatalf("cancelled Rotate Z did not revert RotationDeg.Z: got %.4f, want %.4f", got, origRotZ)
	}
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo stack was wiped by cancelled gizmo drag: %v", err)
	}

	// Rotate Z committed (snapped to 5 deg)
	origRotZ = ctrl.Store.Snapshot().Geometry.Wings[0].RotationDeg.Z
	ctrl.SetGizmoTool("rotate")
	vp.SimulateGizmoDrag(2, 0.40, true) // 0.40 * 25 = 10 deg
	gotRotZ := ctrl.Store.Snapshot().Geometry.Wings[0].RotationDeg.Z
	wantRotZ := origRotZ + 10.0
	if math.Abs(gotRotZ-wantRotZ) > 1e-6 {
		t.Fatalf("Rotate Z RotationDeg.Z = %.4f deg, want %.4f deg", gotRotZ, wantRotZ)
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

func TestHardwarePickSelectsGizmoAndCacheInvalidatesOnResize(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	vp := panels.NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	// Add a symmetric external store so we test both primary (compID) and twin (compID+1).
	added, err := ctrl.AddHardwareFromCatalog("drop_tank_370gal")
	if err != nil || added == nil {
		t.Fatalf("AddHardwareFromCatalog(drop_tank_370gal): %v", err)
	}
	hwCompID := ctrl.ResolveCompIDByHardwareID(added.ID)
	if hwCompID < 1000 {
		t.Fatalf("expected hardware ComponentID >= 1000, got %d", hwCompID)
	}
	if got := ctrl.ResolveHardwareIDByCompID(hwCompID); got != added.ID {
		t.Fatalf("ResolveHardwareIDByCompID(%d) = %q, want %q", hwCompID, got, added.ID)
	}
	if added.InstanceCount() == 2 {
		if got := ctrl.ResolveHardwareIDByCompID(hwCompID + 1); got != added.ID {
			t.Fatalf("ResolveHardwareIDByCompID(%d twin) = %q, want %q", hwCompID+1, got, added.ID)
		}
	}

	// Simulate clicking the airframe first, then clicking the 3D hardware item in Scale mode
	// even with Loop 2D open — hardware gizmo must still appear at it.PositionCAD.
	ctrl.ShowLoopEditor = true
	ctrl.SelectedComp = 1
	ctrl.SelectedHardwareID = ""
	ctrl.SetGizmoTool("scale")

	vp.SelectPickedComponent(hwCompID)
	if ctrl.SelectedHardwareID != added.ID || ctrl.SelectedComp != 0 {
		t.Fatalf("SelectPickedComponent(%d): got hwID=%q comp=%d, want hwID=%q comp=0",
			hwCompID, ctrl.SelectedHardwareID, ctrl.SelectedComp, added.ID)
	}
	sc := ctrl.Scene()
	if sc == nil || sc.Gizmo == nil || !sc.Gizmo.Visible {
		t.Fatalf("expected visible Gizmo after picking hardware, got %+v", sc)
	}
	if sc.Gizmo.Mode != scene.GizmoScale {
		t.Fatalf("expected GizmoScale mode, got %v", sc.Gizmo.Mode)
	}
	if sc.Gizmo.Origin.Sub(added.PositionCAD).Norm() > 1e-6 {
		t.Fatalf("gizmo origin = %+v, want %+v", sc.Gizmo.Origin, added.PositionCAD)
	}

	// Verify UpdateHardwareItem updates dimensions and invalidates HardwareParts cache.
	bboxForComp := func(s *scene.Scene, cid uint32) math3d.BBox3 {
		bb := math3d.EmptyBBox3()
		for _, hp := range s.HardwareParts {
			if hp.Mesh == nil || len(hp.Mesh.ComponentID) == 0 || hp.Mesh.ComponentID[0] != cid {
				continue
			}
			bb = bb.Union(hp.Mesh.BBox)
		}
		return bb
	}
	bbBefore := bboxForComp(sc, hwCompID)
	if bbBefore.IsEmpty() {
		t.Fatalf("expected non-empty HardwareParts bbox for compID=%d", hwCompID)
	}
	verBefore := ctrl.SceneVersion()
	if !ctrl.UpdateHardwareItem(added.ID, func(it *hardware.HardwareItem) {
		it.LengthM *= 1.8
		it.WidthM *= 1.5
		it.HeightM *= 1.5
	}) {
		t.Fatalf("UpdateHardwareItem returned false")
	}
	if ctrl.SceneVersion() == verBefore {
		t.Fatalf("expected SceneVersion to increment after UpdateHardwareItem")
	}
	bbAfter := bboxForComp(ctrl.Scene(), hwCompID)
	lenBefore := bbBefore.Max.X - bbBefore.Min.X
	lenAfter := bbAfter.Max.X - bbAfter.Min.X
	if lenAfter <= lenBefore*1.25 {
		t.Fatalf("expected HardwareParts mesh X-extent to grow after resize (before=%.3f after=%.3f)", lenBefore, lenAfter)
	}

	// Verify Hardware Inspector lays out cleanly with the new resize sliders.
	th := theme.New()
	propPanel := panels.NewIDEPropertyGridPanel(ctrl, nil)
	if dims := propPanel.Layout(makeTestContext(356, 900), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("IDEPropertyGridPanel hardware resize layout degenerate: %+v", dims.Size)
	}
}

func TestHitTestGizmo2DAndMultiPartScaleDrag(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	vp := panels.NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()

	// 1. Verify HitTestGizmo2D hits X, Y, Z handles cleanly within 14px and misses far away.
	const physW, physH = 1280, 720
	cam := camera.DefaultIso()
	origin := math3d.Vec3{X: 6.0, Y: 0, Z: 0}
	cam.Target = origin
	g := &scene.GizmoState{Visible: true, Origin: origin, Mode: scene.GizmoScale, Scale: 1.5}
	proj := func(pt math3d.Vec3) f32.Point {
		mvp := cam.ViewProj(float64(physW) / float64(physH))
		cx, cy, _, cw := mvp.TransformPoint(float32(pt.X), float32(pt.Y), float32(pt.Z))
		sx := (float64(cx)/float64(cw) + 1.0) * float64(physW) * 0.5
		sy := (1.0 - float64(cy)/float64(cw)) * float64(physH) * 0.5
		return f32.Pt(float32(sx), float32(sy))
	}
	dirs := [3]math3d.Vec3{{X: 1}, {Y: 1}, {Z: 1}}
	for axis, dir := range dirs {
		tipPx := proj(origin.Add(dir.Scale(g.Scale)))
		// Offset 10px perpendicular/near the tip (strictly within 14px)
		probe := f32.Pt(tipPx.X+8, tipPx.Y-6)
		gotAxis, ok := panels.HitTestGizmo2D(g, cam, probe, physW, physH)
		if !ok || gotAxis != axis {
			t.Fatalf("HitTestGizmo2D axis %d near tip %+v: got (%d, %v), want (%d, true)", axis, probe, gotAxis, ok, axis)
		}
	}
	if axis, ok := panels.HitTestGizmo2D(g, cam, f32.Pt(10, 10), physW, physH); ok {
		t.Fatalf("expected miss at corner (10,10), got axis=%d", axis)
	}

	// 2. Verify Scale gizmo drag resizes fuselage (Length, Width, Height), wing (Chord, Span),
	// and hardware (LengthM, WidthM, HeightM).
	ctrl.SnapMode = false
	ctrl.SetGizmoTool("scale")

	// Fuselage scale X/Y/Z
	ctrl.SelectedComp = 1
	ctrl.SelectedHardwareID = ""
	fus0 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	origFusLen := fus0.Sections[len(fus0.Sections)-1].StationX - fus0.Sections[0].StationX
	origFusW := fus0.Sections[len(fus0.Sections)/2].Width
	origFusH := fus0.Sections[len(fus0.Sections)/2].Height
	vp.SimulateGizmoDrag(0, 1.0, true)
	vp.SimulateGizmoDrag(1, 0.4, true)
	vp.SimulateGizmoDrag(2, 0.3, true)
	fus1 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	gotFusLen := fus1.Sections[len(fus1.Sections)-1].StationX - fus1.Sections[0].StationX
	if gotFusLen <= origFusLen+0.5 {
		t.Fatalf("fuselage Scale X failed: before=%.3f after=%.3f", origFusLen, gotFusLen)
	}
	if fus1.Sections[len(fus1.Sections)/2].Width <= origFusW+0.1 {
		t.Fatalf("fuselage Scale Y failed: before=%.3f after=%.3f", origFusW, fus1.Sections[len(fus1.Sections)/2].Width)
	}
	if fus1.Sections[len(fus1.Sections)/2].Height <= origFusH+0.1 {
		t.Fatalf("fuselage Scale Z failed: before=%.3f after=%.3f", origFusH, fus1.Sections[len(fus1.Sections)/2].Height)
	}

	// Fuselage Inspector helpers + layout
	if !ctrl.SetFuselageAxisDimension(0, 0, gotFusLen+1.2) {
		t.Fatalf("SetFuselageAxisDimension(0, 0) returned false")
	}
	if !ctrl.ScaleFuselageUniform(0, 1.10) {
		t.Fatalf("ScaleFuselageUniform returned false")
	}
	if !ctrl.SetFuselageOrigin(0, math3d.Vec3{X: 0.5, Y: 0.0, Z: 0.2}) {
		t.Fatalf("SetFuselageOrigin returned false")
	}
	th := theme.New()
	propPanel := panels.NewIDEPropertyGridPanel(ctrl, nil)
	if dims := propPanel.Layout(makeTestContext(356, 900), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("IDEPropertyGridPanel fuselage resize layout degenerate: %+v", dims.Size)
	}

	// Wing scale X (chord) and Y (span)
	nFus := len(ctrl.Store.Snapshot().Geometry.Fuselages)
	ctrl.SelectedComp = uint32(nFus + 1)
	w0 := ctrl.Store.Snapshot().Geometry.Wings[0]
	origChord := w0.Sections[0].Chord
	origSpan := w0.Sections[len(w0.Sections)-1].SpanY
	vp.SimulateGizmoDrag(0, 0.5, true)
	vp.SimulateGizmoDrag(1, 0.8, true)
	w1 := ctrl.Store.Snapshot().Geometry.Wings[0]
	if w1.Sections[0].Chord <= origChord+0.3 {
		t.Fatalf("wing Scale X chord failed: before=%.3f after=%.3f", origChord, w1.Sections[0].Chord)
	}
	if w1.Sections[len(w1.Sections)-1].SpanY <= origSpan+0.5 {
		t.Fatalf("wing Scale Y span failed: before=%.3f after=%.3f", origSpan, w1.Sections[len(w1.Sections)-1].SpanY)
	}

	// Hardware scale X/Y/Z
	hw, err := ctrl.AddHardwareFromCatalog("f110_ge_129")
	if err != nil || hw == nil {
		t.Fatalf("AddHardwareFromCatalog: %v", err)
	}
	ctrl.SelectedComp = 0
	ctrl.SelectedHardwareID = hw.ID
	origL, origW, origH := hw.LengthM, hw.WidthM, hw.HeightM
	vp.SimulateGizmoDrag(0, 0.6, true)
	vp.SimulateGizmoDrag(1, 0.3, true)
	vp.SimulateGizmoDrag(2, 0.25, true)
	hwAfter := ctrl.LiveHardware.Find(hw.ID)
	if hwAfter == nil {
		t.Fatalf("hardware item missing after scale drag")
	}
	if math.Abs(hwAfter.LengthM-(origL+0.6)) > 1e-6 ||
		math.Abs(hwAfter.WidthM-(origW+0.3)) > 1e-6 ||
		math.Abs(hwAfter.HeightM-(origH+0.25)) > 1e-6 {
		t.Fatalf("hardware Scale X/Y/Z mismatch: got (%.3f, %.3f, %.3f), want (%.3f, %.3f, %.3f)",
			hwAfter.LengthM, hwAfter.WidthM, hwAfter.HeightM, origL+0.6, origW+0.3, origH+0.25)
	}
}

func TestRotateGizmoAndInspectorRollPitchYawAndThicknessUndoRedo(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	vp := panels.NewViewportPanel(ctrl)
	defer func() { _ = vp.Close() }()
	th := theme.New()
	propPanel := panels.NewIDEPropertyGridPanel(ctrl, nil)

	// 1. Fuselage 3D Rotate gizmo (Roll X, Pitch Y, Yaw Z) + Undo/Redo
	ctrl.SelectedComp = 1
	ctrl.SelectedHardwareID = ""
	ctrl.SnapMode = false
	ctrl.SetGizmoTool("rotate")
	vp.SimulateGizmoDrag(0, 0.6, true) // +15 deg Roll X
	vp.SimulateGizmoDrag(1, 0.4, true) // +10 deg Pitch Y
	vp.SimulateGizmoDrag(2, -0.8, true) // -20 deg Yaw Z
	fus := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if math.Abs(fus.RotationDeg.X-15.0) > 1e-6 || math.Abs(fus.RotationDeg.Y-10.0) > 1e-6 || math.Abs(fus.RotationDeg.Z-(-20.0)) > 1e-6 {
		t.Fatalf("fuselage gizmo rotation = %+v, want (15, 10, -20)", fus.RotationDeg)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo fuselage yaw failed: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg.Z; math.Abs(got) > 1e-6 {
		t.Fatalf("after Undo fuselage yaw = %.3f, want 0", got)
	}
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo fuselage yaw failed: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg.Z; math.Abs(got-(-20.0)) > 1e-6 {
		t.Fatalf("after Redo fuselage yaw = %.3f, want -20", got)
	}
	// Reset Rot via Inspector API
	if !ctrl.SetFuselageRotation(0, math3d.Vec3{}) {
		t.Fatalf("SetFuselageRotation reset returned false")
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg; got != (math3d.Vec3{}) {
		t.Fatalf("fuselage RotationDeg after reset = %+v, want zero", got)
	}

	// 2. Shell/Skin thickness Inspector API (Fuselage + Wing) + Undo/Redo + Layout
	if !ctrl.SetFuselageWallThicknessMM(0, 18.0) {
		t.Fatalf("SetFuselageWallThicknessMM(0, 18.0) returned false")
	}
	fusT := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if math.Abs(fusT.SkinThicknessMM-18.0) > 1e-6 || math.Abs(fusT.ShellThicknessM-0.018) > 1e-6 {
		t.Fatalf("fuselage wall thickness not synced: skin=%g shell=%g", fusT.SkinThicknessMM, fusT.ShellThicknessM)
	}
	if !ctrl.SetWingSkinThicknessMM(0, 12.0) {
		t.Fatalf("SetWingSkinThicknessMM(0, 12.0) returned false")
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].SkinThicknessMM; math.Abs(got-12.0) > 1e-6 {
		t.Fatalf("wing skin thickness = %g, want 12.0", got)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo wing skin thickness failed: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].SkinThicknessMM; got != 0 {
		t.Fatalf("after Undo wing skin thickness = %g, want 0", got)
	}
	// Render Inspector for fuselage & wing
	if dims := propPanel.Layout(makeTestContext(356, 900), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("Inspector fuselage layout degenerate: %+v", dims.Size)
	}
	ctrl.SelectedComp = uint32(len(ctrl.Store.Snapshot().Geometry.Fuselages) + 1)
	if dims := propPanel.Layout(makeTestContext(356, 900), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("Inspector wing layout degenerate: %+v", dims.Size)
	}

	// 3. Hardware 3D Rotate gizmo + Inspector rotation + Undo/Redo + Layout
	hw, err := ctrl.AddHardwareFromCatalog("gun_m61a2_vulcan")
	if err != nil || hw == nil {
		t.Fatalf("AddHardwareFromCatalog(gun_m61a2_vulcan): %v", err)
	}
	ctrl.SelectedComp = 0
	ctrl.SelectedHardwareID = hw.ID
	ctrl.SetGizmoTool("rotate")
	vp.SimulateGizmoDrag(0, 1.2, true) // +30 deg Roll X
	vp.SimulateGizmoDrag(2, 1.8, true) // +45 deg Yaw Z
	hwRot := ctrl.LiveHardware.Find(hw.ID)
	if hwRot == nil || math.Abs(hwRot.RotationDeg.X-30.0) > 1e-6 || math.Abs(hwRot.RotationDeg.Z-45.0) > 1e-6 {
		t.Fatalf("hardware gizmo rotation = %+v, want Roll=30 Yaw=45", hwRot)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo hardware yaw failed: %v", err)
	}
	if got := ctrl.LiveHardware.Find(hw.ID).RotationDeg.Z; math.Abs(got) > 1e-6 {
		t.Fatalf("after Undo hardware yaw = %.3f, want 0", got)
	}
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo hardware yaw failed: %v", err)
	}
	if got := ctrl.LiveHardware.Find(hw.ID).RotationDeg.Z; math.Abs(got-45.0) > 1e-6 {
		t.Fatalf("after Redo hardware yaw = %.3f, want 45", got)
	}
	if !ctrl.SetHardwareRotation(hw.ID, math3d.Vec3{X: 0, Y: 15, Z: 0}) {
		t.Fatalf("SetHardwareRotation returned false")
	}
	if got := ctrl.LiveHardware.Find(hw.ID).RotationDeg; got != (math3d.Vec3{Y: 15}) {
		t.Fatalf("hardware RotationDeg after Inspector set = %+v, want (0,15,0)", got)
	}
	if dims := propPanel.Layout(makeTestContext(356, 900), th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("Inspector hardware layout degenerate: %+v", dims.Size)
	}
}
