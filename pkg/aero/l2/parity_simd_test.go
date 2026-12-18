package l2

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
)

func TestVLMSIMDAndLUParity(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	// Include both multiple-of-4 (16x6 => m=96) and non-multiple-of-4 (7x3 => m=21) half-meshes.
	meshes := []struct {
		name      string
		nSpanHalf int
		nChord    int
	}{
		{"ONERA_M6_16x6", 16, 6},
		{"ONERA_M6_7x3_NonAligned", 7, 3},
	}

	const tol = 1e-11
	check := func(t *testing.T, label string, got, want float64) {
		t.Helper()
		if math.IsNaN(got) || math.IsInf(got, 0) || math.IsNaN(want) || math.IsInf(want, 0) {
			t.Fatalf("%s non-finite: got=%v want=%v", label, got, want)
		}
		scale := math.Max(1.0, math.Abs(want))
		if diff := math.Abs(got - want); diff > tol*scale {
			t.Fatalf("%s diff=%.3e > %.1e (got=%.15g want=%.15g)", label, diff, tol*scale, got, want)
		}
	}

	for _, mc := range meshes {
		t.Run(mc.name, func(t *testing.T) {
			mesh := buildONERAM6Mesh(mc.nSpanHalf, mc.nChord)
			cfg := Config{
				Formulation:   FormHorseshoe,
				Mach:          0.50,
				Alpha:         3.06 * math.Pi / 180.0,
				Beta:          2.5 * math.Pi / 180.0,
				ComputeDerivs: true,
			}

			// Fast path (AVX2 horseshoe + AVX2 LU + pooled slabs + Y-symmetry)
			got, err := Solve(ctx, mesh, cfg)
			if err != nil {
				t.Fatalf("Solve fast: %v", err)
			}

			// Full scalar reference path (full N x N, scalar horseshoeVelocityFused, core linalg.FactorLUInPlace)
			beta := math.Sqrt(1.0 - cfg.Mach*cfg.Mach)
			soa := packSoA(mesh, beta, 1e-3)
			n := soa.n
			aic := make([]float64, n*n)
			for i := 0; i < n; i++ {
				px, py, pz := soa.cx[i], soa.cy[i], soa.cz[i]
				nx, ny, nz := soa.nx[i], soa.ny[i], soa.nz[i]
				for j := 0; j < n; j++ {
					vx, vy, vz := horseshoeVelocityFused(
						px, py, pz,
						soa.ax[j], soa.ay[j], soa.az[j],
						soa.bx[j], soa.by[j], soa.bz[j],
						soa.r0x[j], soa.r0y[j], soa.r0z[j],
						soa.rc2[j], soa.rc2r02[j],
					)
					aic[i*n+j] = vx*nx + vy*ny + vz*nz
				}
			}
			coreLU, err := linalg.FactorLUInPlace(n, aic)
			if err != nil {
				t.Fatalf("core FactorLUInPlace: %v", err)
			}
			refSolver := &Solver{
				mesh:     mesh,
				mach:     cfg.Mach,
				beta:     beta,
				coreFrac: 1e-3,
				soa:      soa,
				plan:     buildTrefftzPlan(mesh),
				fcache:   buildPanelForceCache(mesh),
				isPlanar: isPlanarMesh(mesh, math.Max(1e-6, mesh.Ref.BRef)),
				luFull:   &denseLUFast{n: n, core: coreLU, CondEst: coreLU.CondEst},
			}
			want, err := refSolver.SolveConfig(cfg)
			if err != nil {
				t.Fatalf("ref SolveConfig: %v", err)
			}

			check(t, "CL", got.CL, want.CL)
			check(t, "CDiTrefftz", got.CDiTrefftz, want.CDiTrefftz)
			check(t, "CDiNearField", got.CDiNearField, want.CDiNearField)
			check(t, "CY", got.CY, want.CY)
			check(t, "Cl", got.Cl, want.Cl)
			check(t, "Cm", got.Cm, want.Cm)
			check(t, "Cn", got.Cn, want.Cn)
			check(t, "CLAlpha", got.Derivs.CLAlpha, want.Derivs.CLAlpha)
			check(t, "CmAlpha", got.Derivs.CmAlpha, want.Derivs.CmAlpha)
			check(t, "CYBeta", got.Derivs.CYBeta, want.Derivs.CYBeta)
			check(t, "ClBeta", got.Derivs.ClBeta, want.Derivs.ClBeta)
			check(t, "CnBeta", got.Derivs.CnBeta, want.Derivs.CnBeta)
			check(t, "CLq", got.Derivs.CLq, want.Derivs.CLq)
			check(t, "Cmq", got.Derivs.Cmq, want.Derivs.Cmq)
			check(t, "Clp", got.Derivs.Clp, want.Derivs.Clp)
			check(t, "Cnp", got.Derivs.Cnp, want.Derivs.Cnp)
			check(t, "Clr", got.Derivs.Clr, want.Derivs.Clr)
			check(t, "Cnr", got.Derivs.Cnr, want.Derivs.Cnr)
			for i := range want.Gamma {
				check(t, "Gamma", got.Gamma[i], want.Gamma[i])
				check(t, "PanelDCp", got.PanelDCp[i], want.PanelDCp[i])
			}
		})
	}
}
