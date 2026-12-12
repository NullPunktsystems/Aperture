package l3

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestL3MalformedMeshAndGMRESGuards(t *testing.T) {
	t.Parallel()

	// Truncated FaceIsTri / Areas / Normals must return an error instead of panicking.
	badBuffers := &mesh.PanelMesh{
		Vertices: []math3d.Vec3{{X: 0}, {X: 1}, {Y: 1}},
		Faces:    [][4]uint32{{0, 1, 2, 2}},
	}
	if _, err := Solve(context.Background(), badBuffers, Config{Ref: aero.RefGeometry{SRef: 1, BRef: 1, CRef: 1}}); err == nil {
		t.Fatal("expected Solve to reject PanelMesh with missing FaceIsTri/Areas/Normals")
	}

	// Out-of-bounds vertex index in Faces must return an error instead of panicking.
	badIdx := &mesh.PanelMesh{
		Vertices:  []math3d.Vec3{{X: 0}, {X: 1}, {Y: 1}},
		Faces:     [][4]uint32{{0, 1, 99, 99}},
		FaceIsTri: []bool{true},
		Areas:     []float64{0.5},
		Normals:   []math3d.Vec3{{Z: 1}},
	}
	if _, err := Solve(context.Background(), badIdx, Config{Ref: aero.RefGeometry{SRef: 1, BRef: 1, CRef: 1}}); err == nil {
		t.Fatal("expected Solve to reject PanelMesh with out-of-bounds face vertex index")
	}

	// GMRES must reject undersized diagInv and non-finite RHS b without panicking or spinning maxIter.
	idMatVec := func(x, y []float64) { copy(y, x) }
	if _, err := linalg.GMRES(context.Background(), 3, idMatVec, []float64{1, 2, 3}, []float64{1}, 3, 10, 1e-6); err == nil {
		t.Fatal("expected GMRES to reject short diagInv")
	}
	if _, err := linalg.GMRES(context.Background(), 2, idMatVec, []float64{1, math.NaN()}, nil, 2, 50, 1e-6); err == nil {
		t.Fatal("expected GMRES to reject NaN RHS immediately")
	}
}
