package scene

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestFuselageWithPoleFanHasSmoothNormals(t *testing.T) {
	t.Parallel()
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:           "fuselage_main",
					FrontCapType: model.FuselageCapPoint,
					RearCapType:  model.FuselageCapOpen,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.0, Height: 0.0, Shape: "ellipse"},
						{StationX: 2.0, Width: 0.8, Height: 0.8, Shape: "ellipse"},
						{StationX: 4.0, Width: 1.4, Height: 1.3, Shape: "ellipse"},
						{StationX: 6.0, Width: 1.6, Height: 1.5, Shape: "ellipse"},
						{StationX: 8.0, Width: 1.5, Height: 1.4, Shape: "ellipse"},
					},
				},
			},
		},
	}
	mb := BuildAircraftPreviewMesh(m)
	assertValidSmoothNormals(t, mb, "fuselage_pole_fan")

	sameAsFlat := 0
	total := 0
	for tri := 0; tri < mb.TriangleCount(); tri++ {
		if mb.ComponentID[tri] != 1 {
			continue
		}
		b0 := int(mb.Indices[tri*3]) * 3
		b1 := int(mb.Indices[tri*3+1]) * 3
		b2 := int(mb.Indices[tri*3+2]) * 3
		p0x, p0y, p0z := float64(mb.Positions[b0]), float64(mb.Positions[b0+1]), float64(mb.Positions[b0+2])
		e1x, e1y, e1z := float64(mb.Positions[b1])-p0x, float64(mb.Positions[b1+1])-p0y, float64(mb.Positions[b1+2])-p0z
		e2x, e2y, e2z := float64(mb.Positions[b2])-p0x, float64(mb.Positions[b2+1])-p0y, float64(mb.Positions[b2+2])-p0z
		cx := e1y*e2z - e1z*e2y
		cy := e1z*e2x - e1x*e2z
		cz := e1x*e2y - e1y*e2x
		cl := math.Sqrt(cx*cx + cy*cy + cz*cz)
		if cl < 1e-12 {
			continue
		}
		fn := [3]float64{cx / cl, cy / cl, cz / cl}
		for k := 0; k < 3; k++ {
			sn := mb.SmoothNormals[tri*3+k]
			dot := fn[0]*float64(sn[0]) + fn[1]*float64(sn[1]) + fn[2]*float64(sn[2])
			total++
			if dot > 0.99999 {
				sameAsFlat++
			}
		}
	}
	if total == 0 {
		t.Fatal("expected component 1 corners > 0")
	}
	flatRatio := float64(sameAsFlat) / float64(total)
	if flatRatio > 0.15 {
		t.Fatalf("curved fuselage with pole fan is flat-shaded: %d/%d (%.1f%%) corners match face normal",
			sameAsFlat, total, flatRatio*100)
	}
}
