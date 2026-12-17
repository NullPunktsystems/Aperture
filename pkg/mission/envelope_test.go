package mission

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

func TestComputeFlightEnvelopeVnAndAltMachBounds(t *testing.T) {
	pm := BuildPerfModelFromAircraft(nil, 28.0, 14.0, 0.022, 0.82, 1.50, 38000, 2.0e-5)

	res, err := ComputeFlightEnvelope(FlightEnvelopeInput{
		Model:     pm,
		MassKg:    9500,
		MAC:       2.1,
		AltM:      0,
		CLAlpha:   5.2,
		CLMaxPos:  1.50,
		CLMaxNeg:  1.00,
		NLimitPos: 4.4,
		NLimitNeg: -1.8,
		MaxMach:   0.88,
		MaxAltM:   18000,
		AltSteps:  24,
		Standard:  structures.StdFAR23Utility,
	})
	if err != nil {
		t.Fatalf("ComputeFlightEnvelope: %v", err)
	}

	// Verify V-n honors NLimitPos/NLimitNeg and forms a closed right boundary at V_D.
	if math.Abs(res.Vn.NMax-4.4) > 1e-6 || math.Abs(res.Vn.NMin-(-1.8)) > 1e-6 {
		t.Fatalf("expected NMax=4.4, NMin=-1.8, got +%.2f / %.2f", res.Vn.NMax, res.Vn.NMin)
	}
	if len(res.Vn.ManeuverPos) < 10 || len(res.Vn.ManeuverNeg) < 10 {
		t.Fatalf("expected dense V-n curves, got pos=%d neg=%d", len(res.Vn.ManeuverPos), len(res.Vn.ManeuverNeg))
	}
	lastPos := res.Vn.ManeuverPos[len(res.Vn.ManeuverPos)-1]
	lastNeg := res.Vn.ManeuverNeg[len(res.Vn.ManeuverNeg)-1]
	if math.Abs(lastPos[0]-lastNeg[0]) > 1e-6 || math.Abs(lastPos[1]-lastNeg[1]) > 1e-6 {
		t.Fatalf("V-n right boundary not closed: lastPos=%v lastNeg=%v", lastPos, lastNeg)
	}

	// Verify Alt-Mach envelope bounds & ceiling.
	if len(res.AltMach) < 5 {
		t.Fatalf("expected >= 5 valid Alt-Mach slices, got %d", len(res.AltMach))
	}
	if res.CeilingAltM < 4000 || res.MaxAchievableMach > 0.8801 || res.MaxAchievableMach < 0.35 {
		t.Fatalf("unexpected Alt-Mach envelope limits: ceil=%.0fm maxM=%.3f", res.CeilingAltM, res.MaxAchievableMach)
	}
	for i, pt := range res.AltMach {
		if !isFinite(pt.MachMin) || !isFinite(pt.MachMax) || pt.MachMin >= pt.MachMax {
			t.Fatalf("AltMach[%d] invalid corridor: min=%.4f max=%.4f at alt=%.0fm", i, pt.MachMin, pt.MachMax, pt.AltM)
		}
		if pt.MachMax > 0.8801 {
			t.Fatalf("AltMach[%d] exceeded MaxMach=0.88: %.4f", i, pt.MachMax)
		}
	}
	// Verify closed ceiling join in StallCurve / UpperCurve.
	if len(res.StallCurveMach) != len(res.AltMach)+1 || len(res.UpperCurveMach) != len(res.AltMach)+1 {
		t.Fatalf("expected closed ceiling join point on curves")
	}
	if math.Abs(res.StallCurveMach[len(res.StallCurveMach)-1]-res.UpperCurveMach[len(res.UpperCurveMach)-1]) > 1e-9 {
		t.Fatalf("expected StallCurve and UpperCurve to meet at ceiling")
	}
}

func TestComputeFlightEnvelopeValidation(t *testing.T) {
	pm := BuildPerfModelFromAircraft(nil, 20, 10, 0.025, 0.8, 1.4, 20000, 2e-5)
	if _, err := ComputeFlightEnvelope(FlightEnvelopeInput{Model: pm, MassKg: 0}); err == nil {
		t.Fatal("expected error for zero mass")
	}
	if _, err := ComputeFlightEnvelope(FlightEnvelopeInput{Model: pm, MassKg: math.Inf(1)}); err == nil {
		t.Fatal("expected error for Inf mass")
	}
}
