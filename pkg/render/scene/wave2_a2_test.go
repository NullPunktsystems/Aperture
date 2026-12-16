package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestWingTwistAndIncidenceMeshVertices(t *testing.T) {
	makeWingModel := func(incidenceRad, tipTwistRad float64) *model.AircraftModel {
		return &model.AircraftModel{
			Geometry: model.GeometryTree{
				Wings: []model.WingSpec{
					{
						ID: "w1", Name: "Twisted Wing", Role: "main_wing",
						Symmetric: false,
						Incidence: incidenceRad,
						OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
						Sections: []model.WingSection{
							{SpanY: 0.0, Chord: 1.0, TwistRad: 0.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
							{SpanY: 2.0, Chord: 1.0, TwistRad: tipTwistRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						},
					},
				},
			},
		}
	}

	flatMB := BuildAircraftPreviewMesh(makeWingModel(0, 0))
	const incRad = 10.0 * math.Pi / 180.0
	const tipWashoutRad = -15.0 * math.Pi / 180.0
	twMB := BuildAircraftPreviewMesh(makeWingModel(incRad, tipWashoutRad))

	// At root (Y≈0), +10 deg incidence drops TE (X≈1) by -chord*sin(10 deg) ≈ -0.1736 m.
	// At tip (Y≈2), net twist is 10 - 15 = -5 deg, lifting TE by +chord*sin(5 deg) ≈ +0.0872 m.
	rootTEZ := func(mb *MeshBuffer) float64 {
		bestX := -1e9
		bestZ := 0.0
		for i := 0; i+2 < len(mb.Positions); i += 3 {
			x, y, z := float64(mb.Positions[i]), float64(mb.Positions[i+1]), float64(mb.Positions[i+2])
			if math.Abs(y) < 0.05 && x > bestX {
				bestX = x
				bestZ = z
			}
		}
		return bestZ
	}
	tipTEZ := func(mb *MeshBuffer) float64 {
		bestX := -1e9
		bestZ := 0.0
		for i := 0; i+2 < len(mb.Positions); i += 3 {
			x, y, z := float64(mb.Positions[i]), float64(mb.Positions[i+1]), float64(mb.Positions[i+2])
			if math.Abs(y-2.0) < 0.05 && x > bestX {
				bestX = x
				bestZ = z
			}
		}
		return bestZ
	}

	if math.Abs(rootTEZ(flatMB)) > 0.01 {
		t.Fatalf("flat root TE Z = %.4f, want ~0", rootTEZ(flatMB))
	}
	wantRootZ := -math.Sin(incRad)
	if math.Abs(rootTEZ(twMB)-wantRootZ) > 0.015 {
		t.Fatalf("twisted root TE Z = %.4f, want %.4f", rootTEZ(twMB), wantRootZ)
	}
	wantTipZ := -math.Sin(incRad + tipWashoutRad)
	if math.Abs(tipTEZ(twMB)-wantTipZ) > 0.015 {
		t.Fatalf("twisted tip TE Z = %.4f, want %.4f", tipTEZ(twMB), wantTipZ)
	}
}

func TestNacelleAndPropellerPreviewRenderingAndCompIDs(t *testing.T) {
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "fus_1", Name: "Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0, Width: 0.4, Height: 0.4},
						{StationX: 2.0, Width: 0.4, Height: 0.4},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{
					ID: "nac_1", Name: "Engine Nacelle 1",
					OriginCAD: math3d.Vec3{X: 0.5, Y: 0.8, Z: -0.1},
					Length:    1.0, InletDia: 0.25, MaxDia: 0.32, ExitDia: 0.22,
					InletType: "pitot", NozzleType: "convergent", Symmetric: true,
				},
				{
					ID: "propeller_2", Name: "Propeller Drive 2",
					OriginCAD: math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
					Length:    0.30, InletDia: 0.10, MaxDia: 0.14, ExitDia: 0.09,
					InletType:  component.PropConfigTractor,
					NozzleType: component.EncodePropellerNacelleParams(0.70, 0.42, 3),
				},
			},
		},
	}

	mb := BuildAircraftPreviewMesh(m)
	if mb.TriangleCount() == 0 {
		t.Fatalf("expected non-empty mesh")
	}
	// Fuselage = compID 1, Nacelle 0 = compID 2, Propeller Nacelle 1 = compID 3.
	counts := map[uint32]int{}
	for _, cid := range mb.ComponentID {
		counts[cid]++
	}
	if counts[2] == 0 || counts[3] == 0 {
		t.Fatalf("expected triangles for nacelles compID 2 & 3, got counts=%v", counts)
	}
	// Symmetric nacelle at Y=+0.8 must mirror to Y <= -0.8.
	if mb.BBox.Min.Y > -0.80 || mb.BBox.Max.Y < 0.80 {
		t.Fatalf("symmetric nacelle bbox missing mirrored side: %+v", mb.BBox)
	}
	names := BuildComponentNames(m)
	if names[2] != "nac_1" || names[3] != "propeller_2" {
		t.Fatalf("BuildComponentNames mismatch: %v", names)
	}
}
