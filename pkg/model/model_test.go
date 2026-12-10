package model

import (
	"testing"

	"github.com/cinderflaer/aperture/pkg/math3d"
)

func sampleAircraft() *AircraftModel {
	return &AircraftModel{
		Schema: SchemaAircraft,
		Meta:   AircraftMetadata{ID: "ref-test", Name: "Test Trainer", Classification: "ga"},
		Ref: ReferenceGeom{
			SRef:   16.2,
			BRef:   11.0,
			CRef:   1.49,
			MRCCAD: math3d.Vec3{X: 2.5, Y: 0, Z: 0},
		},
		Geometry: GeometryTree{
			Wings: []WingSpec{{
				ID:        "wing_main",
				Name:      "Main Wing",
				Role:      "main_wing",
				Symmetric: true,
				Sections: []WingSection{
					{SpanY: 0.0, Chord: 1.6, Airfoil: AirfoilSpec{Type: "naca4", Code: "2412"}},
					{SpanY: 5.5, Chord: 1.2, Airfoil: AirfoilSpec{Type: "naca4", Code: "2412"}},
				},
			}},
		},
		Structure: StructureSpec{NLimitPos: 3.8, NLimitNeg: -1.52, SafetyFactor: 1.5, FrontSparFrac: 0.15, RearSparFrac: 0.65},
		FCS:       FCSSpec{Architecture: "mechanical", Gains: map[string]float64{"kp": 1.2, "kd": 0.4}},
	}
}

func TestDeterministicRevisionAndProvenance100x(t *testing.T) {
	base := sampleAircraft()
	firstRev, err := base.ComputeRevision()
	if err != nil {
		t.Fatalf("ComputeRevision failed: %v", err)
	}
	if len(firstRev) != 4+64 {
		t.Fatalf("unexpected RevisionID length: %q", firstRev)
	}

	firstProv, err := ComputeProvenanceHash(ProvenanceInput{
		AircraftRev:   firstRev,
		SolverID:      "aero.l2.vlm",
		SolverVersion: "0.1.0",
		SolverConfig:  map[string]any{"panels_x": 12, "panels_y": 24, "trefftz": true},
		AtmoConfig:    map[string]any{"model": "isa1976", "alt_m": 3000.0},
		Seed:          42,
	})
	if err != nil {
		t.Fatalf("ComputeProvenanceHash failed: %v", err)
	}

	for i := 0; i < 100; i++ {
		rev, err := base.ComputeRevision()
		if err != nil || rev != firstRev {
			t.Fatalf("iter %d: RevisionID non-deterministic: %q vs %q (err=%v)", i, rev, firstRev, err)
		}
		prov, err := ComputeProvenanceHash(ProvenanceInput{
			AircraftRev:   rev,
			SolverID:      "aero.l2.vlm",
			SolverVersion: "0.1.0",
			SolverConfig:  map[string]any{"trefftz": true, "panels_y": 24, "panels_x": 12},
			AtmoConfig:    map[string]any{"alt_m": 3000.0, "model": "isa1976"},
			Seed:          42,
		})
		if err != nil || prov != firstProv {
			t.Fatalf("iter %d: ProvenanceHash non-deterministic: %q vs %q (err=%v)", i, prov, firstProv, err)
		}
	}
}

func TestStoreCoWUndoRedoAndBatch(t *testing.T) {
	store, err := NewStore(sampleAircraft())
	if err != nil {
		t.Fatalf("NewStore failed: %v", err)
	}
	rev0 := store.Snapshot().Revision

	cmd1 := &FuncCommand{
		CmdID: "set-sref",
		Desc:  "Increase SRef to 18.0 m^2",
		Paths: []string{"ref.s_ref"},
		DoFn:  func(m *AircraftModel) error { m.Ref.SRef = 18.0; return nil },
		UndoFn: func(m *AircraftModel) error { m.Ref.SRef = 16.2; return nil },
	}
	snap1, diff, err := store.Commit(cmd1)
	if err != nil {
		t.Fatalf("Commit failed: %v", err)
	}
	if snap1.Revision == rev0 || snap1.Ref.SRef != 18.0 || len(diff.ChangedPaths) != 1 {
		t.Fatalf("unexpected snap1: rev=%s SRef=%g diff=%+v", snap1.Revision, snap1.Ref.SRef, diff)
	}

	// Undo back to rev0
	undone, err := store.Undo()
	if err != nil || undone.Revision != rev0 || undone.Ref.SRef != 16.2 {
		t.Fatalf("Undo failed: rev=%s SRef=%g err=%v", undone.Revision, undone.Ref.SRef, err)
	}

	// Redo forward to snap1
	redone, err := store.Redo()
	if err != nil || redone.Revision != snap1.Revision || redone.Ref.SRef != 18.0 {
		t.Fatalf("Redo failed: rev=%s SRef=%g err=%v", redone.Revision, redone.Ref.SRef, err)
	}

	// BatchCommand atomic commit
	batch := &BatchCommand{
		BatchID: "batch-1",
		Label:   "Adjust ref span and MAC",
		Ops: []Command{
			&FuncCommand{
				CmdID: "b1", Desc: "BRef", Paths: []string{"ref.b_ref"},
				DoFn: func(m *AircraftModel) error { m.Ref.BRef = 12.0; return nil },
				UndoFn: func(m *AircraftModel) error { m.Ref.BRef = 11.0; return nil },
			},
			&FuncCommand{
				CmdID: "b2", Desc: "CRef", Paths: []string{"ref.c_ref"},
				DoFn: func(m *AircraftModel) error { m.Ref.CRef = 1.5; return nil },
				UndoFn: func(m *AircraftModel) error { m.Ref.CRef = 1.49; return nil },
			},
		},
	}
	snap2, bdiff, err := store.Commit(batch)
	if err != nil || snap2.Ref.BRef != 12.0 || snap2.Ref.CRef != 1.5 || len(bdiff.ChangedPaths) != 2 {
		t.Fatalf("BatchCommand failed: snap=%+v diff=%+v err=%v", snap2.Ref, bdiff, err)
	}
}

func TestFuselageSortSectionsAndHelpers(t *testing.T) {
	t.Parallel()
	f := FuselageSpec{
		ID:       "cockpit_shell",
		Name:     "Open Cockpit",
		Role:     "cockpit",
		OpenLoop: true,
		Sections: []FuselageSection{
			{StationX: 4.0, Width: 1.0, Height: 1.0},
			{StationX: 1.0, Width: 0.6, Height: 0.6},
			{StationX: 2.5, Width: 1.2, Height: 1.1, ContourYZ: [][2]float64{{0.6, 0}, {0, 0.55}, {-0.6, 0}, {0, -0.55}}},
		},
	}
	if !f.IsCanopy() {
		t.Fatal("expected IsCanopy() == true for cockpit role")
	}
	newActive := f.SortSections(2)
	if newActive != 1 {
		t.Fatalf("SortSections(2) = %d, want 1", newActive)
	}
	if f.Sections[0].StationX != 1.0 || f.Sections[1].StationX != 2.5 || f.Sections[2].StationX != 4.0 {
		t.Fatalf("unexpected sorted stations: %+v", f.Sections)
	}
	open, sDeg, eDeg := f.EffectiveOpenArc(f.Sections[0])
	if !open || sDeg != 180.0 || eDeg != 360.0 {
		t.Fatalf("EffectiveOpenArc default = (%v, %g, %g), want (true, 180, 360)", open, sDeg, eDeg)
	}
}
