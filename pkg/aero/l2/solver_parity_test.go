package l2

import (
	"context"
	"math"
	"sync"
	"testing"
)

func TestSymSolverExactParityWithFullSolver(t *testing.T) {
	mesh := buildONERAM6Mesh(10, 4)
	cfg := Config{
		Formulation:   FormHorseshoe,
		Mach:          0.50,
		Alpha:         3.5 * math.Pi / 180.0,
		Beta:          2.0 * math.Pi / 180.0,
		PHat:          0.02,
		QHat:          0.01,
		RHat:          -0.015,
		ComputeDerivs: true,
	}

	symSol, err := Solve(context.Background(), mesh, cfg)
	if err != nil {
		t.Fatalf("sym Solve: %v", err)
	}

	// Build an explicit full (non-symmetric) solver on the exact same mesh.
	fullSolver, err := newSolverInternal(context.Background(), mesh, cfg, true)
	if err != nil {
		t.Fatalf("newSolverInternal: %v", err)
	}
	if fullSolver.sym == nil {
		t.Fatalf("expected ONERA M6 mesh to trigger Y-symmetry solver")
	}
	fullSolver.sym = nil
	fullSolver.luSym = nil
	fullSolver.luAnti.Store(nil)
	if err := fullSolver.assembleAndFactorFull(context.Background()); err != nil {
		t.Fatalf("assembleAndFactorFull: %v", err)
	}
	fullSol, err := fullSolver.SolveConfig(cfg)
	if err != nil {
		t.Fatalf("full SolveConfig: %v", err)
	}

	check := func(name string, a, b float64) {
		t.Helper()
		if math.Abs(a-b) > 1e-11 {
			t.Errorf("%s parity mismatch: sym=%.15g full=%.15g diff=%.3e", name, a, b, math.Abs(a-b))
		}
	}
	check("CL", symSol.CL, fullSol.CL)
	check("CDiTrefftz", symSol.CDiTrefftz, fullSol.CDiTrefftz)
	check("CY", symSol.CY, fullSol.CY)
	check("Cl", symSol.Cl, fullSol.Cl)
	check("Cm", symSol.Cm, fullSol.Cm)
	check("Cn", symSol.Cn, fullSol.Cn)
	check("CLAlpha", symSol.Derivs.CLAlpha, fullSol.Derivs.CLAlpha)
	check("CmAlpha", symSol.Derivs.CmAlpha, fullSol.Derivs.CmAlpha)
	check("CYBeta", symSol.Derivs.CYBeta, fullSol.Derivs.CYBeta)
	check("ClBeta", symSol.Derivs.ClBeta, fullSol.Derivs.ClBeta)
	check("CnBeta", symSol.Derivs.CnBeta, fullSol.Derivs.CnBeta)
	check("CLq", symSol.Derivs.CLq, fullSol.Derivs.CLq)
	check("Cmq", symSol.Derivs.Cmq, fullSol.Derivs.Cmq)
	check("Clp", symSol.Derivs.Clp, fullSol.Derivs.Clp)
	check("Cnr", symSol.Derivs.Cnr, fullSol.Derivs.Cnr)
}

func TestSolverConcurrentLazyAntiRace(t *testing.T) {
	mesh := buildONERAM6Mesh(8, 3)
	cfg := Config{Mach: 0.25, Alpha: 4.0 * math.Pi / 180.0}
	solver, err := newSolverInternal(context.Background(), mesh, cfg, false)
	if err != nil {
		t.Fatalf("newSolverInternal: %v", err)
	}
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			c := cfg
			c.Beta = float64(id+1) * 0.01
			c.ComputeDerivs = id%2 == 0
			sol, err := solver.SolveConfig(c)
			if err != nil {
				t.Errorf("goroutine %d SolveConfig: %v", id, err)
				return
			}
			if math.IsNaN(sol.CL) || math.IsInf(sol.CL, 0) {
				t.Errorf("goroutine %d non-finite CL: %v", id, sol.CL)
			}
		}(g)
	}
	wg.Wait()
}

func TestSolverRejectsNonFiniteRefGeometry(t *testing.T) {
	mesh := buildONERAM6Mesh(4, 2)
	mesh.Ref.SRef = math.NaN()
	if _, err := NewSolver(context.Background(), mesh, Config{Mach: 0.2}); err == nil {
		t.Fatal("expected error for NaN SRef")
	}
}
