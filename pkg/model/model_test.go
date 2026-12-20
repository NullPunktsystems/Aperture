package model

import (
	"encoding/json"
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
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

func TestRotationAndWallThicknessSync(t *testing.T) {
	// Euler XYZ rotation: +90 deg Roll (X) maps (0,1,0) -> (0,0,1)
	pRoll := RotatePointEulerDeg(math3d.Vec3{Y: 1}, math3d.Vec3{X: 90})
	if math.Abs(pRoll.X) > 1e-9 || math.Abs(pRoll.Y) > 1e-9 || math.Abs(pRoll.Z-1) > 1e-9 {
		t.Fatalf("Roll 90 deg of +Y = %+v, want (0,0,1)", pRoll)
	}
	// +90 deg Pitch (Y) maps (0,0,1) -> (1,0,0)
	pPitch := RotatePointEulerDeg(math3d.Vec3{Z: 1}, math3d.Vec3{Y: 90})
	if math.Abs(pPitch.X-1) > 1e-9 || math.Abs(pPitch.Y) > 1e-9 || math.Abs(pPitch.Z) > 1e-9 {
		t.Fatalf("Pitch 90 deg of +Z = %+v, want (1,0,0)", pPitch)
	}
	// +90 deg Yaw (Z) maps (1,0,0) -> (0,1,0)
	pYaw := RotatePointEulerDeg(math3d.Vec3{X: 1}, math3d.Vec3{Z: 90})
	if math.Abs(pYaw.X) > 1e-9 || math.Abs(pYaw.Y-1) > 1e-9 || math.Abs(pYaw.Z) > 1e-9 {
		t.Fatalf("Yaw 90 deg of +X = %+v, want (0,1,0)", pYaw)
	}

	// RotatedBBoxEulerDeg: 90 deg Yaw swaps X and Y half-extents.
	bb := RotatedBBoxEulerDeg(math3d.Vec3{X: 2, Y: 0, Z: 0}, math3d.Vec3{X: 2, Y: 0.5, Z: 0.25}, math3d.Vec3{Z: 90})
	if math.Abs((bb.Max.X-bb.Min.X)-1.0) > 1e-6 || math.Abs((bb.Max.Y-bb.Min.Y)-4.0) > 1e-6 {
		t.Fatalf("RotatedBBoxEulerDeg 90 deg yaw dims = (%.3f, %.3f), want (1.0, 4.0)", bb.Max.X-bb.Min.X, bb.Max.Y-bb.Min.Y)
	}

	// Angle normalization wraps cleanly into [-180, +180].
	if got := NormalizeAngleDeg(270); math.Abs(got-(-90)) > 1e-9 {
		t.Fatalf("NormalizeAngleDeg(270) = %v, want -90", got)
	}
	if got := NormalizeAngleDeg(math.NaN()); got != 0 {
		t.Fatalf("NormalizeAngleDeg(NaN) = %v, want 0", got)
	}

	// Fuselage / Wing / Nacelle thickness helpers sync mm <-> m.
	var f FuselageSpec
	f.SetWallThicknessMM(12.5)
	if math.Abs(f.SkinThicknessMM-12.5) > 1e-9 || math.Abs(f.ShellThicknessM-0.0125) > 1e-9 || math.Abs(f.EffectiveWallThicknessMM()-12.5) > 1e-9 {
		t.Fatalf("FuselageSpec.SetWallThicknessMM(12.5): skin=%g shell=%g eff=%g", f.SkinThicknessMM, f.ShellThicknessM, f.EffectiveWallThicknessMM())
	}
	var w WingSpec
	w.SetSkinThicknessMM(6.0)
	if math.Abs(w.EffectiveSkinThicknessMM()-6.0) > 1e-9 {
		t.Fatalf("WingSpec.EffectiveSkinThicknessMM() = %g, want 6.0", w.EffectiveSkinThicknessMM())
	}
	var n NacelleSpec
	n.SetWallThicknessMM(18.0)
	if math.Abs(n.ShellThicknessM-0.018) > 1e-9 || math.Abs(n.EffectiveWallThicknessMM()-18.0) > 1e-9 {
		t.Fatalf("NacelleSpec.SetWallThicknessMM(18.0): shell=%g eff=%g", n.ShellThicknessM, n.EffectiveWallThicknessMM())
	}
}

func TestLegacyCanopiesJSONIgnoredAndBlankModelEmpty(t *testing.T) {
	t.Parallel()

	var blank AircraftModel
	if len(blank.Geometry.Fuselages) != 0 || len(blank.Geometry.Wings) != 0 ||
		len(blank.Geometry.Nacelles) != 0 || len(blank.Geometry.Stores) != 0 ||
		len(blank.MassItems) != 0 {
		t.Fatalf("blank AircraftModel must start completely empty: %+v", blank.Geometry)
	}

	raw := `{
		"schema": "aperture.aircraft.v1",
		"meta": {"id": "legacy_canopy_doc", "name": "Legacy Canopy"},
		"canopies": [{"id": "root_canopy", "height": 0.5}],
		"geometry": {
			"canopies": [
				{"id": "legacy_bubble", "name": "Bubble Canopy", "length": 2.1}
			],
			"fuselages": [
				{
					"id": "fus_main",
					"name": "Main Fuselage",
					"role": "fuselage",
					"sections": [
						{"station_x": 0.0, "width": 0.2, "height": 0.2, "shape": "ellipse"},
						{"station_x": 4.0, "width": 1.0, "height": 1.0, "shape": "ellipse"}
					]
				}
			]
		}
	}`
	var decoded AircraftModel
	if err := json.Unmarshal([]byte(raw), &decoded); err != nil {
		t.Fatalf("unmarshal legacy canopies JSON failed: %v", err)
	}
	if len(decoded.Geometry.Fuselages) != 1 || decoded.Geometry.Fuselages[0].ID != "fus_main" {
		t.Fatalf("unexpected decoded fuselages: %+v", decoded.Geometry.Fuselages)
	}
	if decoded.Geometry.Fuselages[0].IsCanopy() {
		t.Fatal("main fuselage must not be classified as canopy")
	}
}
