package fsi

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

func buildSweptWingMesh(name string, span, rootChord, tipChord, sweepDeg float64, addAileron bool) *aero.VLMMesh {
	tanSweep := math.Tan(sweepDeg * math.Pi / 180.0)
	mesh := l2.BuildPlanformMesh(
		name,
		span,
		8, // 16 spanwise strips
		4, // 4 chordwise panels
		func(eta float64) float64 { return rootChord + (tipChord-rootChord)*eta },
		func(eta float64) float64 { return 0.5 * span * eta * tanSweep },
	)
	if addAileron {
		for i := range mesh.Panels {
			p := &mesh.Panels[i]
			yMid := 0.5 * (p.BoundA.Y + p.BoundB.Y)
			eta := math.Abs(2.0 * yMid / span)
			if eta >= 0.55 && eta <= 0.95 && p.IsTrailingEdge {
				p.ControlSlot = int(model.SlotAileron)
				if yMid > 0 {
					p.ControlGain = 1.0
				} else {
					p.ControlGain = -1.0
				}
				p.HingePoint = p.P0.Lerp(p.P1, 0.5)
				p.HingeAxis = p.P1.Sub(p.P0).Normalized()
			}
		}
	}
	return mesh
}

func makeWingStiffness(span, eiRoot, gjRoot, sweepDeg float64) []StationStiffness {
	bHalf := 0.5 * span
	sweepRad := sweepDeg * math.Pi / 180.0
	return []StationStiffness{
		{Y: 0.0, EI: eiRoot, GJ: gjRoot, ElasticAxisFrac: 0.35, AeroCenterFrac: 0.25, SweepRad: sweepRad},
		{Y: 0.5 * bHalf, EI: 0.45 * eiRoot, GJ: 0.45 * gjRoot, ElasticAxisFrac: 0.35, AeroCenterFrac: 0.25, SweepRad: sweepRad},
		{Y: bHalf, EI: 0.15 * eiRoot, GJ: 0.15 * gjRoot, ElasticAxisFrac: 0.35, AeroCenterFrac: 0.25, SweepRad: sweepRad},
	}
}

func TestSweptBackWashoutAndSweptForwardWashin(t *testing.T) {
	ctx := context.Background()

	// Swept-back wing (+30 deg): upward bending produces negative streamwise twist (wash-out) -> ElasticCL < RigidCL.
	backMesh := buildSweptWingMesh("swept_back_30", 12.0, 2.2, 1.0, 30.0, false)
	backCfg := Config{
		VLM: l2.Config{
			Mach:  0.4,
			Alpha: 4.0 * math.Pi / 180.0,
		},
		DynamicQPa: 12000.0,
		Stiffness:  makeWingStiffness(12.0, 2.5e6, 2.0e6, 30.0),
		UseAitken:  true,
		TolRad:     1e-5,
	}
	backRes, err := Solve(ctx, backMesh, backCfg)
	if err != nil {
		t.Fatalf("swept-back Solve failed: %v", err)
	}
	if !backRes.Converged {
		t.Fatalf("swept-back FSI did not converge (iters=%d, maxDTheta=%g)", backRes.Iterations, backRes.FinalMaxDThetaRad)
	}
	tipBack := backRes.Stations[len(backRes.Stations)-1]
	if tipBack.DeflectionM <= 0 {
		t.Errorf("expected positive upward tip deflection for swept-back wing, got %v m", tipBack.DeflectionM)
	}
	if tipBack.ElasticTwistDeg >= 0 {
		t.Errorf("expected negative wash-out twist for swept-back wing, got %v deg", tipBack.ElasticTwistDeg)
	}
	if backRes.ElasticCL >= backRes.RigidCL {
		t.Errorf("expected reduced elastic CL for swept-back wing: elastic=%.4f >= rigid=%.4f", backRes.ElasticCL, backRes.RigidCL)
	}

	// Swept-forward wing (-25 deg): upward bending produces positive streamwise twist (wash-in) -> ElasticCL > RigidCL.
	fwdMesh := buildSweptWingMesh("swept_fwd_25", 12.0, 2.2, 1.0, -25.0, false)
	fwdCfg := Config{
		VLM: l2.Config{
			Mach:  0.4,
			Alpha: 4.0 * math.Pi / 180.0,
		},
		DynamicQPa: 8000.0,
		Stiffness:  makeWingStiffness(12.0, 4.0e6, 3.0e6, -25.0),
		UseAitken:  true,
		TolRad:     1e-5,
	}
	fwdRes, err := Solve(ctx, fwdMesh, fwdCfg)
	if err != nil {
		t.Fatalf("swept-forward Solve failed: %v", err)
	}
	if !fwdRes.Converged {
		t.Fatalf("swept-forward FSI did not converge (iters=%d, maxDTheta=%g)", fwdRes.Iterations, fwdRes.FinalMaxDThetaRad)
	}
	tipFwd := fwdRes.Stations[len(fwdRes.Stations)-1]
	if tipFwd.ElasticTwistDeg <= 0 {
		t.Errorf("expected positive wash-in twist for swept-forward wing, got %v deg", tipFwd.ElasticTwistDeg)
	}
	if fwdRes.ElasticCL <= fwdRes.RigidCL {
		t.Errorf("expected increased elastic CL for swept-forward wing: elastic=%.4f <= rigid=%.4f", fwdRes.ElasticCL, fwdRes.RigidCL)
	}
}

func TestJigTwistInverseDesign(t *testing.T) {
	ctx := context.Background()
	mesh := buildSweptWingMesh("cruise_swept", 14.0, 2.4, 1.0, 28.0, false)
	cfg := Config{
		VLM: l2.Config{
			Mach:  0.5,
			Alpha: 3.5 * math.Pi / 180.0,
		},
		DynamicQPa: 14000.0,
		Stiffness:  makeWingStiffness(14.0, 3.5e6, 2.8e6, 28.0),
		UseAitken:  true,
		TolRad:     1e-5,
	}
	jigRes, err := SolveJigTwist(ctx, mesh, cfg)
	if err != nil {
		t.Fatalf("SolveJigTwist failed: %v", err)
	}
	if !jigRes.Converged {
		t.Fatalf("JigTwist did not converge (relErr=%.4f%%)", jigRes.RelativeCLError*100.0)
	}
	if jigRes.RelativeCLError >= 0.005 {
		t.Errorf("expected Jig-Twist to recover target cruise CL within <0.5%%, got %.3f%% (target=%.4f, achieved=%.4f)",
			jigRes.RelativeCLError*100.0, jigRes.TargetCL, jigRes.AchievedElasticCL)
	}
	// For swept-back wash-out wing, unloaded jig twist at tip must be positive (wash-in pre-twist).
	tipJig := jigRes.JigTwistDeg[len(jigRes.JigTwistDeg)-1]
	if tipJig <= 0 {
		t.Errorf("expected positive tip jig twist to compensate wash-out, got %.3f deg", tipJig)
	}
}

func TestAileronEffectivenessAndWingboxStiffness(t *testing.T) {
	ctx := context.Background()
	mesh := buildSweptWingMesh("aileron_wing", 10.0, 1.8, 1.0, 5.0, true)

	// Build stiffness directly from pkg/structures.WingboxStationSpec.
	boxes := []structures.WingboxStationSpec{
		{Y: 0.0, BoxWidthM: 0.85, BoxHeightM: 0.16, SkinUpperM: 0.0025, SkinLowerM: 0.0025, SparWebFrontM: 0.003, SparWebRearM: 0.0025, StringerArea: 0.0005, Material: structures.MatAl7075T6},
		{Y: 2.5, BoxWidthM: 0.65, BoxHeightM: 0.12, SkinUpperM: 0.0018, SkinLowerM: 0.0018, SparWebFrontM: 0.0022, SparWebRearM: 0.002, StringerArea: 0.0003, Material: structures.MatAl7075T6},
		{Y: 5.0, BoxWidthM: 0.45, BoxHeightM: 0.08, SkinUpperM: 0.0012, SkinLowerM: 0.0012, SparWebFrontM: 0.0015, SparWebRearM: 0.0015, StringerArea: 0.0001, Material: structures.MatAl7075T6},
	}
	stiff := StiffnessFromWingbox(boxes, 0.35, 5.0*math.Pi/180.0)
	if len(stiff) != 3 || stiff[0].EI <= stiff[2].EI || stiff[0].GJ <= stiff[2].GJ {
		t.Fatalf("unexpected wingbox stiffness taper: %+v", stiff)
	}

	// Low q vs higher q: aileron effectiveness ratio should degrade as q rises.
	lowCfg := Config{
		VLM:        l2.Config{Mach: 0.25, Alpha: 2.0 * math.Pi / 180.0},
		DynamicQPa: 5000.0,
		Stiffness:  stiff,
		UseAitken:  true,
	}
	hiCfg := lowCfg
	hiCfg.DynamicQPa = 35000.0

	effLow, err := ComputeAileronEffectiveness(ctx, mesh, lowCfg, 2.0*math.Pi/180.0)
	if err != nil {
		t.Fatalf("ComputeAileronEffectiveness(low q) failed: %v", err)
	}
	effHi, err := ComputeAileronEffectiveness(ctx, mesh, hiCfg, 2.0*math.Pi/180.0)
	if err != nil {
		t.Fatalf("ComputeAileronEffectiveness(high q) failed: %v", err)
	}
	if effLow.EffectivenessRatio <= 0 || effLow.EffectivenessRatio > 1.05 {
		t.Errorf("unexpected low-q aileron effectiveness: %.4f", effLow.EffectivenessRatio)
	}
	if effHi.EffectivenessRatio >= effLow.EffectivenessRatio {
		t.Errorf("expected aileron effectiveness to decrease with q: hi=%.4f >= low=%.4f",
			effHi.EffectivenessRatio, effLow.EffectivenessRatio)
	}

	// Verify divergence warning when q approaches q_D on a torsionally soft wing.
	softStiff := []StationStiffness{
		{Y: 0.0, EI: 2e6, GJ: 6e4, ElasticAxisFrac: 0.45, AeroCenterFrac: 0.25, SweepRad: 0},
		{Y: 5.0, EI: 5e5, GJ: 2e4, ElasticAxisFrac: 0.45, AeroCenterFrac: 0.25, SweepRad: 0},
	}
	divCfg := Config{
		VLM:        l2.Config{Mach: 0.3, Alpha: 2.0 * math.Pi / 180.0},
		DynamicQPa: 25000.0,
		Stiffness:  softStiff,
		UseAitken:  true,
	}
	divRes, err := Solve(ctx, mesh, divCfg)
	if err != nil {
		t.Fatalf("divergence Solve failed: %v", err)
	}
	if !divRes.DivergenceWarning {
		t.Errorf("expected DivergenceWarning=true for torsionally soft wing at q=%.0f Pa (qD=%.0f Pa, ratio=%.2f)",
			divCfg.DynamicQPa, divRes.QDivergenceEstPa, divRes.DivergenceRatio)
	}
	_ = math3d.Vec3{}
}
