package evo

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestConstraintAwareOptimizeLocksBoundsAndAirfoilPreservation(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	// 1. DefaultVariableConstraints returns descriptors for wing planform
	baseCfg := EvolutionConfig{
		Part:        PartWingPlanform,
		Backend:     BackendCPU,
		PopSize:     6,
		Generations: 3,
		Seed:        7,
		FlightMach:  0.18,
		AltitudeM:   1500,
		AlphaDeg:    4.0,
	}
	vcs, err := DefaultVariableConstraints(ac, baseCfg)
	if err != nil {
		t.Fatalf("DefaultVariableConstraints: %v", err)
	}
	if len(vcs) != 5 {
		t.Fatalf("expected 5 wing planform variables, got %d", len(vcs))
	}

	// Lock half-span (idx 0) and tighten taper bounds (idx 2)
	vcs[0].Locked = true
	vcs[2].Min = 0.45
	vcs[2].Max = 0.60
	vcs[2].HasMin = true
	vcs[2].HasMax = true

	cfg := baseCfg
	cfg.VariableConstraints = vcs
	cfg.TargetWingID = ac.Geometry.Wings[0].ID
	cfg.MaxStallSpeedMS = 28.0
	cfg.MinFuelVolumeM3 = 0.25

	res, err := RunEvolution(context.Background(), ac, cfg, nil)
	if err != nil {
		t.Fatalf("RunEvolution with constraints: %v", err)
	}
	lockedVal := res.Baseline.Genome[0]
	for _, cand := range append([]Candidate{res.Best}, res.ParetoFront...) {
		if math.Abs(cand.Genome[0]-lockedVal) > 1e-9 {
			t.Fatalf("locked variable 0 drifted: got %.6f, want %.6f", cand.Genome[0], lockedVal)
		}
		if cand.Genome[2] < 0.45-1e-9 || cand.Genome[2] > 0.60+1e-9 {
			t.Fatalf("variable 2 exceeded custom bounds [0.45, 0.60]: got %.6f", cand.Genome[2])
		}
		if _, ok := cand.Metrics["stall_speed_ms"]; !ok {
			t.Fatalf("expected stall_speed_ms metric on candidate")
		}
		if _, ok := cand.Metrics["wing_volume_m3"]; !ok {
			t.Fatalf("expected wing_volume_m3 metric on candidate")
		}
	}

	// 2. Subsonic airfoil preservation during PartFullAircraft mutation
	subCfg := EvolutionConfig{
		Part:                    PartFullAircraft,
		FlightMach:              0.20,
		PreserveSubsonicAirfoil: true,
		TargetWingID:            ac.Geometry.Wings[0].ID,
	}
	cp, err := ac.Clone()
	if err != nil {
		t.Fatalf("Clone: %v", err)
	}
	origType := cp.Geometry.Wings[0].Sections[0].Airfoil.Type
	fullCand := Candidate{
		ID:     "sub-test",
		Part:   PartFullAircraft,
		Genome: []float64{2.0, 5.5, 0.65, 0.12, 0.22, 0.38, 25.0, 9.5, 24.0, 0.5, 0.28},
	}
	cmd := ApplyCandidateWithConfig(cp, fullCand, subCfg)
	next, _, err := cmd.Apply(cp)
	if err != nil {
		t.Fatalf("ApplyCandidateWithConfig Apply: %v", err)
	}
	gotType := next.Geometry.Wings[0].Sections[0].Airfoil.Type
	if gotType == "biconvex" {
		t.Fatalf("expected subsonic airfoil family %q to be preserved, got biconvex", origType)
	}
	if _, _, err := cmd.Inverse().Apply(next); err != nil {
		t.Fatalf("ApplyCandidateWithConfig Inverse: %v", err)
	}
}
