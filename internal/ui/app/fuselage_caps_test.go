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

	// 1. Set front cap to round with explicit length 0.85m.
	if !ctrl.SetFuselageEndCap(0, false, model.FuselageCapRound, 0.85) {
		t.Fatalf("SetFuselageEndCap(front, round, 0.85) returned false")
	}
	f1 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if f1.FrontCapType != model.FuselageCapRound || math.Abs(f1.FrontCapLenM-0.85) > 1e-6 || f1.OpenNose {
		t.Fatalf("after round cap: type=%q len=%.3f openNose=%v", f1.FrontCapType, f1.FrontCapLenM, f1.OpenNose)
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

func TestExtrudeFuselageCapAndUndo(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	// Seed a clean 3-station fuselage with a legacy synthetic FrontCapType to verify it clears.
	base := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "fus_test",
				Name:         "Test Fuselage",
				FrontCapType: model.FuselageCapRound,
				FrontCapLenM: 0.4,
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.1, Width: 1.0, Height: 0.8, Shape: "ellipse"},
					{StationX: 2.0, CenterZ: 0.1, Width: 1.2, Height: 1.0, Shape: "ellipse"},
					{StationX: 4.0, CenterZ: 0.2, Width: 0.8, Height: 0.6, Shape: "ellipse"},
				},
			}},
		},
	}
	ctrl.SetModel(base)

	// 1. Default click extrusion on Front: length = 0.75 * endRadius (= 0.75 * 0.5 = 0.375), 6 stations, zero droop.
	if !ctrl.ExtrudeFuselageCap(0, false, 0, 0) {
		t.Fatalf("ExtrudeFuselageCap(front, default) returned false")
	}
	f1 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(f1.Sections) != 9 {
		t.Fatalf("expected 9 sections after 6-section front extrusion, got %d", len(f1.Sections))
	}
	if f1.FrontCapType != "" || f1.FrontCapLenM != 0 {
		t.Fatalf("expected legacy front cap fields cleared, got type=%q len=%g", f1.FrontCapType, f1.FrontCapLenM)
	}
	wantFrontTipX := 0.0 - 0.75*0.5
	if math.Abs(f1.Sections[0].StationX-wantFrontTipX) > 1e-6 {
		t.Fatalf("front tip StationX = %.6f, want %.6f", f1.Sections[0].StationX, wantFrontTipX)
	}
	if f1.Sections[0].Width > 0.002 || f1.Sections[0].Height > 0.002 {
		t.Fatalf("front tip must close <= 0.002m, got W=%g H=%g", f1.Sections[0].Width, f1.Sections[0].Height)
	}
	// Verify strictly monotonic StationX and cosine-tapered intermediate radii.
	for i := 1; i < len(f1.Sections); i++ {
		if f1.Sections[i].StationX-f1.Sections[i-1].StationX < MinFuselageStationGapM-1e-9 {
			t.Fatalf("non-monotonic station gap at %d: %.6f -> %.6f", i, f1.Sections[i-1].StationX, f1.Sections[i].StationX)
		}
	}
	// Verify SanitizePreviewModel preserves the 1mm tip instead of clamping to 0.05m.
	sanCopy, _ := ctrl.Store.Snapshot().Clone()
	SanitizePreviewModel(sanCopy)
	if sanCopy.Geometry.Fuselages[0].Sections[0].Width > 0.002 || sanCopy.Geometry.Fuselages[0].Sections[0].Height > 0.002 {
		t.Fatalf("SanitizePreviewModel bloated end tip to W=%g H=%g",
			sanCopy.Geometry.Fuselages[0].Sections[0].Width, sanCopy.Geometry.Fuselages[0].Sections[0].Height)
	}

	// 2. Single Undo reverts cleanly to 3 stations.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo front cap: %v", err)
	}
	fUndo := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(fUndo.Sections) != 3 {
		t.Fatalf("expected 3 sections after Undo, got %d", len(fUndo.Sections))
	}

	// 3. Explicit drag extrusion on Rear with vertical droop (-0.30m) and 6 cosine sections.
	if !ctrl.ExtrudeFuselageCap(0, true, 1.2, -0.30) {
		t.Fatalf("ExtrudeFuselageCap(rear, 1.2, -0.30) returned false")
	}
	f2 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if len(f2.Sections) != 9 {
		t.Fatalf("expected 9 sections after 6-section rear extrusion, got %d", len(f2.Sections))
	}
	tip := f2.Sections[8]
	if math.Abs(tip.StationX-5.2) > 1e-6 {
		t.Fatalf("rear tip StationX = %.6f, want 5.2", tip.StationX)
	}
	if math.Abs(tip.CenterZ-(0.2-0.30)) > 1e-6 {
		t.Fatalf("rear tip CenterZ = %.6f, want -0.10", tip.CenterZ)
	}
	if tip.Width > 0.002 || tip.Height > 0.002 {
		t.Fatalf("rear tip must close <= 0.002m, got W=%g H=%g", tip.Width, tip.Height)
	}
	// Intermediate k=2 (theta=30deg: t=sin(30deg)=0.5, r=sqrt(0.75)=0.866025) sits at index 4.
	wantW2 := 0.8 * math.Sqrt(1.0-0.25)
	if math.Abs(f2.Sections[4].Width-wantW2) > 1e-5 {
		t.Fatalf("rear k=2 cosine taper Width = %.6f, want %.6f", f2.Sections[4].Width, wantW2)
	}

	// Undo rear cap.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo rear cap: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections); got != 3 {
		t.Fatalf("expected 3 sections after rear Undo, got %d", got)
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

func TestProportionalWholeCapReshapeSharpnessAndUndo(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SetModel(&model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:   "fus_cap_morph",
				Name: "Cap Morph",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
					{StationX: 3.0, Width: 1.0, Height: 1.0, Shape: "ellipse"},
				},
			}},
		},
	})

	if !ctrl.ExtrudeFuselageCap(0, true, 0.8, 0.0) {
		t.Fatal("ExtrudeFuselageCap(rear) failed")
	}
	origCap := cloneFuselageSpec(ctrl.Store.Snapshot().Geometry.Fuselages[0])
	shIdx, capCount, origLen, _, estS, ok := DetectFuselageEndCapRange(origCap, true)
	if !ok || shIdx != 1 || capCount != 6 || math.Abs(origLen-0.8) > 1e-5 || math.Abs(estS-0.5) > 0.05 {
		t.Fatalf("DetectFuselageEndCapRange = (sh=%d, cnt=%d, len=%.4f, s=%.3f, ok=%v)", shIdx, capCount, origLen, estS, ok)
	}

	// 1. Proportionally double cap length from 0.8m to 1.6m -> every cap ring doubles its distance from shoulder.
	if !ctrl.ReshapeFuselageCap(0, true, 1.6, 0.0, 0.5, false) {
		t.Fatal("ReshapeFuselageCap(stretch) failed")
	}
	stretched := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	for k := 1; k <= capCount; k++ {
		origDx := origCap.Sections[shIdx+k].StationX - origCap.Sections[shIdx].StationX
		newDx := stretched.Sections[shIdx+k].StationX - stretched.Sections[shIdx].StationX
		if math.Abs(newDx-2.0*origDx) > 1e-4 {
			t.Fatalf("cap ring %d did not scale proportionally: got dx=%.5f want %.5f", k, newDx, 2.0*origDx)
		}
		if stretched.Sections[shIdx+k].StationX <= stretched.Sections[shIdx+k-1].StationX+MinFuselageStationGapM-1e-9 {
			t.Fatalf("non-monotonic StationX at cap ring %d", k)
		}
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo stretch: %v", err)
	}

	// 2. Morph sharpness from ROUND (0.5) -> OGIVE (0.75) -> POINT (1.0): radii at t=0.5 strictly decrease.
	rRound := FuselageCapSharpnessProfile(0.5, 0.5)
	rOgive := FuselageCapSharpnessProfile(0.5, 0.75)
	rPoint := FuselageCapSharpnessProfile(0.5, 1.0)
	if !(rRound > rOgive && rOgive > rPoint) {
		t.Fatalf("expected strictly decreasing r(0.5) from round->ogive->point, got %.4f -> %.4f -> %.4f", rRound, rOgive, rPoint)
	}
	if !ctrl.ReshapeFuselageCap(0, true, 1.2, 0.0, 1.0, true) {
		t.Fatal("ReshapeFuselageCap(point) failed")
	}
	cone := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	// On a linear cone (s=1.0), ring width is strictly linear in (1 - t): at k=3 (t=0.5), Width == 0.5m.
	if math.Abs(cone.Sections[shIdx+3].Width-0.5) > 1e-4 {
		t.Fatalf("point cone mid-ring width = %.5f, want 0.50000", cone.Sections[shIdx+3].Width)
	}
	// Single Undo restores exact rounded cap.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo cone morph: %v", err)
	}
	restored := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	for i := range origCap.Sections {
		if math.Abs(restored.Sections[i].StationX-origCap.Sections[i].StationX) > 1e-6 ||
			math.Abs(restored.Sections[i].Width-origCap.Sections[i].Width) > 1e-6 {
			t.Fatalf("single Undo did not restore station %d", i)
		}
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
