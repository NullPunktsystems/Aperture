package fcs

import (
	"errors"
	"math"
	"sync"
	"testing"
)

func TestPhaseTransitionsBlendMonotonicityAndTrimLookup(t *testing.T) {
	t.Parallel()

	pb := DefaultPhaseBook()
	if len(pb.ListPhases()) != 4 {
		t.Fatalf("expected 4 canonical phases, got %d", len(pb.ListPhases()))
	}

	for _, id := range CanonicalPhases {
		trim, err := pb.LookupTrim(id)
		if err != nil {
			t.Fatalf("LookupTrim(%s): %v", id, err)
		}
		if trim.ThrottleTrim <= 0 || trim.ThrottleTrim > 1.0 {
			t.Fatalf("phase %s invalid throttle trim: %.3f", id, trim.ThrottleTrim)
		}
	}

	// Register a custom user loiter phase and verify lookup & listing.
	loiter := PhaseSchedule{
		ID:                 PhaseID("loiter_survey"),
		Name:               "Loiter Survey",
		FlapDeflectDeg:     8.0,
		SlatDeflectDeg:     4.0,
		ChordExtensionFrac: 0.05,
		Gear:               GearRetracted,
		WingSweepDeg:       18.0,
		RefSpeedMS:         52.0,
		RefAltitudeM:       1500.0,
		Trim: TrimTarget{
			AlphaTrimDeg:    4.2,
			ElevatorTrimDeg: -1.4,
			ThrottleTrim:    0.44,
		},
	}
	if err := pb.UpsertPhase(loiter); err != nil {
		t.Fatalf("UpsertPhase(loiter): %v", err)
	}
	gotLoiter, ok := pb.Phase("loiter_survey")
	if !ok || !gotLoiter.Custom {
		t.Fatalf("expected custom phase loiter_survey, got ok=%v custom=%v", ok, gotLoiter.Custom)
	}

	// Verify monotonic transition blending between Cruise -> Landing across 20 steps.
	cruise, _ := pb.Phase(PhaseCruise)
	landing, _ := pb.Phase(PhaseLanding)

	prevFlap := cruise.FlapDeflectDeg
	prevChord := cruise.ChordExtensionFrac
	prevGear := cruise.EffectiveGearFrac()
	prevSpeed := cruise.RefSpeedMS
	prevElev := cruise.Trim.ElevatorTrimDeg

	const steps = 20
	for i := 1; i <= steps; i++ {
		u := float64(i) / float64(steps)
		b, err := BlendPhases(cruise, landing, u)
		if err != nil {
			t.Fatalf("BlendPhases(%.2f): %v", u, err)
		}
		if b.FlapDeflectDeg+1e-9 < prevFlap {
			t.Fatalf("non-monotonic FlapDeflectDeg at u=%.2f: %.4f < %.4f", u, b.FlapDeflectDeg, prevFlap)
		}
		if b.ChordExtensionFrac+1e-9 < prevChord {
			t.Fatalf("non-monotonic ChordExtensionFrac at u=%.2f: %.4f < %.4f", u, b.ChordExtensionFrac, prevChord)
		}
		if b.GearDeployFrac+1e-9 < prevGear {
			t.Fatalf("non-monotonic GearDeployFrac at u=%.2f: %.4f < %.4f", u, b.GearDeployFrac, prevGear)
		}
		if b.RefSpeedMS-1e-9 > prevSpeed {
			t.Fatalf("non-monotonic RefSpeedMS at u=%.2f: %.4f > %.4f", u, b.RefSpeedMS, prevSpeed)
		}
		if b.Trim.ElevatorTrimDeg-1e-9 > prevElev {
			t.Fatalf("non-monotonic ElevatorTrimDeg at u=%.2f: %.4f > %.4f", u, b.Trim.ElevatorTrimDeg, prevElev)
		}
		prevFlap = b.FlapDeflectDeg
		prevChord = b.ChordExtensionFrac
		prevGear = b.GearDeployFrac
		prevSpeed = b.RefSpeedMS
		prevElev = b.Trim.ElevatorTrimDeg
	}

	// Timed transition state machine test: Takeoff -> Cruise -> Transition.
	if err := pb.SwitchTo(PhaseTakeoff, 0); err != nil {
		t.Fatalf("SwitchTo(Takeoff): %v", err)
	}
	if err := pb.SwitchTo(PhaseTransition, 4.0); err != nil {
		t.Fatalf("SwitchTo(Transition, 4s): %v", err)
	}
	mid, err := pb.StepTransition(2.0)
	if err != nil {
		t.Fatalf("StepTransition(2.0): %v", err)
	}
	if math.Abs(mid.NacelleTiltDeg-22.5) > 1e-6 {
		t.Fatalf("expected 22.5 deg midpoint nacelle tilt, got %.4f", mid.NacelleTiltDeg)
	}
	done, err := pb.StepTransition(2.5)
	if err != nil {
		t.Fatalf("StepTransition(2.5): %v", err)
	}
	if math.Abs(done.NacelleTiltDeg-45.0) > 1e-6 || pb.TransitionProgress() != 1.0 {
		t.Fatalf("expected completed 45 deg transition, got %.4f (progress=%.2f)", done.NacelleTiltDeg, pb.TransitionProgress())
	}
}

func TestMixerDifferentialARIFlapPitchAndQFeelClamping(t *testing.T) {
	t.Parallel()

	cfg := DefaultMixerConfig()

	// 1. Aileron differential: up-going deflection strictly exceeds down-going deflection
	// for both right (+Roll) and left (-Roll) commands at low dynamic pressure.
	lowQ := FlightCondition{DynamicPressurePa: 600.0, AlphaDeg: 5.0}
	rightOut, err := EvaluateMixer(cfg, CommandVector{Roll: 0.75}, lowQ, nil)
	if err != nil {
		t.Fatalf("EvaluateMixer right roll: %v", err)
	}
	if rightOut.RightAileronDeg >= 0 || rightOut.LeftAileronDeg <= 0 {
		t.Fatalf("expected right aileron TE-up (<0) and left TE-down (>0), got L=%.2f R=%.2f",
			rightOut.LeftAileronDeg, rightOut.RightAileronDeg)
	}
	if rightOut.UpGoingAileronMagDeg() <= rightOut.DownGoingAileronMagDeg() {
		t.Fatalf("expected up-going aileron (%.2f deg) > down-going (%.2f deg)",
			rightOut.UpGoingAileronMagDeg(), rightOut.DownGoingAileronMagDeg())
	}

	leftOut, err := EvaluateMixer(cfg, CommandVector{Roll: -0.75}, lowQ, nil)
	if err != nil {
		t.Fatalf("EvaluateMixer left roll: %v", err)
	}
	if leftOut.UpGoingAileronMagDeg() <= leftOut.DownGoingAileronMagDeg() {
		t.Fatalf("expected left roll up-going (%.2f) > down-going (%.2f)",
			leftOut.UpGoingAileronMagDeg(), leftOut.DownGoingAileronMagDeg())
	}

	// 2. ARI feed-forward coordination: right roll induces positive right rudder,
	// increasing with angle of attack and attenuating at high dynamic pressure.
	highAlphaCond := FlightCondition{DynamicPressurePa: 600.0, AlphaDeg: 12.0}
	highAlphaOut, err := EvaluateMixer(cfg, CommandVector{Roll: 0.75}, highAlphaCond, nil)
	if err != nil {
		t.Fatalf("EvaluateMixer high alpha: %v", err)
	}
	if rightOut.RudderDeg <= 0 {
		t.Fatalf("expected positive pro-turn ARI rudder for right roll, got %.3f", rightOut.RudderDeg)
	}
	if highAlphaOut.EffectiveARIGain <= rightOut.EffectiveARIGain {
		t.Fatalf("expected higher ARI gain at 12 deg AoA (%.3f) than 5 deg AoA (%.3f)",
			highAlphaOut.EffectiveARIGain, rightOut.EffectiveARIGain)
	}

	// 3. Flap-to-elevator pitch-trim compensation (piecewise-linear + polynomial).
	noFlapOut, err := EvaluateMixer(cfg, CommandVector{Flaps: 0.0}, lowQ, nil)
	if err != nil {
		t.Fatalf("EvaluateMixer no flaps: %v", err)
	}
	fullFlapOut, err := EvaluateMixer(cfg, CommandVector{Flaps: 1.0}, lowQ, nil)
	if err != nil {
		t.Fatalf("EvaluateMixer full flaps: %v", err)
	}
	if math.Abs(fullFlapOut.ElevatorDeg-noFlapOut.ElevatorDeg) < 2.0 {
		t.Fatalf("expected significant flap-to-elevator compensation, got %.2f vs %.2f",
			noFlapOut.ElevatorDeg, fullFlapOut.ElevatorDeg)
	}

	polyCfg := cfg
	polyCfg.FlapPitch = FlapPitchLaw{PolyCoeffs: []float64{0.0, -0.10, -0.002}}
	polyOut, err := EvaluateMixer(polyCfg, CommandVector{Flaps: 0.5}, lowQ, nil)
	if err != nil {
		t.Fatalf("EvaluateMixer polynomial flap pitch: %v", err)
	}
	wantComp := -0.10*17.5 - 0.002*17.5*17.5
	if math.Abs(polyOut.FlapElevatorCompDeg-wantComp) > 1e-6 {
		t.Fatalf("polynomial flap pitch comp = %.4f, want %.4f", polyOut.FlapElevatorCompDeg, wantComp)
	}

	// 4. Q-Feel gain scheduling & high-q hinge-moment blowdown clamping.
	highQ := FlightCondition{DynamicPressurePa: 18000.0, AlphaDeg: 2.0}
	lowQFull, err := EvaluateMixer(cfg, CommandVector{Roll: 1.0, Pitch: 1.0, Yaw: 1.0}, lowQ, nil)
	if err != nil {
		t.Fatalf("EvaluateMixer lowQFull: %v", err)
	}
	highQFull, err := EvaluateMixer(cfg, CommandVector{Roll: 1.0, Pitch: 1.0, Yaw: 1.0}, highQ, nil)
	if err != nil {
		t.Fatalf("EvaluateMixer highQFull: %v", err)
	}
	if lowQFull.QFeelScale != 1.0 {
		t.Fatalf("expected QFeelScale == 1.0 below corner q, got %.4f", lowQFull.QFeelScale)
	}
	if highQFull.QFeelScale >= 0.35 || highQFull.QFeelScale < cfg.QFeel.MinGain {
		t.Fatalf("expected attenuated QFeelScale in [%.2f, 0.35) at high q, got %.4f",
			cfg.QFeel.MinGain, highQFull.QFeelScale)
	}
	if math.Abs(highQFull.ElevatorDeg) >= math.Abs(lowQFull.ElevatorDeg) {
		t.Fatalf("expected smaller high-q elevator deflection (%.2f) than low-q (%.2f)",
			highQFull.ElevatorDeg, lowQFull.ElevatorDeg)
	}

	// Extreme q where aerodynamic hinge moment clamps below QFeel MinGain demand.
	extremeQ := FlightCondition{DynamicPressurePa: 85000.0, AlphaDeg: 1.0}
	extOut, err := EvaluateMixer(cfg, CommandVector{Pitch: 1.0}, extremeQ, nil)
	if err != nil {
		t.Fatalf("EvaluateMixer extremeQ: %v", err)
	}
	var elevHingeClamped bool
	for _, st := range extOut.Effectors {
		if st.ID == EffectorElevator {
			elevHingeClamped = st.HingeMomentClamped
		}
	}
	if !elevHingeClamped {
		t.Fatalf("expected elevator hinge-moment blowdown clamp at q=85 kPa")
	}
}

func TestFiniteValueGuards(t *testing.T) {
	t.Parallel()

	pb := DefaultPhaseBook()
	c, _ := pb.Phase(PhaseCruise)
	l, _ := pb.Phase(PhaseLanding)

	if _, err := BlendPhases(c, l, math.NaN()); !errors.Is(err, ErrNonFinite) {
		t.Fatalf("expected ErrNonFinite on NaN progress, got %v", err)
	}
	badPhase := c
	badPhase.RefSpeedMS = math.Inf(1)
	if err := pb.UpsertPhase(badPhase); !errors.Is(err, ErrNonFinite) {
		t.Fatalf("expected ErrNonFinite on Inf RefSpeedMS, got %v", err)
	}

	cfg := DefaultMixerConfig()
	if _, err := EvaluateMixer(cfg, CommandVector{Roll: math.NaN()}, FlightCondition{}, nil); !errors.Is(err, ErrNonFinite) {
		t.Fatalf("expected ErrNonFinite on NaN Roll command, got %v", err)
	}
	if _, err := EvaluateMixer(cfg, CommandVector{}, FlightCondition{DynamicPressurePa: math.Inf(-1)}, nil); !errors.Is(err, ErrNonFinite) {
		t.Fatalf("expected ErrNonFinite on -Inf DynamicPressurePa, got %v", err)
	}
}

func TestPhaseBookConcurrentRaceSafety(t *testing.T) {
	t.Parallel()

	pb := DefaultPhaseBook()
	var wg sync.WaitGroup
	for g := 0; g < 6; g++ {
		wg.Add(1)
		go func(worker int) {
			defer wg.Done()
			for i := 0; i < 64; i++ {
				id := CanonicalPhases[(worker+i)%len(CanonicalPhases)]
				next := CanonicalPhases[(worker+i+1)%len(CanonicalPhases)]
				_ = pb.SwitchTo(id, 1.5)
				_, _ = pb.StepTransition(0.25)
				_ = pb.SetTransitionProgress(id, next, float64(i%5)*0.25)
				_, _ = pb.CurrentBlended()
				_ = pb.ListPhases()
				_ = pb.ActivePhaseID()
				_ = pb.TransitionProgress()
				cp := pb.Clone()
				if cp == nil || len(cp.ListPhases()) < 4 {
					t.Errorf("unexpected PhaseBook.Clone() result")
					return
				}
			}
		}(g)
	}
	wg.Wait()
}
