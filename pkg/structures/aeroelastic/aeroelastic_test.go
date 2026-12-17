package aeroelastic

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

// makeGolandClassWing constructs a Goland-class cantilevered transport/research
// half-wing (SpanHalf = 6.096 m, Chord = 1.8288 m, EA at 33% chord, CG at 43% chord)
// with configurable torsional stiffness multiplier gjScale and sweep angle.
func makeGolandClassWing(gjScale, sweepDeg float64) WingSpec {
	const m = 16
	const spanHalf = 6.096
	const chord = 1.8288
	stations := make([]BeamStation, m)
	for i := 0; i < m; i++ {
		y := spanHalf * (float64(i) + 0.5) / float64(m)
		ail := 0.0
		if y >= 0.62*spanHalf {
			ail = 1.0
		}
		stations[i] = BeamStation{
			YM:                y,
			ChordM:            chord,
			EI:                9.77e6,
			GJ:                0.987e6 * gjScale,
			XEAChordFrac:      0.33,
			XACChordFrac:      0.25,
			XCGChordFrac:      0.43,
			MassPerSpanKgM:    35.71,
			PolarInertiaEAKgM: 8.64,
			ClAlpha:           2.0 * math.Pi,
			AileronWeight:     ail,
			ClDeltaA:          2.65,
			CmDeltaA:          -0.62,
		}
	}
	return WingSpec{
		Name:                   "Goland-Cantilever",
		SpanHalfM:              spanHalf,
		SweepEARad:             sweepDeg * math.Pi / 180.0,
		AircraftMassKg:         2400.0,
		RhoKgM3:                1.225,
		Mach:                   0.20,
		StructuralDampingH:     0.005,
		StructuralDampingTheta: 0.005,
		Stations:               stations,
	}
}

func TestStaticTrimLoadFactorProportionalityAndSweptWashout(t *testing.T) {
	wbUnswept, err := NewWorkbench(context.Background(), makeGolandClassWing(1.0, 0.0))
	if err != nil {
		t.Fatalf("NewWorkbench unswept: %v", err)
	}
	qCruise := 0.5 * 1.225 * 75.0 * 75.0

	trim1g, err := wbUnswept.SolveStaticTrim(1.0, qCruise)
	if err != nil {
		t.Fatalf("SolveStaticTrim 1g: %v", err)
	}
	trim25g, err := wbUnswept.SolveStaticTrim(2.5, qCruise)
	if err != nil {
		t.Fatalf("SolveStaticTrim 2.5g: %v", err)
	}

	t.Logf("Static trim (q=%.0f Pa): 1.0g w_tip=%.4f m, theta_tip=%.4f deg; 2.5g w_tip=%.4f m, theta_tip=%.4f deg; V_div=%.1f m/s",
		qCruise, trim1g.TipDeflectionM, trim1g.TipTwistRad*180/math.Pi,
		trim25g.TipDeflectionM, trim25g.TipTwistRad*180/math.Pi, trim1g.VDivergenceMS)

	if !(trim1g.TipDeflectionM > 0 && trim1g.TipTwistRad > 0) {
		t.Fatalf("expected positive upward tip deflection and wash-in twist (EA aft of AC), got w=%.5f theta=%.5f",
			trim1g.TipDeflectionM, trim1g.TipTwistRad)
	}

	// Verify strict linearity with maneuver load factor n (2.5g vs 1.0g).
	ratioW := trim25g.TipDeflectionM / trim1g.TipDeflectionM
	ratioTh := trim25g.TipTwistRad / trim1g.TipTwistRad
	if math.Abs(ratioW-2.5) > 1e-6 || math.Abs(ratioTh-2.5) > 1e-6 {
		t.Fatalf("expected tip deflection/twist proportional to load factor n=2.5, got w_ratio=%.8f theta_ratio=%.8f",
			ratioW, ratioTh)
	}

	// Verify aft-swept wing (+28 deg) produces aeroelastic washout relative to unswept wing,
	// relieving root bending moment and raising divergence speed V_div.
	wbSwept, err := NewWorkbench(context.Background(), makeGolandClassWing(1.0, 28.0))
	if err != nil {
		t.Fatalf("NewWorkbench swept: %v", err)
	}
	trimSwept, err := wbSwept.SolveStaticTrim(2.5, qCruise)
	if err != nil {
		t.Fatalf("SolveStaticTrim swept: %v", err)
	}
	_, vDivUnswept := wbUnswept.Divergence()
	_, vDivSwept := wbSwept.Divergence()
	if !(trimSwept.TipTwistRad < trim25g.TipTwistRad && vDivSwept > vDivUnswept) {
		t.Fatalf("expected aft sweep washout (theta %.4f < %.4f) and higher V_div (%.1f > %.1f)",
			trimSwept.TipTwistRad, trim25g.TipTwistRad, vDivSwept, vDivUnswept)
	}
}

func TestFiniteDivergenceAndMonotonicAileronReversal(t *testing.T) {
	wb, err := NewWorkbench(context.Background(), makeGolandClassWing(1.0, 0.0))
	if err != nil {
		t.Fatalf("NewWorkbench: %v", err)
	}
	qDiv, vDiv := wb.Divergence()
	if !isFinite(qDiv) || !isFinite(vDiv) || vDiv <= 50.0 {
		t.Fatalf("expected finite positive divergence speed > 50 m/s, got qDiv=%v vDiv=%v", qDiv, vDiv)
	}

	rev, err := wb.SolveAileronReversal(30)
	if err != nil {
		t.Fatalf("SolveAileronReversal: %v", err)
	}
	if !rev.FoundReversal || !isFinite(rev.VReversalMS) || rev.VReversalMS <= 40.0 {
		t.Fatalf("expected finite positive aileron reversal speed, got %+v", rev)
	}
	t.Logf("Divergence V_div=%.2f m/s (q=%.0f Pa); Aileron reversal V_rev=%.2f m/s (q=%.0f Pa)",
		vDiv, qDiv, rev.VReversalMS, rev.QReversalPa)

	// Verify effectiveness starts at 1.0, decreases monotonically toward 0 at V_rev, and goes negative beyond V_rev.
	if len(rev.Curve) < 10 {
		t.Fatalf("expected populated reversal curve, got %d samples", len(rev.Curve))
	}
	if math.Abs(rev.Curve[0].EffectivenessRatio-1.0) > 1e-9 {
		t.Fatalf("expected effectiveness=1.0 at V=0, got %.6f", rev.Curve[0].EffectivenessRatio)
	}
	for i := 1; i < len(rev.Curve); i++ {
		if !(rev.Curve[i].EffectivenessRatio < rev.Curve[i-1].EffectivenessRatio) {
			t.Fatalf("expected strictly monotonically decreasing roll effectiveness: idx %d (%.5f) >= idx %d (%.5f)",
				i, rev.Curve[i].EffectivenessRatio, i-1, rev.Curve[i-1].EffectivenessRatio)
		}
	}
	ratAtRev, _, _, err := wb.RollEffectivenessAtQ(rev.QReversalPa)
	if err != nil || math.Abs(ratAtRev) > 1e-6 {
		t.Fatalf("expected ~0 roll effectiveness at QReversalPa, got %.3e (err=%v)", ratAtRev, err)
	}
}

func TestCoupledBendingTorsionFlutterVgVfAndGJStiffening(t *testing.T) {
	wbBase, err := NewWorkbench(context.Background(), makeGolandClassWing(1.0, 0.0))
	if err != nil {
		t.Fatalf("NewWorkbench base: %v", err)
	}
	flBase, err := wbBase.SolveCoupledFlutter(FlutterSweepConfig{
		VMinMS:   20.0,
		VMaxMS:   280.0,
		NumSteps: 90,
		VDiveMS:  120.0,
	})
	if err != nil {
		t.Fatalf("SolveCoupledFlutter base: %v", err)
	}
	if !flBase.FoundFlutter || !isFinite(flBase.VFlutterMS) || flBase.VFlutterMS <= 50.0 {
		t.Fatalf("expected positive flutter boundary crossing (g=0), got %+v", flBase)
	}
	if len(flBase.BendingCurve) != 91 || len(flBase.TorsionCurve) != 91 {
		t.Fatalf("expected 91 V-g/V-f points per mode, got bend=%d tors=%d",
			len(flBase.BendingCurve), len(flBase.TorsionCurve))
	}

	// Doubling torsional stiffness GJ must strictly increase critical flutter speed V_flutter.
	wbStiff, err := NewWorkbench(context.Background(), makeGolandClassWing(2.0, 0.0))
	if err != nil {
		t.Fatalf("NewWorkbench stiff GJ: %v", err)
	}
	flStiff, err := wbStiff.SolveCoupledFlutter(FlutterSweepConfig{
		VMinMS:   20.0,
		VMaxMS:   340.0,
		NumSteps: 100,
		VDiveMS:  120.0,
	})
	if err != nil {
		t.Fatalf("SolveCoupledFlutter stiff: %v", err)
	}

	t.Logf("Coupled 3D Flutter: 1xGJ -> V_flutter=%.2f m/s, f_flutter=%.2f Hz (f_h=%.2f Hz, f_t=%.2f Hz, mode=%s); 2xGJ -> V_flutter=%.2f m/s, f_flutter=%.2f Hz",
		flBase.VFlutterMS, flBase.FFlutterHz, flBase.NaturalBendingHz, flBase.NaturalTorsionHz, flBase.CriticalMode,
		flStiff.VFlutterMS, flStiff.FFlutterHz)

	if !flStiff.FoundFlutter || !(flStiff.VFlutterMS > flBase.VFlutterMS*1.20) {
		t.Fatalf("expected stiffer 2xGJ wing to increase V_flutter by >20%%: base=%.2f m/s vs stiff=%.2f m/s",
			flBase.VFlutterMS, flStiff.VFlutterMS)
	}

	// Also verify StationsFromWingbox helper composes cleanly with structures.WingboxStationSpec.
	boxes := []structures.WingboxStationSpec{
		{Y: 0.5, BoxWidthM: 0.8, BoxHeightM: 0.22, SkinUpperM: 0.003, SkinLowerM: 0.003, SparWebFrontM: 0.004, SparWebRearM: 0.004, Material: structures.MatAl7075T6},
		{Y: 2.5, BoxWidthM: 0.65, BoxHeightM: 0.18, SkinUpperM: 0.0025, SkinLowerM: 0.0025, SparWebFrontM: 0.003, SparWebRearM: 0.003, Material: structures.MatAl7075T6},
		{Y: 4.5, BoxWidthM: 0.5, BoxHeightM: 0.14, SkinUpperM: 0.002, SkinLowerM: 0.002, SparWebFrontM: 0.0025, SparWebRearM: 0.0025, Material: structures.MatAl7075T6},
	}
	stFromBox := StationsFromWingbox(boxes, []float64{1.8, 1.5, 1.2}, 0.35, 0.44)
	if len(stFromBox) != 3 || !(stFromBox[0].GJ > stFromBox[2].GJ) {
		t.Fatalf("expected tapered Bredt-Batho GJ from WingboxStationSpec, got %+v", stFromBox)
	}
}
