package app_test

import (
	"math"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

func TestTelemetryRingSPSCConcurrent(t *testing.T) {
	ring := app.NewTelemetryRing(1024)
	const total = 5000
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < total; i++ {
			f := app.TelemetryFrame{TimeSec: float64(i) * 0.0025, Nz: 1.0 + float64(i%5)}
			for !ring.Push(f) {
				// spin until consumer drains
			}
		}
	}()

	got := 0
	for got < total {
		if f, ok := ring.Pop(); ok {
			if f.TimeSec != float64(got)*0.0025 {
				t.Fatalf("out of order frame %d: got t=%v", got, f.TimeSec)
			}
			got++
		}
	}
	wg.Wait()
}

func TestControllerProposalUndoAndDirtyZeroIdle(t *testing.T) {
	invalidations := 0
	ctrl, err := app.NewController(func() { invalidations++ })
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	_ = ctrl.ConsumeDirty()
	if ctrl.ConsumeDirty() != app.DirtyNone {
		t.Fatalf("expected DirtyNone when idle")
	}

	baseRev := ctrl.Store.Snapshot().Revision
	oldSpan := ctrl.Store.Snapshot().Ref.BRef
	cmd := &model.FuncCommand{
		CmdID:  "ai-wing-span",
		Desc:   "Increase wingspan by 0.8m",
		Paths:  []string{"ref.b_ref"},
		DoFn:   func(m *model.AircraftModel) error { m.Ref.BRef = oldSpan + 0.8; return nil },
		UndoFn: func(m *model.AircraftModel) error { m.Ref.BRef = oldSpan; return nil },
	}
	prop, err := ctrl.ProposeDiff("p1", "Improve L/D", "+4% L/D", cmd)
	if err != nil || prop.Status != app.ProposalPending {
		t.Fatalf("expected pending proposal, got %+v err=%v", prop, err)
	}
	if ctrl.Scene().Ghost == nil {
		t.Fatalf("expected 3D Ghost mesh while proposal is pending")
	}
	if err := ctrl.DecideProposal("p1", true); err != nil {
		t.Fatalf("DecideProposal accept failed: %v", err)
	}
	if ctrl.Store.Snapshot().Revision == baseRev {
		t.Fatalf("expected new revision after accepting proposal")
	}
	if _, err := ctrl.Store.Undo(); err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	if ctrl.Store.Snapshot().Revision != baseRev {
		t.Fatalf("expected Undo to restore base revision %s, got %s", baseRev, ctrl.Store.Snapshot().Revision)
	}
}

func TestControllerGizmoToolAndSceneLoops(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SelectedComp = 1 // Main fuselage
	ctrl.SetGizmoTool("scale")
	if ctrl.ActiveTool != "scale" || ctrl.GizmoMode != scene.GizmoScale {
		t.Fatalf("SetGizmoTool(scale): tool=%q mode=%v", ctrl.ActiveTool, ctrl.GizmoMode)
	}
	sc := ctrl.Scene()
	if sc == nil || sc.Gizmo == nil || !sc.Gizmo.Visible || sc.Gizmo.Mode != scene.GizmoScale {
		t.Fatalf("expected visible GizmoScale in scene, got %+v", sc.Gizmo)
	}
	nSta := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections)
	if len(sc.StationLoops) != nSta {
		t.Fatalf("StationLoops len = %d, want %d", len(sc.StationLoops), nSta)
	}

	ctrl.SetGizmoTool("move")
	if ctrl.ActiveTool != "move" || ctrl.GizmoMode != scene.GizmoTranslate {
		t.Fatalf("SetGizmoTool(move): tool=%q mode=%v", ctrl.ActiveTool, ctrl.GizmoMode)
	}
	if ctrl.Scene().Gizmo.Mode != scene.GizmoTranslate {
		t.Fatalf("expected GizmoTranslate in scene after move")
	}

	// Loop editor centers gizmo on active station
	ctrl.ActiveStation = 2
	ctrl.SetLoopEditorOpen(true)
	f0 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	wantX := f0.OriginCAD.X + f0.Sections[2].StationX
	if got := ctrl.Scene().Gizmo.Origin.X; math.Abs(got-wantX) > 1e-6 {
		t.Fatalf("LoopEditor gizmo origin X = %.3f, want %.3f", got, wantX)
	}
	if len(ctrl.Scene().StationLoops) != len(f0.Sections) {
		t.Fatalf("LoopEditor StationLoops len = %d, want %d", len(ctrl.Scene().StationLoops), len(f0.Sections))
	}
}

func TestControllerBlankCanvasSpawnsAndCanopy(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank) failed: %v", err)
	}
	// Strip starter parts to test true 0-part blank canvas
	for ctrl.Store.Snapshot() != nil && (len(ctrl.Store.Snapshot().Geometry.Fuselages) > 0 || len(ctrl.Store.Snapshot().Geometry.Wings) > 0) {
		ctrl.SelectedComp = 1
		if !ctrl.DeleteSelectedComponent() {
			break
		}
	}
	if len(ctrl.Store.Snapshot().Geometry.Fuselages) != 0 || len(ctrl.Store.Snapshot().Geometry.Wings) != 0 {
		t.Fatalf("expected 0-part blank canvas")
	}

	// Canopy on 0-part blank canvas spawns at {0, 0, 0.45} as open half-shell
	ctrl.AddCanopyPrimitive()
	snap := ctrl.Store.Snapshot()
	if len(snap.Geometry.Fuselages) != 1 {
		t.Fatalf("expected 1 canopy fuselage, got %d", len(snap.Geometry.Fuselages))
	}
	can := snap.Geometry.Fuselages[0]
	if can.Role != "canopy" || !can.OpenLoop || can.OpenArcStartDeg != 0 || can.OpenArcEndDeg != 180 || math.Abs(can.ShellThicknessM-0.035) > 1e-6 {
		t.Fatalf("unexpected canopy spec: %+v", can)
	}
	if math.Abs(can.OriginCAD.X) > 1e-6 || math.Abs(can.OriginCAD.Y) > 1e-6 || math.Abs(can.OriginCAD.Z-0.45) > 1e-6 {
		t.Fatalf("blank canvas canopy origin = %+v, want {0,0,0.45}", can.OriginCAD)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo AddCanopyPrimitive failed: %v", err)
	}
	if len(ctrl.Store.Snapshot().Geometry.Fuselages) != 0 {
		t.Fatalf("expected 0 fuselages after Undo canopy")
	}

	// Fuselage on 0-part blank canvas spawns at origin {0,0,0}
	ctrl.AddFuselagePrimitive()
	f0 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if f0.OriginCAD != (math3d.Vec3{}) {
		t.Fatalf("blank canvas fuselage origin = %+v, want origin", f0.OriginCAD)
	}

	// Wing attaches dynamically to primary fuselage and recomputes Ref geometry
	ctrl.AddWingPrimitive("main_wing", "Wing", 4.0, 2.5, 1.0, 0.35, 0.05, true, math3d.Vec3{X: 99, Y: 99, Z: 99})
	snap = ctrl.Store.Snapshot()
	if len(snap.Geometry.Wings) != 1 {
		t.Fatalf("expected 1 wing, got %d", len(snap.Geometry.Wings))
	}
	w0 := snap.Geometry.Wings[0]
	if w0.OriginCAD.X >= 90 || w0.OriginCAD.Y >= 90 {
		t.Fatalf("expected dynamic fuselage attachment, got hardcoded origin %+v", w0.OriginCAD)
	}
	if snap.Ref.SRef <= 5.0 || snap.Ref.BRef <= 5.0 || snap.Ref.CRef <= 1.0 {
		t.Fatalf("expected RecomputeReferenceGeom to update Ref, got %+v", snap.Ref)
	}

	// Vertical tail with 90-deg dihedral must produce finite ControlPoints (B14)
	ctrl.AddWingPrimitive("vstab", "Vertical Tail", 2.4, 2.0, 0.7, math.Pi/2, math.Pi/2, false, math3d.Vec3{})
	sc := ctrl.Scene()
	if len(sc.ControlPoints) < 4 {
		t.Fatalf("expected >= 4 wing control points, got %d", len(sc.ControlPoints))
	}
	for i, pt := range sc.ControlPoints {
		if math.IsNaN(pt.X) || math.IsInf(pt.X, 0) || math.IsNaN(pt.Y) || math.IsInf(pt.Y, 0) || math.IsNaN(pt.Z) || math.IsInf(pt.Z, 0) {
			t.Fatalf("non-finite wing control point %d: %+v", i, pt)
		}
	}
}

func TestControllerExtrudeDuplicateMirrorAndHardwareUndo(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// 1. Extrude fuselage
	ctrl.SelectedComp = 1
	origStaCount := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections)
	ctrl.ActiveStation = origStaCount - 1
	if !ctrl.ExtrudeSelected() {
		t.Fatalf("ExtrudeSelected fuselage returned false")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != origStaCount+1 {
		t.Fatalf("fuselage stations after extrude = %d, want %d", got, origStaCount+1)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo extrude fuselage failed: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != origStaCount {
		t.Fatalf("fuselage stations after undo = %d, want %d", got, origStaCount)
	}

	// 2. Extrude wing (split station)
	nFus := len(ctrl.Store.Snapshot().Geometry.Fuselages)
	ctrl.SelectedComp = uint32(nFus + 1)
	origWingSta := len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections)
	if !ctrl.ExtrudeSelected() {
		t.Fatalf("ExtrudeSelected wing returned false")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections); got != origWingSta+1 {
		t.Fatalf("wing stations after split = %d, want %d", got, origWingSta+1)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo extrude wing failed: %v", err)
	}

	// 3. Duplicate wing & ToggleMirrorSelected
	origWingCount := len(ctrl.Store.Snapshot().Geometry.Wings)
	origX := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD.X
	if !ctrl.DuplicateSelectedComponent() {
		t.Fatalf("DuplicateSelectedComponent wing returned false")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Wings); got != origWingCount+1 {
		t.Fatalf("wings after duplicate = %d, want %d", got, origWingCount+1)
	}
	dupW := ctrl.Store.Snapshot().Geometry.Wings[origWingCount]
	if math.Abs(dupW.OriginCAD.X-(origX+0.5)) > 1e-6 {
		t.Fatalf("duplicated wing X = %.3f, want %.3f", dupW.OriginCAD.X, origX+0.5)
	}
	origSym := dupW.Symmetric
	if !ctrl.ToggleMirrorSelected() {
		t.Fatalf("ToggleMirrorSelected wing returned false")
	}
	if ctrl.Store.Snapshot().Geometry.Wings[origWingCount].Symmetric == origSym {
		t.Fatalf("expected wing Symmetric to toggle")
	}

	// 4. AddHardwareFromCatalog auto-X-Ray + gizmo attached + UpdateHardwareItem Undo/Redo
	ctrl.Shading = swrast.ShadingMatte
	added, err := ctrl.AddHardwareFromCatalog("f119_pw_100")
	if err != nil {
		t.Fatalf("AddHardwareFromCatalog failed: %v", err)
	}
	if ctrl.Shading != swrast.ShadingXRay {
		t.Fatalf("expected auto ShadingXRay for internal engine, got %v", ctrl.Shading)
	}
	if ctrl.SelectedHardwareID != added.ID || ctrl.SelectedComp != 0 {
		t.Fatalf("expected hardware %q selected with SelectedComp=0, got id=%q comp=%d", added.ID, ctrl.SelectedHardwareID, ctrl.SelectedComp)
	}
	sc := ctrl.Scene()
	if sc.Gizmo == nil || !sc.Gizmo.Visible || math.Abs(sc.Gizmo.Origin.X-added.PositionCAD.X) > 1e-6 {
		t.Fatalf("expected gizmo centered on hardware %+v, got %+v", added.PositionCAD, sc.Gizmo)
	}

	oldX := added.PositionCAD.X
	if !ctrl.UpdateHardwareItem(added.ID, func(it *hardware.HardwareItem) {
		it.PositionCAD.X += 1.25
	}) {
		t.Fatalf("UpdateHardwareItem returned false")
	}
	if got := ctrl.LiveHardware.Find(added.ID).PositionCAD.X; math.Abs(got-(oldX+1.25)) > 1e-6 {
		t.Fatalf("updated hardware X = %.3f, want %.3f", got, oldX+1.25)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo UpdateHardwareItem failed: %v", err)
	}
	if got := ctrl.LiveHardware.Find(added.ID).PositionCAD.X; math.Abs(got-oldX) > 1e-6 {
		t.Fatalf("after Undo hardware X = %.3f, want %.3f", got, oldX)
	}
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo UpdateHardwareItem failed: %v", err)
	}
	if got := ctrl.LiveHardware.Find(added.ID).PositionCAD.X; math.Abs(got-(oldX+1.25)) > 1e-6 {
		t.Fatalf("after Redo hardware X = %.3f, want %.3f", got, oldX+1.25)
	}
}

func TestRebuildSceneHardwarePartsCacheAndPreviewFastPath(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// Add twin symmetric M88-2 industrial CAD engines (2 x 4,332 tris) to stress HardwareParts.
	hw := ctrl.LiveHardware.Clone()
	if _, err := hw.AddFromCatalog("m88_2", "twin_m88", math3d.Vec3{X: 9.5, Y: 0.72, Z: 0.0}, true); err != nil {
		t.Fatalf("AddFromCatalog(m88_2) failed: %v", err)
	}
	ctrl.SetHardwareLayout(hw)
	ctrl.Shading = swrast.ShadingMatte
	ctrl.RebuildScene()

	sc1 := ctrl.Scene()
	if len(sc1.HardwareParts) == 0 {
		t.Fatalf("expected non-empty HardwareParts with twin m88_2 engines")
	}
	if len(sc1.Primary.SmoothNormals) != len(sc1.Primary.Indices) {
		t.Fatalf("expected precomputed SmoothNormals (%d) to match Indices (%d)", len(sc1.Primary.SmoothNormals), len(sc1.Primary.Indices))
	}

	// Simulate interactive drag preview frames: HardwareParts must be reused identically
	// and Matte AeroOverlay must be skipped during preview.
	preview, err := ctrl.Store.Snapshot().Clone()
	if err != nil {
		t.Fatalf("Clone failed: %v", err)
	}
	preview.Geometry.Fuselages[0].Sections[2].Width += 0.15

	const iters = 8
	start := time.Now()
	for i := 0; i < iters; i++ {
		ctrl.SetPreviewModel(preview)
	}
	avgMs := float64(time.Since(start).Nanoseconds()) / float64(iters) / 1e6
	t.Logf("Cached RebuildScene() with twin m88_2 engines avg: %.2f ms", avgMs)

	sc2 := ctrl.Scene()
	if len(sc2.HardwareParts) != len(sc1.HardwareParts) || &sc2.HardwareParts[0] != &sc1.HardwareParts[0] {
		t.Fatalf("expected cached HardwareParts slice to be reused across airframe drag frames")
	}
	if sc2.Aero != nil {
		t.Fatalf("expected AeroOverlay to be skipped during ShadingMatte drag preview")
	}

	// Clearing preview restores AeroOverlay and still reuses HardwareParts cache.
	ctrl.SetPreviewModel(nil)
	sc3 := ctrl.Scene()
	if sc3.Aero == nil {
		t.Fatalf("expected AeroOverlay restored after clearing preview")
	}
	if &sc3.HardwareParts[0] != &sc1.HardwareParts[0] {
		t.Fatalf("expected cached HardwareParts slice to stay valid after clearing preview")
	}

	// Moving hardware must immediately invalidate the HardwareParts cache.
	if !ctrl.UpdateHardwareItem("twin_m88", func(it *hardware.HardwareItem) {
		it.PositionCAD.X += 0.50
	}) {
		t.Fatalf("UpdateHardwareItem(twin_m88) returned false")
	}
	sc4 := ctrl.Scene()
	if len(sc4.HardwareParts) == 0 || &sc4.HardwareParts[0] == &sc1.HardwareParts[0] {
		t.Fatalf("expected HardwareParts cache to invalidate immediately when hardware moves")
	}
}

func BenchmarkRebuildSceneCachedHardware(b *testing.B) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		b.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	hw := ctrl.LiveHardware.Clone()
	if _, err := hw.AddFromCatalog("m88_2", "twin_m88", math3d.Vec3{X: 9.5, Y: 0.72, Z: 0.0}, true); err != nil {
		b.Fatalf("AddFromCatalog(m88_2) failed: %v", err)
	}
	ctrl.SetHardwareLayout(hw)
	ctrl.Shading = swrast.ShadingMatte

	preview, err := ctrl.Store.Snapshot().Clone()
	if err != nil {
		b.Fatalf("Clone failed: %v", err)
	}
	ctrl.SetPreviewModel(preview)

	b.ResetTimer()
	for b.Loop() {
		ctrl.RebuildScene()
	}
}
