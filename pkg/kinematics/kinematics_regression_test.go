package kinematics

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestRotateAndMirrorMalformedPanelMeshSafety(t *testing.T) {
	t.Parallel()

	// PanelMesh with omitted FaceIsTri/Normals/Areas and an OOB vertex index must not panic.
	malformed := &mesh.PanelMesh{
		Vertices: []math3d.Vec3{{X: 0, Y: 1, Z: 0}, {X: 1, Y: 1, Z: 0}, {X: 0, Y: 2, Z: 0}},
		Faces: [][4]uint32{
			{0, 1, 2, 99}, // OOB 4th quad vertex index
		},
	}
	rot := RotateMeshRodrigues(malformed, math3d.Vec3{}, math3d.Vec3{Y: 1}, 0.25)
	if rot == nil || len(rot.Faces) != 1 || len(rot.Normals) != 1 {
		t.Fatalf("unexpected rotated malformed PanelMesh: %+v", rot)
	}
	mir := MirrorMeshY(malformed)
	if mir == nil || len(mir.Faces) != 1 || mir.Vertices[0].Y != -1 {
		t.Fatalf("unexpected mirrored malformed PanelMesh: %+v", mir)
	}
}
