package groundeffect

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// solveFullReference runs the unoptimized full N x N scalar Mirror-VLM reference
// path (no Y-symmetry block reduction, no dual horseshoe fusion) for parity tests.
func solveFullReference(ctx context.Context, mesh *aero.VLMMesh, cfg Config) (*Result, error) {
	runAt := func(alpha float64) (*Result, error) {
		panels, mrcG, minZ, err := transformPanels(mesh, cfg, alpha)
		if err != nil {
			return nil, err
		}
		n := len(panels)
		hasImage := !cfg.DisableImage
		aic := make([]float64, n*n)
		for i := 0; i < n; i++ {
			pi := &panels[i]
			for j := 0; j < n; j++ {
				pj := &panels[j]
				rc2 := pj.rc2
				if pj.surfID != pi.surfID {
					rcCross := 0.25 * pj.span
					if rcCross*rcCross > rc2 {
						rc2 = rcCross * rcCross
					}
				}
				vx, vy, vz := surfaceHorseshoeVel(pi.cx, pi.cy, pi.cz, pj, 1.0, rc2)
				if hasImage {
					ivx, ivy, ivz := surfaceHorseshoeVel(pi.cx, pi.cy, pi.cz, pj, -1.0, rc2)
					vx -= ivx
					vy -= ivy
					vz -= ivz
				}
				aic[i*n+j] = vx*pi.nx + vy*pi.ny + vz*pi.nz
			}
		}
		lu, err := linalg.FactorLUInPlace(n, aic)
		if err != nil {
			return nil, err
		}
		cosB, sinB := math.Cos(cfg.Beta), math.Sin(cfg.Beta)
		vInfG := math3d.Vec3{X: cosB, Y: -sinB, Z: 0}
		rhs := make([]float64, n)
		for i := range panels {
			pi := &panels[i]
			rhs[i] = -(vInfG.X*pi.nx + vInfG.Y*pi.ny + vInfG.Z*pi.nz)
		}
		gamma := make([]float64, n)
		lu.SolveInto(rhs, gamma)
		dcp := make([]float64, n)
		cl, cdiT, cdiNF, cy, cRoll, cPitch, cYaw, eEff := integrateGroundForces(
			ctx, mesh, panels, gamma, alpha, cfg.Beta, mrcG, hasImage, true, 1, dcp,
		)
		var maxW float64
		if hasImage {
			maxW = sampleGroundNormalVelocity(panels, gamma)
		}
		return &Result{
			CL:                      cl,
			CDi:                     cdiT,
			CDiNearField:            cdiNF,
			CY:                      cy,
			Cl:                      cRoll,
			Cm:                      cPitch,
			Cn:                      cYaw,
			EffectiveSpanEfficiency: eEff,
			MinGroundClearanceM:     minZ,
			MaxGroundNormalVel:      maxW,
			Gamma:                   gamma,
			PanelDCp:                dcp,
		}, nil
	}
	res, err := runAt(cfg.Alpha)
	if err != nil {
		return nil, err
	}
	if cfg.ComputeDerivs {
		const dAlpha = 1e-3
		resP, errP := runAt(cfg.Alpha + dAlpha)
		resM, errM := runAt(cfg.Alpha - dAlpha)
		if errP == nil && errM == nil {
			res.CLAlpha = (resP.CL - resM.CL) / (2.0 * dAlpha)
			res.CmAlpha = (resP.Cm - resM.Cm) / (2.0 * dAlpha)
		}
	}
	return res, nil
}

func TestGroundEffectFastVsFullReferenceParity(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	mesh := l2.BuildPlanformMesh("Parity-UAV-IGE", 2.0, 12, 4,
		func(eta float64) float64 { return 0.26 - 0.10*math.Abs(eta) },
		func(eta float64) float64 { return 0.04 * math.Abs(eta) },
	)

	cases := []struct {
		name string
		cfg  Config
	}{
		{
			name: "IGE_Symmetric_Derivs",
			cfg: Config{
				HeightAGL:     0.40,
				Alpha:         5.0 * math.Pi / 180.0,
				Mach:          0.08,
				ComputeDerivs: true,
			},
		},
		{
			name: "IGE_Sideslip_Antisym",
			cfg: Config{
				HeightAGL:     0.55,
				Alpha:         4.0 * math.Pi / 180.0,
				Beta:          4.0 * math.Pi / 180.0,
				Mach:          0.15,
				ComputeDerivs: true,
			},
		},
		{
			name: "OGE_Baseline",
			cfg: Config{
				HeightAGL:     0.40,
				Alpha:         5.0 * math.Pi / 180.0,
				Mach:          0.08,
				DisableImage:  true,
				ComputeDerivs: true,
			},
		},
	}

	const tol = 1e-11
	check := func(t *testing.T, label string, got, want float64) {
		t.Helper()
		if !isFinite(got) || !isFinite(want) {
			t.Fatalf("%s non-finite: got=%v want=%v", label, got, want)
		}
		scale := math.Max(1.0, math.Abs(want))
		if diff := math.Abs(got - want); diff > tol*scale {
			t.Fatalf("%s diff=%.3e > %.1e (got=%.15g want=%.15g)", label, diff, tol*scale, got, want)
		}
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := Solve(ctx, mesh, tc.cfg)
			if err != nil {
				t.Fatalf("Solve: %v", err)
			}
			want, err := solveFullReference(ctx, mesh, tc.cfg)
			if err != nil {
				t.Fatalf("solveFullReference: %v", err)
			}
			check(t, "CL", got.CL, want.CL)
			check(t, "CDi", got.CDi, want.CDi)
			check(t, "CDiNearField", got.CDiNearField, want.CDiNearField)
			check(t, "CY", got.CY, want.CY)
			check(t, "Cl", got.Cl, want.Cl)
			check(t, "Cm", got.Cm, want.Cm)
			check(t, "Cn", got.Cn, want.Cn)
			check(t, "CLAlpha", got.CLAlpha, want.CLAlpha)
			check(t, "CmAlpha", got.CmAlpha, want.CmAlpha)
			check(t, "MaxGroundNormalVel", got.MaxGroundNormalVel, want.MaxGroundNormalVel)
			for i := range want.Gamma {
				check(t, "Gamma", got.Gamma[i], want.Gamma[i])
				check(t, "PanelDCp", got.PanelDCp[i], want.PanelDCp[i])
			}
		})
	}
}
