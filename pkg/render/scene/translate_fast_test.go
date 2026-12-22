package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestComponentVertIndex_TranslateSnapshotMatchesFullScan(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Revision: "rev-translate-fast",
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:        "fus-1",
				Name:      "Fuselage",
				OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
					{StationX: 2.0, Width: 0.8, Height: 0.8, Shape: "ellipse"},
					{StationX: 5.0, Width: 0.2, Height: 0.2, Shape: "ellipse"},
				},
			}},
			Wings: []model.WingSpec{{
				ID:        "wing-1",
				Name:      "Main Wing",
				Role:      "main_wing",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 1.5, Y: 0.3, Z: 0.0},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 1.4, SweepRad: 0.2, Dihedral: 0.05, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					{SpanY: 2.0, Chord: 0.9, SweepRad: 0.3, Dihedral: 0.08, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					{SpanY: 4.0, Chord: 0.5, SweepRad: 0.1, Dihedral: 0.15, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
				},
			}},
		},
	}

	base := BuildAircraftPreviewMeshWithWorkers(m, ControlDeflections{}, nil, 1)
	if base == nil || base.TriangleCount() == 0 {
		t.Fatal("expected non-empty preview mesh")
	}
	origPos := append([]float32(nil), base.Positions...)

	tests := []struct {
		name    string
		compSet map[uint32]bool
		symSet  map[uint32]bool
		delta   [3]float32
	}{
		{
			name:    "asymmetric fuselage X/Y/Z",
			compSet: map[uint32]bool{1: true},
			symSet:  nil,
			delta:   [3]float32{1.25, -0.5, 0.75},
		},
		{
			name:    "symmetric wing lateral Y mirrors port side",
			compSet: map[uint32]bool{2: true},
			symSet:  map[uint32]bool{2: true},
			delta:   [3]float32{0.8, 0.4, -0.3},
		},
		{
			name:    "multi-component fuselage and symmetric wing",
			compSet: map[uint32]bool{1: true, 2: true},
			symSet:  map[uint32]bool{2: true},
			delta:   [3]float32{-0.6, 0.35, 0.9},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			idx := BuildComponentVertIndex(base, tt.compSet, tt.symSet)
			if idx == nil {
				t.Fatal("BuildComponentVertIndex returned nil")
			}
			got := idx.TranslateSnapshot(tt.delta[0], tt.delta[1], tt.delta[2])
			if got == nil {
				t.Fatal("TranslateSnapshot returned nil")
			}

			// Verify base was never mutated.
			for i := range origPos {
				if base.Positions[i] != origPos[i] {
					t.Fatalf("base.Positions[%d] mutated: got %v, want %v", i, base.Positions[i], origPos[i])
				}
			}

			// Verify incremental BBox matches full ComputeBBox.
			wantBBox := *got
			wantBBox.ComputeBBox()
			if got.BBox.Min.Dist(wantBBox.BBox.Min) > 1e-4 || got.BBox.Max.Dist(wantBBox.BBox.Max) > 1e-4 {
				t.Fatalf("incremental BBox = %+v, want %+v", got.BBox, wantBBox.BBox)
			}

			// Verify symmetric wing Y-shift moved +Y vertices by +dy and -Y vertices by -dy.
			if tt.symSet[2] && tt.delta[1] != 0 {
				if len(idx.PosVerts) == 0 || len(idx.NegYVerts) == 0 {
					t.Fatalf("expected both PosVerts (%d) and NegYVerts (%d) for symmetric wing", len(idx.PosVerts), len(idx.NegYVerts))
				}
				pv := int(idx.PosVerts[0]) * 3
				nv := int(idx.NegYVerts[0]) * 3
				if math.Abs(float64(got.Positions[pv+1]-(base.Positions[pv+1]+tt.delta[1]))) > 1e-5 {
					t.Fatalf("pos-side Y shift mismatch: got %v, want %v", got.Positions[pv+1], base.Positions[pv+1]+tt.delta[1])
				}
				if math.Abs(float64(got.Positions[nv+1]-(base.Positions[nv+1]-tt.delta[1]))) > 1e-5 {
					t.Fatalf("neg-side Y shift mismatch: got %v, want %v", got.Positions[nv+1], base.Positions[nv+1]-tt.delta[1])
				}
			}
		})
	}
}

func TestTranslateMeshRigid_BBoxAndImmutability(t *testing.T) {
	t.Parallel()
	src := &MeshBuffer{
		Positions: []float32{0, 0, 0, 1, 2, 3, -1, 0.5, -2},
		Indices:   []uint32{0, 1, 2},
	}
	src.ComputeBBox()

	got := TranslateMeshRigid(src, 2.0, -1.5, 4.0)
	if got == nil {
		t.Fatal("TranslateMeshRigid returned nil")
	}
	if src.Positions[0] != 0 || src.Positions[1] != 0 || src.Positions[2] != 0 {
		t.Fatal("TranslateMeshRigid mutated source Positions")
	}
	ref := *got
	ref.ComputeBBox()
	if got.BBox.Min.Dist(ref.BBox.Min) > 1e-5 || got.BBox.Max.Dist(ref.BBox.Max) > 1e-5 {
		t.Fatalf("rigid BBox = %+v, want %+v", got.BBox, ref.BBox)
	}
}
