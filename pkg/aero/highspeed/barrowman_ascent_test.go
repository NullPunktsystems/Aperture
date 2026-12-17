package highspeed

import (
	"math"
	"testing"
)

func TestEvaluateBarrowmanAtBurnCGShiftAndPoweredDrag(t *testing.T) {
	spec := RocketBodySpec{
		NoseLaw:      "von_karman",
		NoseLengthM:  0.40,
		BodyDiaM:     0.10,
		TotalLengthM: 2.00,
		FinSets: []RocketFinSetSpec{{
			Count:      4,
			RootChordM: 0.24,
			TipChordM:  0.10,
			SemiSpanM:  0.12,
			SweepDistM: 0.12,
			XRootLEM:   1.72,
			BodyRadM:   0.05,
		}},
		XCGWetM: 1.25,
		XCGDryM: 1.12,
	}

	wet := EvaluateBarrowmanAtBurn(spec, 0.8, 500, 0.0, true)
	mid := EvaluateBarrowmanAtBurn(spec, 0.8, 500, 0.5, true)
	dry := EvaluateBarrowmanAtBurn(spec, 0.8, 500, 1.0, false)

	if math.Abs(wet.XCGWet-1.25) > 1e-6 || math.Abs(mid.XCGWet-1.185) > 1e-6 || math.Abs(dry.XCGWet-1.12) > 1e-6 {
		t.Fatalf("unexpected CG interpolation: wet=%.3f mid=%.3f dry=%.3f", wet.XCGWet, mid.XCGWet, dry.XCGWet)
	}
	if dry.StaticMarginWetCal <= wet.StaticMarginWetCal {
		t.Fatalf("expected forward burnout CG shift to increase static margin: wet=%.2f dry=%.2f", wet.StaticMarginWetCal, dry.StaticMarginWetCal)
	}
	if wet.CDBase >= dry.CDBase {
		t.Fatalf("expected powered base drag (%.4f) < coasting base drag (%.4f)", wet.CDBase, dry.CDBase)
	}
	if aRef := RocketRefAreaM2(spec); math.Abs(aRef-0.25*math.Pi*0.01) > 1e-9 {
		t.Fatalf("unexpected RocketRefAreaM2: %.9f", aRef)
	}
}
