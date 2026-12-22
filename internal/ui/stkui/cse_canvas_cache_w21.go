package stkui

import (
	"image"
	"image/color"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

type cseCanvasCacheKey struct {
	physW         int
	physH         int
	dark          bool
	zoomBits      uint64
	mirrorY       bool
	mirrorZ       bool
	hasSec        bool
	fIdx          int
	sIdx          int
	widthBits     uint64
	heightBits    uint64
	shape         string
	contourLen    int
	contourHash   uint64
	selectedVert  int
	multiSelHash  uint64
	hoverVert     int
	marqueeActive bool
	marqueeX0     int
	marqueeY0     int
	marqueeX1     int
	marqueeY1     int
}

func (a cseCanvasCacheKey) equal(b cseCanvasCacheKey) bool {
	return a.physW == b.physW &&
		a.physH == b.physH &&
		a.dark == b.dark &&
		a.zoomBits == b.zoomBits &&
		a.mirrorY == b.mirrorY &&
		a.mirrorZ == b.mirrorZ &&
		a.hasSec == b.hasSec &&
		a.fIdx == b.fIdx &&
		a.sIdx == b.sIdx &&
		a.widthBits == b.widthBits &&
		a.heightBits == b.heightBits &&
		a.shape == b.shape &&
		a.contourLen == b.contourLen &&
		a.contourHash == b.contourHash &&
		a.selectedVert == b.selectedVert &&
		a.multiSelHash == b.multiSelHash &&
		a.hoverVert == b.hoverVert &&
		a.marqueeActive == b.marqueeActive &&
		a.marqueeX0 == b.marqueeX0 &&
		a.marqueeY0 == b.marqueeY0 &&
		a.marqueeX1 == b.marqueeX1 &&
		a.marqueeY1 == b.marqueeY1
}

type cseCanvasStaticKey struct {
	physW   int
	physH   int
	dark    bool
	cxBits  uint64
	cyBits  uint64
	mirrorY bool
	mirrorZ bool
}

func (a cseCanvasStaticKey) equal(b cseCanvasStaticKey) bool {
	return a.physW == b.physW &&
		a.physH == b.physH &&
		a.dark == b.dark &&
		a.cxBits == b.cxBits &&
		a.cyBits == b.cyBits &&
		a.mirrorY == b.mirrorY &&
		a.mirrorZ == b.mirrorZ
}

func hashContourYZ(pts [][2]float64) uint64 {
	const (
		offset64 = 14695981039346656037
		prime64  = 1099511628211
	)
	var h uint64 = offset64
	for _, p := range pts {
		b0 := math.Float64bits(p[0])
		b1 := math.Float64bits(p[1])
		h ^= b0
		h *= prime64
		h ^= b1
		h *= prime64
	}
	return h
}

func fillImageRGBA(img *image.RGBA, c color.RGBA) {
	if img == nil {
		return
	}
	b := img.Bounds()
	w, h := b.Dx(), b.Dy()
	if w <= 0 || h <= 0 {
		return
	}
	stride := img.Stride
	pix := img.Pix
	for x := 0; x < w; x++ {
		off := x * 4
		pix[off+0] = c.R
		pix[off+1] = c.G
		pix[off+2] = c.B
		pix[off+3] = c.A
	}
	row0 := pix[:w*4]
	for y := 1; y < h; y++ {
		copy(pix[y*stride:y*stride+w*4], row0)
	}
}

// activeCSEContourMeta returns lightweight metadata for cache key checks
// without allocating a fallback preset contour on cache hits.
func (s *Shell) activeCSEContourMeta() (fIdx, sIdx int, sec model.FuselageSection, hasSec bool) {
	if s == nil || s.ctrl == nil {
		return -1, -1, model.FuselageSection{}, false
	}
	snap := s.ctrl.ActiveModelSnapshot()
	if snap == nil || len(snap.Geometry.Fuselages) == 0 {
		return -1, -1, model.FuselageSection{}, false
	}
	fIdx = s.ctrl.SelectedFuselageIndex()
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		fIdx = s.ctrl.ActiveFuselageIndex(snap)
	}
	if fIdx < 0 || fIdx >= len(snap.Geometry.Fuselages) {
		fIdx = 0
	}
	fus := snap.Geometry.Fuselages[fIdx]
	if len(fus.Sections) == 0 {
		return fIdx, -1, model.FuselageSection{}, false
	}
	sIdx = s.ctrl.ActiveStation
	if sIdx < 0 {
		sIdx = 0
	} else if sIdx >= len(fus.Sections) {
		sIdx = len(fus.Sections) - 1
	}
	return fIdx, sIdx, fus.Sections[sIdx], true
}

func sampleClosedCatmullRomInto(dst [][2]float64, pts [][2]float64, subdivs int) [][2]float64 {
	n := len(pts)
	if n < 3 {
		return pts
	}
	if subdivs < 2 {
		subdivs = 2
	}
	subdivsF := float64(subdivs)
	if n == 0 || subdivsF == 0 {
		return pts
	}
	need := n * subdivs
	if cap(dst) < need {
		dst = make([][2]float64, 0, need)
	} else {
		dst = dst[:0]
	}
	for i := range pts {
		i0 := (i - 1 + n) % n
		i2 := (i + 1) % n
		i3 := (i + 2) % n
		var p0, p2, p3 [2]float64
		p1 := pts[i]
		if i0 >= 0 && i0 < len(pts) {
			p0 = pts[i0]
		}
		if i2 >= 0 && i2 < len(pts) {
			p2 = pts[i2]
		}
		if i3 >= 0 && i3 < len(pts) {
			p3 = pts[i3]
		}
		for s := 0; s < subdivs; s++ {
			t := float64(s) / subdivsF
			dst = append(dst, catmullRomCentripetal(p0, p1, p2, p3, t))
		}
	}
	return dst
}
