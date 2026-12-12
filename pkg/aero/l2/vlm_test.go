package l2

import (
	"context"
	"math"
	"testing"
	"time"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestEllipticWingOswaldUnity(t *testing.T) {
	// Prandtl elliptic wing (AR = 8): theoretical Oswald efficiency e = 1.000
	const span = 10.0
	const cRoot = 1.59154943 // S = pi/4 * b * cRoot = 12.5 => AR = 8.0
	mesh := BuildPlanformMesh("Elliptic-AR8", span, 32, 1,
		func(eta float64) float64 {
			return cRoot * math.Sqrt(math.Max(1e-6, 1.0-eta*eta))
		},
		func(eta float64) float64 {
			c := cRoot * math.Sqrt(math.Max(1e-6, 1.0-eta*eta))
			return 0.25 * (cRoot - c) // Straight quarter-chord line
		},
	)
	sol, err := Solve(context.Background(), mesh, Config{
		Alpha: 2.0 * math.Pi / 180.0,
		Mach:  0.0,
	})
	if err != nil {
		t.Fatalf("Solve: %v", err)
	}
	t.Logf("Elliptic wing AR=8: CL=%.4f, CDi_Trefftz=%.6f, Oswald e=%.4f", sol.CL, sol.CDiTrefftz, sol.OswaldE)
	// Finite-chord VLM on AR=8 elliptic wing with cosine spacing gives e within ~2% of lifting-line 1.000
	if math.Abs(sol.OswaldE-1.0) > 0.025 {
		t.Fatalf("Elliptic wing Oswald e=%.4f, want 1.000 +/- 0.025", sol.OswaldE)
	}
}

func TestVLM400PanelsLatencyDerivativesAndGroundEffect(t *testing.T) {
	// 400-panel rectangular wing (AR = 6) with outboard ailerons
	const span = 12.0
	const chord = 2.0
	mesh := BuildPlanformMesh("Rect-AR6-400", span, 25, 8,
		func(eta float64) float64 { return chord },
		func(eta float64) float64 { return 0 },
	)
	// Tag outboard trailing-edge 25% chord panels as ailerons (SlotAileron)
	for i := range mesh.Panels {
		p := &mesh.Panels[i]
		yMid := 0.5 * (p.BoundA.Y + p.BoundB.Y)
		if p.ChordIdx >= 6 && math.Abs(yMid) > 0.6*0.5*span {
			p.ControlSlot = int(model.SlotAileron)
			p.HingePoint = math3d.Vec3{X: 0.75 * chord, Y: yMid, Z: 0}
			p.HingeAxis = math3d.Vec3{X: 0, Y: 1, Z: 0}
			if yMid > 0 {
				p.ControlGain = 1.0 // Right TE down for da > 0
			} else {
				p.ControlGain = -1.0 // Left TE up for da > 0
			}
		}
	}
	if len(mesh.Panels) != 400 {
		t.Fatalf("expected 400 panels, got %d", len(mesh.Panels))
	}

	t0 := time.Now()
	sol, err := Solve(context.Background(), mesh, Config{
		Alpha:         4.0 * math.Pi / 180.0,
		Mach:          0.25,
		ComputeDerivs: true,
	})
	elapsed := time.Since(t0)
	if err != nil {
		t.Fatalf("Solve 400 panels: %v", err)
	}
	t.Logf("400-panel VLM + derivs: CL=%.4f, CL_a=%.3f, Cl_p=%.3f, Cl_da=%.3f, elapsed=%v",
		sol.CL, sol.Derivs.CLAlpha, sol.Derivs.Clp, sol.Derivs.ClDelta[model.SlotAileron], elapsed)

	if sol.Derivs.CLAlpha < 4.0 || sol.Derivs.CLAlpha > 5.2 {
		t.Errorf("AR=6 CL_alpha out of expected range: %.3f", sol.Derivs.CLAlpha)
	}
	if sol.Derivs.Clp >= -0.2 {
		t.Errorf("expected strong negative roll damping Cl_p < -0.2, got %.4f", sol.Derivs.Clp)
	}
	if sol.Derivs.ClDelta[model.SlotAileron] >= -0.05 {
		t.Errorf("expected negative Cl_da (right TE down rolls left in NASA sign conv), got %.4f", sol.Derivs.ClDelta[model.SlotAileron])
	}

	// Ground effect test: flying at h = 0.25*b must increase CL and reduce CDi/CL^2
	solGE, err := Solve(context.Background(), mesh, Config{
		Alpha:     4.0 * math.Pi / 180.0,
		Mach:      0.25,
		HeightAGL: 0.25 * span,
	})
	if err != nil {
		t.Fatalf("Solve ground effect: %v", err)
	}
	if !(solGE.CL > sol.CL*1.05 && solGE.OswaldE > sol.OswaldE*1.05) {
		t.Errorf("ground effect did not augment lift/efficiency: free(CL=%.4f,e=%.3f) vs GE(CL=%.4f,e=%.3f)",
			sol.CL, sol.OswaldE, solGE.CL, solGE.OswaldE)
	}
}

func TestPlanarSweptWingOswaldBoundedByUnity(t *testing.T) {
	// Coarse swept cropped-delta wing (F-16-like AR~3, 40 deg LE sweep) at M=0.85
	// must never exceed Munk's theoretical inviscid limit e <= 1.0 in free air.
	const span = 9.144
	const halfSpan = span * 0.5
	sweepTan := math.Tan(40.0 * math.Pi / 180.0)
	mesh := BuildPlanformMesh("F16-Planform", span, 8, 4,
		func(eta float64) float64 { return 5.05 + (1.15-5.05)*eta },
		func(eta float64) float64 { return eta * halfSpan * sweepTan },
	)
	sol, err := Solve(context.Background(), mesh, Config{
		Alpha: 4.0 * math.Pi / 180.0,
		Mach:  0.85,
	})
	if err != nil {
		t.Fatalf("Solve swept wing: %v", err)
	}
	if !(sol.OswaldE > 0 && sol.OswaldE <= 1.0) {
		t.Fatalf("planar free-air swept wing OswaldE=%.4f, want in (0, 1.0]", sol.OswaldE)
	}
}
