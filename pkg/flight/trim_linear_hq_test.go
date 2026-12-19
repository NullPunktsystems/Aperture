package flight

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildSyntheticLinearModel(spZeta, spWn, drZeta, drWn, lp, lda float64) *LinearModel {
	// 4x4 block-diagonal ALon: ShortPeriod (2x2) + Phugoid (2x2, zeta=0.08, wn=0.18).
	aLon := math3d.NewDenseMat(4, 4)
	aLon.Set(0, 0, -2*spZeta*spWn)
	aLon.Set(0, 1, -spWn*spWn)
	aLon.Set(1, 0, 1.0)
	aLon.Set(2, 2, -2*0.08*0.18)
	aLon.Set(2, 3, -0.18*0.18)
	aLon.Set(3, 2, 1.0)

	// 4x4 block-diagonal ALat: DutchRoll (2x2 at indices 0,2) + RollSubsidence (idx 1) + Spiral (idx 3).
	aLat := math3d.NewDenseMat(4, 4)
	aLat.Set(0, 0, -2*drZeta*drWn)
	aLat.Set(0, 2, -drWn*drWn)
	aLat.Set(2, 0, 1.0)
	aLat.Set(1, 1, lp)
	aLat.Set(3, 3, -0.02)

	bLat := math3d.NewDenseMat(4, 2)
	bLat.Set(1, 0, lda)
	return &LinearModel{ALon: aLon, ALat: aLat, BLat: bLat}
}

func TestMILSTD1797ACompleteHQGrading(t *testing.T) {
	// Well-behaved Class I cruise aircraft:
	// SP: wn=3.0, zeta=0.65, n/alpha=10 -> CAP = 9/10 = 0.90 (Level 1 in A/B/C)
	// DR: wn=2.0, zeta=0.22 -> zeta*wn = 0.44 (Level 1 in A/B/C)
	// Roll: Lp=-4.0 (tauR=0.25s), Lda=-12.0, maxAil=20deg -> p_ss=1.047 rad/s, b=10m, V=50m/s -> pb/2V = 0.1047 (Level 1)
	lmGood := buildSyntheticLinearModel(0.65, 3.0, 0.22, 2.0, -4.0, -12.0)
	rep, err := EvaluateFlyingQualitiesWithOptions(lmGood, 10.0, HQEvalOptions{
		Class:         ClassI,
		Phase:         PhaseCatA,
		AirspeedMS:    50.0,
		SpanB:         10.0,
		MaxAileronRad: 20.0 * math.Pi / 180.0,
	})
	if err != nil {
		t.Fatalf("EvaluateFlyingQualitiesWithOptions: %v", err)
	}
	if rep.CAPLevel != 1 || rep.DutchRollLevel != 1 || rep.RollPowerLevel != 1 || rep.OverallLevel != 1 || !rep.PassedLevel1 {
		t.Fatalf("expected full Level 1 pass, got %+v", rep)
	}
	if math.Abs(rep.CAP-0.90) > 1e-3 {
		t.Fatalf("CAP=%.4f, want 0.90", rep.CAP)
	}
	if math.Abs(rep.DutchRollZetaOmega-0.44) > 1e-3 {
		t.Fatalf("DutchRoll zeta*wn=%.4f, want 0.44", rep.DutchRollZetaOmega)
	}
	if rep.PB2V < 0.09 {
		t.Fatalf("expected pb/2V >= 0.09, got %.4f", rep.PB2V)
	}

	// Category A vs Category B boundary check on CAP = 0.20 (Level 1 in Cat B, Level 2 in Cat A).
	// SP wn=2.0, n/alpha=20 -> CAP = 4/20 = 0.20.
	lmMidCAP := buildSyntheticLinearModel(0.65, 2.0, 0.22, 2.0, -4.0, -12.0)
	repB, _ := EvaluateFlyingQualitiesWithOptions(lmMidCAP, 20.0, HQEvalOptions{Class: ClassI, Phase: PhaseCatB, PB2V: 0.10})
	repA, _ := EvaluateFlyingQualitiesWithOptions(lmMidCAP, 20.0, HQEvalOptions{Class: ClassI, Phase: PhaseCatA, PB2V: 0.10})
	if repB.CAPLevel != 1 || repA.CAPLevel != 2 {
		t.Fatalf("CAP=0.20 should be Level 1 in Cat B (got %d) and Level 2 in Cat A (got %d)", repB.CAPLevel, repA.CAPLevel)
	}

	// Dutch Roll product check: zeta=0.10, wn=1.0 -> zeta*wn=0.10 (Level 2 in Cat B because < 0.15 even though zeta >= 0.08!).
	lmLowDRProd := buildSyntheticLinearModel(0.65, 3.0, 0.10, 1.0, -4.0, -12.0)
	repDR, _ := EvaluateFlyingQualitiesWithOptions(lmLowDRProd, 10.0, HQEvalOptions{Class: ClassI, Phase: PhaseCatB, PB2V: 0.10})
	if repDR.DutchRollLevel != 2 {
		t.Fatalf("expected DutchRollLevel=2 for zeta*wn=0.10 (<0.15), got %d", repDR.DutchRollLevel)
	}

	// Class IV Cat A requires pb/2V >= 0.12 -> pb/2V = 0.08 should be Level 2; Class III Cat B (min 0.04) should be Level 1.
	repC4, _ := EvaluateFlyingQualitiesWithOptions(lmGood, 10.0, HQEvalOptions{Class: ClassIV, Phase: PhaseCatA, PB2V: 0.08})
	repC3, _ := EvaluateFlyingQualitiesWithOptions(lmGood, 10.0, HQEvalOptions{Class: ClassIII, Phase: PhaseCatB, PB2V: 0.08})
	if repC4.RollPowerLevel != 2 || repC3.RollPowerLevel != 1 {
		t.Fatalf("pb/2V=0.08: Class IV Cat A want L2 (got %d), Class III Cat B want L1 (got %d)", repC4.RollPowerLevel, repC3.RollPowerLevel)
	}
}
