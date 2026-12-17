package highlift

import (
	"math"
	"testing"
)

func TestHighLiftDevices_MonotonicityAndSignSanity(t *testing.T) {
	t.Parallel()
	wing := DefaultWingConfig()

	// 1. All 7 high-lift device kinds produce positive DeltaCLMax and DeltaCD0 when deployed.
	for _, kind := range AllDeviceKinds() {
		ext := 0.0
		defl := 30.0
		cf := 0.25
		if kind == Fowler || kind == DoubleSlotted {
			ext = 0.22
		}
		if kind.IsLeadingEdge() {
			cf = 0.16
			defl = 24.0
			if kind == LeadingEdgeSlat {
				ext = 0.08
			}
		}
		res, err := EvaluateDevice(wing, DeviceSpec{
			ID:                  string(kind),
			Kind:                kind,
			EtaIn:               0.12,
			EtaOut:              0.68,
			ChordRatio:          cf,
			ChordExtensionRatio: ext,
			DeflectionDeg:       defl,
			HingeSweepDeg:       10.0,
		})
		if err != nil {
			t.Fatalf("EvaluateDevice(%s): %v", kind, err)
		}
		if res.DeltaCLMax <= 0 {
			t.Errorf("%s: DeltaCLMax = %g, want > 0", kind, res.DeltaCLMax)
		}
		if res.DeltaCD0 <= 0 {
			t.Errorf("%s: DeltaCD0 = %g, want > 0", kind, res.DeltaCD0)
		}
		if res.DeltaK <= 0 {
			t.Errorf("%s: DeltaK = %g, want > 0 for part-span deflection", kind, res.DeltaK)
		}
		if kind.IsLeadingEdge() {
			if res.DeltaAlphaStallDeg <= 0 {
				t.Errorf("LE device %s: DeltaAlphaStallDeg = %g, want > 0 (stall delay)", kind, res.DeltaAlphaStallDeg)
			}
		} else {
			if res.DeltaCL0 <= 0 {
				t.Errorf("TE flap %s: DeltaCL0 = %g, want > 0", kind, res.DeltaCL0)
			}
			if res.DeltaCm0 >= 0 {
				t.Errorf("TE flap %s: DeltaCm0 = %g, want < 0 (aft CP nose-down moment)", kind, res.DeltaCm0)
			}
			if res.DeltaAlphaStallDeg >= 0 {
				t.Errorf("TE flap %s: DeltaAlphaStallDeg = %g, want < 0", kind, res.DeltaAlphaStallDeg)
			}
		}
	}

	// 2. Device hierarchy at matched span/chord/deflection:
	// Fowler (with chord extension) & DoubleSlotted > SingleSlotted > Split > Plain.
	evalAt := func(k DeviceKind, ext float64) DeviceResult {
		r, err := EvaluateDevice(wing, DeviceSpec{
			ID:                  string(k),
			Kind:                k,
			EtaIn:               0.10,
			EtaOut:              0.65,
			ChordRatio:          0.26,
			ChordExtensionRatio: ext,
			DeflectionDeg:       35.0,
			HingeSweepDeg:       8.0,
		})
		if err != nil {
			t.Fatalf("evalAt(%s): %v", k, err)
		}
		return r
	}
	rPlain := evalAt(Plain, 0)
	rSplit := evalAt(Split, 0)
	rSingle := evalAt(SingleSlotted, 0.05)
	rFowler := evalAt(Fowler, 0.25)
	rDouble := evalAt(DoubleSlotted, 0.25)

	if !(rFowler.DeltaCLMax > rSingle.DeltaCLMax && rSingle.DeltaCLMax > rSplit.DeltaCLMax && rSplit.DeltaCLMax > rPlain.DeltaCLMax) {
		t.Errorf("unexpected CLMax ordering: Fowler=%g Single=%g Split=%g Plain=%g",
			rFowler.DeltaCLMax, rSingle.DeltaCLMax, rSplit.DeltaCLMax, rPlain.DeltaCLMax)
	}
	if !(rDouble.DeltaCLMax > rSingle.DeltaCLMax) {
		t.Errorf("expected DoubleSlotted (%g) > SingleSlotted (%g)", rDouble.DeltaCLMax, rSingle.DeltaCLMax)
	}
	if !(rSplit.DeltaCD0 > rPlain.DeltaCD0 && rPlain.DeltaCD0 > rFowler.DeltaCD0) {
		t.Errorf("expected bluff wake CD0 ordering Split(%g) > Plain(%g) > Fowler(%g)",
			rSplit.DeltaCD0, rPlain.DeltaCD0, rFowler.DeltaCD0)
	}

	// 3. Monotonicity across deflection angle and Fowler chord extension.
	var prevCL, prevCD, prevAbsCm float64
	for _, defl := range []float64{5, 15, 25, 35, 45} {
		r, err := EvaluateDevice(wing, DeviceSpec{
			ID:                  "fowler",
			Kind:                Fowler,
			EtaIn:               0.12,
			EtaOut:              0.66,
			ChordRatio:          0.28,
			ChordExtensionRatio: 0.20,
			DeflectionDeg:       defl,
			HingeSweepDeg:       12.0,
		})
		if err != nil {
			t.Fatalf("defl %g: %v", defl, err)
		}
		if !(r.DeltaCLMax > prevCL && r.DeltaCD0 > prevCD && -r.DeltaCm0 > prevAbsCm) {
			t.Errorf("non-monotonic Fowler deflection at %g deg: CLMax=%g (prev %g), CD0=%g (prev %g), Cm0=%g (prev %g)",
				defl, r.DeltaCLMax, prevCL, r.DeltaCD0, prevCD, r.DeltaCm0, -prevAbsCm)
		}
		prevCL, prevCD, prevAbsCm = r.DeltaCLMax, r.DeltaCD0, -r.DeltaCm0
	}

	prevCL, prevCD, prevAbsCm = 0, 0, 0
	for _, ext := range []float64{0.0, 0.10, 0.20, 0.32} {
		r, err := EvaluateDevice(wing, DeviceSpec{
			ID:                  "fowler_ext",
			Kind:                Fowler,
			EtaIn:               0.12,
			EtaOut:              0.66,
			ChordRatio:          0.28,
			ChordExtensionRatio: ext,
			DeflectionDeg:       30.0,
			HingeSweepDeg:       12.0,
		})
		if err != nil {
			t.Fatalf("ext %g: %v", ext, err)
		}
		if !(r.DeltaCLMax > prevCL && r.DeltaCD0 > prevCD && -r.DeltaCm0 > prevAbsCm) {
			t.Errorf("non-monotonic Fowler chord extension at %g: CLMax=%g, CD0=%g, Cm0=%g",
				ext, r.DeltaCLMax, r.DeltaCD0, r.DeltaCm0)
		}
		prevCL, prevCD, prevAbsCm = r.DeltaCLMax, r.DeltaCD0, -r.DeltaCm0
	}

	// 4. Slat & Krueger deflection monotonicity.
	for _, leKind := range []DeviceKind{LeadingEdgeSlat, Krueger} {
		var lastCL, lastStall, lastCD float64
		for _, defl := range []float64{8, 16, 24, 32} {
			r, err := EvaluateDevice(wing, DeviceSpec{
				ID:                  string(leKind),
				Kind:                leKind,
				EtaIn:               0.15,
				EtaOut:              0.92,
				ChordRatio:          0.16,
				ChordExtensionRatio: 0.06,
				DeflectionDeg:       defl,
				HingeSweepDeg:       14.0,
			})
			if err != nil {
				t.Fatalf("%s defl %g: %v", leKind, defl, err)
			}
			if !(r.DeltaCLMax > lastCL && r.DeltaAlphaStallDeg > lastStall && r.DeltaCD0 > lastCD) {
				t.Errorf("non-monotonic %s at %g deg: CLMax=%g, AlphaStall=%g, CD0=%g",
					leKind, defl, r.DeltaCLMax, r.DeltaAlphaStallDeg, r.DeltaCD0)
			}
			lastCL, lastStall, lastCD = r.DeltaCLMax, r.DeltaAlphaStallDeg, r.DeltaCD0
		}
	}

	// 5. Higher hinge sweep reduces high-lift effectiveness (cos Lambda_hinge).
	rUnswept, _ := EvaluateDevice(wing, DeviceSpec{
		ID: "sw0", Kind: SingleSlotted, EtaIn: 0.1, EtaOut: 0.7, ChordRatio: 0.25, DeflectionDeg: 35, HingeSweepDeg: 0,
	})
	rSwept, _ := EvaluateDevice(wing, DeviceSpec{
		ID: "sw35", Kind: SingleSlotted, EtaIn: 0.1, EtaOut: 0.7, ChordRatio: 0.25, DeflectionDeg: 35, HingeSweepDeg: 35,
	})
	if !(rSwept.DeltaCLMax < rUnswept.DeltaCLMax) {
		t.Errorf("expected swept hinge CLMax (%g) < unswept (%g)", rSwept.DeltaCLMax, rUnswept.DeltaCLMax)
	}
}

func TestEvaluateConfiguration_AndPolarSynthesis(t *testing.T) {
	t.Parallel()
	wing := DefaultWingConfig()

	cleanCfg, err := EvaluateConfiguration(wing, nil)
	if err != nil {
		t.Fatalf("clean EvaluateConfiguration: %v", err)
	}
	landingDevices := []DeviceSpec{
		{
			ID:                  "inboard_fowler",
			Kind:                Fowler,
			EtaIn:               0.10,
			EtaOut:              0.68,
			ChordRatio:          0.28,
			ChordExtensionRatio: 0.24,
			DeflectionDeg:       38.0,
			HingeSweepDeg:       10.0,
		},
		{
			ID:                  "outboard_slat",
			Kind:                LeadingEdgeSlat,
			EtaIn:               0.18,
			EtaOut:              0.95,
			ChordRatio:          0.16,
			ChordExtensionRatio: 0.08,
			DeflectionDeg:       25.0,
			HingeSweepDeg:       14.0,
		},
	}
	landCfg, err := EvaluateConfiguration(wing, landingDevices)
	if err != nil {
		t.Fatalf("landing EvaluateConfiguration: %v", err)
	}
	if landCfg.EffectiveCLMax <= cleanCfg.EffectiveCLMax+0.7 {
		t.Errorf("expected substantial landing CLMax boost, got %g vs clean %g",
			landCfg.EffectiveCLMax, cleanCfg.EffectiveCLMax)
	}
	if landCfg.EffectiveSRefRatio <= 1.05 {
		t.Errorf("expected extended area ratio > 1.05, got %g", landCfg.EffectiveSRefRatio)
	}

	alphas := make([]float64, 0, 29)
	for a := -4.0; a <= 24.0; a += 1.0 {
		alphas = append(alphas, a)
	}
	cleanPolar, err := SynthesizePolar(wing, cleanCfg, alphas)
	if err != nil {
		t.Fatalf("SynthesizePolar clean: %v", err)
	}
	shiftedPolar, err := ApplyToPolar(cleanPolar, wing, landCfg)
	if err != nil {
		t.Fatalf("ApplyToPolar landing: %v", err)
	}

	var maxCleanCL, maxLandCL float64
	for i := range alphas {
		if cleanPolar[i].CL > maxCleanCL {
			maxCleanCL = cleanPolar[i].CL
		}
		if shiftedPolar[i].CL > maxLandCL {
			maxLandCL = shiftedPolar[i].CL
		}
		if math.Abs(alphas[i]) < 1e-9 {
			if !(shiftedPolar[i].CL > cleanPolar[i].CL && shiftedPolar[i].CD > cleanPolar[i].CD && shiftedPolar[i].Cm < cleanPolar[i].Cm) {
				t.Errorf("at alpha=0 expected shifted CL up, CD up, Cm nose-down; clean=%+v shifted=%+v",
					cleanPolar[i], shiftedPolar[i])
			}
		}
	}
	if !(maxLandCL > maxCleanCL+0.65) {
		t.Errorf("expected shifted polar peak CL (%g) > clean peak CL (%g) + 0.65", maxLandCL, maxCleanCL)
	}
}

func TestSpoilersAndSpoileronMix(t *testing.T) {
	t.Parallel()
	wing := DefaultWingConfig()

	flightSp, err := EvaluateSpoiler(wing, SpoilerSpec{
		ID:            "flight_sp",
		Kind:          FlightSpoiler,
		EtaIn:         0.35,
		EtaOut:        0.75,
		ChordRatio:    0.15,
		DeflectionDeg: 35.0,
	})
	if err != nil {
		t.Fatalf("FlightSpoiler: %v", err)
	}
	groundDump, err := EvaluateSpoiler(wing, SpoilerSpec{
		ID:            "gnd_dump",
		Kind:          GroundLiftDump,
		EtaIn:         0.15,
		EtaOut:        0.78,
		ChordRatio:    0.18,
		DeflectionDeg: 60.0,
	})
	if err != nil {
		t.Fatalf("GroundLiftDump: %v", err)
	}
	fuseBrake, err := EvaluateSpoiler(wing, SpoilerSpec{
		ID:            "tail_sb",
		Kind:          FuselageSpeedbrake,
		BrakeAreaM2:   0.85,
		DeflectionDeg: 55.0,
	})
	if err != nil {
		t.Fatalf("FuselageSpeedbrake: %v", err)
	}

	if !(flightSp.DeltaCL < 0 && flightSp.DeltaCD0 > 0) {
		t.Errorf("FlightSpoiler expected DeltaCL < 0 & DeltaCD0 > 0, got %+v", flightSp)
	}
	if !(groundDump.DeltaCL < flightSp.DeltaCL && groundDump.DeltaCD0 > flightSp.DeltaCD0) {
		t.Errorf("GroundLiftDump (%+v) must dump more lift and add more drag than FlightSpoiler (%+v)",
			groundDump, flightSp)
	}
	if !(fuseBrake.DeltaCL == 0 && fuseBrake.DeltaCD0 > 0) {
		t.Errorf("FuselageSpeedbrake expected pure drag (DeltaCL=0, DeltaCD0>0), got %+v", fuseBrake)
	}

	// Spoileron mixing: right roll (+15 deg) with 0 symmetric dump.
	mixR, err := ComputeSpoileronMix(15.0, 0.0)
	if err != nil {
		t.Fatalf("ComputeSpoileronMix(+15, 0): %v", err)
	}
	if !(mixR.RightDeflectDeg > 0 && mixR.LeftDeflectDeg == 0) {
		t.Errorf("pure right roll expected Right > 0, Left == 0; got R=%g L=%g", mixR.RightDeflectDeg, mixR.LeftDeflectDeg)
	}
	if !(mixR.DeltaCl > 0 && mixR.DeltaCn > 0 && mixR.DeltaCL < 0 && mixR.DeltaCD0 > 0) {
		t.Errorf("right roll spoileron expected Cl>0, Cn>0 (proverse yaw), CL<0, CD0>0; got %+v", mixR)
	}

	// Anti-symmetry on left roll (-15 deg).
	mixL, err := ComputeSpoileronMix(-15.0, 0.0)
	if err != nil {
		t.Fatalf("ComputeSpoileronMix(-15, 0): %v", err)
	}
	if math.Abs(mixL.LeftDeflectDeg-mixR.RightDeflectDeg) > 1e-12 || mixL.RightDeflectDeg != 0 {
		t.Errorf("anti-symmetry deflection mismatch: L=%+v R=%+v", mixL, mixR)
	}
	if math.Abs(mixL.DeltaCl+mixR.DeltaCl) > 1e-12 || math.Abs(mixL.DeltaCn+mixR.DeltaCn) > 1e-12 {
		t.Errorf("anti-symmetry moment mismatch: L=%+v R=%+v", mixL, mixR)
	}
	if math.Abs(mixL.DeltaCL-mixR.DeltaCL) > 1e-12 || math.Abs(mixL.DeltaCD0-mixR.DeltaCD0) > 1e-12 {
		t.Errorf("symmetric longitudinal mismatch: L=%+v R=%+v", mixL, mixR)
	}

	// Combined roll + high symmetric dump (0.85) preserves roll authority via opposite-side washout.
	mixCombined, err := ComputeSpoileronMix(20.0, 0.85)
	if err != nil {
		t.Fatalf("ComputeSpoileronMix(20, 0.85): %v", err)
	}
	if !(mixCombined.RightDeflectDeg > mixCombined.LeftDeflectDeg && mixCombined.DeltaCl > 0) {
		t.Errorf("combined dump + right roll lost roll authority: %+v", mixCombined)
	}
}

func TestHighLift_FiniteAndValidationGuards(t *testing.T) {
	t.Parallel()
	wing := DefaultWingConfig()

	badWings := []WingConfig{
		{SRef: math.NaN(), Span: 10},
		{SRef: 0, Span: 10},
		{SRef: 16, Span: 11, SweepQuarterChordDeg: 85},
		{SRef: 16, Span: 11, OswaldE: 1.2},
	}
	for i, bw := range badWings {
		if _, err := EvaluateConfiguration(bw, nil); err == nil {
			t.Errorf("badWing[%d] expected error, got nil", i)
		}
	}

	badDevs := []DeviceSpec{
		{Kind: "invalid", EtaIn: 0.1, EtaOut: 0.5, ChordRatio: 0.25},
		{Kind: Fowler, EtaIn: 0.6, EtaOut: 0.3, ChordRatio: 0.25},
		{Kind: Fowler, EtaIn: 0.1, EtaOut: 0.5, ChordRatio: 0.85},
		{Kind: Fowler, EtaIn: 0.1, EtaOut: 0.5, ChordRatio: 0.25, DeflectionDeg: math.Inf(1)},
		{Kind: LeadingEdgeSlat, EtaIn: 0.1, EtaOut: 0.5, ChordRatio: 0.15, DeflectionDeg: -5},
	}
	for i, bd := range badDevs {
		if _, err := EvaluateDevice(wing, bd); err == nil {
			t.Errorf("badDev[%d] expected error, got nil", i)
		}
	}

	// Overlapping TE flaps must error.
	_, err := EvaluateConfiguration(wing, []DeviceSpec{
		{ID: "f1", Kind: Plain, EtaIn: 0.10, EtaOut: 0.50, ChordRatio: 0.25, DeflectionDeg: 20},
		{ID: "f2", Kind: Fowler, EtaIn: 0.40, EtaOut: 0.70, ChordRatio: 0.25, DeflectionDeg: 20},
	})
	if err == nil {
		t.Error("expected error for overlapping TE flap span stations")
	}

	if _, err := ComputeSpoileronMix(math.NaN(), 0.2); err == nil {
		t.Error("expected error for NaN aileron deflection")
	}
	if _, err := ComputeSpoileronMix(10.0, 1.5); err == nil {
		t.Error("expected error for symmetricDumpFrac > 1")
	}
}
