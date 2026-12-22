package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestMirrorMultiSectionWingToolAndSymmetrySync(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.Close()

	deg := func(d float64) float64 { return d * math.Pi / 180.0 }
	af := model.AirfoilSpec{Type: "naca4", Code: "2412"}

	// Install a 4-section non-symmetric cranked wing with distinct sweep/dihedral/chord/offsets.
	crankedWing := model.WingSpec{
		ID:        "wing-cranked-4",
		Name:      "Cranked 4-Section Wing",
		Role:      "main_wing",
		Symmetric: false,
		OriginCAD: math3d.Vec3{X: 2.0, Y: 0.3, Z: 0.1},
		Incidence: deg(1.5),
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.5, SweepRad: deg(35), Dihedral: deg(3), TwistRad: deg(1), Airfoil: af, OffsetCAD: math3d.Vec3{X: 0.02, Y: 0.01, Z: 0.02}},
			{SpanY: 1.5, Chord: 1.7, SweepRad: deg(42), Dihedral: deg(7), TwistRad: deg(-0.5), SweepFrac: 0.25, Airfoil: af, OffsetCAD: math3d.Vec3{X: 0.05, Y: 0.02, Z: -0.01}},
			{SpanY: 3.2, Chord: 1.0, SweepRad: 0.0, Dihedral: 0.0, TwistRad: deg(-1.5), Airfoil: af},
			{SpanY: 4.5, Chord: 0.5, SweepRad: deg(24), Dihedral: deg(35), TwistRad: deg(-2.5), Airfoil: af},
		},
	}

	var wIdx int
	if err := ctrl.CommitEditInteractive(&model.FuncCommand{
		CmdID: "add-cranked-4sec-wing",
		Desc:  "Add cranked 4-section wing",
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			wIdx = len(m.Geometry.Wings)
			m.Geometry.Wings = append(m.Geometry.Wings, cloneWingSpec(crankedWing))
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = m.Geometry.Wings[:len(m.Geometry.Wings)-1]
			return nil
		},
	}); err != nil {
		t.Fatalf("add cranked wing: %v", err)
	}

	cur := ctrl.Store.Snapshot()
	wingCID := uint32(len(cur.Geometry.Fuselages) + wIdx + 1)
	ctrl.SetSelection(wingCID, "", true)

	// 1. MirrorSelected("Y") must enable Symmetric=true and preserve all 4 sections 1:1.
	wingsBefore := len(cur.Geometry.Wings)
	if !ctrl.MirrorSelected("Y") {
		t.Fatal("MirrorSelected(Y) returned false")
	}
	afterY := ctrl.Store.Snapshot()
	if len(afterY.Geometry.Wings) != wingsBefore {
		t.Fatalf("MirrorSelected(Y) changed wing count %d -> %d, want in-place Symmetric=true", wingsBefore, len(afterY.Geometry.Wings))
	}
	wMir := afterY.Geometry.Wings[wIdx]
	if !wMir.Symmetric {
		t.Fatal("expected Symmetric=true after MirrorSelected(Y)")
	}
	if len(wMir.Sections) != 4 {
		t.Fatalf("section count = %d, want 4", len(wMir.Sections))
	}
	for i, want := range crankedWing.Sections {
		got := wMir.Sections[i]
		if got.SpanY != want.SpanY || got.Chord != want.Chord || got.SweepRad != want.SweepRad ||
			got.Dihedral != want.Dihedral || got.TwistRad != want.TwistRad || got.SweepFrac != want.SweepFrac ||
			got.OffsetCAD != want.OffsetCAD || got.Airfoil.Code != want.Airfoil.Code {
			t.Fatalf("section %d mutated during MirrorSelected(Y): got %+v, want %+v", i, got, want)
		}
	}

	// Verify the rebuilt scene has symmetric Y bounds for this wing component.
	sc := ctrl.Scene()
	if sc == nil || sc.Primary == nil {
		t.Fatal("expected non-nil scene after MirrorSelected(Y)")
	}
	var minY, maxY float32 = 1e30, -1e30
	nTris := min(len(sc.Primary.ComponentID), len(sc.Primary.Indices)/3)
	for ti := 0; ti < nTris; ti++ {
		if sc.Primary.ComponentID[ti] != wingCID {
			continue
		}
		for k := 0; k < 3; k++ {
			vi := int(sc.Primary.Indices[ti*3+k])
			y := sc.Primary.Positions[vi*3+1]
			if y < minY {
				minY = y
			}
			if y > maxY {
				maxY = y
			}
		}
	}
	if math.Abs(float64(minY+maxY)) > 1e-3 || maxY < 3.5 {
		t.Fatalf("expected symmetric multi-section wing Y extents, got [%v, %v]", minY, maxY)
	}

	// 2. Calling MirrorSelected("Y") again on an already-Symmetric wing must NOT append a broken duplicate.
	if !ctrl.MirrorSelected("Y") {
		t.Fatal("second MirrorSelected(Y) returned false")
	}
	if len(ctrl.Store.Snapshot().Geometry.Wings) != wingsBefore {
		t.Fatalf("MirrorSelected(Y) on symmetric wing appended duplicate: got %d wings, want %d",
			len(ctrl.Store.Snapshot().Geometry.Wings), wingsBefore)
	}

	// 3. Splitting bay 1->2 (the explicit 0-sweep, 0-dihedral bay) preserves 0 sweep/dihedral and syncs both halves.
	if !ctrl.InsertWingSectionAtBayMidpoint(wIdx, 1) {
		t.Fatal("InsertWingSectionAtBayMidpoint(1) returned false")
	}
	afterSplit := ctrl.Store.Snapshot().Geometry.Wings[wIdx]
	if len(afterSplit.Sections) != 5 {
		t.Fatalf("expected 5 sections after split, got %d", len(afterSplit.Sections))
	}
	if math.Abs(afterSplit.Sections[2].SweepRad) > 1e-9 || math.Abs(afterSplit.Sections[2].Dihedral) > 1e-9 {
		t.Fatalf("splitting explicit 0-sweep/0-dihedral bay introduced kink: sweep=%v dih=%v",
			afterSplit.Sections[2].SweepRad, afterSplit.Sections[2].Dihedral)
	}
	if !afterSplit.Symmetric {
		t.Fatal("expected Symmetric=true preserved after InsertWingSectionAtBayMidpoint")
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo InsertWingSectionAtBayMidpoint: %v", err)
	}
	if len(ctrl.Store.Snapshot().Geometry.Wings[wIdx].Sections) != 4 {
		t.Fatal("Undo did not restore 4 sections")
	}

	// 4. MirrorSelected("Z") negates Incidence, Dihedral, TwistRad, and OffsetCAD.Z across all 4 sections.
	ctrl.SetSelection(wingCID, "", true)
	if !ctrl.MirrorSelected("Z") {
		t.Fatal("MirrorSelected(Z) returned false")
	}
	afterZ := ctrl.Store.Snapshot()
	wZ := afterZ.Geometry.Wings[len(afterZ.Geometry.Wings)-1]
	if math.Abs(wZ.Incidence+crankedWing.Incidence) > 1e-9 {
		t.Fatalf("MirrorSelected(Z) Incidence = %v, want %v", wZ.Incidence, -crankedWing.Incidence)
	}
	if len(wZ.Sections) != 4 {
		t.Fatalf("MirrorSelected(Z) section count = %d, want 4", len(wZ.Sections))
	}
	for i, s := range crankedWing.Sections {
		got := wZ.Sections[i]
		if math.Abs(got.Dihedral+s.Dihedral) > 1e-9 || math.Abs(got.TwistRad+s.TwistRad) > 1e-9 || math.Abs(got.OffsetCAD.Z+s.OffsetCAD.Z) > 1e-9 {
			t.Fatalf("MirrorSelected(Z) section %d mismatch: got %+v, src %+v", i, got, s)
		}
	}
}
