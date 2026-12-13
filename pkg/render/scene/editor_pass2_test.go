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
