package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestHollowCylinderSplitRimNormalsAndInwardWall(t *testing.T) {
	// 32-point circular ContourYZ to exercise smooth contour resampling + split rim creases.
	const nPts = 32
	contour := make([][2]float64, nPts)
	for i := 0; i < nPts; i++ {
		ang := 2.0 * math.Pi * float64(i) / float64(nPts)
		contour[i] = [2]float64{0.5 * math.Cos(ang), 0.5 * math.Sin(ang)}
	}
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "hollow-tube-test", Name: "Hollow Tube"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:              "tube-1",
				Name:            "Hollow Tube",
				OpenNose:        true,
				OpenAft:         true,
				ShellThicknessM: 0.05,
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 1.0, Height: 1.0, Shape: "ellipse", ContourYZ: contour},
					{StationX: 4.0, Width: 1.0, Height: 1.0, Shape: "ellipse", ContourYZ: contour},
				},
			}},
		},
	}
	mb := BuildAircraftPreviewMesh(m)
	if mb == nil || mb.TriangleCount() == 0 {
		t.Fatalf("expected non-empty hollow cylinder mesh")
	}

	innerVertsChecked := 0
	badInnerNormals := 0
	for i := 0; i+2 < len(mb.Positions) && i+2 < len(mb.Normals); i += 3 {
		x := float64(mb.Positions[i])
		y := float64(mb.Positions[i+1])
		z := float64(mb.Positions[i+2])
		// Sample strictly inside the cylindrical bore away from the two rim shrouds.
		if x < 0.8 || x > 3.2 {
			continue
		}
		rad := math.Hypot(y, z)
		if rad > 0.40 && rad < 0.475 {
			innerVertsChecked++
			inward := math3d.Vec3{X: 0, Y: -y / rad, Z: -z / rad}
			n := math3d.Vec3{
				X: float64(mb.Normals[i]),
				Y: float64(mb.Normals[i+1]),
				Z: float64(mb.Normals[i+2]),
			}
			if n.Dot(inward) < 0.90 || math.Abs(n.X) > 0.12 {
				badInnerNormals++
			}
		}
	}
	if innerVertsChecked < 50 {
		t.Fatalf("expected >= 50 inner cylindrical wall vertices, found %d", innerVertsChecked)
	}
	if badInnerNormals > 0 {
		t.Fatalf("found %d inner-wall vertex normals with inverted direction or rim axial bleed", badInnerNormals)
	}
}

func TestWingWithNoControlsRendersCleanZeroSeams(t *testing.T) {
	baseModel := func(withControls bool) *model.AircraftModel {
		m := &model.AircraftModel{
			Meta: model.AircraftMetadata{ID: "clean-wing-test", Name: "Clean Wing"},
			Geometry: model.GeometryTree{
				Wings: []model.WingSpec{{
					ID:        "wing-main",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.4, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 5.0, Chord: 1.2, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				}},
			},
		}
		if withControls {
			m.Geometry.Controls = []model.ControlSurfaceSpec{
				{
					ID:           "wing-main-flap",
					ParentID:     "wing-main",
					Type:         "flap",
					Slot:         model.SlotFlap,
					EtaIn:        0.12,
					EtaOut:       0.52,
					HingeFracIn:  0.72,
					HingeFracOut: 0.72,
					Symmetric:    true,
				},
			}
		}
		return m
	}

	// Clean wing with zero configured controls must be unaffected by flap/aileron deflections
	// and must not emit hardcoded decorative cutout/fairing triangles.
	cleanZero := BuildAircraftPreviewMeshWithControls(baseModel(false), ControlDeflections{})
	cleanDefl := BuildAircraftPreviewMeshWithControls(baseModel(false), ControlDeflections{FlapDeg: 25, AileronDeg: 20, SlatDeg: 15})
	if cleanZero.TriangleCount() == 0 {
		t.Fatalf("expected non-empty clean wing mesh")
	}
	if cleanZero.TriangleCount() != cleanDefl.TriangleCount() {
		t.Fatalf("clean wing with no ControlSurfaceSpec changed tri count under deflections: %d vs %d",
			cleanZero.TriangleCount(), cleanDefl.TriangleCount())
	}
	for i := 0; i < len(cleanZero.Positions) && i < len(cleanDefl.Positions); i++ {
		if math.Abs(float64(cleanZero.Positions[i]-cleanDefl.Positions[i])) > 1e-6 {
			t.Fatalf("clean wing with no ControlSurfaceSpec moved vertex coord %d under control deflection", i)
		}
	}

	// Wing with a real ControlSurfaceSpec must emit cutout/flap geometry and respond to FlapDeg.
	withFlapZero := BuildAircraftPreviewMeshWithControls(baseModel(true), ControlDeflections{})
	withFlapDefl := BuildAircraftPreviewMeshWithControls(baseModel(true), ControlDeflections{FlapDeg: 25})
	if withFlapZero.TriangleCount() <= cleanZero.TriangleCount() {
		t.Fatalf("expected wing with real flap ControlSurfaceSpec to add control geometry: clean=%d withFlap=%d",
			cleanZero.TriangleCount(), withFlapZero.TriangleCount())
	}
	movedVerts := 0
	for i := 0; i+2 < len(withFlapZero.Positions) && i+2 < len(withFlapDefl.Positions); i += 3 {
		dx := float64(withFlapZero.Positions[i] - withFlapDefl.Positions[i])
		dy := float64(withFlapZero.Positions[i+1] - withFlapDefl.Positions[i+1])
		dz := float64(withFlapZero.Positions[i+2] - withFlapDefl.Positions[i+2])
		if math.Sqrt(dx*dx+dy*dy+dz*dz) > 0.02 {
			movedVerts++
		}
	}
	if movedVerts == 0 {
		t.Fatalf("expected configured flap ControlSurfaceSpec to deflect vertices when FlapDeg=25")
	}
}

func TestCentripetalResamplingZeroOvershootOnUnevenControlPoints(t *testing.T) {
	// Closed contour with extreme uneven vertex spacing (tiny 0.02m cluster adjacent
	// to long 1.2m spans) that causes uniform/chord-scaled splines to loop/overshoot.
	uneven := [][2]float64{
		{0.00, 0.80},
		{-0.015, 0.799},
		{-0.03, 0.796},
		{-0.95, 0.25},
		{-1.00, 0.00},
		{-0.95, -0.25},
		{-0.02, -0.798},
		{0.00, -0.80},
		{0.02, -0.798},
		{0.95, -0.25},
		{1.00, 0.00},
		{0.95, 0.25},
		{0.03, 0.796},
		{0.015, 0.799},
	}
	res := smoothResampleClosedContourYZ(uneven, 96)
	if len(res) != 96 {
		t.Fatalf("expected 96 resampled points, got %d", len(res))
	}

	// 1. Verify strictly positive CCW area (no loop inversion) and tight radial bounds (zero overshoot spikes).
	if area2 := polygonSignedAreaYZ(res); area2 <= 0 {
		t.Fatalf("resampled contour inverted winding: signed area2 = %.6f", area2)
	}
	for i, pt := range res {
		if math.IsNaN(pt[0]) || math.IsNaN(pt[1]) {
			t.Fatalf("non-finite resampled point at %d: %v", i, pt)
		}
		if math.Abs(pt[0]) > 1.08 || math.Abs(pt[1]) > 0.88 {
			t.Fatalf("centripetal resampling overshot control envelope at %d: (%.4f, %.4f)", i, pt[0], pt[1])
		}
	}

	// 2. Verify zero self-intersecting edges (zero overshoot loops).
	n := len(res)
	for i := 0; i < n; i++ {
		in := (i + 1) % n
		for j := i + 2; j < n; j++ {
			if i == 0 && j == n-1 {
				continue
			}
			jn := (j + 1) % n
			if segmentsProperlyIntersect2D(res[i], res[in], res[j], res[jn]) {
				t.Fatalf("overshoot self-intersection detected between edges %d-%d and %d-%d", i, in, j, jn)
			}
		}
	}

	// 3. Verify sharp 90-degree square corners remain crisp (zero rounding bulge outside [-1,1]).
	square := [][2]float64{{1, 1}, {-1, 1}, {-1, -1}, {1, -1}}
	resSq := smoothResampleClosedContourYZ(square, 64)
	for i, pt := range resSq {
		if math.Abs(pt[0]) > 1.001 || math.Abs(pt[1]) > 1.001 {
			t.Fatalf("sharp square corner bulged at %d: %v", i, pt)
		}
	}
}

func TestInwardShellMiterClampNoSelfIntersectionOnConcaveAndSharpCorners(t *testing.T) {
	// Concave V-notch + sharp 90-deg bottom corners with thick shell wall (0.14m).
	concave := [][2]float64{
		{0.0, 0.15},   // sharp concave V-notch dipping inward at top
		{-0.55, 0.70}, // sharp upper-left peak
		{-0.65, -0.55},
		{0.65, -0.55},
		{0.55, 0.70}, // sharp upper-right peak
	}
	res := smoothResampleClosedContourYZ(concave, 64)
	inner := insetClosedRingYZ(res, 0.14)
	if len(inner) != len(res) {
		t.Fatalf("inner len %d != outer len %d", len(inner), len(res))
	}

	// Winding must remain strictly positive (same CCW orientation as outer ring).
	outerArea := polygonSignedAreaYZ(res)
	innerArea := polygonSignedAreaYZ(inner)
	if outerArea <= 0 || innerArea <= 0 || innerArea >= outerArea {
		t.Fatalf("invalid inner ring area: outer=%.4f inner=%.4f", outerArea, innerArea)
	}

	// Zero self-intersections on inner ring.
	n := len(inner)
	for i := 0; i < n; i++ {
		in := (i + 1) % n
		for j := i + 2; j < n; j++ {
			if i == 0 && j == n-1 {
				continue
			}
			jn := (j + 1) % n
			if segmentsProperlyIntersect2D(inner[i], inner[in], inner[j], inner[jn]) {
				t.Fatalf("clamped inward shell wall self-intersected between edges %d-%d and %d-%d", i, in, j, jn)
			}
		}
	}

	// Build full hollow tube mesh with this concave cross-section and verify finite non-degenerate output.
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "concave-hollow", Name: "Concave Hollow"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:              "concave-1",
				Name:            "Concave Tube",
				OpenNose:        true,
				OpenAft:         true,
				ShellThicknessM: 0.10,
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 1.3, Height: 1.25, ContourYZ: concave},
					{StationX: 3.0, Width: 1.3, Height: 1.25, ContourYZ: concave},
				},
			}},
		},
	}
	mb := BuildAircraftPreviewMesh(m)
	if mb == nil || mb.TriangleCount() == 0 {
		t.Fatalf("expected non-empty concave hollow tube mesh")
	}
}

func segmentsProperlyIntersect2D(a, b, c, d [2]float64) bool {
	if math.Max(a[0], b[0]) < math.Min(c[0], d[0])-1e-9 ||
		math.Max(c[0], d[0]) < math.Min(a[0], b[0])-1e-9 ||
		math.Max(a[1], b[1]) < math.Min(c[1], d[1])-1e-9 ||
		math.Max(c[1], d[1]) < math.Min(a[1], b[1])-1e-9 {
		return false
	}
	d1 := cross2DYZ(a, b, c)
	d2 := cross2DYZ(a, b, d)
	d3 := cross2DYZ(c, d, a)
	d4 := cross2DYZ(c, d, b)
	return ((d1 > 1e-12 && d2 < -1e-12) || (d1 < -1e-12 && d2 > 1e-12)) &&
		((d3 > 1e-12 && d4 < -1e-12) || (d3 < -1e-12 && d4 > 1e-12))
}
