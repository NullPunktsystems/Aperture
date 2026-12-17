package layout

import (
	"bytes"
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func sampleCivilAircraft() *model.AircraftModel {
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "civil-trainer-01",
			Name:           "Civil Trainer",
			Classification: "ga",
		},
		Ref: model.ReferenceGeom{
			SRef:   16.2,
			BRef:   10.8,
			CRef:   1.50,
			MRCCAD: math3d.Vec3{X: 2.50, Y: 0, Z: 0.05},
		},
		Structure: model.StructureSpec{
			NLimitPos:     3.8,
			NLimitNeg:     -1.52,
			SafetyFactor:  1.5,
			FrontSparFrac: 0.22,
			RearSparFrac:  0.66,
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:              "fus_main",
					Name:            "Main Fuselage",
					Role:            "fuselage",
					SkinThicknessMM: 2.0,
					Sections: []model.FuselageSection{
						{StationX: 0.0, CenterZ: 0.0, Width: 0.40, Height: 0.40, Shape: "ellipse"},
						{StationX: 1.5, CenterZ: 0.05, Width: 1.20, Height: 1.25, Shape: "ellipse"},
						{StationX: 3.5, CenterZ: 0.05, Width: 1.20, Height: 1.20, Shape: "ellipse"},
						{StationX: 6.5, CenterZ: 0.15, Width: 0.35, Height: 0.45, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:              "wing_main",
					Name:            "Main Wing",
					Role:            "main_wing",
					Symmetric:       true,
					OriginCAD:       math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.40},
					SkinThicknessMM: 1.5,
					Sections: []model.WingSection{
						{
							SpanY:   0.0,
							Chord:   1.60,
							Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"},
						},
						{
							SpanY:    5.4,
							Chord:    1.10,
							SweepRad: 0.04,
							Dihedral: 0.03,
							Airfoil:  model.AirfoilSpec{Type: "naca4", Code: "2412"},
						},
					},
				},
			},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "prop_nose",
				Name:           "Front Prop",
				Type:           "piston_prop",
				Count:          1,
				ThrustPointCAD: math3d.Vec3{X: -0.15, Y: 0, Z: 0.05},
				PropDiamM:      1.80,
				PropBlades:     2,
			},
		},
	}
	_ = m.Finalize()
	return m
}

func TestGenerateInternalStructureAndDXFSync(t *testing.T) {
	m := sampleCivilAircraft()
	cfg := DefaultStructureLayoutConfig()
	cfg.AuxSparFracs = []float64{0.44}
	cfg.RibSpacingM = 0.60
	cfg.BulkheadSpacingM = 0.80
	cfg.LighteningHoles = true

	st, err := GenerateInternalStructure(m, cfg)
	if err != nil {
		t.Fatalf("GenerateInternalStructure: %v", err)
	}

	// Symmetric wing with 3 spars (front, aux, rear) -> 6 spars total.
	if st.Summary.SparCount != 6 {
		t.Fatalf("SparCount = %d, want 6", st.Summary.SparCount)
	}
	if st.Summary.RibCount < 16 {
		t.Fatalf("RibCount = %d, expected >= 16 across symmetric 5.4 m wing", st.Summary.RibCount)
	}
	if st.Summary.BulkheadCount < 6 {
		t.Fatalf("BulkheadCount = %d, expected >= 6 across 6.5 m fuselage", st.Summary.BulkheadCount)
	}
	if st.Summary.StringerCount == 0 {
		t.Fatal("expected wing and fuselage stringers to be generated")
	}
	if st.Summary.LighteningHoleCount == 0 {
		t.Fatal("expected lightening holes in ribs and/or bulkheads")
	}
	if !isFinite(st.Summary.EstimatedMassKg) || st.Summary.EstimatedMassKg <= 0 {
		t.Fatalf("EstimatedMassKg = %v, want > 0 finite", st.Summary.EstimatedMassKg)
	}
	if st.Summary.MinWingboxDepthMM <= 0 || st.Summary.MaxWingboxDepthMM < st.Summary.MinWingboxDepthMM {
		t.Fatalf("invalid wingbox depth range: %.2f .. %.2f mm", st.Summary.MinWingboxDepthMM, st.Summary.MaxWingboxDepthMM)
	}

	// Verify 1:1 DXF sync plan and deterministic ASCII DXF output.
	plan, err := BuildDXFExportPlan(st)
	if err != nil {
		t.Fatalf("BuildDXFExportPlan: %v", err)
	}
	if plan.Units != "mm" || plan.Scale != "1:1" {
		t.Fatalf("plan units/scale = %q/%q, want mm/1:1", plan.Units, plan.Scale)
	}
	if len(plan.Parts) == 0 || plan.TotalContours == 0 || plan.TotalHoles == 0 {
		t.Fatalf("expected non-empty DXF parts/contours/holes, got parts=%d contours=%d holes=%d",
			len(plan.Parts), plan.TotalContours, plan.TotalHoles)
	}

	dxf1, err := RenderDXF1To1(plan)
	if err != nil {
		t.Fatalf("RenderDXF1To1: %v", err)
	}
	dxf2, err := RenderDXF1To1(plan)
	if err != nil {
		t.Fatalf("RenderDXF1To1 second call: %v", err)
	}
	if !bytes.Equal(dxf1, dxf2) {
		t.Fatal("RenderDXF1To1 is not deterministic")
	}
	txt := string(dxf1)
	for _, token := range []string{"$INSUNITS\n70\n4", "LWPOLYLINE", "OML", "SPAR_SLOT", "CIRCLE", "LIGHTENING_HOLE", "EOF"} {
		if !strings.Contains(txt, token) {
			t.Errorf("DXF missing expected token %q", token)
		}
	}
	if strings.Contains(txt, "NaN") || strings.Contains(txt, "Inf") {
		t.Fatal("DXF contains NaN or Inf")
	}
}

func TestCheckInternalPackaging_CleanAndViolations(t *testing.T) {
	m := sampleCivilAircraft()
	st, err := GenerateInternalStructure(m, DefaultStructureLayoutConfig())
	if err != nil {
		t.Fatalf("GenerateInternalStructure: %v", err)
	}

	// 1. Clean internal avionics box placed cleanly between bulkheads inside fuselage OML.
	// Find midpoint between two interior bulkheads.
	midX := 2.40
	if len(st.Bulkheads) >= 3 {
		midX = 0.5 * (st.Bulkheads[1].StationXM + st.Bulkheads[2].StationXM)
	}
	cleanHW := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:          "fc_1",
				Name:        "Flight Controller",
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: midX, Y: 0.0, Z: 0.05},
				LengthM:     0.12,
				WidthM:      0.10,
				HeightM:     0.06,
			},
		},
	}
	keepIn := ReferenceEnvelope{
		Name:      "Avionics Bay",
		Kind:      EnvelopeKeepIn,
		BoundsMin: math3d.Vec3{X: midX - 0.30, Y: -0.30, Z: -0.25},
		BoundsMax: math3d.Vec3{X: midX + 0.30, Y: 0.30, Z: 0.35},
	}
	keepOut := ReferenceEnvelope{
		Name:      "Control Linkage Corridor",
		Kind:      EnvelopeKeepOut,
		BoundsMin: math3d.Vec3{X: midX - 0.20, Y: 0.25, Z: -0.20},
		BoundsMax: math3d.Vec3{X: midX + 0.20, Y: 0.35, Z: 0.20},
	}

	cleanRep, err := CheckInternalPackaging(m, cleanHW, st, []ReferenceEnvelope{keepIn, keepOut}, DefaultPackagingCheckConfig())
	if err != nil {
		t.Fatalf("CheckInternalPackaging clean: %v", err)
	}
	if !cleanRep.Pass || cleanRep.ErrorCount != 0 {
		t.Fatalf("expected clean packaging to pass, got errors=%d findings=%+v", cleanRep.ErrorCount, cleanRep.Findings)
	}

	// 2. Deliberate violations: OML protrusion, spar clash, item clash, Keep-In breach, Keep-Out intrusion, NaN input.
	var sparCenter math3d.Vec3
	if len(st.Spars) > 0 {
		sparCenter = st.Spars[0].Bounds.Center()
	}
	badHW := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:          "protruding_box",
				Name:        "Oversize Battery",
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: midX, Y: 0.58, Z: 0.05}, // protrudes past fuselage half-width 0.60
				LengthM:     0.20,
				WidthM:      0.30,
				HeightM:     0.20,
			},
			{
				ID:          "spar_clash_box",
				Name:        "Wing Sensor",
				Mount:       hardware.MountInternal,
				PositionCAD: sparCenter,
				LengthM:     0.15,
				WidthM:      0.15,
				HeightM:     0.10,
			},
			{
				ID:          "clash_a",
				Name:        "Radio A",
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: midX, Y: 0.28, Z: 0.05}, // also intrudes into keepOut Y=[0.25, 0.35]
				LengthM:     0.12,
				WidthM:      0.12,
				HeightM:     0.08,
			},
			{
				ID:          "clash_b",
				Name:        "Radio B",
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: midX + 0.03, Y: 0.28, Z: 0.05},
				LengthM:     0.12,
				WidthM:      0.12,
				HeightM:     0.08,
			},
			{
				ID:          "nan_item",
				Name:        "Corrupt Item",
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: math.NaN(), Y: 0, Z: 0},
				LengthM:     0.10,
				WidthM:      0.10,
				HeightM:     0.10,
			},
		},
	}

	badRep, err := CheckInternalPackaging(m, badHW, st, []ReferenceEnvelope{keepIn, keepOut}, DefaultPackagingCheckConfig())
	if err != nil {
		t.Fatalf("CheckInternalPackaging bad: %v", err)
	}
	if badRep.Pass || badRep.ErrorCount < 5 {
		t.Fatalf("expected >= 5 errors, got pass=%v errors=%d findings=%+v", badRep.Pass, badRep.ErrorCount, badRep.Findings)
	}

	seenKinds := make(map[ViolationKind]bool)
	for _, f := range badRep.Findings {
		seenKinds[f.Kind] = true
	}
	for _, want := range []ViolationKind{
		ViolationProtrusion,
		ViolationStructureClash,
		ViolationItemClash,
		ViolationKeepInBreach,
		ViolationKeepOutIntrusion,
		ViolationInvalidInput,
	} {
		if !seenKinds[want] {
			t.Errorf("expected violation kind %q in findings, got %v", want, seenKinds)
		}
	}
}

func TestEvaluateGroundHandling_Tricycle(t *testing.T) {
	// Well-proportioned GA tricycle aircraft:
	// Nose gear at X=0.70, CG at X=2.45, Main gear at X=2.80 (wheelbase=2.10 m, nose load=0.35/2.10=16.67%)
	// Ground at Z=-1.10, CG at Z=0.05 -> CG height = 1.15 m
	// Tipback angle = atan2(0.35, 1.15) = 16.93 deg (>= 15 deg)
	// Half-track = 1.35 m -> Turnover angle well under 63 deg
	// Prop hub at Z=0.05, radius 0.85 m -> clearance = (0.05 - 0.85) - (-1.10) = 0.30 m (>= 0.18 m)
	cfg := LandingGearConfig{
		ConfigType:         GearTricycle,
		MainGearCAD:        math3d.Vec3{X: 2.80, Y: 1.35, Z: -1.10},
		AuxGearCAD:         math3d.Vec3{X: 0.70, Y: 0.0, Z: -1.10},
		CGCAD:              math3d.Vec3{X: 2.45, Y: 0.0, Z: 0.05},
		TailStrikePointCAD: math3d.Vec3{X: 6.40, Y: 0.0, Z: -0.15},
		HasTailStrikePoint: true,
		PropellerHubCAD:    math3d.Vec3{X: -0.15, Y: 0.0, Z: 0.05},
		PropellerRadiusM:   0.85,
	}

	rep, err := EvaluateGroundHandling(cfg)
	if err != nil {
		t.Fatalf("EvaluateGroundHandling tricycle: %v", err)
	}
	if !rep.Pass || rep.ErrorCount != 0 {
		t.Fatalf("expected tricycle to pass, got errors=%d checks=%+v", rep.ErrorCount, rep.Checks)
	}
	wantTip := math.Atan2(0.35, 1.15) * 180.0 / math.Pi
	if math.Abs(rep.TipbackAngleDeg-wantTip) > 1e-4 {
		t.Errorf("TipbackAngleDeg = %.4f, want %.4f", rep.TipbackAngleDeg, wantTip)
	}
	wantNosePct := (0.35 / 2.10) * 100.0
	if math.Abs(rep.AuxGearLoadPct-wantNosePct) > 1e-4 {
		t.Errorf("AuxGearLoadPct = %.4f, want %.4f", rep.AuxGearLoadPct, wantNosePct)
	}
	if math.Abs(rep.PropClearanceM-0.30) > 1e-6 {
		t.Errorf("PropClearanceM = %.4f, want 0.30", rep.PropClearanceM)
	}
	if rep.TurnoverAngleDeg >= 63.0 {
		t.Errorf("TurnoverAngleDeg = %.2f, expected < 63.0", rep.TurnoverAngleDeg)
	}

	// Now break tricycle: narrow track (turnover fail), aft CG (tipback fail), oversize prop (strike).
	bad := cfg
	bad.MainGearCAD.Y = 0.30
	bad.CGCAD.X = 2.75
	bad.PropellerRadiusM = 1.25
	badRep, err := EvaluateGroundHandling(bad)
	if err != nil {
		t.Fatalf("EvaluateGroundHandling bad tricycle: %v", err)
	}
	if badRep.Pass || badRep.ErrorCount < 3 {
		t.Fatalf("expected >= 3 tricycle failures, got pass=%v errors=%d checks=%+v", badRep.Pass, badRep.ErrorCount, badRep.Checks)
	}
}

func TestEvaluateGroundHandling_TaildraggerAndDerive(t *testing.T) {
	// Taildragger: main gear forward of CG, tailwheel aft.
	// Main at X=2.00, CG at X=2.40, Tailwheel at X=6.00 (wheelbase=4.00 m, tailwheel load=0.40/4.00=10.0%)
	// Ground at Z=-1.05, CG at Z=0.05 -> CG height = 1.10 m
	// Nose-over angle = atan2(0.40, 1.10) = 19.98 deg (>= 16 deg)
	cfg := LandingGearConfig{
		ConfigType:       GearTaildragger,
		MainGearCAD:      math3d.Vec3{X: 2.00, Y: 1.25, Z: -1.05},
		AuxGearCAD:       math3d.Vec3{X: 6.00, Y: 0.0, Z: -1.05},
		CGCAD:            math3d.Vec3{X: 2.40, Y: 0.0, Z: 0.05},
		PropellerHubCAD:  math3d.Vec3{X: -0.10, Y: 0.0, Z: 0.05},
		PropellerRadiusM: 0.80,
	}

	rep, err := EvaluateGroundHandling(cfg)
	if err != nil {
		t.Fatalf("EvaluateGroundHandling taildragger: %v", err)
	}
	if !rep.Pass || rep.ErrorCount != 0 {
		t.Fatalf("expected taildragger to pass, got errors=%d checks=%+v", rep.ErrorCount, rep.Checks)
	}
	if math.Abs(rep.AuxGearLoadPct-10.0) > 1e-4 {
		t.Errorf("Tailwheel load = %.4f%%, want 10.0%%", rep.AuxGearLoadPct)
	}
	if rep.TipbackAngleDeg < 19.0 {
		t.Errorf("Nose-over angle = %.2f deg, expected ~20.0 deg", rep.TipbackAngleDeg)
	}

	// Verify DeriveLandingGearConfig produces valid, evaluatable config for a model.
	m := sampleCivilAircraft()
	derived := DeriveLandingGearConfig(m, nil, m.Ref.MRCCAD)
	dRep, err := EvaluateGroundHandling(derived)
	if err != nil {
		t.Fatalf("EvaluateGroundHandling(derived): %v", err)
	}
	if !dRep.HasPropeller {
		t.Error("expected DeriveLandingGearConfig to detect propeller from PropulsionSpec")
	}

	// Non-finite guard.
	badFinite := cfg
	badFinite.CGCAD.X = math.Inf(1)
	if _, err := EvaluateGroundHandling(badFinite); err == nil {
		t.Error("expected error for non-finite CG")
	}
}
