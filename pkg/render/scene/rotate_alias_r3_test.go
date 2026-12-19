package scene

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// TestRotateMeshBufferAliasedNormalsNotDoubleRotated_R3_1 verifies that when
// Normals aliases SmoothNormals (via smoothNormalsAsFloat32), rotateMeshBufferAbout
// rotates every normal exactly once (1 * rotDeg), not twice (2 * rotDeg).
func TestRotateMeshBufferAliasedNormalsNotDoubleRotated_R3_1(t *testing.T) {
	smooth := [][3]float32{{0, 0, 1}, {0, 0, 1}, {0, 0, 1}}
	mb := &MeshBuffer{
		Positions:     []float32{0, 0, 0, 1, 0, 0, 0, 1, 0},
		Normals:       smoothNormalsAsFloat32(smooth),
		SmoothNormals: smooth,
		Indices:       []uint32{0, 1, 2},
		ComponentID:   []uint32{1},
		PanelID:       []uint32{1},
	}
	rot := math3d.Vec3{Y: 45}
	rotateMeshBufferAbout(mb, math3d.Vec3{}, rot)

	want := model.RotatePointEulerDeg(math3d.Vec3{Z: 1}, rot)
	for i := 0; i < 3; i++ {
		got := math3d.Vec3{
			X: float64(mb.SmoothNormals[i][0]),
			Y: float64(mb.SmoothNormals[i][1]),
			Z: float64(mb.SmoothNormals[i][2]),
		}
		if got.Dist(want) > 1e-5 {
			t.Fatalf("corner %d: got normal %+v, want %+v (double-rotation bug if rotated by 90 deg)", i, got, want)
		}
	}
}
