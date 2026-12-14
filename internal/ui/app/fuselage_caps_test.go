package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
)

func TestSetFuselageEndCapUndoRedoAndOpenSync(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	orig := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	origFrontType := orig.FrontCapType
	origFrontLen := orig.FrontCapLenM
	origOpenNose := orig.OpenNose
	origCount := len(orig.Sections)

	// 1. Set front cap to round with explicit length 0.85m; adds 0 extra stations.
	if !ctrl.SetFuselageEndCap(0, false, model.FuselageCapRound, 0.85) {
		t.Fatalf("SetFuselageEndCap(front, round, 0.85) returned false")
	}
	f1 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if f1.FrontCapType != model.FuselageCapRound || math.Abs(f1.FrontCapLenM-0.85) > 1e-6 || f1.OpenNose {
		t.Fatalf("after round cap: type=%q len=%.3f openNose=%v", f1.FrontCapType, f1.FrontCapLenM, f1.OpenNose)
	}
	if len(f1.Sections) != origCount {
		t.Fatalf("SetFuselageEndCap must add 0 extra stations: got %d, want %d", len(f1.Sections), origCount)
	}

	// 2. Duplicate call is a no-op (no spurious Undo entry).
	if ctrl.SetFuselageEndCap(0, false, model.FuselageCapRound, 0.85) {
		t.Fatalf("duplicate SetFuselageEndCap should return false")
	}

	// 3. Change cap length via SetFuselageCapLength.
	if !ctrl.SetFuselageCapLength(0, false, 1.40) {
		t.Fatalf("SetFuselageCapLength(front, 1.40) returned false")
	}
	f2 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if math.Abs(f2.FrontCapLenM-1.40) > 1e-6 {
		t.Fatalf("after SetFuselageCapLength: len=%.3f, want 1.40", f2.FrontCapLenM)
	}

	// 4. Switch rear cap to open -> sets OpenAft=true; SetFuselageCapLength must refuse when open.
	if !ctrl.SetFuselageCapType(0, true, model.FuselageCapOpen) {
		t.Fatalf("SetFuselageCapType(rear, open) returned false")
	}
	f3 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if f3.RearCapType != model.FuselageCapOpen || !f3.OpenAft {
		t.Fatalf("after rear open: type=%q openAft=%v", f3.RearCapType, f3.OpenAft)
	}
	if ctrl.SetFuselageCapLength(0, true, 0.9) {
		t.Fatalf("SetFuselageCapLength on open cap should return false")
	}

	// 5. Undo rear open, Undo front length, Undo front round -> exact original state restored.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo 1: %v", err)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo 2: %v", err)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo 3: %v", err)
	}
	fRestored := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if fRestored.FrontCapType != origFrontType || math.Abs(fRestored.FrontCapLenM-origFrontLen) > 1e-6 || fRestored.OpenNose != origOpenNose {
		t.Fatalf("after Undo: front=(%q, %.3f, open=%v), want (%q, %.3f, open=%v)",
			fRestored.FrontCapType, fRestored.FrontCapLenM, fRestored.OpenNose,
			origFrontType, origFrontLen, origOpenNose)
	}

	// 6. Invalid inputs are safely rejected.
	if ctrl.SetFuselageEndCap(0, false, "invalid_cap", 0.5) {
		t.Fatalf("invalid cap type should return false")
	}
	if ctrl.SetFuselageEndCap(0, false, model.FuselageCapOgive, math.NaN()) {
		t.Fatalf("NaN cap length should return false")
	}
	if ctrl.SetFuselageEndCap(99, false, model.FuselageCapOgive, 0.5) {
		t.Fatalf("out-of-range fIdx should return false")
	}
}

func TestMoveFuselageStationClampingAndUndo(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	base := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:   "fus_move",
				Name: "Move Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.0, Width: 0.6, Height: 0.6},
					{StationX: 2.0, CenterZ: 0.1, Width: 1.0, Height: 0.8},
					{StationX: 4.0, CenterZ: 0.0, Width: 0.6, Height: 0.6},
				},
			}},
		},
	}
	ctrl.SetModel(base)

	// Try to drag interior station 1 far past station 2 (+10m) and shift CenterZ by +0.25m.
	if !ctrl.MoveFuselageStation(0, 1, 10.0, 0.25) {
		t.Fatalf("MoveFuselageStation returned false")
	}
	sec1 := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	wantMaxX := 4.0 - MinFuselageStationGapM
	if math.Abs(sec1.StationX-wantMaxX) > 1e-9 {
		t.Fatalf("interior station not clamped to neighbor: got X=%.6f, want %.6f", sec1.StationX, wantMaxX)
	}
	if math.Abs(sec1.CenterZ-0.35) > 1e-9 {
		t.Fatalf("interior station CenterZ = %.6f, want 0.35", sec1.CenterZ)
	}

	// Single Undo restores exact original StationX and CenterZ.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo station move: %v", err)
	}
	sec1Undo := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if math.Abs(sec1Undo.StationX-2.0) > 1e-9 || math.Abs(sec1Undo.CenterZ-0.1) > 1e-9 {
		t.Fatalf("Undo did not restore station 1: got (%.6f, %.6f)", sec1Undo.StationX, sec1Undo.CenterZ)
	}

	// End station 0 can drag unbounded outward (-X).
	if !ctrl.MoveFuselageStation(0, 0, -1.5, -0.2) {
		t.Fatalf("MoveFuselageStation(end 0) returned false")
	}
	sec0 := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0]
	if math.Abs(sec0.StationX-(-1.5)) > 1e-9 || math.Abs(sec0.CenterZ-(-0.2)) > 1e-9 {
		t.Fatalf("end station 0 drag failed: got (%.6f, %.6f)", sec0.StationX, sec0.CenterZ)
	}
}

func TestResizeFuselageStationTopAndBottomIndependentAndUndo(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	base := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:   "fus_tb",
				Name: "TopBot Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.1, Width: 1.0, Height: 0.8, Shape: "ellipse"},
					{
						StationX: 2.0,
						CenterZ:  0.2,
						Width:    1.2,
						Height:   1.0,
						ContourYZ: [][2]float64{
							{0.0, 0.5},
							{0.6, 0.0},
							{0.0, -0.5},
							{-0.6, 0.0},
						},
					},
				},
			}},
		},
	}
	ctrl.SetModel(base)

	// 1. Raise Top (+Z) on station 0 by +0.40m -> bottom stays fixed at -0.30m, top moves 0.50 -> 0.90m.
	origBot0, origTop0 := FuselageSectionBoundsZ(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0])
	if !ctrl.ResizeFuselageStationTop(0, 0, 0.40) {
		t.Fatal("ResizeFuselageStationTop(0, 0, +0.40) failed")
	}
	s0Top := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0]
	bot0, top0 := FuselageSectionBoundsZ(s0Top)
	if math.Abs(bot0-origBot0) > 1e-9 {
		t.Fatalf("top resize shifted bottom Z: got %.6f, want %.6f", bot0, origBot0)
	}
	if math.Abs(top0-(origTop0+0.40)) > 1e-9 {
		t.Fatalf("top resize top Z = %.6f, want %.6f", top0, origTop0+0.40)
	}
	if math.Abs(s0Top.Height-1.20) > 1e-9 || math.Abs(s0Top.CenterZ-0.30) > 1e-9 {
		t.Fatalf("top resize H=%.6f CenterZ=%.6f, want H=1.20 CenterZ=0.30", s0Top.Height, s0Top.CenterZ)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo top resize: %v", err)
	}
	s0Undo := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0]
	if math.Abs(s0Undo.Height-0.8) > 1e-9 || math.Abs(s0Undo.CenterZ-0.1) > 1e-9 {
		t.Fatalf("Undo did not restore station 0: H=%.6f CenterZ=%.6f", s0Undo.Height, s0Undo.CenterZ)
	}

	// 2. Lower Bottom (-Z) on ContourYZ station 1 by -0.30m -> top stays fixed at 0.70m, bottom moves -0.30 -> -0.60m.
	origBot1, origTop1 := FuselageSectionBoundsZ(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1])
	if !ctrl.ResizeFuselageStationBottom(0, 1, -0.30) {
		t.Fatal("ResizeFuselageStationBottom(0, 1, -0.30) failed")
	}
	s1Bot := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	bot1, top1 := FuselageSectionBoundsZ(s1Bot)
	if math.Abs(top1-origTop1) > 1e-9 {
		t.Fatalf("bottom resize shifted top Z: got %.6f, want %.6f", top1, origTop1)
	}
	if math.Abs(bot1-(origBot1-0.30)) > 1e-9 {
		t.Fatalf("bottom resize bot Z = %.6f, want %.6f", bot1, origBot1-0.30)
	}
	if math.Abs(s1Bot.Height-1.30) > 1e-9 {
		t.Fatalf("bottom resize ContourYZ Height = %.6f, want 1.30", s1Bot.Height)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo bottom resize: %v", err)
	}
	s1Undo := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	undoBot1, undoTop1 := FuselageSectionBoundsZ(s1Undo)
	if math.Abs(undoBot1-origBot1) > 1e-9 || math.Abs(undoTop1-origTop1) > 1e-9 {
		t.Fatalf("Undo did not restore ContourYZ bounds: got (%.6f, %.6f)", undoBot1, undoTop1)
	}

	// 3. Extreme inward top drag clamps height >= MinFuselageStationDimM while keeping bottom fixed.
	if !ctrl.ResizeFuselageStationTop(0, 0, -5.0) {
		t.Fatal("ResizeFuselageStationTop clamp failed")
	}
	s0Clamp := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[0]
	cBot, cTop := FuselageSectionBoundsZ(s0Clamp)
	if math.Abs(cBot-origBot0) > 1e-9 || math.Abs((cTop-cBot)-MinFuselageStationDimM) > 1e-9 {
		t.Fatalf("top clamp failed: bot=%.6f top=%.6f h=%.6f", cBot, cTop, cTop-cBot)
	}
}

func TestAddSpherePodPrimitiveSmoothPolesAndSymmetry(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SetModel(&model.AircraftModel{})
	ctrl.AddSpherePodPrimitive()

	snap := ctrl.Store.Snapshot()
	if len(snap.Geometry.Fuselages) != 1 {
		t.Fatalf("expected 1 fuselage after AddSpherePodPrimitive, got %d", len(snap.Geometry.Fuselages))
	}
	pod := snap.Geometry.Fuselages[0]
	if len(pod.Sections) != 11 {
		t.Fatalf("expected 11-station Sphere / Pod, got %d stations", len(pod.Sections))
	}
	if pod.OpenNose || pod.OpenAft {
		t.Fatal("Sphere / Pod must be closed on both ends")
	}
	if pod.Sections[0].Shape != "point" || pod.Sections[10].Shape != "point" {
		t.Fatalf("Sphere / Pod end stations must be poles, got front=%q rear=%q",
			pod.Sections[0].Shape, pod.Sections[10].Shape)
	}
	// Verify symmetric radii and strictly single peak at equator (no flat cylinder waist).
	for i := 0; i < 5; i++ {
		j := 10 - i
		if math.Abs(pod.Sections[i].StationX+pod.Sections[j].StationX) > 1e-9 {
			t.Fatalf("asymmetric StationX[%d]=%.5f vs [%d]=%.5f", i, pod.Sections[i].StationX, j, pod.Sections[j].StationX)
		}
		if math.Abs(pod.Sections[i].Width-pod.Sections[j].Width) > 1e-9 ||
			math.Abs(pod.Sections[i].Height-pod.Sections[j].Height) > 1e-9 {
			t.Fatalf("asymmetric radii at %d vs %d", i, j)
		}
		if pod.Sections[i+1].Width <= pod.Sections[i].Width {
			t.Fatalf("non-increasing front hemisphere radius at %d -> %d", i, i+1)
		}
	}
	if pod.Sections[4].Width >= pod.Sections[5].Width || pod.Sections[6].Width >= pod.Sections[5].Width {
		t.Fatal("Sphere / Pod must have a single equator peak with zero flat cylinder waist")
	}

	// Verify scene mesh has zero EDGES crease lines (true smooth poles, zero tip plugs).
	mb := scene.BuildAircraftPreviewMesh(snap)
	if edges := gpuvk.ExtractMeshCADHardEdges(mb, gpuvk.DefaultCADCreaseAngleDeg); len(edges) != 0 {
		t.Fatalf("Sphere / Pod expected 0 CAD hard edges, got %d", len(edges))
	}

	// Single Undo removes the primitive cleanly.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo AddSpherePodPrimitive: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages); got != 0 {
		t.Fatalf("expected 0 fuselages after Undo, got %d", got)
	}
}
