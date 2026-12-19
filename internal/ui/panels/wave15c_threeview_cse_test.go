package panels

import (
	"image"
	"image/color"
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/f32"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestRasterizeProjectedQuadPerspectiveAndOpacity(t *testing.T) {
	src := image.NewNRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			src.SetNRGBA(x, y, color.NRGBA{R: 200, G: 100, B: 50, A: 255})
		}
	}

	// Foreshortened trapezoid in screen space: top edge narrowed [20..60], bottom [0..80].
	pts := [4]f32.Point{
		f32.Pt(20, 0),
		f32.Pt(60, 0),
		f32.Pt(80, 60),
		f32.Pt(0, 60),
	}
	dst := rasterizeProjectedQuad(src, pts, 0, 0, 80, 60, 128)
	if dst == nil {
		t.Fatalf("expected non-nil projected quad image")
	}

	// Corner (2, 2) is inside the AABB [0..80, 0..60] but OUTSIDE the trapezoid:
	// must be fully transparent (A == 0), proving no opaque AABB distortion.
	if a := dst.NRGBAAt(2, 2).A; a != 0 {
		t.Fatalf("expected transparent pixel outside perspective quad at (2,2), got alpha=%d", a)
	}

	// Center (40, 30) is INSIDE the trapezoid: must honor opacity ~128.
	c := dst.NRGBAAt(40, 30)
	if c.R != 200 || c.G != 100 || c.B != 50 {
		t.Fatalf("unexpected center color %+v", c)
	}
	if c.A < 126 || c.A > 130 {
		t.Fatalf("expected opacity-modulated alpha ~128 inside quad, got %d", c.A)
	}
}

func TestLoopEditorBezierCSESectionRoundTrip(t *testing.T) {
	in := model.FuselageSection{
		StationX:      2.0,
		Width:         1.8,
		Height:        1.4,
		SmoothContour: true,
		ContourYZ:     [][2]float64{{0, 0.7}, {-0.9, 0}, {0, -0.7}, {0.9, 0}},
		VertexMeta: []model.ContourVertexMeta{
			{HasOutTangent: true, TangentOut: [2]float64{-0.3, 0}},
			{HardCorner: true},
			{},
			{HardCorner: true},
		},
	}
	cs := fuselageSectionToCSE(in)
	if !cs.SmoothContour || len(cs.VertexMeta) != 4 || !cs.VertexMeta[1].HardCorner {
		t.Fatalf("fuselageSectionToCSE dropped spline metadata: %+v", cs)
	}
	back := cseSectionToFuselage(cs)
	if !back.SmoothContour || len(back.VertexMeta) != 4 || !back.VertexMeta[3].HardCorner ||
		math.Abs(back.VertexMeta[0].TangentOut[0]+0.3) > 1e-9 {
		t.Fatalf("cseSectionToFuselage dropped spline metadata: %+v", back)
	}
}
