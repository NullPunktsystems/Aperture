package app

import (
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evo"
)

func waitForEvoResult(t *testing.T, ctrl *Controller, timeout time.Duration) LiveEvoSnapshot {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		snap := ctrl.EvoSnapshot()
		if !snap.Running && (snap.Result != nil || snap.LastError != "") {
			return snap
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for StartEvo result")
	return LiveEvoSnapshot{}
}

func TestStartEvoEnforcesVariableLocksBoundsAndConstraints(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.ResetEvo()

	ctrl.SetEvoPart(evo.PartWingPlanform)
	ctrl.SetEvoBackend(evo.BackendCPU)
	ctrl.SetEvoUseMAPElites(false)
	ctrl.SetEvoUseSurrogate(false)
	ctrl.SetEvoGenerations(5)
	ctrl.SetEvoPopSize(8)

	m, _ := ctrl.ActiveAircraftForPhysics()
	defaults, err := evo.DefaultVariableConstraints(m, evo.EvolutionConfig{
		Part:       evo.PartWingPlanform,
		FlightMach: ctrl.AeroMach,
	})
	if err != nil || len(defaults) < 2 {
		t.Fatalf("DefaultVariableConstraints: len=%d err=%v", len(defaults), err)
	}

	// Lock variable 0 at its baseline nominal value and narrow variable 1 bounds.
	lockedVar := defaults[0]
	lockedVar.Locked = true

	boundedVar := defaults[1]
	lo := boundedVar.Min + 0.25*(boundedVar.Max-boundedVar.Min)
	hi := boundedVar.Min + 0.55*(boundedVar.Max-boundedVar.Min)
	boundedVar.Min = lo
	boundedVar.Max = hi
	boundedVar.HasMin = true
	boundedVar.HasMax = true

	targetWingID := ""
	if m != nil && len(m.Geometry.Wings) > 0 {
		targetWingID = m.Geometry.Wings[0].ID
	}

	override := func(cfg evo.EvolutionConfig) evo.EvolutionConfig {
		cfg.TargetWingID = targetWingID
		cfg.VariableConstraints = []evo.VariableConstraint{lockedVar, boundedVar}
		return cfg
	}

	if !ctrl.StartEvo(override) {
		t.Fatalf("StartEvo(override) returned false")
	}
	snap := waitForEvoResult(t, ctrl, 30*time.Second)
	if snap.LastError != "" {
		t.Fatalf("StartEvo failed: %s", snap.LastError)
	}
	if snap.Result == nil {
		t.Fatalf("expected non-nil EvolutionResult")
	}

	base0 := snap.Result.Baseline.Genome[0]
	for _, cand := range append([]evo.Candidate{snap.Result.Best}, snap.Result.ParetoFront...) {
		if len(cand.Genome) < 2 {
			continue
		}
		if math.Abs(cand.Genome[0]-base0) > 1e-6 {
			t.Fatalf("locked gene[0] drifted: got %.6f, want baseline %.6f", cand.Genome[0], base0)
		}
		if cand.Genome[1] < lo-1e-6 || cand.Genome[1] > hi+1e-6 {
			t.Fatalf("bounded gene[1]=%.6f escaped [%.6f, %.6f]", cand.Genome[1], lo, hi)
		}
	}
}

func TestStartEvoStallAndFuelConstraintsPenalizeCandidates(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.ResetEvo()

	ctrl.SetEvoPart(evo.PartWingPlanform)
	ctrl.SetEvoBackend(evo.BackendCPU)
	ctrl.SetEvoUseMAPElites(false)
	ctrl.SetEvoUseSurrogate(false)
	ctrl.SetEvoGenerations(5)
	ctrl.SetEvoPopSize(8)

	// Impose intentionally impossible stall speed ceiling (1.0 m/s) and huge fuel volume floor (50 m^3)
	// so every evaluated candidate must incur a strictly positive ConstraintViol penalty.
	override := func(cfg evo.EvolutionConfig) evo.EvolutionConfig {
		cfg.MaxStallSpeedMS = 1.0
		cfg.MinFuelVolumeM3 = 50.0
		return cfg
	}

	if !ctrl.StartEvo(override) {
		t.Fatalf("StartEvo(override) returned false")
	}
	snap := waitForEvoResult(t, ctrl, 30*time.Second)
	if snap.LastError != "" || snap.Result == nil {
		t.Fatalf("StartEvo failed: err=%q res=%v", snap.LastError, snap.Result)
	}
	if snap.Result.Best.ConstraintViol <= 0 {
		t.Fatalf("expected positive ConstraintViol under strict stall/fuel constraints, got %.6f", snap.Result.Best.ConstraintViol)
	}
}
