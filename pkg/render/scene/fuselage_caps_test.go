package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func meshSignedVolume(mb *MeshBuffer) float64 {
	var vol6 float64
	for i := 0; i+2 < len(mb.Indices); i += 3 {
		i0 := mb.Indices[i] * 3
		i1 := mb.Indices[i+1] * 3
		i2 := mb.Indices[i+2] * 3
		v0 := math3d.Vec3{X: float64(mb.Positions[i0]), Y: float64(mb.Positions[i0+1]), Z: float64(mb.Positions[i0+2])}
		v1 := math3d.Vec3{X: float64(mb.Positions[i1]), Y: float64(mb.Positions[i1+1]), Z: float64(mb.Positions[i1+2])}
		v2 := math3d.Vec3{X: float64(mb.Positions[i2]), Y: float64(mb.Positions[i2+1]), Z: float64(mb.Positions[i2+2])}
		vol6 += v0.Dot(v1.Cross(v2))
	}
	return vol6 / 6.0
}

func TestSceneFuselageEndCapsGeometryAndNormals(t *testing.T) {
	base := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:   "f1",
				Name: "Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.1, Width: 1.0, Height: 0.8, Shape: "ellipse"},
					{StationX: 4.0, CenterZ: 0.1, Width: 1.0, Height: 0.8, Shape: "ellipse"},
				},
			}},
		},
	}
	mbBase := BuildAircraftPreviewMesh(base)

	flat := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "f1",
				Name:         "Fuselage",
				OpenNose:     true,
				FrontCapType: model.FuselageCapFlat,
				RearCapType:  model.FuselageCapFlat,
				Sections:     base.Geometry.Fuselages[0].Sections,
			}},
		},
	}
	mbFlat := BuildAircraftPreviewMesh(flat)
	if mbBase.TriangleCount() != mbFlat.TriangleCount() {
		t.Fatalf("explicit flat cap overriding OpenNose should match default closed fuselage tri count: got %d want %d",
			mbFlat.TriangleCount(), mbBase.TriangleCount())
	}

	capped := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "f1",
				Name:         "Fuselage",
				FrontCapType: model.FuselageCapRound,
				FrontCapLenM: 0.7,
				RearCapType:  model.FuselageCapPoint,
				RearCapLenM:  1.1,
				Sections:     base.Geometry.Fuselages[0].Sections,
			}},
		},
	}
	mbCapped := BuildAircraftPreviewMesh(capped)
	if math.Abs(mbCapped.BBox.Min.X-(-0.7)) > 1e-4 || math.Abs(mbCapped.BBox.Max.X-5.1) > 1e-4 {
		t.Fatalf("capped scene BBox X = [%.4f, %.4f], want [-0.7000, 5.1000]", mbCapped.BBox.Min.X, mbCapped.BBox.Max.X)
	}
	volBase := meshSignedVolume(mbBase)
	volCapped := meshSignedVolume(mbCapped)
	if volCapped <= volBase {
		t.Fatalf("capped fuselage signed volume (%g) must exceed uncapped (%g) with outward CCW winding", volCapped, volBase)
	}

	// Verify ContourYZ + OffsetY + CenterZ + RotationDeg + Symmetric
	contour := [][2]float64{
		{0.0, 0.4},
		{0.5, 0.0},
		{0.0, -0.4},
		{-0.5, 0.0},
	}
	sym := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:           "boom",
				Symmetric:    true,
				OriginCAD:    math3d.Vec3{X: 1.0, Y: 2.0, Z: 0.0},
				RotationDeg:  math3d.Vec3{X: 0, Y: 15, Z: 0},
				FrontCapType: model.FuselageCapOgive,
				FrontCapLenM: 0.8,
				RearCapType:  model.FuselageCapRound,
				RearCapLenM:  0.5,
				Sections: []model.FuselageSection{
					{StationX: 0.0, CenterZ: 0.2, OffsetY: 0.1, ContourYZ: contour},
					{StationX: 3.0, CenterZ: 0.2, OffsetY: 0.1, ContourYZ: contour},
				},
			}},
		},
	}
	mbSym := BuildAircraftPreviewMesh(sym)
	if mbSym.BBox.Min.Y >= -1.5 || mbSym.BBox.Max.Y <= 1.5 {
		t.Fatalf("expected symmetric boom caps on both +Y and -Y, got BBox Y=[%.3f, %.3f]", mbSym.BBox.Min.Y, mbSym.BBox.Max.Y)
	}
	if meshSignedVolume(mbSym) <= 0 {
		t.Fatalf("expected positive signed volume for symmetric capped boom, got %g", meshSignedVolume(mbSym))
	}
}
