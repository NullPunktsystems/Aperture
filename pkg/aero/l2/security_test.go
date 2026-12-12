package l2

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestVLMRejectsNonFiniteInputsAndDegenerateMesh(t *testing.T) {
	mesh := BuildPlanformMesh("rect", 10.0, 4, 2,
		func(eta float64) float64 { return 1.0 },
		func(eta float64) float64 { return 0.0 },
	)
	var nanCtrl [model.NumControlSlots]float64
	nanCtrl[model.SlotElevator] = math.NaN()
	badCfgs := []Config{
		{Mach: math.NaN()},
		{Mach: math.Inf(1)},
		{Alpha: math.NaN()},
		{Beta: math.Inf(-1)},
		{PHat: math.NaN()},
		{QHat: math.NaN()},
		{RHat: math.Inf(1)},
		{HeightAGL: math.NaN()},
		{CoreRadiusFrac: math.Inf(1)},
		{Controls: nanCtrl},
		{Formulation: FormVortexRing},
	}
	for i, cfg := range badCfgs {
		if _, err := Solve(context.Background(), mesh, cfg); err == nil {
			t.Errorf("case %d: Solve accepted non-finite config %+v", i, cfg)
		}
	}

	// Degenerate BuildPlanformMesh calls must not panic or produce NaN.
	degen := []*struct {
		span      float64
		nSpanHalf int
		nChord    int
	}{
		{0, 4, 2},
		{-5, 4, 2},
		{math.NaN(), 4, 2},
		{10, 0, 2},
		{10, -2, 2},
		{10, 4, 0},
		{10, 4, -3},
	}
	for i, d := range degen {
		m := BuildPlanformMesh("degen", d.span, d.nSpanHalf, d.nChord,
			func(eta float64) float64 { return 1.0 },
			func(eta float64) float64 { return 0.0 },
		)
		if math.IsNaN(m.Ref.SRef) || math.IsNaN(m.Ref.CRef) || len(m.Panels) != 0 {
			t.Errorf("case %d: degenerate BuildPlanformMesh returned invalid mesh: panels=%d SRef=%v CRef=%v",
				i, len(m.Panels), m.Ref.SRef, m.Ref.CRef)
		}
	}
}
