package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	gjscene "github.com/NullPunktsystems/Gongjang-core/pkg/render/scene"
)

func cross2DYZ(a, b, c [2]float64) float64 {
	return (b[0]-a[0])*(c[1]-a[1]) - (b[1]-a[1])*(c[0]-a[0])
}

func TestTriangulatePolygonYZ_ConcaveVNotch(t *testing.T) {
	// Concave V-notch dorsal groove: top center pulled deep below (0, 0) centroid.
	// A naive centroid fan to (0, 0) would create overlapping/inverted triangles.
	poly := [][2]float64{
		{0.0, -0.35},  // Deep concave V-notch apex (below centroid)
		{-0.65, 0.55}, // Left dorsal ridge
		{-0.90, 0.10}, // Left flank
		{-0.65, -0.60},
		{0.0, -0.75},  // Ventral keel
		{0.65, -0.60},
		{0.90, 0.10},  // Right flank
		{0.65, 0.55},  // Right dorsal ridge
	}

	wantArea := math.Abs(polygonSignedAreaYZ(poly)) * 0.5
	tris := triangulatePolygonYZ(poly)
	if len(tris) != len(poly)-2 {
		t.Fatalf("got %d triangles, want %d", len(tris), len(poly)-2)
	}

	var gotArea float64
	for i, tr := range tris {
		cr := cross2DYZ(poly[tr[0]], poly[tr[1]], poly[tr[2]])
		if cr <= 0 {
			t.Fatalf("triangle %d (%v) has non-positive CCW cross product %g", i, tr, cr)
		}
		gotArea += cr * 0.5
	}
	if math.Abs(gotArea-wantArea) > 1e-9 {
		t.Fatalf("area mismatch: got %.9f, want %.9f", gotArea, wantArea)
	}

	// Reversed (CW) input must produce identical positive area and strictly CCW triangles.
	rev := make([][2]float64, len(poly))
	for i := range poly {
		rev[i] = poly[len(poly)-1-i]
	}
	revTris := triangulatePolygonYZ(rev)
	var revArea float64
	for i, tr := range revTris {
		cr := cross2DYZ(rev[tr[0]], rev[tr[1]], rev[tr[2]])
		if cr <= 0 {
			t.Fatalf("reversed input triangle %d has non-positive cross %g", i, cr)
		}
		revArea += cr * 0.5
	}
	if math.Abs(revArea-wantArea) > 1e-9 {
		t.Fatalf("reversed area mismatch: got %.9f, want %.9f", revArea, wantArea)
	}
}

func TestAppendClosedCap_ConcaveVNotchNormalsAndArea(t *testing.T) {
	// Deep U/V-channel cross-section where the notch sits below CenterZ.
	contour := [][2]float64{
		{0.0, -0.30},
		{-0.55, 0.50},
		{-0.85, 0.15},
		{-0.70, -0.55},
		{0.0, -0.70},
		{0.70, -0.55},
		{0.85, 0.15},
		{0.55, 0.50},
	}
	sec := model.FuselageSection{
		StationX:  2.0,
		Width:     1.70,
		Height:    1.20,
		ContourYZ: contour,
	}
	fuse := model.FuselageSpec{
		OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
		Sections:  []model.FuselageSection{sec},
	}

	yz := evalClosedSectionYZ(sec, fuselageClosedSegs, true)
	wantArea := math.Abs(polygonSignedAreaYZ(yz)) * 0.5

	for _, tc := range []struct {
		name      string
		isAft     bool
		wantNormX float64
	}{
		{name: "nose_cap_faces_neg_X", isAft: false, wantNormX: -1.0},
		{name: "aft_cap_faces_pos_X", isAft: true, wantNormX: 1.0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mb := &MeshBuffer{}
			pid := uint32(1)
			appendClosedCap(mb, fuse, sec, fuselageClosedSegs, tc.isAft, 10, &pid)

			if len(mb.Indices) == 0 || len(mb.Indices)%3 != 0 {
				t.Fatalf("unexpected index count %d", len(mb.Indices))
			}

			vecAt := func(idx uint32) math3d.Vec3 {
				o := int(idx) * 3
				return math3d.Vec3{
					X: float64(mb.Positions[o]),
					Y: float64(mb.Positions[o+1]),
					Z: float64(mb.Positions[o+2]),
				}
			}
			var totalArea float64
			for i := 0; i < len(mb.Indices); i += 3 {
				a := vecAt(mb.Indices[i])
				b := vecAt(mb.Indices[i+1])
				c := vecAt(mb.Indices[i+2])
				n := b.Sub(a).Cross(c.Sub(a))
				mag := math.Sqrt(n.X*n.X + n.Y*n.Y + n.Z*n.Z)
				if mag <= 1e-12 {
					t.Fatalf("degenerate zero-area cap triangle at %d", i/3)
				}
				nx := n.X / mag
				if math.Abs(nx-tc.wantNormX) > 1e-6 {
					t.Fatalf("cap triangle %d normal.X = %.6f, want %.1f (inverted triangle!)", i/3, nx, tc.wantNormX)
				}
				totalArea += mag * 0.5
			}
			if math.Abs(totalArea-wantArea) > 1e-4 {
				t.Fatalf("cap area = %.6f, want %.6f", totalArea, wantArea)
			}
		})
	}
}

func TestCockpitInteriorFlagStamping(t *testing.T) {
	// 1. Closed concave V-notch fuselage must have ZERO PanelFlagCockpitInterior vertices.
	concave := [][2]float64{
		{0.0, -0.25}, {-0.60, 0.50}, {-0.85, 0.05}, {-0.65, -0.55},
		{0.0, -0.70}, {0.65, -0.55}, {0.85, 0.05}, {0.60, 0.50},
	}
	closedFuse := model.FuselageSpec{
		ID: "closed_concave",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.7, Height: 1.2, ContourYZ: concave},
			{StationX: 4.0, Width: 1.7, Height: 1.2, ContourYZ: concave},
		},
	}
	mbClosed := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{closedFuse}},
	})
	for i, pid := range mbClosed.PanelID {
		if (pid & gjscene.PanelFlagCockpitInterior) != 0 {
			t.Fatalf("closed concave fuselage triangle %d unexpectedly stamped with PanelFlagCockpitInterior", i)
		}
	}

	// 2. Mixed open-cockpit fuselage must stamp PanelFlagCockpitInterior on inner tub triangles
	// while leaving outer skin untagged.
	mixedFuse := model.FuselageSpec{
		ID:   "main_fuselage",
		Role: "fuselage",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.8, Height: 0.8},
			{StationX: 2.0, Width: 1.4, Height: 1.2, OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
			{StationX: 4.5, Width: 1.4, Height: 1.2, OpenLoop: true, OpenArcStartDeg: 180, OpenArcEndDeg: 360},
			{StationX: 8.0, Width: 1.0, Height: 1.0},
		},
	}
	mbMixed := BuildAircraftPreviewMesh(&model.AircraftModel{
		Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{mixedFuse}},
	})
	var interiorCount, exteriorCount int
	for _, pid := range mbMixed.PanelID {
		if (pid & gjscene.PanelFlagCockpitInterior) != 0 {
			interiorCount++
		} else {
			exteriorCount++
		}
	}
	if interiorCount == 0 {
		t.Fatalf("mixed open-cockpit fuselage emitted 0 vertices with PanelFlagCockpitInterior")
	}
	if exteriorCount == 0 {
		t.Fatalf("mixed open-cockpit fuselage emitted 0 untagged exterior vertices")
	}
}
