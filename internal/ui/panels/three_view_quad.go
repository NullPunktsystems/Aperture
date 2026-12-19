package panels

import (
	"image"
	"math"

	"github.com/NullPunktsystems/santokki/f32"
)

type threeViewQuadKey struct {
	img     *image.NRGBA
	alpha   uint8
	x0, y0  int
	w, h    int
	corners [4][2]int32
}

func makeThreeViewQuadKey(img *image.NRGBA, alpha uint8, x0, y0, w, h int, pts [4]f32.Point) threeViewQuadKey {
	var q [4][2]int32
	for i, p := range pts {
		q[i] = [2]int32{int32(math.Round(float64(p.X) * 2.0)), int32(math.Round(float64(p.Y) * 2.0))}
	}
	return threeViewQuadKey{
		img:     img,
		alpha:   alpha,
		x0:      x0,
		y0:      y0,
		w:       w,
		h:       h,
		corners: q,
	}
}

// rasterizeProjectedQuad renders src into a cropped screen-space NRGBA image
// bounded by [minX..minX+outW, minY..minY+outH] using exact 2D projective
// homography mapping unit-square UVs onto the 4 perspective-projected screen
// corners pts, modulated by alpha (0..255). Pixels outside the quad remain
// fully transparent so orbiting never produces opaque AABB distortion.
func rasterizeProjectedQuad(
	src *image.NRGBA,
	pts [4]f32.Point,
	minX, minY, outW, outH int,
	alpha uint8,
) *image.NRGBA {
	if src == nil || outW <= 0 || outH <= 0 || alpha == 0 {
		return nil
	}
	b := src.Bounds()
	srcW, srcH := b.Dx(), b.Dy()
	if srcW <= 0 || srcH <= 0 {
		return nil
	}

	// Shift quad corners into local buffer coordinates [0..outW, 0..outH].
	x0 := float64(pts[0].X) - float64(minX)
	y0 := float64(pts[0].Y) - float64(minY)
	x1 := float64(pts[1].X) - float64(minX)
	y1 := float64(pts[1].Y) - float64(minY)
	x2 := float64(pts[2].X) - float64(minX)
	y2 := float64(pts[2].Y) - float64(minY)
	x3 := float64(pts[3].X) - float64(minX)
	y3 := float64(pts[3].Y) - float64(minY)

	// Heckbert unit-square -> quadrilateral projective homography H.
	dx1 := x1 - x2
	dx2 := x3 - x2
	dx3 := x0 - x1 + x2 - x3
	dy1 := y1 - y2
	dy2 := y3 - y2
	dy3 := y0 - y1 + y2 - y3
	det := dx1*dy2 - dx2*dy1
	if math.Abs(det) < 1e-9 || math.IsNaN(det) || math.IsInf(det, 0) {
		return nil
	}
	g := (dx3*dy2 - dx2*dy3) / det
	h := (dx1*dy3 - dx3*dy1) / det
	a := x1 - x0 + g*x1
	bb := x3 - x0 + h*x3
	c := x0
	d := y1 - y0 + g*y1
	e := y3 - y0 + h*y3
	f := y0

	// Adjugate of H maps local screen (sx, sy, 1) -> homogeneous (u*q, v*q, q).
	A := e - f*h
	B := c*h - bb
	C := bb*f - c*e
	D := f*g - d
	E := a - c*g
	F := c*d - a*f
	G := d*h - e*g
	H2 := bb*g - a*h
	I := a*e - bb*d

	dst := image.NewNRGBA(image.Rect(0, 0, outW, outH))
	aScale := uint32(alpha)
	maxSrcX := float64(srcW - 1)
	maxSrcY := float64(srcH - 1)

	for py := 0; py < outH; py++ {
		sy := float64(py) + 0.5
		rowU := B*sy + C
		rowV := E*sy + F
		rowW := H2*sy + I
		dstRow := py * dst.Stride
		for px := 0; px < outW; px++ {
			sx := float64(px) + 0.5
			denom := G*sx + rowW
			if math.Abs(denom) < 1e-12 {
				continue
			}
			invW := 1.0 / denom
			u := (A*sx + rowU) * invW
			if u < 0 || u > 1 {
				continue
			}
			v := (D*sx + rowV) * invW
			if v < 0 || v > 1 {
				continue
			}
			ix := int(u*maxSrcX + 0.5)
			iy := int(v*maxSrcY + 0.5)
			if ix < 0 {
				ix = 0
			} else if ix >= srcW {
				ix = srcW - 1
			}
			if iy < 0 {
				iy = 0
			} else if iy >= srcH {
				iy = srcH - 1
			}
			si := (b.Min.Y+iy-src.Rect.Min.Y)*src.Stride + (b.Min.X+ix-src.Rect.Min.X)*4
			di := dstRow + px*4
			dst.Pix[di+0] = src.Pix[si+0]
			dst.Pix[di+1] = src.Pix[si+1]
			dst.Pix[di+2] = src.Pix[si+2]
			dst.Pix[di+3] = uint8((uint32(src.Pix[si+3])*aScale + 127) / 255)
		}
	}
	return dst
}
