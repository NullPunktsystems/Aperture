package acoustics_test

import (
	"errors"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/acoustics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func gaPropBaseline() acoustics.RotorConfig {
	return acoustics.RotorConfig{
		ID:             "c172_prop",
		NumBlades:      2,
		DiameterM:      1.90,
		RPM:            2500.0,
		ThrustN:        1450.0,
		ShaftPowerW:    120000.0,
		FlightSpeedMPS: 55.0,
		MeanChordM:     0.13,
		ThicknessRatio: 0.12,
		NumHarmonics:   10,
	}
}

func TestBPFFrequencyInverseSquareAttenuationAndTipMachSensitivity(t *testing.T) {
	base := gaPropBaseline()

	// 1. Exact BPF = N_blades * RPM / 60 and harmonic multiples m * BPF, plus helical tip Mach.
	bpf, mRot, mTip, err := acoustics.HelicalTipMach(base)
	if err != nil {
		t.Fatalf("HelicalTipMach: %v", err)
	}
	wantBPF := 2.0 * 2500.0 / 60.0 // 83.333333 Hz
	if math.Abs(bpf-wantBPF) > 1e-9 {
		t.Fatalf("BPF=%.6f Hz, want %.6f Hz", bpf, wantBPF)
	}
	if mTip <= mRot || mTip <= 0.65 || mTip >= 0.90 {
		t.Fatalf("unexpected helical/rotational tip Mach: M_rot=%.4f M_tip=%.4f", mRot, mTip)
	}

	// 2. Pure spherical spreading (before atmospheric absorption): doubling observer distance
	// along the exact same directivity ray must attenuate both OASPL and dBA by 20*log10(2) = 6.0206 dB.
	noAbs := base
	noAbs.Atmosphere.DisableAtmoAbsorption = true
	dir := math3d.Vec3{X: 0.25, Y: 0.90, Z: -0.35}.Normalized()

	r30, err := acoustics.EvaluateObserver(noAbs, dir.Scale(30.0), 0.0)
	if err != nil {
		t.Fatalf("EvaluateObserver 30m: %v", err)
	}
	r60, err := acoustics.EvaluateObserver(noAbs, dir.Scale(60.0), 0.0)
	if err != nil {
		t.Fatalf("EvaluateObserver 60m: %v", err)
	}
	r120, err := acoustics.EvaluateObserver(noAbs, dir.Scale(120.0), 0.0)
	if err != nil {
		t.Fatalf("EvaluateObserver 120m: %v", err)
	}

	for m, h := range r30.Harmonics {
		wantFreq := float64(m+1) * wantBPF
		if math.Abs(h.FrequencyHz-wantFreq) > 1e-9 {
			t.Fatalf("harmonic %d freq=%.6f, want %.6f", m+1, h.FrequencyHz, wantFreq)
		}
	}

	const twoXLossDB = 6.020599913279624 // 20 * log10(2)
	dOASPL1 := r30.OASPLDB - r60.OASPLDB
	dDBA1 := r30.DBALevel - r60.DBALevel
	dDBA2 := r60.DBALevel - r120.DBALevel
	t.Logf("Spherical spreading 30m->60m->120m: dBA %.2f -> %.2f -> %.2f (deltas %.4f dB, %.4f dB)",
		r30.DBALevel, r60.DBALevel, r120.DBALevel, dDBA1, dDBA2)

	if math.Abs(dOASPL1-twoXLossDB) > 1e-4 || math.Abs(dDBA1-twoXLossDB) > 1e-4 || math.Abs(dDBA2-twoXLossDB) > 1e-4 {
		t.Fatalf("expected -6.0206 dB per doubling of distance, got dOASPL=%.5f dDBA1=%.5f dDBA2=%.5f",
			dOASPL1, dDBA1, dDBA2)
	}

	// Enabling ISO 9613-1 atmospheric absorption must attenuate strictly more than pure spherical spreading.
	withAbs120, err := acoustics.EvaluateObserver(base, dir.Scale(120.0), 0.0)
	if err != nil {
		t.Fatalf("EvaluateObserver 120m with absorption: %v", err)
	}
	if withAbs120.DBALevel >= r120.DBALevel {
		t.Fatalf("expected atmospheric absorption to reduce 120m dBA: withAbs=%.3f >= noAbs=%.3f",
			withAbs120.DBALevel, r120.DBALevel)
	}

	// 3. Tip-Mach sensitivity: increasing RPM across [1800, 2200, 2600, 2950] strictly increases M_tip, OASPL, and dBA.
	rpms := []float64{1800, 2200, 2600, 2950}
	var prevDBA, prevMTip float64
	for i, rpm := range rpms {
		c := base
		c.RPM = rpm
		res, err := acoustics.EvaluateObserver(c, math3d.Vec3{X: 8.0, Y: 30.0, Z: -10.0}, 0.0)
		if err != nil {
			t.Fatalf("EvaluateObserver RPM=%.0f: %v", rpm, err)
		}
		if i > 0 {
			if res.HelicalTipMach <= prevMTip {
				t.Fatalf("M_tip not increasing with RPM: %.4f <= %.4f", res.HelicalTipMach, prevMTip)
			}
			if res.DBALevel <= prevDBA+2.0 {
				t.Fatalf("expected strong dBA rise with tip Mach (RPM %.0f -> %.0f): %.2f -> %.2f dBA",
					rpms[i-1], rpm, prevDBA, res.DBALevel)
			}
		}
		prevMTip = res.HelicalTipMach
		prevDBA = res.DBALevel
	}
}

func TestNoiseContourGridFootprintSymmetryAndAltitudeScaling(t *testing.T) {
	prop := gaPropBaseline()

	gridLow, err := acoustics.ComputeNoiseContourGrid(acoustics.ContourGridConfig{
		Rotor:              prop,
		FlyoverAltitudeM:   150.0,
		PitchAttitudeDeg:   3.0,
		XMinM:              -1200.0,
		XMaxM:              1200.0,
		YMinM:              -1200.0,
		YMaxM:              1200.0,
		NX:                 81,
		NY:                 81,
		GroundReflectionDB: 3.0,
		ThresholdsDBA:      []float64{65.0, 75.0},
	})
	if err != nil {
		t.Fatalf("ComputeNoiseContourGrid 150m: %v", err)
	}

	gridHigh, err := acoustics.ComputeNoiseContourGrid(acoustics.ContourGridConfig{
		Rotor:              prop,
		FlyoverAltitudeM:   300.0,
		PitchAttitudeDeg:   3.0,
		XMinM:              -1200.0,
		XMaxM:              1200.0,
		YMinM:              -1200.0,
		YMaxM:              1200.0,
		NX:                 81,
		NY:                 81,
		GroundReflectionDB: 3.0,
		ThresholdsDBA:      []float64{65.0, 75.0},
	})
	if err != nil {
		t.Fatalf("ComputeNoiseContourGrid 300m: %v", err)
	}

	t.Logf("Flyover 150m PeakDBA=%.2f (Area>=65dBA=%.0f m^2, >=75dBA=%.0f m^2) vs 300m PeakDBA=%.2f (Area>=65dBA=%.0f m^2, >=75dBA=%.0f m^2)",
		gridLow.PeakDBA, gridLow.AreaAboveThresholdM2[65.0], gridLow.AreaAboveThresholdM2[75.0],
		gridHigh.PeakDBA, gridHigh.AreaAboveThresholdM2[65.0], gridHigh.AreaAboveThresholdM2[75.0],
	)

	// Lateral symmetry across Y = 0 for a centerline propeller.
	for ix := 0; ix < 81; ix++ {
		if diff := math.Abs(gridLow.DBA[8][ix] - gridLow.DBA[72][ix]); diff > 1e-9 {
			t.Fatalf("sideline symmetry broken at ix=%d: %.4f vs %.4f", ix, gridLow.DBA[8][ix], gridLow.DBA[72][ix])
		}
	}
	if gridHigh.PeakDBA >= gridLow.PeakDBA-5.5 {
		t.Fatalf("expected 300m flyover peak dBA (%.2f) at least 5.5 dB quieter than 150m (%.2f)",
			gridHigh.PeakDBA, gridLow.PeakDBA)
	}
	if gridHigh.AreaAboveThresholdM2[65.0] >= gridLow.AreaAboveThresholdM2[65.0] {
		t.Fatalf("expected 65 dBA ground footprint area to shrink at double flyover altitude")
	}
}

func TestAcousticsGuards(t *testing.T) {
	bad := gaPropBaseline()
	bad.RPM = 0
	if _, _, _, err := acoustics.HelicalTipMach(bad); !errors.Is(err, acoustics.ErrInvalidRotor) {
		t.Fatalf("expected ErrInvalidRotor, got %v", err)
	}
	nanCfg := gaPropBaseline()
	nanCfg.ThrustN = math.Inf(1)
	if _, err := acoustics.EvaluateObserver(nanCfg, math3d.Vec3{Y: 20}, 0); !errors.Is(err, acoustics.ErrNonFiniteInput) {
		t.Fatalf("expected ErrNonFiniteInput, got %v", err)
	}
	if _, err := acoustics.EvaluateObserver(gaPropBaseline(), math3d.Vec3{Y: 0.05}, 0); !errors.Is(err, acoustics.ErrInvalidObserver) {
		t.Fatalf("expected ErrInvalidObserver near hub singularity, got %v", err)
	}
}
