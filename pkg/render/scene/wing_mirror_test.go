package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestWingMultiSectionSymmetricMirrorMesh(t *testing.T) {
	t.Parallel()

	deg := func(d float64) float64 { return d * math.Pi / 180.0 }
	af := model.AirfoilSpec{Type: "naca4", Code: "2412"}

	tests := []struct {
		name string
		wing model.WingSpec
	}{
		{
			name: "3-section cranked wing with rotation",
			wing: model.WingSpec{
				ID:          "wing-3sec",
				Name:        "Cranked 3-Section",
				Role:        "main_wing",
				Symmetric:   true,
				OriginCAD:   math3d.Vec3{X: 2.0, Y: 0.35, Z: 0.1},
				RotationDeg: math3d.Vec3{X: 4.0, Y: 2.0, Z: -3.0},
				Incidence:   deg(1.5),
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.2, SweepRad: deg(30), Dihedral: deg(4), TwistRad: deg(1), Airfoil: af, OffsetCAD: math3d.Vec3{X: 0.04, Y: 0.02, Z: 0.01}},
					{SpanY: 1.6, Chord: 1.4, SweepRad: deg(42), Dihedral: deg(8), TwistRad: deg(-1), SweepFrac: 0.25, Airfoil: af, OffsetCAD: math3d.Vec3{X: 0.08, Y: 0.05, Z: -0.02}},
					{SpanY: 4.0, Chord: 0.6, SweepRad: deg(15), Dihedral: deg(14), TwistRad: deg(-2.5), SweepFrac: 0.25, Airfoil: af},
				},
			},
		},
		{
			name: "4-section double-crank wing with explicit zero outer sweep and dihedral",
			wing: model.WingSpec{
				ID:          "wing-4sec",
				Name:        "Double-Crank 4-Section",
				Role:        "main_wing",
				Symmetric:   true,
				OriginCAD:   math3d.Vec3{X: 1.2, Y: 0.0, Z: 0.0},
				RotationDeg: math3d.Vec3{X: 5.0, Y: 0.0, Z: 2.0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 2.6, SweepRad: deg(40), Dihedral: deg(6), Airfoil: af},
					{SpanY: 1.4, Chord: 1.8, SweepRad: deg(40), Dihedral: deg(6), Airfoil: af},
					{SpanY: 3.2, Chord: 1.1, SweepRad: 0.0, Dihedral: 0.0, Airfoil: af},
					{SpanY: 4.5, Chord: 0.5, SweepRad: deg(25), Dihedral: deg(38), Airfoil: af},
				},
			},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			mb := &MeshBuffer{BBox: math3d.EmptyBBox3()}
			panelID := uint32(1)
			appendWingWithControls(mb, tt.wing, nil, 1, &panelID, ControlDeflections{})
			mb.ComputeBBox()

			nTris := mb.TriangleCount()
			if nTris == 0 || nTris%2 != 0 {
				t.Fatalf("expected non-zero even triangle count for symmetric wing, got %d", nTris)
			}
			halfTris := nTris / 2

			// Verify every right-side vertex mirrors 1:1 to a left-side vertex at (X, -Y, Z),
			// every triangle has finite outward normal, and neither half has collapsed/inverted volume.
			type qpt struct{ x, y, z int64 }
			quant := func(v math3d.Vec3) qpt {
				return qpt{
					x: int64(math.Round(v.X * 1e3)),
					y: int64(math.Round(v.Y * 1e3)),
					z: int64(math.Round(v.Z * 1e3)),
				}
			}
			leftVerts := make(map[qpt]struct{}, halfTris*3)
			var volR, volL float64
			readTri := func(triIdx int) (v0, v1, v2 math3d.Vec3, vol float64) {
				i0 := int(mb.Indices[triIdx*3]) * 3
				i1 := int(mb.Indices[triIdx*3+1]) * 3
				i2 := int(mb.Indices[triIdx*3+2]) * 3
				v0 = math3d.Vec3{X: float64(mb.Positions[i0]), Y: float64(mb.Positions[i0+1]), Z: float64(mb.Positions[i0+2])}
				v1 = math3d.Vec3{X: float64(mb.Positions[i1]), Y: float64(mb.Positions[i1+1]), Z: float64(mb.Positions[i1+2])}
				v2 = math3d.Vec3{X: float64(mb.Positions[i2]), Y: float64(mb.Positions[i2+1]), Z: float64(mb.Positions[i2+2])}
				n := v1.Sub(v0).Cross(v2.Sub(v0))
				if math.IsNaN(n.X) || math.IsNaN(n.Y) || math.IsNaN(n.Z) || math.IsInf(n.X, 0) || math.IsInf(n.Y, 0) || math.IsInf(n.Z, 0) {
					t.Fatalf("tri %d has non-finite normal %v", triIdx, n)
				}
				return v0, v1, v2, v0.Dot(v1.Cross(v2)) / 6.0
			}
			for ti := 0; ti < halfTris; ti++ {
				l0, l1, l2, vl := readTri(halfTris + ti)
				volL += vl
				leftVerts[quant(l0)] = struct{}{}
				leftVerts[quant(l1)] = struct{}{}
				leftVerts[quant(l2)] = struct{}{}
			}
			for ti := 0; ti < halfTris; ti++ {
				r0, r1, r2, vr := readTri(ti)
				volR += vr
				for _, rv := range [3]math3d.Vec3{r0, r1, r2} {
					mir := math3d.Vec3{X: rv.X, Y: -rv.Y, Z: rv.Z}
					if _, ok := leftVerts[quant(mir)]; !ok {
						t.Fatalf("tri %d right vertex %v has no mirrored left partner %v", ti, rv, mir)
					}
				}
			}

			if volR <= 0 || volL <= 0 {
				t.Fatalf("expected positive outward-normal enclosed volume on both halves: volR=%v volL=%v", volR, volL)
			}
			if math.Abs(volR-volL)/volR > 5e-3 {
				t.Fatalf("mirrored half volume mismatch: volR=%v volL=%v", volR, volL)
			}
			if math.Abs(mb.BBox.Min.Y+mb.BBox.Max.Y) > 1e-4 {
				t.Fatalf("expected symmetric BBox Y bounds, got Min.Y=%v Max.Y=%v", mb.BBox.Min.Y, mb.BBox.Max.Y)
			}

			// Verify 4-section explicit zero sweep and dihedral bay is preserved in buildWingAnchors.
			if tt.wing.ID == "wing-4sec" {
				dih := effectiveWingDihedrals(tt.wing)
				anchorsR, _ := buildWingAnchors(tt.wing, dih, 1.0)
				anchorsL, _ := buildWingAnchors(tt.wing, dih, -1.0)
				if len(anchorsR) != 4 || len(anchorsL) != 4 {
					t.Fatalf("anchor counts R=%d L=%d, want 4", len(anchorsR), len(anchorsL))
				}
				if math.Abs(anchorsR[2].x-anchorsR[1].x) > 1e-9 || math.Abs(anchorsL[2].x-anchorsL[1].x) > 1e-9 {
					t.Fatalf("explicit 0-sweep bay 1->2 distorted: R dx=%v L dx=%v", anchorsR[2].x-anchorsR[1].x, anchorsL[2].x-anchorsL[1].x)
				}
				if math.Abs(anchorsR[2].z-anchorsR[1].z) > 1e-9 || math.Abs(anchorsL[2].z-anchorsL[1].z) > 1e-9 {
					t.Fatalf("explicit 0-dihedral bay 1->2 distorted: R dz=%v L dz=%v", anchorsR[2].z-anchorsR[1].z, anchorsL[2].z-anchorsL[1].z)
				}
			}
		})
	}
}
