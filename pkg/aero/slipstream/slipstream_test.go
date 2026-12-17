package slipstream

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestBlownWingLiftIncreaseWithPositiveThrust(t *testing.T) {
	mesh := l2.BuildPlanformMesh("Rect-Blown-AR6", 12.0, 16, 4,
		func(eta float64) float64 { return 2.0 },
		func(eta float64) float64 { return 0.0 },
	)
	alpha := 5.0 * math.Pi / 180.0

	resZero, err := Solve(context.Background(), mesh, Config{
		VInfMS:  45.0,
		RhoKgM3: 1.225,
		Alpha:   alpha,
		Rotors: []RotorSpec{
			{ID: "prop_L", DiskCenterCAD: math3d.Vec3{X: -0.9, Y: -3.0, Z: 0}, RadiusM: 1.1, ThrustN: 0},
			{ID: "prop_R", DiskCenterCAD: math3d.Vec3{X: -0.9, Y: +3.0, Z: 0}, RadiusM: 1.1, ThrustN: 0},
		},
	})
	if err != nil {
		t.Fatalf("Solve T=0: %v", err)
	}
	if math.Abs(resZero.DeltaCL) > 1e-12 {
		t.Fatalf("expected zero DeltaCL at T=0, got %.6e", resZero.DeltaCL)
	}

	resBlown, err := Solve(context.Background(), mesh, Config{
		VInfMS:  45.0,
		RhoKgM3: 1.225,
		Alpha:   alpha,
		Rotors: []RotorSpec{
			{ID: "prop_L", DiskCenterCAD: math3d.Vec3{X: -0.9, Y: -3.0, Z: 0}, RadiusM: 1.1, ThrustN: 3200},
			{ID: "prop_R", DiskCenterCAD: math3d.Vec3{X: -0.9, Y: +3.0, Z: 0}, RadiusM: 1.1, ThrustN: 3200},
		},
	})
	if err != nil {
		t.Fatalf("Solve T>0: %v", err)
	}
	t.Logf("Blown wing: unblown CL=%.4f -> blown CL=%.4f (dCL=+%.4f, dCDi=%+.5f, dCD0_scrub=+%.5f)",
		resBlown.UnblownCL, resBlown.CL, resBlown.DeltaCL, resBlown.DeltaCDi, resBlown.DeltaCD0Scrub)

	if !(resBlown.CL > resZero.CL*1.08 && resBlown.DeltaCL > 0.03) {
		t.Fatalf("expected blown CL > 1.08 * unblown CL, got blown=%.4f unblown=%.4f", resBlown.CL, resZero.CL)
	}
	if !(resBlown.DeltaCD0Scrub > 0) {
		t.Fatalf("expected positive scrubbing drag increment, got %.6e", resBlown.DeltaCD0Scrub)
	}
}

func TestDEPMultiPropSpanwiseLiftRedistribution(t *testing.T) {
	// 6-rotor Distributed Electric Propulsion (DEP) high-aspect-ratio wing (14 m span).
	const span = 14.0
	mesh := l2.BuildPlanformMesh("DEP-6Rotor-AR10", span, 28, 3,
		func(eta float64) float64 { return 1.4 },
		func(eta float64) float64 { return 0.0 },
	)

	yStations := []float64{-5.2, -3.4, -1.6, 1.6, 3.4, 5.2}
	rotors := make([]RotorSpec, len(yStations))
	for i, y := range yStations {
		sense := 1
		if y < 0 {
			sense = -1
		}
		rotors[i] = RotorSpec{
			DiskCenterCAD: math3d.Vec3{X: -0.6, Y: y, Z: 0},
			RadiusM:       0.65,
			ThrustN:       900.0,
			RPM:           2600,
			RotationSense: sense,
		}
	}

	res, err := Solve(context.Background(), mesh, Config{
		VInfMS:  35.0,
		RhoKgM3: 1.225,
		Alpha:   6.0 * math.Pi / 180.0,
		Rotors:  rotors,
	})
	if err != nil {
		t.Fatalf("Solve DEP: %v", err)
	}

	if !(res.DeltaCL > 0.08) {
		t.Fatalf("expected substantial DEP lift augmentation dCL > 0.08, got %.4f", res.DeltaCL)
	}

	// Verify local Cl inside rotor slipstream centers exceeds unblown Cl at every rotor station,
	// and exceeds the unblown root gap (y ~ 0).
	var rootBoost float64
	boostedRotors := 0
	for i, y := range res.SpanLoad.Y {
		dCl := res.SpanLoad.Cl[i] - res.UnblownSpanLoad.Cl[i]
		if math.Abs(y) < 0.35 {
			if dCl > rootBoost {
				rootBoost = dCl
			}
		}
		for _, yr := range yStations {
			if math.Abs(y-yr) < 0.25 && dCl > 0.12 {
				boostedRotors++
			}
		}
	}
	if boostedRotors < len(yStations) {
		t.Fatalf("expected spanload lift peaks across all %d DEP rotor stations, matched %d", len(yStations), boostedRotors)
	}
	if !(rootBoost < 0.05) {
		t.Fatalf("expected unblown center fuselage gap (|y|<0.35) to have minimal direct boost, got dCl=%.4f", rootBoost)
	}
}

func TestCounterRotatingVsCoRotatingSwirlRollMoment(t *testing.T) {
	mesh := l2.BuildPlanformMesh("Twin-Swirl", 12.0, 20, 4,
		func(eta float64) float64 { return 1.8 },
		func(eta float64) float64 { return 0.0 },
	)

	// Co-rotating twin propellers (both sense = +1) must produce an asymmetric swirl roll moment.
	coRot, err := Solve(context.Background(), mesh, Config{
		VInfMS:  40.0,
		RhoKgM3: 1.225,
		Alpha:   4.0 * math.Pi / 180.0,
		Rotors: []RotorSpec{
			{ID: "L", DiskCenterCAD: math3d.Vec3{X: -0.8, Y: -3.2, Z: 0}, RadiusM: 1.05, ThrustN: 2400, TorqueNm: 680, RPM: 2200, RotationSense: +1},
			{ID: "R", DiskCenterCAD: math3d.Vec3{X: -0.8, Y: +3.2, Z: 0}, RadiusM: 1.05, ThrustN: 2400, TorqueNm: 680, RPM: 2200, RotationSense: +1},
		},
	})
	if err != nil {
		t.Fatalf("Solve co-rotating: %v", err)
	}

	// Counter-rotating symmetric twin propellers (+1 right, -1 left) must cancel swirl roll moment.
	counterRot, err := Solve(context.Background(), mesh, Config{
		VInfMS:  40.0,
		RhoKgM3: 1.225,
		Alpha:   4.0 * math.Pi / 180.0,
		Rotors: []RotorSpec{
			{ID: "L", DiskCenterCAD: math3d.Vec3{X: -0.8, Y: -3.2, Z: 0}, RadiusM: 1.05, ThrustN: 2400, TorqueNm: 680, RPM: 2200, RotationSense: -1},
			{ID: "R", DiskCenterCAD: math3d.Vec3{X: -0.8, Y: +3.2, Z: 0}, RadiusM: 1.05, ThrustN: 2400, TorqueNm: 680, RPM: 2200, RotationSense: +1},
		},
	})
	if err != nil {
		t.Fatalf("Solve counter-rotating: %v", err)
	}

	t.Logf("Swirl roll moment: co-rotating Cl=%+.6f (%.1f N*m), counter-rotating Cl=%+.6e (%.4f N*m)",
		coRot.DeltaClSwirl, coRot.RollMomentNm, counterRot.DeltaClSwirl, counterRot.RollMomentNm)

	if math.Abs(coRot.DeltaClSwirl) < 1e-4 {
		t.Fatalf("expected non-zero asymmetric swirl roll moment for co-rotating props, got %.6e", coRot.DeltaClSwirl)
	}
	if math.Abs(counterRot.DeltaClSwirl) > 1e-10 {
		t.Fatalf("expected counter-rotating swirl roll moment cancellation, got %.6e", counterRot.DeltaClSwirl)
	}
}

func TestZeroAirspeedHoverLimitFiniteGuard(t *testing.T) {
	mesh := l2.BuildPlanformMesh("Hover-Test", 10.0, 10, 2,
		func(eta float64) float64 { return 1.5 },
		func(eta float64) float64 { return 0.0 },
	)
	// Tilt wing normals aft (+X, positive incidence / TE-down flap in CAD +X aft, +Z up).
	for i := range mesh.Panels {
		mesh.Panels[i].Normal = math3d.Vec3{X: 0.25, Y: 0, Z: 0.9682458}.Normalized()
	}

	// Case A: V_inf = 0, Thrust > 0 (static hover / blown-wing ground run).
	resHover, err := Solve(context.Background(), mesh, Config{
		VInfMS:  0.0,
		RhoKgM3: 1.225,
		Alpha:   0.0,
		Rotors: []RotorSpec{
			{DiskCenterCAD: math3d.Vec3{X: -0.5, Y: -2.0, Z: 0}, RadiusM: 0.9, ThrustN: 1800, TorqueNm: 320, RPM: 2400, RotationSense: -1},
			{DiskCenterCAD: math3d.Vec3{X: -0.5, Y: +2.0, Z: 0}, RadiusM: 0.9, ThrustN: 1800, TorqueNm: 320, RPM: 2400, RotationSense: +1},
		},
	})
	if err != nil {
		t.Fatalf("Solve V_inf=0 T>0: %v", err)
	}
	for name, val := range map[string]float64{
		"CL": resHover.CL, "CDi": resHover.CDi, "DeltaCD0Scrub": resHover.DeltaCD0Scrub,
		"Cl": resHover.Cl, "Cm": resHover.Cm, "Cn": resHover.Cn, "LiftN": resHover.LiftN,
	} {
		if math.IsNaN(val) || math.IsInf(val, 0) {
			t.Fatalf("non-finite %s in V_inf=0 hover limit: %v", name, val)
		}
	}
	if !(resHover.LiftN > 100.0) {
		t.Fatalf("expected positive static blown-wing lift force [N] on tilted wing, got %.2f N", resHover.LiftN)
	}

	// Case B: V_inf = 0 AND Thrust = 0 (completely dead air).
	resDead, err := Solve(context.Background(), mesh, Config{
		VInfMS: 0.0,
		Rotors: []RotorSpec{{RadiusM: 0.9, ThrustN: 0}},
	})
	if err != nil {
		t.Fatalf("Solve V_inf=0 T=0: %v", err)
	}
	if math.IsNaN(resDead.CL) || math.IsInf(resDead.CL, 0) || resDead.CL != 0 {
		t.Fatalf("expected clean 0 CL in dead-air limit, got %v", resDead.CL)
	}

	// Verify slipstream contraction approaches R/sqrt(2) far downstream in hover.
	rsFar := SlipstreamRadiusAt(1.0, 0.0, 12.0, 1000.0)
	if math.Abs(rsFar-1.0/math.Sqrt2) > 1e-3 {
		t.Fatalf("hover asymptotic slipstream contraction = %.4f, want %.4f (1/sqrt(2))", rsFar, 1.0/math.Sqrt2)
	}
}
