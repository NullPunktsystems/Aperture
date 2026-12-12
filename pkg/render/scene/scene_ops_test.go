package scene

import (
	"image/color"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestDelegatedSceneOpsOnApertureMeshes(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fus_main",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
						{StationX: 2.0, Width: 1.2, Height: 1.0, Shape: "ellipse"},
						{StationX: 4.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
					},
				},
			},
		},
	}

	base := BuildAircraftPreviewMesh(m)
	if base.TriangleCount() == 0 {
		t.Fatal("expected non-empty fuselage mesh")
	}

	// TransformBuffer: translate +5m in X and verify bounds shift cleanly.
	shifted := TransformBuffer(base, math3d.Vec3{X: 5.0}, math3d.Vec3{}, math3d.Vec3{X: 1, Y: 1, Z: 1})
	if shifted.TriangleCount() != base.TriangleCount() {
		t.Fatalf("TransformBuffer tri count = %d, want %d", shifted.TriangleCount(), base.TriangleCount())
	}
	if math.Abs(shifted.BBox.Min.X-(base.BBox.Min.X+5.0)) > 1e-4 {
		t.Fatalf("shifted Min.X = %.4f, want %.4f", shifted.BBox.Min.X, base.BBox.Min.X+5.0)
	}

	// MergeBuffers + ComputeBounds + RecalcSmoothNormals.
	merged := MergeBuffers(base, shifted)
	if merged.TriangleCount() != base.TriangleCount()*2 {
		t.Fatalf("MergeBuffers tri count = %d, want %d", merged.TriangleCount(), base.TriangleCount()*2)
	}
	bb := ComputeBounds(base, shifted)
	if math.Abs(bb.Min.X-base.BBox.Min.X) > 1e-4 || math.Abs(bb.Max.X-shifted.BBox.Max.X) > 1e-4 {
		t.Fatalf("ComputeBounds X = [%.4f, %.4f], want [%.4f, %.4f]", bb.Min.X, bb.Max.X, base.BBox.Min.X, shifted.BBox.Max.X)
	}
	RecalcSmoothNormals(merged, 0)
	if len(merged.SmoothNormals) != merged.TriangleCount()*3 {
		t.Fatalf("RecalcSmoothNormals len = %d, want %d", len(merged.SmoothNormals), merged.TriangleCount()*3)
	}

	// SliceMeshByPlane at X=2.07 (strictly interior to a loft bay) must produce a closed ring of cross-section segments.
	segs := SliceMeshByPlane(base, math3d.Vec3{X: 2.07}, math3d.Vec3{X: 1}, color.RGBA{R: 232, G: 111, B: 58, A: 255})
	if len(segs) < 16 {
		t.Fatalf("SliceMeshByPlane expected >= 16 cross-section segments, got %d", len(segs))
	}

	// BuildWireframeEdges emits edges for the preview mesh and deduplicates shared
	// edges on indexed meshes (e.g. a 2-triangle quad with 4 shared vertices -> 5 edges).
	wire := BuildWireframeEdges(base, color.RGBA{R: 180, G: 190, B: 200, A: 255})
	if len(wire) == 0 || len(wire) > base.TriangleCount()*3 {
		t.Fatalf("BuildWireframeEdges count = %d out of range (0, %d]", len(wire), base.TriangleCount()*3)
	}
	indexedQuad := &MeshBuffer{
		Positions: []float32{0, 0, 0, 1, 0, 0, 1, 1, 0, 0, 1, 0},
		Normals:   []float32{0, 0, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1},
		Indices:   []uint32{0, 1, 2, 0, 2, 3},
	}
	quadWire := BuildWireframeEdges(indexedQuad, color.RGBA{R: 180, G: 190, B: 200, A: 255})
	if len(quadWire) != 5 {
		t.Fatalf("BuildWireframeEdges(indexedQuad) = %d edges, want 5", len(quadWire))
	}
}
