package controlmesh

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func makeTestGridBox(minPt, maxPt math3d.Vec3, subdiv int) *mesh.PanelMesh {
	pm := &mesh.PanelMesh{}
	addFace := func(o, u, v math3d.Vec3) {
		n := subdiv
		base := uint32(len(pm.Vertices))
		for i := 0; i <= n; i++ {
			fu := float64(i) / float64(n)
			for j := 0; j <= n; j++ {
				fv := float64(j) / float64(n)
				pm.Vertices = append(pm.Vertices, o.Add(u.Scale(fu)).Add(v.Scale(fv)))
			}
		}
		stride := uint32(n + 1)
		for i := 0; i < n; i++ {
			for j := 0; j < n; j++ {
				v00 := base + uint32(i)*stride + uint32(j)
				v10 := v00 + stride
				v11 := v10 + 1
				v01 := v00 + 1
				pm.Faces = append(pm.Faces, [4]uint32{v00, v10, v11, v01})
				pm.FaceIsTri = append(pm.FaceIsTri, false)
			}
		}
	}
	dx := math3d.Vec3{X: maxPt.X - minPt.X}
	dy := math3d.Vec3{Y: maxPt.Y - minPt.Y}
	dz := math3d.Vec3{Z: maxPt.Z - minPt.Z}
	addFace(minPt, dy, dx)
	addFace(minPt.Add(dz), dx, dy)
	addFace(minPt, dx, dz)
	addFace(minPt.Add(dy), dz, dx)
	addFace(minPt, dz, dy)
	addFace(minPt.Add(dx), dy, dz)
	return pm
}

// TestBVHClearanceMatchesBruteForce verifies exact equivalence between the
// BVH + separating-plane path (>=64 tris) and the direct scan path on
// separated, grazing, and intersecting meshes.
func TestBVHClearanceMatchesBruteForce(t *testing.T) {
	cases := []struct {
		name string
		offX float64
	}{
		{"separated", 1.25},
		{"grazing", 1.003},
		{"intersecting", 0.75},
	}
	meshA := makeTestGridBox(math3d.Vec3{X: 0, Y: 0, Z: 0}, math3d.Vec3{X: 1, Y: 1, Z: 1}, 4) // 192 tris
	trisA, err := extractTrianglesInto(meshA, nil)
	if err != nil {
		t.Fatalf("extract A: %v", err)
	}
	bvhA := acquireTriBVH(trisA)
	defer releaseTriBVH(bvhA)
	aabbA := meshA.ComputeBBox()
	obbA := ComputeMeshOBB(meshA, math3d.Vec3{X: 1}, math3d.Vec3{Y: 1})
	bodyA := ColliderBody{ID: "a", Name: "A", IsControlSurface: true, Mesh: meshA, OBB: obbA}

	for _, tc := range cases {
		meshB := makeTestGridBox(math3d.Vec3{X: tc.offX, Y: 0.1, Z: -0.05}, math3d.Vec3{X: tc.offX + 1, Y: 1.1, Z: 0.95}, 4)
		trisB, err := extractTrianglesInto(meshB, nil)
		if err != nil {
			t.Fatalf("%s extract B: %v", tc.name, err)
		}
		bvhB := acquireTriBVH(trisB)
		aabbB := meshB.ComputeBBox()
		obbB := ComputeMeshOBB(meshB, math3d.Vec3{X: 1}, math3d.Vec3{Y: 1})
		bodyB := ColliderBody{ID: "b", Name: "B", IsControlSurface: true, Mesh: meshB, OBB: obbB}

		got := evaluatePairClearance(bodyA, trisA, bvhA, aabbA, obbA, bodyB, trisB, bvhB, aabbB, obbB, 0.005)
		want := evaluatePairClearance(bodyA, trisA, nil, aabbA, obbA, bodyB, trisB, nil, aabbB, obbB, 0.005)
		releaseTriBVH(bvhB)

		if got.Colliding != want.Colliding || got.MarginWarning != want.MarginWarning {
			t.Fatalf("%s flags mismatch: got=(coll=%v warn=%v) want=(coll=%v warn=%v)",
				tc.name, got.Colliding, got.MarginWarning, want.Colliding, want.MarginWarning)
		}
		if math.Abs(got.ClearanceM-want.ClearanceM) > 1e-12 {
			t.Fatalf("%s clearance mismatch: got=%.15g want=%.15g", tc.name, got.ClearanceM, want.ClearanceM)
		}
		if len(got.HighlightTriangles) != len(want.HighlightTriangles) {
			t.Fatalf("%s highlight tris mismatch: got=%d want=%d", tc.name, len(got.HighlightTriangles), len(want.HighlightTriangles))
		}
	}
}
