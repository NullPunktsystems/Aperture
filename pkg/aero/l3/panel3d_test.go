package l3

import (
	"context"
	"math"
	"testing"

	"github.com/cinderflaer/aperture/pkg/aero"
	"github.com/cinderflaer/aperture/pkg/geom/mesh"
)

func TestSphereAnalyticalCpDistribution(t *testing.T) {
	// Analytical potential flow around a unit sphere: Cp(theta) = 1 - (9/4)*sin^2(theta),
	// where theta is angle from stagnation nose (-X in CAD frame, flow along +X).
	pm := mesh.BuildSphereMesh(1.0, 14, 24)
	if !pm.IsWatertight() {
		t.Fatalf("sphere mesh must be watertight")
	}
	sol, err := Solve(context.Background(), pm, Config{
		Mach:  0.0,
		Alpha: 0.0,
		Ref:   aero.RefGeometry{SRef: math.Pi, BRef: 2.0, CRef: 2.0},
	})
	if err != nil {
		t.Fatalf("Solve sphere: %v", err)
	}
	var sumSq float64
	var minCp, maxCp float64 = 1e9, -1e9
	for i, f := range pm.Faces {
		var cX, cY, cZ float64
		if pm.FaceIsTri[i] {
			cX = (pm.Vertices[f[0]].X + pm.Vertices[f[1]].X + pm.Vertices[f[2]].X) / 3.0
			cY = (pm.Vertices[f[0]].Y + pm.Vertices[f[1]].Y + pm.Vertices[f[2]].Y) / 3.0
			cZ = (pm.Vertices[f[0]].Z + pm.Vertices[f[1]].Z + pm.Vertices[f[2]].Z) / 3.0
		} else {
			cX = 0.25 * (pm.Vertices[f[0]].X + pm.Vertices[f[1]].X + pm.Vertices[f[2]].X + pm.Vertices[f[3]].X)
			cY = 0.25 * (pm.Vertices[f[0]].Y + pm.Vertices[f[1]].Y + pm.Vertices[f[2]].Y + pm.Vertices[f[3]].Y)
			cZ = 0.25 * (pm.Vertices[f[0]].Z + pm.Vertices[f[1]].Z + pm.Vertices[f[2]].Z + pm.Vertices[f[3]].Z)
		}
		r := math.Sqrt(cX*cX + cY*cY + cZ*cZ)
		sin2 := (cY*cY + cZ*cZ) / (r * r)
		cpExact := 1.0 - 2.25*sin2
		diff := sol.Cp[i] - cpExact
		sumSq += diff * diff
		if sol.Cp[i] < minCp {
			minCp = sol.Cp[i]
		}
		if sol.Cp[i] > maxCp {
			maxCp = sol.Cp[i]
		}
	}
	rms := math.Sqrt(sumSq / float64(len(pm.Faces)))
	t.Logf("Sphere L3 Panel (%d faces): RMS Cp err=%.4f, minCp=%.3f (exact -1.25), maxCp=%.3f (exact +1.00)",
		len(pm.Faces), rms, minCp, maxCp)
	if rms > 0.08 {
		t.Fatalf("Sphere RMS Cp error too large: %.4f > 0.08", rms)
	}
	if sol.FieldMesh == nil || len(sol.FieldMesh.Cp) != len(pm.Vertices) {
		t.Fatalf("invalid AeroFieldMesh output")
	}
	for _, cfg := range []Config{{Mach: math.NaN()}, {Alpha: math.Inf(1)}, {Beta: math.NaN()}} {
		if _, err := Solve(context.Background(), pm, cfg); err == nil {
			t.Fatalf("expected l3.Solve to reject non-finite config %+v", cfg)
		}
	}
}
