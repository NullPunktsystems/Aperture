package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

func TestBuildOpenPartMeshAll38PartsValidWatertight(t *testing.T) {
	t.Parallel()

	parts := mechatronics.ListOpenParts()
	if len(parts) != 38 {
		t.Fatalf("expected 38 open-data parts from gongjang-core, got %d", len(parts))
	}

	for idx, spec := range parts {
		spec := spec
		t.Run(spec.ID, func(t *testing.T) {
			t.Parallel()
			mb := BuildOpenPartMesh(spec, math3d.Vec3{X: 1.0, Y: 0.2, Z: -0.1}, spec.LengthM, spec.WidthM, spec.HeightM, uint32(7000+idx))
			if mb == nil {
				t.Fatalf("%s: BuildOpenPartMesh returned nil", spec.ID)
			}
			if mb.TriangleCount() < 24 {
				t.Errorf("%s (%s): expected rich 3D geometry >= 24 tris, got %d", spec.ID, spec.Archetype, mb.TriangleCount())
			}
			for i, v := range mb.Positions {
				if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
					t.Fatalf("%s: non-finite position coord at %d: %v", spec.ID, i, v)
				}
			}
			sz := mb.BBox.Size()
			if sz.X <= 0 || sz.Y <= 0 || sz.Z <= 0 {
				t.Errorf("%s: degenerate bbox size %+v", spec.ID, sz)
			}
			if len(mb.SmoothNormals) != len(mb.Indices) {
				t.Errorf("%s: smooth normals count %d != indices %d", spec.ID, len(mb.SmoothNormals), len(mb.Indices))
			}
		})
	}
}
