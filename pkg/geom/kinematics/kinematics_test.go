package kinematics

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func sampleMainWingSpec() model.WingSpec {
	return model.WingSpec{
		ID:        "wing_main",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.2},
		Sections: []model.WingSection{
			{
				SpanY:     0.0,
				Chord:     2.2,
				SweepRad:  degToRad(18.0),
				SweepFrac: 0.25,
				Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2412"},
			},
			{
				SpanY:     6.0,
				Chord:     1.1,
				SweepRad:  degToRad(18.0),
				SweepFrac: 0.25,
				Airfoil:   model.AirfoilSpec{Type: "naca4", Code: "2412"},
			},
		},
	}
}

func assertSymmetricPositiveDefinite(t *testing.T, m math3d.Mat3, label string) {
	t.Helper()
	const symTol = 1e-9
	if math.Abs(m.At(0, 1)-m.At(1, 0)) > symTol ||
		math.Abs(m.At(0, 2)-m.At(2, 0)) > symTol ||
		math.Abs(m.At(1, 2)-m.At(2, 1)) > symTol {
		t.Fatalf("%s inertia tensor is not symmetric: %+v", label, m)
	}
	// Sylvester's criterion: leading principal minors > 0.
	m1 := m.At(0, 0)
	m2 := m.At(0, 0)*m.At(1, 1) - m.At(0, 1)*m.At(1, 0)
	m3 := m.Det()
	if !(m1 > 0 && m2 > 0 && m3 > 0) {
		t.Fatalf("%s inertia tensor is not positive-definite: minors=(%g, %g, %g), mat=%+v", label, m1, m2, m3, m)
	}
}

func TestKinematicsJointClampingPresetsRateAndChainComposition(t *testing.T) {
	joints := []Joint{
		{
			ID:               "shoulder_sweep",
			Name:             "Wing Shoulder Pivot",
			Kind:             RevoluteHinge,
			Origin:           math3d.Vec3{X: 2.0, Y: 1.0, Z: 0.0},
			Axis:             math3d.Vec3{X: 0, Y: 0, Z: 1},
			MinTravel:        0,
			MaxTravel:        90,
			MaxRatePerSec:    30,
			IntermediateFrac: 0.4,
		},
		{
			ID:        "elbow_slide",
			Name:      "Outboard Telescoping Actuator",
			ParentID:  "shoulder_sweep",
			Kind:      PrismaticActuator,
			Origin:    math3d.Vec3{X: 2.0, Y: 3.0, Z: 0.0},
			Axis:      math3d.Vec3{X: 0, Y: 1, Z: 0},
			MinTravel: -0.2,
			MaxTravel: 1.5,
		},
		{
			ID:                  "tip_helical",
			Name:                "Wingtip Helical Fold",
			ParentID:            "elbow_slide",
			Kind:                HelicalFold,
			Origin:              math3d.Vec3{X: 2.0, Y: 4.0, Z: 0.0},
			Axis:                math3d.Vec3{X: 1, Y: 0, Z: 0},
			MinTravel:           0,
			MaxTravel:           90,
			HelicalPitchMPerDeg: 0.002,
		},
		{
			ID:                 "sensor_gimbal",
			Name:               "2-Axis Gimbal",
			Kind:               Gimbal2Axis,
			Origin:             math3d.Vec3{X: 0.5, Y: 0.0, Z: -0.3},
			Axis:               math3d.Vec3{X: 0, Y: 0, Z: 1},
			SecondaryAxis:      math3d.Vec3{X: 0, Y: 1, Z: 0},
			MinTravel:          -45,
			MaxTravel:          45,
			MinSecondaryTravel: -30,
			MaxSecondaryTravel: 30,
		},
	}

	chain, err := NewKinematicChain(joints)
	if err != nil {
		t.Fatalf("NewKinematicChain: %v", err)
	}

	// Verify clamping outside [MinTravel, MaxTravel] and rate slewing.
	j0, _ := chain.JointByID("shoulder_sweep")
	clamped := j0.ClampValue(JointValue{Primary: 145})
	if clamped.Primary != 90 {
		t.Fatalf("expected clamped max 90, got %v", clamped.Primary)
	}
	stepped, err := j0.StepToward(JointValue{Primary: 0}, JointValue{Primary: 90}, 1.0)
	if err != nil {
		t.Fatalf("StepToward: %v", err)
	}
	if math.Abs(stepped.Primary-30.0) > 1e-9 {
		t.Fatalf("expected rate-limited 30 deg after 1s, got %v", stepped.Primary)
	}

	// Verify presets Retracted=0, Intermediate=0.4, Deployed=1.
	retPoses, err := chain.EvaluatePreset(PresetRetracted)
	if err != nil {
		t.Fatalf("EvaluatePreset(Retracted): %v", err)
	}
	midPoses, err := chain.EvaluatePreset(PresetIntermediate)
	if err != nil {
		t.Fatalf("EvaluatePreset(Intermediate): %v", err)
	}
	depPoses, err := chain.EvaluatePreset(PresetDeployed)
	if err != nil {
		t.Fatalf("EvaluatePreset(Deployed): %v", err)
	}
	if math.Abs(retPoses["shoulder_sweep"].Value.Primary-0) > 1e-9 {
		t.Fatalf("unexpected Retracted angle: %v", retPoses["shoulder_sweep"].Value.Primary)
	}
	if math.Abs(midPoses["shoulder_sweep"].Value.Primary-36.0) > 1e-9 {
		t.Fatalf("expected Intermediate angle 36 deg (0.4*90), got %v", midPoses["shoulder_sweep"].Value.Primary)
	}
	if math.Abs(depPoses["shoulder_sweep"].Value.Primary-90.0) > 1e-9 {
		t.Fatalf("expected Deployed angle 90 deg, got %v", depPoses["shoulder_sweep"].Value.Primary)
	}

	// Verify hierarchical parent->child composition and 4x4 Mat4 equivalence.
	// Move elbow_slide +1.0m along +Y in rest frame (from Y=4 to Y=5), then rotate shoulder +90 deg around +Z at (2,1,0):
	// Point initially at (2, 4, 0) -> local slide moves to (2, 5, 0) -> shoulder rotates (0, +4, 0) about +Z to (-4, 0, 0) -> world (-2, 1, 0).
	poses, err := chain.Evaluate(map[string]JointValue{
		"shoulder_sweep": {Primary: 90},
		"elbow_slide":    {Primary: 1.0},
		"tip_helical":    {Primary: 0},
		"sensor_gimbal":  {Primary: 20, Secondary: -15},
	})
	if err != nil {
		t.Fatalf("chain.Evaluate: %v", err)
	}
	testPt := math3d.Vec3{X: 2.0, Y: 4.0, Z: 0.0}
	pTransform := poses["elbow_slide"].World.ApplyPoint(testPt)
	pMat4 := poses["elbow_slide"].WorldMat4.ApplyPoint(testPt)
	wantPt := math3d.Vec3{X: -2.0, Y: 1.0, Z: 0.0}
	if pTransform.Dist(wantPt) > 1e-9 {
		t.Fatalf("parent->child composition mismatch: got %+v, want %+v", pTransform, wantPt)
	}
	if pTransform.Dist(pMat4) > 1e-12 {
		t.Fatalf("Mat4 vs Transform mismatch: %+v vs %+v", pMat4, pTransform)
	}
	invPt := poses["elbow_slide"].World.Inverse().ApplyPoint(pTransform)
	if invPt.Dist(testPt) > 1e-9 {
		t.Fatalf("Transform.Inverse round-trip failed: got %+v, want %+v", invPt, testPt)
	}

	// Reject cyclic chains and NaN inputs.
	_, err = NewKinematicChain([]Joint{
		{ID: "a", ParentID: "b", Kind: RevoluteHinge, Axis: math3d.Vec3{Z: 1}, MaxTravel: 10},
		{ID: "b", ParentID: "a", Kind: RevoluteHinge, Axis: math3d.Vec3{Z: 1}, MaxTravel: 10},
	})
	if err == nil {
		t.Fatal("expected cycle error on cyclic joint graph")
	}
	if _, err := chain.EvaluateNormalized(nil, math.NaN()); err == nil {
		t.Fatal("expected error on NaN normalized input")
	}
}

func TestKinematicsVariableSweepWingFoldInertiaAndVLMMetrics(t *testing.T) {
	wing := sampleMainWingSpec()
	asm := MechanismAssembly{
		Sweep: VariableSweepConfig{
			Enabled:       true,
			Symmetric:     true,
			SweepMinDeg:   18.0,
			SweepMaxDeg:   63.0,
			RestSweepDeg:  18.0,
			PivotRightCAD: math3d.Vec3{X: 2.5, Y: 0.8, Z: 0.2},
		},
		WingFold: WingFoldConfig{
			Enabled:         true,
			Symmetric:       true,
			FoldSpanEta:     0.55,
			MaxFoldAngleDeg: 90.0,
		},
		FoldingProps: []FoldingPropConfig{
			{
				ID:             "nose_prop",
				NumBlades:      3,
				HubOriginCAD:   math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
				FoldDirCAD:     math3d.Vec3{X: 1, Y: 0, Z: 0},
				HubRadiusM:     0.08,
				BladeLengthM:   0.65,
				BladeWidthM:    0.09,
				HubMassKg:      1.5,
				PerBladeMassKg: 0.6,
			},
		},
		MassBodies: []RigidMassBody{
			{
				ID:           "fuselage_core",
				Binding:      BindFixedAirframe,
				MassKg:       420.0,
				LocalCG:      math3d.Vec3{X: 2.4, Y: 0.0, Z: 0.1},
				LocalInertia: BoxLocalInertia(420.0, 6.5, 1.1, 1.0),
				EnvelopePoints: BoxCornerPoints(math3d.BBox3{
					Min: math3d.Vec3{X: 0.0, Y: -0.55, Z: -0.4},
					Max: math3d.Vec3{X: 6.5, Y: 0.55, Z: 0.6},
				}),
			},
			{
				ID:           "wing_in_r",
				Binding:      BindWingInboardRight,
				MassKg:       65.0,
				LocalCG:      math3d.Vec3{X: 2.8, Y: 1.9, Z: 0.2},
				LocalInertia: BoxLocalInertia(65.0, 1.6, 2.2, 0.2),
			},
			{
				ID:           "wing_in_l",
				Binding:      BindWingInboardLeft,
				MassKg:       65.0,
				LocalCG:      math3d.Vec3{X: 2.8, Y: -1.9, Z: 0.2},
				LocalInertia: BoxLocalInertia(65.0, 1.6, 2.2, 0.2),
			},
			{
				ID:           "wing_out_r",
				Binding:      BindWingOutboardRight,
				MassKg:       40.0,
				LocalCG:      math3d.Vec3{X: 3.4, Y: 4.6, Z: 0.2},
				LocalInertia: BoxLocalInertia(40.0, 1.2, 2.6, 0.15),
			},
			{
				ID:           "wing_out_l",
				Binding:      BindWingOutboardLeft,
				MassKg:       40.0,
				LocalCG:      math3d.Vec3{X: 3.4, Y: -4.6, Z: 0.2},
				LocalInertia: BoxLocalInertia(40.0, 1.2, 2.6, 0.15),
			},
		},
		WingSpec: &wing,
	}

	baseState, err := EvaluateMechanismState(asm, MechanismInputs{
		SweepNorm:    0.0,
		WingFoldNorm: 0.0,
		PropFoldNorm: 0.0,
	})
	if err != nil {
		t.Fatalf("EvaluateMechanismState(base): %v", err)
	}
	assertSymmetricPositiveDefinite(t, baseState.TotalInertia, "base")
	if math.Abs(baseState.TotalCGCAD.Y) > 1e-9 {
		t.Fatalf("expected symmetric Y_CG == 0 at rest, got %g", baseState.TotalCGCAD.Y)
	}

	// 1. Variable sweep (18 -> 63 deg): X_CG and aerodynamic center shift aft (+X),
	// projected wingspan decreases, roll inertia Ixx decreases while bilateral Y_CG stays 0.
	sweptState, err := EvaluateMechanismState(asm, MechanismInputs{
		SweepNorm:    1.0,
		WingFoldNorm: 0.0,
		PropFoldNorm: 0.0,
	})
	if err != nil {
		t.Fatalf("EvaluateMechanismState(swept): %v", err)
	}
	assertSymmetricPositiveDefinite(t, sweptState.TotalInertia, "swept")
	if math.Abs(sweptState.TotalCGCAD.Y) > 1e-9 {
		t.Fatalf("expected symmetric Y_CG == 0 when swept, got %g", sweptState.TotalCGCAD.Y)
	}
	if !(sweptState.TotalCGCAD.X > baseState.TotalCGCAD.X+0.15) {
		t.Fatalf("expected aft CG shift (+X) on aft wing sweep: base=%g swept=%g", baseState.TotalCGCAD.X, sweptState.TotalCGCAD.X)
	}
	if !(sweptState.WingGeometry.ProjectedSpanM < baseState.WingGeometry.ProjectedSpanM*0.75) {
		t.Fatalf("expected reduced projected span on aft sweep: base=%g swept=%g", baseState.WingGeometry.ProjectedSpanM, sweptState.WingGeometry.ProjectedSpanM)
	}
	if !(sweptState.WingGeometry.ACShiftCAD.X > 0.5) {
		t.Fatalf("expected positive aft VLM aerodynamic center shift, got %+v", sweptState.WingGeometry.ACShiftCAD)
	}
	if !(sweptState.WingGeometry.MAC > 0.5) {
		t.Fatalf("expected positive VLM MAC, got %g", sweptState.WingGeometry.MAC)
	}
	if !(sweptState.TotalInertia.At(0, 0) < baseState.TotalInertia.At(0, 0)) {
		t.Fatalf("expected roll inertia Ixx to decrease as wing mass sweeps inboard: base=%g swept=%g",
			baseState.TotalInertia.At(0, 0), sweptState.TotalInertia.At(0, 0))
	}

	// 2. Naval wing fold (0 -> 90 deg upward) + propeller fold (0 -> 1):
	// stowed span shrinks sharply, Z_CG rises (+Z), stowage height grows, and folded prop diameter shrinks.
	foldedState, err := EvaluateMechanismState(asm, MechanismInputs{
		SweepNorm:    0.0,
		WingFoldNorm: 1.0,
		PropFoldNorm: 1.0,
	})
	if err != nil {
		t.Fatalf("EvaluateMechanismState(folded): %v", err)
	}
	assertSymmetricPositiveDefinite(t, foldedState.TotalInertia, "folded")
	if math.Abs(foldedState.TotalCGCAD.Y) > 1e-9 {
		t.Fatalf("expected symmetric Y_CG == 0 when folded, got %g", foldedState.TotalCGCAD.Y)
	}
	if !(foldedState.Stowage.SpanM < baseState.Stowage.SpanM*0.65) {
		t.Fatalf("expected stowed span < 65%% of deployed span: deployed=%g stowed=%g", baseState.Stowage.SpanM, foldedState.Stowage.SpanM)
	}
	if !(foldedState.Stowage.HeightM > baseState.Stowage.HeightM+1.5) {
		t.Fatalf("expected stowed height increase on 90-deg upward wing fold: deployed=%g stowed=%g", baseState.Stowage.HeightM, foldedState.Stowage.HeightM)
	}
	if !(foldedState.TotalCGCAD.Z > baseState.TotalCGCAD.Z+0.1) {
		t.Fatalf("expected Z_CG to rise on upward wing fold: base=%g folded=%g", baseState.TotalCGCAD.Z, foldedState.TotalCGCAD.Z)
	}
	if !(foldedState.PropStates[0].EffectiveSpanDiaM < baseState.PropStates[0].EffectiveSpanDiaM*0.30) {
		t.Fatalf("expected folded propeller disk diameter to collapse: deployed=%g folded=%g",
			baseState.PropStates[0].EffectiveSpanDiaM, foldedState.PropStates[0].EffectiveSpanDiaM)
	}
	if !(foldedState.PropStates[0].CGCAD.X > baseState.PropStates[0].CGCAD.X+0.15) {
		t.Fatalf("expected folded propeller CG to shift aft (+X): deployed=%g folded=%g",
			baseState.PropStates[0].CGCAD.X, foldedState.PropStates[0].CGCAD.X)
	}
}

func TestKinematicsTiltRotorAndTVCWrenchAndTrimResidual(t *testing.T) {
	cgCAD := math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.0}
	aftTVC := VectoringPropulsor{
		ID:                "aft_tvc_nozzle",
		PivotCAD:          math3d.Vec3{X: 7.0, Y: 0.0, Z: 0.0}, // 4.0 m aft of CG -> Body (-4, 0, 0)
		MinTiltDeg:        -15,
		MaxTiltDeg:        105,
		MaxGimbalPitchDeg: 20,
		MaxGimbalYawDeg:   20,
	}

	// 1. Forward cruise (Tilt=0, Pitch=0, Yaw=0): F_body = (+T, 0, 0), M_body = 0.
	wCruise, err := EvaluatePropulsorWrench(aftTVC, PropulsorCommand{ThrustN: 10000, TiltDeg: 0}, cgCAD)
	if err != nil {
		t.Fatalf("EvaluatePropulsorWrench(cruise): %v", err)
	}
	if wCruise.ForceBodyN.Dist(math3d.Vec3{X: 10000, Y: 0, Z: 0}) > 1e-9 {
		t.Fatalf("expected pure +Fx cruise thrust, got %+v", wCruise.ForceBodyN)
	}
	if wCruise.MomentBodyNm.Norm() > 1e-9 {
		t.Fatalf("expected zero moment for centerline axial thrust, got %+v", wCruise.MomentBodyNm)
	}

	// 2. Vertical hover tilt (Tilt=90 deg): F_body = (0, 0, -T) in FRD.
	// Lever arm in FRD is (-4, 0, 0), so M = (-4,0,0) x (0,0,-10000) = (0, -40000, 0) Nm.
	wHover, err := EvaluatePropulsorWrench(aftTVC, PropulsorCommand{ThrustN: 10000, TiltDeg: 90}, cgCAD)
	if err != nil {
		t.Fatalf("EvaluatePropulsorWrench(hover): %v", err)
	}
	if wHover.ForceBodyN.Dist(math3d.Vec3{X: 0, Y: 0, Z: -10000}) > 1e-9 {
		t.Fatalf("expected pure upward -Fz hover thrust, got %+v", wHover.ForceBodyN)
	}
	if wHover.MomentBodyNm.Dist(math3d.Vec3{X: 0, Y: -40000, Z: 0}) > 1e-7 {
		t.Fatalf("expected pitching moment (0, -40000, 0), got %+v", wHover.MomentBodyNm)
	}

	// 3. 2-axis TVC yaw (+15 deg right thrust vectoring at aft nozzle):
	// F_y > 0, lever_x = -4 m -> M_z = (-4)*F_y < 0 (nose-left yaw moment).
	wYaw, err := EvaluatePropulsorWrench(aftTVC, PropulsorCommand{ThrustN: 10000, GimbalYawDeg: 15}, cgCAD)
	if err != nil {
		t.Fatalf("EvaluatePropulsorWrench(yaw): %v", err)
	}
	wantFy := 10000.0 * math.Sin(degToRad(15))
	if math.Abs(wYaw.ForceBodyN.Y-wantFy) > 1e-7 || math.Abs(wYaw.MomentBodyNm.Z-(-4.0*wantFy)) > 1e-6 {
		t.Fatalf("unexpected TVC yaw force/moment: F=%+v M=%+v", wYaw.ForceBodyN, wYaw.MomentBodyNm)
	}

	// 4. Quad tilt-rotor hover trim equilibrium: 4 symmetric nacelles at Tilt=90 deg
	// carrying 1000 kg total mass with counter-rotating reaction torques cancelling to zero.
	massKg := 1000.0
	perRotorT := (massKg * gravityAccelMS2) / 4.0
	quad := []VectoringPropulsor{
		{ID: "fl", PivotCAD: math3d.Vec3{X: 1.0, Y: -2.0, Z: 0}, MinTiltDeg: 0, MaxTiltDeg: 100, ReactionTorqueNm: +120},
		{ID: "fr", PivotCAD: math3d.Vec3{X: 1.0, Y: +2.0, Z: 0}, MinTiltDeg: 0, MaxTiltDeg: 100, ReactionTorqueNm: -120},
		{ID: "rl", PivotCAD: math3d.Vec3{X: 5.0, Y: -2.0, Z: 0}, MinTiltDeg: 0, MaxTiltDeg: 100, ReactionTorqueNm: -120},
		{ID: "rr", PivotCAD: math3d.Vec3{X: 5.0, Y: +2.0, Z: 0}, MinTiltDeg: 0, MaxTiltDeg: 100, ReactionTorqueNm: +120},
	}
	cmds := []PropulsorCommand{
		{ThrustN: perRotorT, TiltDeg: 90},
		{ThrustN: perRotorT, TiltDeg: 90},
		{ThrustN: perRotorT, TiltDeg: 90},
		{ThrustN: perRotorT, TiltDeg: 90},
	}
	trimRes, err := EvaluateTrimEquilibriumResidual(TrimEquilibriumInput{
		MassKg:     massKg,
		CGCAD:      cgCAD,
		Propulsors: quad,
		Commands:   cmds,
	})
	if err != nil {
		t.Fatalf("EvaluateTrimEquilibriumResidual: %v", err)
	}
	if !trimRes.IsTrimmed || trimRes.ForceResidualNormN > 1e-8 || trimRes.MomentResidualNormNm > 1e-8 {
		t.Fatalf("expected exact hover trim equilibrium, got F_res=%g N, M_res=%g Nm",
			trimRes.ForceResidualNormN, trimRes.MomentResidualNormNm)
	}
}
