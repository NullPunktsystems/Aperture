package l3

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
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

func mergeTestPanelMeshes(meshes []*mesh.PanelMesh) *mesh.PanelMesh {
	out := &mesh.PanelMesh{}
	for _, sub := range meshes {
		if sub == nil || len(sub.Faces) == 0 {
			continue
		}
		vOff := uint32(len(out.Vertices))
		fOff := uint32(len(out.Faces))
		out.Vertices = append(out.Vertices, sub.Vertices...)
		for i, f := range sub.Faces {
			out.Faces = append(out.Faces, [4]uint32{f[0] + vOff, f[1] + vOff, f[2] + vOff, f[3] + vOff})
			out.FaceIsTri = append(out.FaceIsTri, sub.FaceIsTri[i])
			out.Normals = append(out.Normals, sub.Normals[i])
			out.Areas = append(out.Areas, sub.Areas[i])
			out.ComponentID = append(out.ComponentID, sub.ComponentID[i])
			out.SurfaceID = append(out.SurfaceID, sub.SurfaceID[i])
		}
		for _, te := range sub.TEEdges {
			out.TEEdges = append(out.TEEdges, mesh.Edge{
				V0:         te.V0 + vOff,
				V1:         te.V1 + vOff,
				FaceUpper:  te.FaceUpper + fOff,
				FaceLower:  te.FaceLower + fOff,
				WakeBisect: te.WakeBisect,
			})
		}
	}
	return out
}

func TestL3WingKuttaLiftSlopeAndFiniteCp(t *testing.T) {
	aircraft := []struct {
		name string
		fn   func() (*model.AircraftModel, error)
	}{
		{"c172", refdata.Ref1C172},
		{"b747", refdata.Ref2B747},
		{"f16", refdata.Ref3F16},
		{"hale", refdata.Ref4HALE},
	}

	const mach = 0.30
	alpha0 := 0.0
	alpha4 := 4.0 * math.Pi / 180.0

	for _, acDef := range aircraft {
		ac, err := acDef.fn()
		if err != nil {
			if acDef.name == "f16" {
				continue
			}
			t.Fatalf("%s: %v", acDef.name, err)
		}
		ew, err := component.EvaluateWing(ac.Geometry.Wings[0], 25)
		if err != nil {
			t.Fatalf("%s EvaluateWing: %v", acDef.name, err)
		}
		pm := mergeTestPanelMeshes(mesh.BuildFullWingMeshes(ew, 0, 0))
		if len(pm.TEEdges) == 0 {
			t.Fatalf("%s: no TEEdges", acDef.name)
		}
		for i, te := range pm.TEEdges {
			if te.FaceUpper == te.FaceLower {
				t.Fatalf("%s: TEEdge[%d] has FaceUpper == FaceLower (%d)", acDef.name, i, te.FaceUpper)
			}
		}

		ref := aero.RefGeometry{
			SRef:   ac.Ref.SRef,
			BRef:   ac.Ref.BRef,
			CRef:   ac.Ref.CRef,
			MRCCAD: ac.Ref.MRCCAD,
		}
		sol0, err := Solve(context.Background(), pm, Config{Mach: mach, Alpha: alpha0, Ref: ref})
		if err != nil {
			t.Fatalf("%s alpha=0: %v", acDef.name, err)
		}
		sol4, err := Solve(context.Background(), pm, Config{Mach: mach, Alpha: alpha4, Ref: ref})
		if err != nil {
			t.Fatalf("%s alpha=4: %v", acDef.name, err)
		}

		maxAbsCp := 0.0
		maxCpIdx := 0
		maxAbsMu := 0.0
		for i, cpv := range sol4.Cp {
			if math.IsNaN(cpv) || math.IsInf(cpv, 0) {
				t.Fatalf("%s: non-finite Cp", acDef.name)
			}
			if a := math.Abs(cpv); a > maxAbsCp {
				maxAbsCp = a
				maxCpIdx = i
			}
			if m := math.Abs(sol4.Mu[i]); m > maxAbsMu {
				maxAbsMu = m
			}
		}
		cla := (sol4.CL - sol0.CL) / (alpha4 - alpha0)
		t.Logf("%s: faces=%d TE=%d CL(0)=%.4f CL(4)=%.4f CLa=%.3f/rad CDp=%.4f max|Cp|=%.3f (face=%d isTri=%v area=%.3e n=%+.2f,%+.2f,%+.2f) max|mu|=%.4f condEst=%.2f",
			acDef.name, len(pm.Faces), len(pm.TEEdges), sol0.CL, sol4.CL, cla, sol4.CDp, maxAbsCp,
			maxCpIdx, pm.FaceIsTri[maxCpIdx], pm.Areas[maxCpIdx],
			pm.Normals[maxCpIdx].X, pm.Normals[maxCpIdx].Y, pm.Normals[maxCpIdx].Z, maxAbsMu, sol4.Diag.CondEst)

		if math.IsNaN(sol4.CL) || math.IsInf(sol4.CL, 0) || math.Abs(sol4.CL) > 5.0 {
			t.Errorf("%s: unphysical CL=%.4g", acDef.name, sol4.CL)
		}
		if maxAbsCp > 50.0 {
			t.Errorf("%s: Cp explosion max|Cp|=%.4g", acDef.name, maxAbsCp)
		}
		if cla <= 0 || sol4.CL <= sol0.CL {
			t.Errorf("%s: non-positive lift slope CLa=%.4f (CL0=%.4f, CL4=%.4f)", acDef.name, cla, sol0.CL, sol4.CL)
		}
	}
}
