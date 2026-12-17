package gear_test

import (
	"errors"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	coremesh "github.com/NullPunktsystems/Gongjang-core/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertValidWatertightMesh(t *testing.T, label string, m *coremesh.PanelMesh) {
	t.Helper()
	if m == nil {
		t.Fatalf("%s: nil mesh", label)
	}
	if len(m.Vertices) == 0 || len(m.Faces) == 0 {
		t.Fatalf("%s: empty mesh (verts=%d, faces=%d)", label, len(m.Vertices), len(m.Faces))
	}
	for i, v := range m.Vertices {
		if !v.IsFinite() {
			t.Fatalf("%s: non-finite vertex[%d] = %+v", label, i, v)
		}
	}
	for i, n := range m.Normals {
		if !n.IsFinite() || n.Norm() < 0.99 {
			t.Fatalf("%s: invalid unit normal[%d] = %+v (norm=%.6f)", label, i, n, n.Norm())
		}
		if !m.FaceIsTri[i] {
			t.Fatalf("%s: face[%d] is not a triangle", label, i)
		}
		if math.IsNaN(m.Areas[i]) || math.IsInf(m.Areas[i], 0) || m.Areas[i] <= 0 {
			t.Fatalf("%s: non-positive face area[%d] = %e", label, i, m.Areas[i])
		}
	}
	if !m.IsWatertight() {
		t.Fatalf("%s: mesh is not 2-manifold watertight", label)
	}
	vol := coremesh.ComputeLoftEnclosedVolume(m)
	if math.IsNaN(vol) || vol <= 0 {
		t.Fatalf("%s: expected positive enclosed volume, got %e", label, vol)
	}
}

func TestBuildGearMeshAllArrangementsWatertight(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		cfg  gear.GearSystemConfig
	}{
		{
			name: "tricycle_with_bays",
			cfg: func() gear.GearSystemConfig {
				c := gear.DefaultTricycleConfig()
				c.IncludeBayBoxesInMesh = true
				return c
			}(),
		},
		{
			name: "taildragger_unfaired",
			cfg:  gear.DefaultTaildraggerConfig(false),
		},
		{
			name: "taildragger_wheel_pants",
			cfg:  gear.DefaultTaildraggerConfig(true),
		},
		{
			name: "quadricycle_dual_wheel_bogie",
			cfg:  gear.DefaultQuadricycleConfig(),
		},
		{
			name: "skid_rotorcraft",
			cfg:  gear.DefaultSkidConfig(),
		},
		{
			name: "tandem_four_wheel_bogie",
			cfg: func() gear.GearSystemConfig {
				c := gear.DefaultTricycleConfig()
				c.Assemblies[1].Wheel.Bogie = gear.BogieSpec{WheelsPerAxle: 2, TandemAxles: 2}
				c.Assemblies[2].Wheel.Bogie = gear.BogieSpec{WheelsPerAxle: 2, TandemAxles: 2}
				return c
			}(),
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			for _, u := range []float64{0.0, 0.5, 1.0} {
				m, err := gear.BuildGearMesh(tc.cfg, u)
				if err != nil {
					t.Fatalf("BuildGearMesh(u=%.2f): %v", u, err)
				}
				assertValidWatertightMesh(t, tc.name, m)
			}
		})
	}
}

func TestBayStowageContainmentPassAndProtrusionFail(t *testing.T) {
	t.Parallel()
	cfg := gear.DefaultTricycleConfig()
	rep, err := gear.EvaluateBayStowage(cfg)
	if err != nil {
		t.Fatalf("EvaluateBayStowage: %v", err)
	}
	if len(rep.Checks) != 3 {
		t.Fatalf("expected 3 bay checks, got %d", len(rep.Checks))
	}
	if !rep.AllContained || rep.MinClearanceMargin <= 0 {
		t.Fatalf("expected DefaultTricycleConfig to fit inside all wheel bays, got AllContained=%v minMargin=%.4f checks=%+v",
			rep.AllContained, rep.MinClearanceMargin, rep.Checks)
	}

	// Shrink nose bay X bound so retracted nose tire protrudes forward.
	tightCfg := gear.DefaultTricycleConfig()
	nb := *tightCfg.Assemblies[0].Bay
	nb.Bounds.Min.X = 0.70
	tightCfg.Assemblies[0].Bay = &nb

	failRep, err := gear.EvaluateBayStowage(tightCfg)
	if err != nil {
		t.Fatalf("EvaluateBayStowage(tight): %v", err)
	}
	if failRep.AllContained || failRep.Checks[0].Contained || failRep.Checks[0].BayClearanceMarginM >= 0 {
		t.Fatalf("expected protruding nose gear to fail bay containment with negative margin, got %+v", failRep.Checks[0])
	}
}

func TestRetractionMassShiftAllDirectionsAndInertiaSanity(t *testing.T) {
	t.Parallel()
	mkSingleLeg := func(y float64, dir gear.RetractionDirection) gear.GearSystemConfig {
		role := gear.RoleRightMain
		if y < 0 {
			role = gear.RoleLeftMain
		}
		return gear.GearSystemConfig{
			Arrangement: gear.ArrangementTricycle,
			Assemblies: []gear.AssemblyConfig{
				{
					ID:                  "test_leg",
					Role:                role,
					AttachCAD:           math3d.Vec3{X: 3.0, Y: y, Z: -0.2},
					UncompressedLengthM: 0.80,
					StaticStrokeM:       0.10,
					MaxStrokeM:          0.22,
					StrutDiameterM:      0.10,
					MassKg:              50.0,
					Wheel:               gear.WheelSpec{TireDiameterM: 0.50, TireWidthM: 0.16},
					Retraction:          gear.RetractionSpec{Direction: dir, MaxAngleDeg: 90.0},
				},
			},
		}
	}

	airInertia := math3d.Mat3{
		1200, 0, 0,
		0, 2800, 0,
		0, 0, 3600,
	}
	airCG := math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.0}

	fwdShift, err := gear.ComputeRetractionMassShift(mkSingleLeg(1.2, gear.RetractForward), 950.0, airCG, airInertia)
	if err != nil {
		t.Fatalf("forward shift: %v", err)
	}
	if fwdShift.GearCGDeltaCAD.X >= -0.35 || fwdShift.GearCGDeltaCAD.Z <= 0.35 {
		t.Fatalf("expected forward retraction to move CG -X and +Z, got %+v", fwdShift.GearCGDeltaCAD)
	}
	if fwdShift.CoupledCGDeltaCAD.X >= 0 {
		t.Fatalf("expected coupled aircraft CG to shift forward (-X), got %+v", fwdShift.CoupledCGDeltaCAD)
	}

	aftShift, err := gear.ComputeRetractionMassShift(mkSingleLeg(1.2, gear.RetractAft), 950.0, airCG, airInertia)
	if err != nil {
		t.Fatalf("aft shift: %v", err)
	}
	if aftShift.GearCGDeltaCAD.X <= 0.35 || aftShift.GearCGDeltaCAD.Z <= 0.35 {
		t.Fatalf("expected aft retraction to move CG +X and +Z, got %+v", aftShift.GearCGDeltaCAD)
	}

	inbRight, err := gear.ComputeRetractionMassShift(mkSingleLeg(1.5, gear.RetractInboard), 950.0, airCG, airInertia)
	if err != nil {
		t.Fatalf("inboard right: %v", err)
	}
	if inbRight.GearCGDeltaCAD.Y >= -0.35 {
		t.Fatalf("expected right main inboard retraction to move Y inward (-Y), got %+v", inbRight.GearCGDeltaCAD)
	}

	inbLeft, err := gear.ComputeRetractionMassShift(mkSingleLeg(-1.5, gear.RetractInboard), 950.0, airCG, airInertia)
	if err != nil {
		t.Fatalf("inboard left: %v", err)
	}
	if inbLeft.GearCGDeltaCAD.Y <= 0.35 {
		t.Fatalf("expected left main inboard retraction to move Y inward (+Y), got %+v", inbLeft.GearCGDeltaCAD)
	}

	outRight, err := gear.ComputeRetractionMassShift(mkSingleLeg(1.5, gear.RetractOutboard), 950.0, airCG, airInertia)
	if err != nil {
		t.Fatalf("outboard right: %v", err)
	}
	if outRight.GearCGDeltaCAD.Y <= 0.35 {
		t.Fatalf("expected right main outboard retraction to move Y outward (+Y), got %+v", outRight.GearCGDeltaCAD)
	}

	// Full bilateral inboard retraction must decrease roll inertia Ixx (mass moves closer to centerline & Z_cg).
	tri := gear.DefaultTricycleConfig()
	triShift, err := gear.ComputeRetractionMassShift(tri, 1100.0, math3d.Vec3{X: 3.7, Y: 0, Z: 0.05}, airInertia)
	if err != nil {
		t.Fatalf("tricycle shift: %v", err)
	}
	if triShift.RetractedInertiaCG.At(0, 0) >= triShift.DeployedInertiaCG.At(0, 0) {
		t.Fatalf("expected inboard+upward retraction to reduce roll inertia Ixx (ret=%.2f vs dep=%.2f)",
			triShift.RetractedInertiaCG.At(0, 0), triShift.DeployedInertiaCG.At(0, 0))
	}
	// Verify 3x3 inertia symmetry and positive diagonal moments.
	for _, mat := range []math3d.Mat3{triShift.DeployedInertiaCG, triShift.RetractedInertiaCG} {
		for r := 0; r < 3; r++ {
			if mat.At(r, r) <= 0 {
				t.Fatalf("non-positive diagonal inertia I[%d,%d]=%.4f", r, r, mat.At(r, r))
			}
			for c := r + 1; c < 3; c++ {
				if math.Abs(mat.At(r, c)-mat.At(c, r)) > 1e-9 {
					t.Fatalf("asymmetric inertia I[%d,%d]=%.6f != I[%d,%d]=%.6f", r, c, mat.At(r, c), c, r, mat.At(c, r))
				}
			}
		}
	}
}

func TestGroundHandlingBridgePassAndOleoStrikeFail(t *testing.T) {
	t.Parallel()
	tri := gear.DefaultTricycleConfig()
	airframe := gear.AirframeGroundState{
		AirframeDryMassKg:    1050.0,
		AirframeCGCAD:        math3d.Vec3{X: 3.68, Y: 0, Z: 0.05},
		CoupleGearMassIntoCG: true,
		TailStrikePointCAD:   math3d.Vec3{X: 8.20, Y: 0, Z: -0.22},
		HasTailStrikePoint:   true,
	}
	prop := gear.PropellerArcSpec{
		HubCAD:            math3d.Vec3{X: 0.45, Y: 0, Z: 0.02},
		RadiusM:           0.88,
		MinPropClearanceM: 0.18,
	}

	rep, err := gear.EvaluateGearGroundHandling(tri, airframe, prop)
	if err != nil {
		t.Fatalf("EvaluateGearGroundHandling: %v", err)
	}
	if !rep.Pass || !rep.StaticReport.Pass {
		t.Fatalf("expected healthy tricycle gear to pass ground handling, got checks=%+v", rep.StaticReport.Checks)
	}
	if rep.CompressedPropClearanceM >= rep.StaticReport.PropClearanceM {
		t.Fatalf("expected compressed oleo prop clearance (%.3f m) < static clearance (%.3f m)",
			rep.CompressedPropClearanceM, rep.StaticReport.PropClearanceM)
	}

	// Oversized propeller that clears statically by 18.5 cm (> 18 cm) should pass if oleo margin holds,
	// whereas a propeller that clears statically with tiny MinPropClearanceM override or hits ground
	// under MaxStrokeM compression must trigger GEAR-006 failure!
	strikeProp := gear.PropellerArcSpec{
		HubCAD:            math3d.Vec3{X: 0.45, Y: 0, Z: 0.02},
		RadiusM:           1.14, // Static groundZ ~ -1.22 -> static clearance ~ 0.10 m, compressed ~ -0.04 m (strikes runway!)
		MinPropClearanceM: 0.08, // Static passes 0.08 m override, but bottomed-out oleo strikes!
	}
	failRep, err := gear.EvaluateGearGroundHandling(tri, airframe, strikeProp)
	if err != nil {
		t.Fatalf("EvaluateGearGroundHandling(strike): %v", err)
	}
	if failRep.Pass || failRep.CompressedPropClearanceM >= 0.02 {
		t.Fatalf("expected oleo-compressed prop strike to fail report, got Pass=%v compressedClearance=%.3f",
			failRep.Pass, failRep.CompressedPropClearanceM)
	}

	// Taildragger and Skid configurations also bridge cleanly into EvaluateGroundHandling.
	td := gear.DefaultTaildraggerConfig(true)
	tdAir := gear.AirframeGroundState{
		AirframeDryMassKg: 720.0,
		AirframeCGCAD:     math3d.Vec3{X: 2.30, Y: 0, Z: 0.05},
	}
	tdRep, err := gear.EvaluateGearGroundHandling(td, tdAir, gear.PropellerArcSpec{})
	if err != nil {
		t.Fatalf("taildragger ground handling: %v", err)
	}
	if !tdRep.Pass {
		t.Fatalf("expected default taildragger to pass ground handling: %+v", tdRep.StaticReport.Checks)
	}

	sk := gear.DefaultSkidConfig()
	skAir := gear.AirframeGroundState{
		AirframeDryMassKg: 580.0,
		AirframeCGCAD:     math3d.Vec3{X: 2.85, Y: 0, Z: -0.10},
	}
	skRep, err := gear.EvaluateGearGroundHandling(sk, skAir, gear.PropellerArcSpec{})
	if err != nil {
		t.Fatalf("skid ground handling: %v", err)
	}
	if !skRep.Pass {
		t.Fatalf("expected default skid gear to pass ground handling: %+v", skRep.StaticReport.Checks)
	}
}

func TestGearFiniteGuards(t *testing.T) {
	t.Parallel()
	cfg := gear.DefaultTricycleConfig()
	if _, err := gear.BuildGearMesh(cfg, math.NaN()); !errors.Is(err, gear.ErrInvalidGearConfig) {
		t.Fatalf("expected ErrInvalidGearConfig on NaN deployFrac, got %v", err)
	}
	if _, err := gear.BuildGearMesh(cfg, 1.2); !errors.Is(err, gear.ErrInvalidGearConfig) {
		t.Fatalf("expected ErrInvalidGearConfig on deployFrac > 1, got %v", err)
	}
	bad := gear.DefaultTricycleConfig()
	bad.Assemblies[0].StrutDiameterM = -0.1
	if _, err := gear.BuildGearMesh(bad, 1.0); !errors.Is(err, gear.ErrInvalidGearConfig) {
		t.Fatalf("expected ErrInvalidGearConfig on negative diameter, got %v", err)
	}
}
