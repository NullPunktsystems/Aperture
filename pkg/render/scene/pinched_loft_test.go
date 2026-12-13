package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
)

// TestPinchedOpenFuselageNormalsWindingSeamAndEdges verifies the extreme aspect-ratio
// open hollow fuselage transition (W=2.0m, H=0.4m -> W=0.4m, H=2.0m):
//   - 100% consistent outward outer-wall normals
//   - 100% consistent inward inner-wall normals
//   - Zero inverted, NaN, or zero-area triangles
//   - Smooth normal continuity across the 0 <-> N-1 wrap seam (no sharp normal jump)
//   - Crisp 90-degree split normals at machined open end rims (no pillow-shading)
//   - Zero stray interior seam/axial crease lines in EDGES extraction
func TestPinchedOpenFuselageNormalsWindingSeamAndEdges(t *testing.T) {
	t.Parallel()

	f := model.FuselageSpec{
		ID:           "pinched_open",
		Name:         "Pinched Open Fuselage",
		FrontCapType: model.FuselageCapOpen,
		RearCapType:  model.FuselageCapOpen,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 2.0, Height: 0.4, Shape: "ellipse"},
			{StationX: 3.0, Width: 0.4, Height: 2.0, Shape: "ellipse"},
		},
	}
	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{f}},
	})
	if mb == nil || mb.TriangleCount() == 0 {
		t.Fatal("expected non-empty pinched open fuselage mesh")
	}

	// Watertight closed shell with positive volume and flush machined end rims.
	if free := countSceneFreeEdges(mb); free != 0 {
		t.Fatalf("expected 0 free edges (watertight open hollow shell), got %d", free)
	}
	if vol := meshSignedVolume(mb); vol <= 0 {
		t.Fatalf("expected positive signed volume, got %g", vol)
	}
	if math.Abs(mb.BBox.Min.X-0.0) > 1e-4 || math.Abs(mb.BBox.Max.X-3.0) > 1e-4 {
		t.Fatalf("expected flush machined rims at X=[0, 3], got [%.5f, %.5f]", mb.BBox.Min.X, mb.BBox.Max.X)
	}

	outerChecked, innerChecked := 0, 0
	frontRimChecked, aftRimChecked := 0, 0
	for ti := 0; ti < mb.TriangleCount(); ti++ {
		i0 := mb.Indices[ti*3] * 3
		i1 := mb.Indices[ti*3+1] * 3
		i2 := mb.Indices[ti*3+2] * 3
		v0 := math3d.Vec3{X: float64(mb.Positions[i0]), Y: float64(mb.Positions[i0+1]), Z: float64(mb.Positions[i0+2])}
		v1 := math3d.Vec3{X: float64(mb.Positions[i1]), Y: float64(mb.Positions[i1+1]), Z: float64(mb.Positions[i1+2])}
		v2 := math3d.Vec3{X: float64(mb.Positions[i2]), Y: float64(mb.Positions[i2+1]), Z: float64(mb.Positions[i2+2])}
		cr := v1.Sub(v0).Cross(v2.Sub(v0))
		area2 := cr.Norm()
		if math.IsNaN(area2) || math.IsInf(area2, 0) || area2 <= 1e-10 {
			t.Fatalf("triangle %d is degenerate/NaN (area2=%g)", ti, area2)
		}
		fn := cr.Scale(1.0 / area2)

		// Check all 3 SmoothNormals are finite unit vectors.
		for c := 0; c < 3; c++ {
			sn := mb.SmoothNormals[ti*3+c]
			l := math.Sqrt(float64(sn[0]*sn[0] + sn[1]*sn[1] + sn[2]*sn[2]))
			if math.IsNaN(l) || math.IsInf(l, 0) || math.Abs(l-1.0) > 1e-3 {
				t.Fatalf("triangle %d corner %d has invalid SmoothNormal %v (len=%g)", ti, c, sn, l)
			}
		}

		// Classify rim vs wall triangles.
		if math.Abs(v0.X) < 1e-5 && math.Abs(v1.X) < 1e-5 && math.Abs(v2.X) < 1e-5 {
			frontRimChecked++
			if fn.X > -0.999 {
				t.Fatalf("front rim tri %d normal %v does not point -X", ti, fn)
			}
			for c := 0; c < 3; c++ {
				if mb.SmoothNormals[ti*3+c][0] > -0.99 {
					t.Fatalf("front rim tri %d corner %d SmoothNormal %v bled from wall (pillow-shading)", ti, c, mb.SmoothNormals[ti*3+c])
				}
			}
			continue
		}
		if math.Abs(v0.X-3.0) < 1e-5 && math.Abs(v1.X-3.0) < 1e-5 && math.Abs(v2.X-3.0) < 1e-5 {
			aftRimChecked++
			if fn.X < 0.999 {
				t.Fatalf("aft rim tri %d normal %v does not point +X", ti, fn)
			}
			for c := 0; c < 3; c++ {
				if mb.SmoothNormals[ti*3+c][0] < 0.99 {
					t.Fatalf("aft rim tri %d corner %d SmoothNormal %v bled from wall (pillow-shading)", ti, c, mb.SmoothNormals[ti*3+c])
				}
			}
			continue
		}

		cx := (v0.X + v1.X + v2.X) / 3.0
		cy := (v0.Y + v1.Y + v2.Y) / 3.0
		cz := (v0.Z + v1.Z + v2.Z) / 3.0
		u := cx / 3.0
		rx := 0.5 * (2.0*(1.0-u) + 0.4*u)
		rz := 0.5 * (0.4*(1.0-u) + 2.0*u)
		elR := math.Hypot(cy/rx, cz/rz)
		// Outward YZ gradient of ellipse (y/rx)^2 + (z/rz)^2 = 1.
		radDot := fn.Y*(cy/(rx*rx)) + fn.Z*(cz/(rz*rz))
		if elR > 0.985 {
			outerChecked++
			if radDot <= 0 {
				t.Fatalf("outer wall tri %d at (%.3f,%.3f,%.3f) has inward normal %v (radDot=%g)", ti, cx, cy, cz, fn, radDot)
			}
		} else {
			innerChecked++
			if radDot >= 0 {
				t.Fatalf("inner wall tri %d at (%.3f,%.3f,%.3f) has outward/inverted normal %v (radDot=%g)", ti, cx, cy, cz, fn, radDot)
			}
		}
	}
	if outerChecked < 500 || innerChecked < 500 {
		t.Fatalf("expected >=500 outer & inner wall tris, got outer=%d inner=%d", outerChecked, innerChecked)
	}
	if frontRimChecked < 100 || aftRimChecked < 100 {
		t.Fatalf("expected >=100 front & aft rim tris, got front=%d aft=%d", frontRimChecked, aftRimChecked)
	}

	// Verify smooth normal continuity across all interior wall vertices (including 0 <-> N-1 wrap seam).
	type vKey struct{ x, y, z int32 }
	q := func(v math3d.Vec3) vKey {
		return vKey{int32(math.Round(v.X * 1e4)), int32(math.Round(v.Y * 1e4)), int32(math.Round(v.Z * 1e4))}
	}
	vertNorms := make(map[vKey][][3]float32)
	for ti := 0; ti < mb.TriangleCount(); ti++ {
		for c := 0; c < 3; c++ {
			vi := mb.Indices[ti*3+c] * 3
			p := math3d.Vec3{X: float64(mb.Positions[vi]), Y: float64(mb.Positions[vi+1]), Z: float64(mb.Positions[vi+2])}
			if p.X <= 0.05 || p.X >= 2.95 {
				continue
			}
			k := q(p)
			vertNorms[k] = append(vertNorms[k], mb.SmoothNormals[ti*3+c])
		}
	}
	// Verify smooth normal continuity across all interior wall vertices:
	// - Strict continuity (dot >= 0.999, <2.5 deg) across the 0 <-> N-1 wrap seam (Y ≈ 0, Z > 0).
	// - Smooth continuity (dot >= 0.99, <8 deg) everywhere else including tight 5:1 ellipse tips
	//   where a 1-ring spans ~30 deg under 28-deg auto-smooth (vs 71.3 deg before the fix).
	for k, ns := range vertNorms {
		y := float64(k.y) / 1e4
		z := float64(k.z) / 1e4
		minDot := 0.99
		if math.Abs(y) < 0.02 && z > 0 {
			minDot = 0.999
		}
		for i := 1; i < len(ns); i++ {
			dot := float64(ns[0][0]*ns[i][0] + ns[0][1]*ns[i][1] + ns[0][2]*ns[i][2])
			if dot < minDot {
				t.Fatalf("smooth normal discontinuity at (%.4f,%.4f,%.4f): dot=%.6f (min=%.3f) between %v and %v",
					float64(k.x)/1e4, y, z, dot, minDot, ns[0], ns[i])
			}
		}
	}

	// Verify EDGES extraction emits ZERO stray axial/interior seam creases (only the 4 circular rim boundaries).
	edges := gpuvk.ExtractMeshCADHardEdges(mb, gpuvk.DefaultCADCreaseAngleDeg)
	for _, e := range edges {
		if e.IsBoundary {
			t.Fatalf("unexpected open boundary CAD edge %v -> %v", e.A, e.B)
		}
		if math.Abs(float64(e.B[0]-e.A[0])) > 1e-3 {
			t.Fatalf("unexpected stray axial/interior CAD crease edge %v -> %v", e.A, e.B)
		}
	}
	// Expect exactly 4 * fuselageClosedSegs rim edges (outer + inner ring at X=0 and X=3).
	wantRimEdges := 4 * fuselageClosedSegs
	if len(edges) != wantRimEdges {
		t.Fatalf("expected exactly %d crisp rim CAD edges, got %d", wantRimEdges, len(edges))
	}
}

func TestPinchedSingleOpenEndShroudConformsAndCrispRim(t *testing.T) {
	t.Parallel()

	f := model.FuselageSpec{
		ID:           "pinched_single_open",
		Name:         "Pinched Single Open",
		FrontCapType: model.FuselageCapOpen,
		RearCapType:  model.FuselageCapFlat,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 2.0, Height: 0.4, Shape: "ellipse"},
			{StationX: 3.0, Width: 0.4, Height: 2.0, Shape: "ellipse"},
		},
	}
	mb := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{f}},
	})
	if mb == nil || mb.TriangleCount() == 0 {
		t.Fatal("expected non-empty single-open pinched fuselage mesh")
	}
	if math.Abs(mb.BBox.Min.X-0.0) > 1e-4 || math.Abs(mb.BBox.Max.X-3.0) > 1e-4 {
		t.Fatalf("expected flush machined rim at X=[0, 3], got [%.5f, %.5f]", mb.BBox.Min.X, mb.BBox.Max.X)
	}
	// Verify every deep shroud vertex stays strictly inside the outer ellipse at its X station.
	for i := 0; i+2 < len(mb.Positions); i += 3 {
		x := float64(mb.Positions[i])
		y := float64(mb.Positions[i+1])
		z := float64(mb.Positions[i+2])
		if x <= 0.01 || x >= 2.99 {
			continue
		}
		u := x / 3.0
		rx := 0.5 * (2.0*(1.0-u) + 0.4*u)
		rz := 0.5 * (0.4*(1.0-u) + 2.0*u)
		if elR := math.Hypot(y/rx, z/rz); elR > 1.005 {
			t.Fatalf("vertex at (%.4f,%.4f,%.4f) protrudes outside outer loft (elR=%.4f)", x, y, z, elR)
		}
	}
}
