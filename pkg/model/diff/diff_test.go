package diff

import (
	"context"
	"encoding/json"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildTestTransportModel() *model.AircraftModel {
	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "uav_survey_mk1",
			Name:           "Survey UAV Mk1",
			Classification: "uav",
		},
		Ref: model.ReferenceGeom{
			SRef:   2.40,
			BRef:   4.00,
			CRef:   0.60,
			MRCCAD: math3d.Vec3{X: 1.15, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:              "fuse_main",
					Name:            "Main Fuselage",
					Role:            "fuselage",
					OriginCAD:       math3d.Vec3{X: 0, Y: 0, Z: 0},
					SkinThicknessMM: 2.0,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.06, Height: 0.06, Shape: "ellipse"},
						{StationX: 0.6, Width: 0.36, Height: 0.38, Shape: "ellipse"},
						{StationX: 2.0, Width: 0.34, Height: 0.34, Shape: "ellipse"},
						{StationX: 3.0, Width: 0.10, Height: 0.10, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:              "wing_main",
					Name:            "Main Wing",
					Role:            "main_wing",
					Symmetric:       true,
					OriginCAD:       math3d.Vec3{X: 1.00, Y: 0, Z: 0.05},
					Incidence:       2.0 * math.Pi / 180.0,
					SkinThicknessMM: 1.6,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.70, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
						{SpanY: 2.0, Chord: 0.50, SweepRad: 4.0 * math.Pi / 180.0, Dihedral: 2.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
					},
				},
				{
					ID:              "tail_h",
					Name:            "Horizontal Stabilizer",
					Role:            "hstab",
					Symmetric:       true,
					OriginCAD:       math3d.Vec3{X: 2.65, Y: 0, Z: 0.08},
					Incidence:       -1.0 * math.Pi / 180.0,
					SkinThicknessMM: 1.2,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.35, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012", ThickMax: 0.12}},
						{SpanY: 0.65, Chord: 0.25, SweepRad: 6.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012", ThickMax: 0.12}},
					},
				},
				{
					ID:              "fin_v",
					Name:            "Vertical Fin",
					Role:            "vstab",
					Symmetric:       false,
					OriginCAD:       math3d.Vec3{X: 2.60, Y: 0, Z: 0.10},
					SkinThicknessMM: 1.2,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.38, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012", ThickMax: 0.12}},
						{SpanY: 0.50, Chord: 0.22, SweepRad: 12.0 * math.Pi / 180.0, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012", ThickMax: 0.12}},
					},
				},
			},
		},
		MassItems: []model.MassItem{
			{ID: "battery_fwd", Name: "Forward Battery Pack", Category: "systems", MassKg: 8.0, CGCAD: math3d.Vec3{X: 0.85, Y: 0, Z: 0}},
			{ID: "payload_bay", Name: "Optical Survey Payload", Category: "payload", MassKg: 5.0, CGCAD: math3d.Vec3{X: 1.20, Y: 0, Z: -0.05}},
		},
		Propulsion: []model.PropulsionSpec{
			{ID: "prop_electric", Name: "Tail Pusher Electric", Type: "electric", Count: 1, ThrustPointCAD: math3d.Vec3{X: 3.0, Y: 0, Z: 0}, MaxThrustN: 180.0, PowerW: 12000},
		},
		Structure: model.StructureSpec{
			NLimitPos:    4.5,
			NLimitNeg:    -2.0,
			SafetyFactor: 1.5,
			MaterialSpec: "AMS-4045 (7075-T6)",
		},
	}
	_ = ac.Finalize()
	return ac
}

func TestCompareModelsPerturbationAndGhostOverlay(t *testing.T) {
	revA := buildTestTransportModel()
	revB, err := revA.Clone()
	if err != nil {
		t.Fatalf("clone baseline: %v", err)
	}

	// Perturb revB:
	// 1. Add aft ballast mass (+6 kg at X = 2.40 m, aft of baseline CG ~1.1-1.3 m) -> +dMass, +dX_CG (aft), -dStaticMargin.
	revB.MassItems = append(revB.MassItems, model.MassItem{
		ID:       "aft_telemetry_pack",
		Name:     "Aft Telemetry Unit",
		Category: "systems",
		MassKg:   6.0,
		CGCAD:    math3d.Vec3{X: 2.40, Y: 0.04, Z: 0.02},
	})
	// 2. Increase main wing span from 2.0 m semi-span to 2.5 m semi-span ( higher AR & wetted area -> +dWettedArea, +d(L/D) ).
	revB.Geometry.Wings[0].Sections[1].SpanY = 2.50
	revB.Ref.BRef = 5.00
	revB.Ref.SRef = 3.00
	// 3. Change structural material.
	revB.Structure.MaterialSpec = "Toray T800S/3900-2 CFRP"
	if err := revB.Finalize(); err != nil {
		t.Fatalf("finalize candidate: %v", err)
	}

	hwA := &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{
			{
				ID: "imu_main", CatalogID: "sensor_imu_civil_6dof", Name: "Primary IMU",
				Category: hardware.CategoryAvionics, Mount: hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 0.70, Y: 0, Z: 0},
				LengthM:     0.06, WidthM: 0.05, HeightM: 0.03, DryMassKg: 0.12,
			},
		},
	}
	hwB := &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items:        nil, // Removed primary IMU in candidate
	}

	rep, err := CompareModels(context.Background(), revA, revB, Options{
		CruiseMach:     0.25,
		CruiseAltM:     1500,
		CruiseAlphaDeg: 4.0,
		HardwareA:      hwA,
		HardwareB:      hwB,
	})
	if err != nil {
		t.Fatalf("CompareModels failed: %v", err)
	}

	if rep.Identical {
		t.Fatalf("expected non-identical diff report")
	}
	if rep.AddedCount != 1 || rep.RemovedCount != 1 || rep.ModifiedCnt < 2 {
		t.Fatalf("unexpected change counts: added=%d removed=%d modified=%d", rep.AddedCount, rep.RemovedCount, rep.ModifiedCnt)
	}

	// Verify exact engineering delta signs and magnitudes:
	// +6 kg added mass + wider wing OML shell mass - 0.12 kg removed IMU => dMass > 5.88 kg.
	if rep.Deltas.DMassKg <= 5.88 {
		t.Errorf("expected DMassKg > 5.88 kg, got %.4f kg", rep.Deltas.DMassKg)
	}
	// Aft mass at X = 2.40 m shifts X_CG aft (+X).
	if rep.Deltas.DXCGM <= 0.15 {
		t.Errorf("expected aft CG shift DXCGM > 0.15 m, got %.4f m", rep.Deltas.DXCGM)
	}
	// Aft CG shift reduces longitudinal static margin (dSM < 0).
	if rep.Deltas.DStaticMarginFrac >= -0.05 || rep.Deltas.DStaticMarginPct >= -5.0 {
		t.Errorf("expected negative static margin delta from aft CG shift, got frac=%.4f pct=%.2f%%",
			rep.Deltas.DStaticMarginFrac, rep.Deltas.DStaticMarginPct)
	}
	// Extending semi-span by +0.5 m per side increases wetted area and aspect-ratio cruise L/D.
	if rep.Deltas.DWettedAreaM2 <= 0.5 {
		t.Errorf("expected DWettedAreaM2 > 0.5 m^2, got %.4f", rep.Deltas.DWettedAreaM2)
	}
	if rep.Deltas.DLD <= 0 {
		t.Errorf("expected positive DLD from higher aspect ratio wing, got %.4f (base=%.3f cand=%.3f)",
			rep.Deltas.DLD, rep.Baseline.LD, rep.Candidate.LD)
	}

	// Verify 3D Ghost Overlay meshes & displacement descriptors.
	if rep.Ghost.BaselineGhostMesh.VertexCount() == 0 || rep.Ghost.BaselineGhostMesh.TriangleCount() == 0 || rep.Ghost.BaselineGhostMesh.EdgeCount() == 0 {
		t.Fatalf("baseline ghost mesh is empty: verts=%d tris=%d edges=%d",
			rep.Ghost.BaselineGhostMesh.VertexCount(), rep.Ghost.BaselineGhostMesh.TriangleCount(), rep.Ghost.BaselineGhostMesh.EdgeCount())
	}
	if rep.Ghost.CandidateMesh.VertexCount() == 0 || rep.Ghost.CandidateMesh.TriangleCount() == 0 {
		t.Fatalf("candidate ghost mesh is empty")
	}
	// Semi-span extended by 0.50 m along Y => max vertex displacement on wing_main must be ~0.50 m.
	foundWing := false
	for _, p := range rep.Ghost.Parts {
		if p.ID == "wing_main" {
			foundWing = true
			if !p.Changed {
				t.Errorf("expected wing_main ghost part marked changed")
			}
			if math.Abs(p.MaxVertexDispM-0.50) > 0.05 {
				t.Errorf("expected wing_main max vertex displacement ~0.50 m, got %.4f m", p.MaxVertexDispM)
			}
		}
	}
	if !foundWing {
		t.Errorf("wing_main missing from ghost overlay parts")
	}
	if len(rep.Ghost.ChangedPartIDs) < 2 {
		t.Errorf("expected changed part highlight IDs, got %v", rep.Ghost.ChangedPartIDs)
	}
}

func TestCompareSnapshotJSONBundleRoundTrip(t *testing.T) {
	revA := buildTestTransportModel()
	revB, err := revA.Clone()
	if err != nil {
		t.Fatal(err)
	}
	revB.Propulsion[0].MaxThrustN = 240.0
	_ = revB.Finalize()

	bundleA, err := json.Marshal(map[string]any{
		"schema":   "aperture.bundle.v1",
		"aircraft": revA,
	})
	if err != nil {
		t.Fatal(err)
	}
	rawB, err := json.Marshal(revB)
	if err != nil {
		t.Fatal(err)
	}

	rep, err := CompareSnapshotJSON(context.Background(), bundleA, rawB, Options{})
	if err != nil {
		t.Fatalf("CompareSnapshotJSON failed: %v", err)
	}
	if rep.Identical || rep.ModifiedCnt != 1 {
		t.Fatalf("expected 1 modified propulsor, got identical=%v modified=%d", rep.Identical, rep.ModifiedCnt)
	}
	if rep.Components[0].Category != "propulsor" || rep.Components[0].ID != "prop_electric" {
		t.Fatalf("unexpected changed component: %+v", rep.Components[0])
	}

	// Self-diff must be identical with zero deltas.
	sameRep, err := CompareSnapshotJSON(context.Background(), rawB, rawB, Options{})
	if err != nil {
		t.Fatalf("self CompareSnapshotJSON failed: %v", err)
	}
	if !sameRep.Identical || len(sameRep.Components) != 0 || sameRep.Deltas.DMassKg != 0 {
		t.Fatalf("expected identical self-diff, got %+v", sameRep)
	}
}
