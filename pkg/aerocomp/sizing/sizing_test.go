package sizing

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestF16FighterConstraintEnvelope(t *testing.T) {
	// F-16C Block 50 class fighter requirements:
	//   W/S ~ 4200 N/m^2 (12,000 kg / 27.87 m^2), T/W_SL ~ 1.07 (127 kN AB / 118 kN)
	req := Requirements{
		Propulsion: PropTurbofanLowBPR,
		Polar: AeroPolar{
			CD0:           0.019,
			AspectRatio:   3.2,
			OswaldE:       0.80,
			CLMaxClean:    1.4,
			CLMaxTakeoff:  1.8,
			CLMaxLanding:  2.0,
			CD0Supersonic: 0.042,
			KSupersonic:   0.22,
		},
		WSMinPa:           500.0,
		WSMaxPa:           9000.0,
		VStallMS:          65.0,   // ~126 kt landing stall
		LandingFieldM:     1200.0, // Tactical runway
		LandingWeightFrac: 0.80,
		TakeoffFieldM:     900.0,
		CruiseMach:        0.85,
		CruiseAltM:        11000.0,
		CruiseWeightFrac:  0.90,
		TurnNz:            5.0, // 5g sustained turn at M=0.85 @ 6 km
		TurnMach:          0.85,
		TurnAltM:          6000.0,
		TurnWeightFrac:    0.85,
		TurnUseAB:         true,
		ClimbPsMS:         50.0, // 50 m/s dry military Ps climb @ M=0.7, 3 km
		ClimbMach:         0.70,
		ClimbAltM:         3000.0,
		CeilingAltM:       15000.0,
		DashMach:          1.8, // M=1.8 dash at 12 km with AB
		DashAltM:          12000.0,
		DashWeightFrac:    0.85,
		DashUseAB:         true,
	}

	diag, err := ComputeDiagram(req)
	if err != nil {
		t.Fatalf("ComputeDiagram(F-16) failed: %v", err)
	}
	if !diag.HasFeasibleRegion {
		t.Fatalf("expected non-empty feasible region for F-16 requirements")
	}
	if len(diag.Curves) != 8 {
		t.Errorf("expected 8 constraint curves, got %d", len(diag.Curves))
	}
	if diag.OptimalPoint.WSPa < 1500 || diag.OptimalPoint.WSPa > diag.WSMaxFeasiblePa {
		t.Errorf("unexpected optimal W/S*: %.1f Pa (WSMax=%.1f Pa)", diag.OptimalPoint.WSPa, diag.WSMaxFeasiblePa)
	}

	f16 := DesignPoint{Name: "F-16C", WSPa: 4200.0, TWSL: 1.07}
	eval, err := EvaluateDesignPoint(diag, f16)
	if err != nil {
		t.Fatalf("EvaluateDesignPoint(F-16) failed: %v", err)
	}
	if !eval.Feasible {
		for _, m := range eval.Margins {
			if !m.Feasible {
				t.Logf("infeasible constraint %s: req=%.3f actual=%.3f margin=%.3f", m.ConstraintID, m.Required, m.Actual, m.Margin)
			}
		}
		t.Errorf("expected F-16 design point (W/S=%.0f, T/W=%.2f) to be feasible", f16.WSPa, f16.TWSL)
	}

	// Verify an underpowered point is properly flagged infeasible.
	weak := DesignPoint{Name: "Underpowered", WSPa: 4200.0, TWSL: 0.30}
	evalWeak, _ := EvaluateDesignPoint(diag, weak)
	if evalWeak.Feasible {
		t.Errorf("expected underpowered fighter (T/W=0.30) to be infeasible")
	}
}

func TestC172GeneralAviationConstraintEnvelope(t *testing.T) {
	// Cessna 172 / Navion class GA requirements:
	//   W/S ~ 650-750 N/m^2, T/W_SL ~ 0.25-0.30
	req := Requirements{
		Propulsion: PropPistonProp,
		Polar: AeroPolar{
			CD0:          0.032,
			AspectRatio:  7.3,
			OswaldE:      0.78,
			CLMaxClean:   1.45,
			CLMaxTakeoff: 1.70,
			CLMaxLanding: 2.10,
		},
		WSMinPa:           500.0,
		WSMaxPa:           3000.0,
		VStallMS:          25.5,  // ~50 kt stall
		LandingFieldM:     600.0, // GA strip
		LandingWeightFrac: 0.95,
		TakeoffFieldM:     550.0,
		CruiseTASMS:       60.0, // ~117 kt cruise
		CruiseAltM:        2400.0,
		CruiseWeightFrac:  0.96,
		ClimbPsMS:         3.5, // ~690 fpm sea-level climb
		ClimbTASMS:        38.0,
		ClimbAltM:         0.0,
		CeilingAltM:       4200.0, // ~13,800 ft service ceiling
	}

	diag, err := ComputeDiagram(req)
	if err != nil {
		t.Fatalf("ComputeDiagram(C172) failed: %v", err)
	}
	if !diag.HasFeasibleRegion {
		t.Fatalf("expected non-empty feasible region for C172")
	}

	c172 := DesignPoint{Name: "C172S", WSPa: 685.0, TWSL: 0.28}
	eval, err := EvaluateDesignPoint(diag, c172)
	if err != nil {
		t.Fatalf("EvaluateDesignPoint(C172) failed: %v", err)
	}
	if !eval.Feasible {
		for _, m := range eval.Margins {
			if !m.Feasible {
				t.Logf("infeasible C172 constraint %s: req=%.3f actual=%.3f margin=%.3f", m.ConstraintID, m.Required, m.Actual, m.Margin)
			}
		}
		t.Errorf("expected C172 design point (W/S=%.0f, T/W=%.2f) to be feasible", c172.WSPa, c172.TWSL)
	}

	// Also test extracting a DesignPoint directly from Aperture's built-in Ref1C172 model.
	refModel, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172 failed: %v", err)
	}
	refPt, err := DesignPointFromModel(refModel)
	if err != nil {
		t.Fatalf("DesignPointFromModel(Ref1C172) failed: %v", err)
	}
	if refPt.WSPa < 400 || refPt.WSPa > 1200 || refPt.TWSL <= 0.1 {
		t.Errorf("unexpected Ref1C172 design point: %+v", refPt)
	}
}
