package evo

import (
	"context"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestMAPElitesFullAircraftCoEvolutionAndUndoRedo(t *testing.T) {
	base, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747 failed: %v", err)
	}

	cfg := EvolutionConfig{
		Part:         PartFullAircraft,
		Objective:    ObjectiveBalanced,
		Backend:      BackendCPU,
		FlightMach:   0.85,
		AltitudeM:    9000.0,
		AlphaDeg:     3.0,
		Seed:         42,
		UseMAPElites: true,
		MAPElitesConfig: &MAPElitesConfig{
			GridRows:           6,
			GridCols:           6,
			InitialSamples:     10,
			Iterations:         3,
			SurrogateBatchSize: 64,
			GradSteps:          4,
			GradStepSize:       0.06,
			ExactVerifyPerIter: 4,
			UncertaintyWeight:  0.35,
		},
	}

	var events []GenerationEvent
	res, err := RunEvolution(context.Background(), base, cfg, func(ev GenerationEvent) {
		events = append(events, ev)
	})
	if err != nil {
		t.Fatalf("RunEvolution(MAP-Elites full_aircraft) failed: %v", err)
	}
	if res.MAPElites == nil {
		t.Fatalf("expected EvolutionResult.MAPElites to be populated")
	}
	arch := res.MAPElites
	if arch.Rows != 6 || arch.Cols != 6 {
		t.Fatalf("expected 6x6 MAP-Elites grid, got %dx%d", arch.Rows, arch.Cols)
	}
	if len(arch.Cells) < 2 {
		t.Fatalf("expected >= 2 occupied MAP-Elites cells, got %d", len(arch.Cells))
	}
	if arch.SurrogateEvals < 192 {
		t.Fatalf("expected >= 192 surrogate evaluations, got %d", arch.SurrogateEvals)
	}
	if arch.GradRefinements < 3 {
		t.Fatalf("expected >= 3 gradient refinements, got %d", arch.GradRefinements)
	}
	if len(arch.ArchetypeChampions) == 0 {
		t.Fatalf("expected at least 1 named archetype champion")
	}
	for _, cell := range arch.Cells {
		if !cell.VerifiedExact {
			t.Fatalf("cell (%d,%d) was not exact-physics verified", cell.Row, cell.Col)
		}
		if cell.Archetype == "" {
			t.Fatalf("cell (%d,%d) missing archetype label", cell.Row, cell.Col)
		}
	}
	if len(events) != 3 {
		t.Fatalf("expected 3 progress events, got %d", len(events))
	}

	// Verify atomic ApplyCandidateToModel + Inverse undo on PartFullAircraft
	origSRef := base.Ref.SRef
	cmd := ApplyCandidateToModel(base, res.Best)
	next, _, err := cmd.Apply(base)
	if err != nil {
		t.Fatalf("ApplyCandidateToModel Apply failed: %v", err)
	}
	restored, _, err := cmd.Inverse().Apply(next)
	if err != nil {
		t.Fatalf("ApplyCandidateToModel Inverse Apply failed: %v", err)
	}
	if restored.Ref.SRef != origSRef {
		t.Fatalf("Undo did not restore SRef: got %.4f want %.4f", restored.Ref.SRef, origSRef)
	}

	t.Logf("MAP-Elites FullAircraft: %d/%d cells (%.1f%%), %d archetypes, surrEvals=%d, exactEvals=%d, gradRef=%d, bestScore=%.2f",
		len(arch.Cells), arch.Rows*arch.Cols, arch.CoveragePct, len(arch.ArchetypeChampions),
		arch.SurrogateEvals, arch.ExactEvals, arch.GradRefinements, res.Best.ScalarScore)
}

func TestEvolutionAndMAPElitesConfigNormalization(t *testing.T) {
	cfg := EvolutionConfig{
		Part:               PartFullAircraft,
		Generations:        250,
		PopSize:            96,
		MutationSigma:      0.18,
		TargetMach:         1.45,
		MinStaticMarginPct: 4.0,
		MaxRCSdBsm:         -20.0,
	}.Normalized()
	if cfg.Generations != 250 || cfg.PopSize != 96 || cfg.FlightMach != 1.45 || cfg.MutationSigma != 0.18 {
		t.Fatalf("unexpected EvolutionConfig normalization: %+v", cfg)
	}

	me := MAPElitesConfig{
		ArchiveBinsX:  8,
		ArchiveBinsY:  10,
		GradientSteps: 9,
		Iterations:    150,
		BehaviorAxes:  [2]string{"L_D", "neg_rcs"},
	}.Normalized()
	if me.GridRows != 8 || me.GridCols != 10 || me.GradSteps != 9 || me.Iterations != 150 {
		t.Fatalf("unexpected MAPElitesConfig normalization: %+v", me)
	}
}
