package mesh

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertNoDegenerateEdges(t *testing.T, label string, m *PanelMesh) {
	t.Helper()
	for fi, f := range m.Faces {
		n := 4
		if m.FaceIsTri[fi] {
			n = 3
		}
		for k := 0; k < n; k++ {
			a := m.Vertices[f[k]]
			b := m.Vertices[f[(k+1)%n]]
			if a.Dist(b) <= 1e-9 {
				t.Fatalf("%s: face %d has degenerate edge (%d->%d) dist=%g", label, fi, f[k], f[(k+1)%n], a.Dist(b))
			}
		}
	}
}

func TestBuildFuselageMeshWithEndCapsWatertight(t *testing.T) {
	contour := [][2]float64{
		{0.0, 0.45},
		{0.55, 0.15},
		{0.35, -0.35},
		{-0.35, -0.35},
		{-0.55, 0.15},
	}

	cases := []struct {
		name      string
		spec      model.FuselageSpec
		wantMinX  float64
		wantMaxX  float64
	}{
		{
			name: "round_front_point_rear",
			spec: model.FuselageSpec{
				ID:           "f_rp",
				FrontCapType: model.FuselageCapRound,
				FrontCapLenM: 0.8,
				RearCapType:  model.FuselageCapPoint,
				RearCapLenM:  1.2,
				Sections: []model.FuselageSection{
					{StationX: 0, Width: 1.2, Height: 1.0, Shape: "ellipse"},
					{StationX: 5, Width: 1.2, Height: 1.0, Shape: "ellipse"},
				},
			},
			wantMinX: -0.8,
			wantMaxX: 6.2,
		},
		{
			name: "ogive_front_flat_rear",
			spec: model.FuselageSpec{
				ID:           "f_of",
				FrontCapType: model.FuselageCapOgive,
				FrontCapLenM: 1.5,
				RearCapType:  model.FuselageCapFlat,
				Sections: []model.FuselageSection{
					{StationX: 1, Width: 1.0, Height: 1.0, Shape: "superellipse", ExpTop: 2.5, ExpBot: 2.0},
					{StationX: 4, Width: 1.0, Height: 1.0, Shape: "superellipse", ExpTop: 2.5, ExpBot: 2.0},
				},
			},
			wantMinX: -0.5,
			wantMaxX: 4.0,
		},
		{
			name: "contour_offset_centerz",
			spec: model.FuselageSpec{
				ID:           "f_contour",
				OriginCAD:    math3d.Vec3{X: 0.5, Y: 0.2, Z: -0.1},
				FrontCapType: model.FuselageCapRound,
				FrontCapLenM: 0.6,
				RearCapType:  model.FuselageCapOgive,
				RearCapLenM:  0.9,
				Sections: []model.FuselageSection{
					{StationX: 0, CenterZ: 0.15, OffsetY: 0.3, ContourYZ: contour},
					{StationX: 3, CenterZ: 0.15, OffsetY: 0.3, ContourYZ: contour},
				},
			},
			wantMinX: -0.1,
			wantMaxX: 4.4,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ef, err := component.EvaluateFuselage(tc.spec, 24)
			if err != nil {
				t.Fatalf("EvaluateFuselage: %v", err)
			}
			pm := BuildFuselageMesh(ef, 1, 1)
			if pm == nil {
				t.Fatal("BuildFuselageMesh returned nil")
			}
			if !pm.IsWatertight() {
				t.Fatalf("%s: mesh is not watertight", tc.name)
			}
			if chi := pm.EulerCharacteristic(); chi != 2 {
				t.Fatalf("%s: EulerCharacteristic = %d, want 2", tc.name, chi)
			}
			assertNoDegenerateEdges(t, tc.name, pm)
			if pm.Volume() <= 0 || pm.WetArea() <= 0 {
				t.Fatalf("%s: non-positive volume=%g or wetArea=%g", tc.name, pm.Volume(), pm.WetArea())
			}
			bb := pm.ComputeBBox()
			if math.Abs(bb.Min.X-tc.wantMinX) > 1e-6 || math.Abs(bb.Max.X-tc.wantMaxX) > 1e-6 {
				t.Fatalf("%s: bbox X = [%.6f, %.6f], want [%.6f, %.6f]",
					tc.name, bb.Min.X, bb.Max.X, tc.wantMinX, tc.wantMaxX)
			}
		})
	}
}
