package stkui

import (
	"image"
	"image/color"
	"math"
	"sort"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func (st *cseShapeSidecar) isVertSelectedLocked(idx int) bool {
	if idx < 0 {
		return false
	}
	if len(st.selectedVerts) > 0 {
		_, ok := st.selectedVerts[idx]
		return ok
	}
	return idx == st.selectedVert
}

func (st *cseShapeSidecar) selectedVertCountLocked() int {
	if len(st.selectedVerts) > 0 {
		return len(st.selectedVerts)
	}
	if st.selectedVert >= 0 {
		return 1
	}
	return 0
}

func (st *cseShapeSidecar) setSingleSelectedVertLocked(idx int) {
	if st.selectedVerts != nil {
		clear(st.selectedVerts)
	}
	st.selectedVert = idx
	if idx >= 0 {
		if st.selectedVerts == nil {
			st.selectedVerts = make(map[int]struct{}, 4)
		}
		st.selectedVerts[idx] = struct{}{}
	}
}

func (st *cseShapeSidecar) toggleSelectedVertLocked(idx int) {
	if idx < 0 {
		return
	}
	if st.selectedVerts == nil {
		st.selectedVerts = make(map[int]struct{}, 4)
		if st.selectedVert >= 0 {
			st.selectedVerts[st.selectedVert] = struct{}{}
		}
	} else if len(st.selectedVerts) == 0 && st.selectedVert >= 0 {
		st.selectedVerts[st.selectedVert] = struct{}{}
	}
	if _, exists := st.selectedVerts[idx]; exists {
		delete(st.selectedVerts, idx)
		if st.selectedVert == idx {
			next := -1
			for k := range st.selectedVerts {
				if next < 0 || k < next {
					next = k
				}
			}
			st.selectedVert = next
		}
		return
	}
	st.selectedVerts[idx] = struct{}{}
	st.selectedVert = idx
}

func (st *cseShapeSidecar) selectedVertsSliceLocked(n int) []int {
	if len(st.selectedVerts) == 0 {
		if st.selectedVert >= 0 && st.selectedVert < n {
			return []int{st.selectedVert}
		}
		return nil
	}
	out := make([]int, 0, len(st.selectedVerts))
	for k := range st.selectedVerts {
		if k >= 0 && k < n {
			out = append(out, k)
		}
	}
	sort.Ints(out)
	return out
}

func (st *cseShapeSidecar) multiSelHashLocked() uint64 {
	if len(st.selectedVerts) == 0 {
		return 0
	}
	var xorH, sumH uint64
	for k := range st.selectedVerts {
		v := uint64(k+1) * 0x9e3779b97f4a7c15
		xorH ^= v
		sumH += v
	}
	return xorH ^ (sumH << 1) ^ (uint64(len(st.selectedVerts)) << 48)
}

func (st *cseShapeSidecar) selectMarqueeVertsLocked(pts [][2]float64, cx, cy, scale, widthM, heightM float64, x0, y0, x1, y1 float32) int {
	minX := math.Min(float64(x0), float64(x1))
	maxX := math.Max(float64(x0), float64(x1))
	minY := math.Min(float64(y0), float64(y1))
	maxY := math.Max(float64(y0), float64(y1))

	if st.selectedVerts == nil {
		st.selectedVerts = make(map[int]struct{}, len(pts))
	} else {
		clear(st.selectedVerts)
	}

	tol := math.Max(0.05, math.Max(widthM, heightM)*0.25)
	for i, p := range pts {
		vx, vy := cseWorldToCanvas(p[0], p[1], cx, cy, scale)
		if vx < minX || vx > maxX || vy < minY || vy > maxY {
			continue
		}
		st.selectedVerts[i] = struct{}{}
		if st.mirrorY && math.Abs(p[0]) > 1e-4 {
			if py := findMirrorPartner(pts, i, -p[0], p[1], tol); py >= 0 {
				st.selectedVerts[py] = struct{}{}
			}
		}
		if st.mirrorZ && math.Abs(p[1]) > 1e-4 {
			if pz := findMirrorPartner(pts, i, p[0], -p[1], tol); pz >= 0 {
				st.selectedVerts[pz] = struct{}{}
			}
		}
		if st.mirrorY && st.mirrorZ && math.Abs(p[0]) > 1e-4 && math.Abs(p[1]) > 1e-4 {
			if pyz := findMirrorPartner(pts, i, -p[0], -p[1], tol); pyz >= 0 {
				st.selectedVerts[pyz] = struct{}{}
			}
		}
	}

	first := -1
	for k := range st.selectedVerts {
		if first < 0 || k < first {
			first = k
		}
	}
	st.selectedVert = first
	return len(st.selectedVerts)
}

func applyCSEMultiVertexDrag(sec *model.FuselageSection, anchorIdx int, selected []int, dy, dz float64, mirrorY, mirrorZ bool) bool {
	if sec == nil || math.IsNaN(dy) || math.IsInf(dy, 0) || math.IsNaN(dz) || math.IsInf(dz, 0) {
		return false
	}
	uiapp.EnsureSectionContourYZ(sec, 16)
	n := len(sec.ContourYZ)
	if anchorIdx < 0 || anchorIdx >= n {
		return false
	}
	if len(selected) <= 1 {
		orig := sec.ContourYZ[anchorIdx]
		return applyCSEVertexDrag(sec, anchorIdx, orig[0]+dy, orig[1]+dz, mirrorY, mirrorZ)
	}

	orig := make([][2]float64, n)
	copy(orig, sec.ContourYZ)
	applied := make([]bool, n)
	tol := math.Max(0.05, math.Max(sec.Width, sec.Height)*0.25)
	anchorY := orig[anchorIdx][0]
	anchorZ := orig[anchorIdx][1]

	order := make([]int, 0, len(selected)+1)
	order = append(order, anchorIdx)
	for _, idx := range selected {
		if idx != anchorIdx && idx >= 0 && idx < n {
			order = append(order, idx)
		}
	}

	for _, idx := range order {
		if applied[idx] {
			continue
		}
		sdy, sdz := dy, dz
		if mirrorY && math.Abs(anchorY) > 1e-4 && orig[idx][0]*anchorY < -1e-6 {
			sdy = -dy
		}
		if mirrorZ && math.Abs(anchorZ) > 1e-4 && orig[idx][1]*anchorZ < -1e-6 {
			sdz = -dz
		}
		ny := orig[idx][0] + sdy
		nz := orig[idx][1] + sdz
		sec.ContourYZ[idx] = [2]float64{ny, nz}
		applied[idx] = true

		if mirrorY && math.Abs(orig[idx][0]) > 1e-4 {
			if pY := findMirrorPartner(orig, idx, -orig[idx][0], orig[idx][1], tol); pY >= 0 && !applied[pY] {
				sec.ContourYZ[pY] = [2]float64{-ny, nz}
				applied[pY] = true
			}
		}
		if mirrorZ && math.Abs(orig[idx][1]) > 1e-4 {
			if pZ := findMirrorPartner(orig, idx, orig[idx][0], -orig[idx][1], tol); pZ >= 0 && !applied[pZ] {
				sec.ContourYZ[pZ] = [2]float64{ny, -nz}
				applied[pZ] = true
			}
		}
		if mirrorY && mirrorZ && math.Abs(orig[idx][0]) > 1e-4 && math.Abs(orig[idx][1]) > 1e-4 {
			if pYZ := findMirrorPartner(orig, idx, -orig[idx][0], -orig[idx][1], tol); pYZ >= 0 && !applied[pYZ] {
				sec.ContourYZ[pYZ] = [2]float64{-ny, -nz}
				applied[pYZ] = true
			}
		}
	}
	syncSectionBoundsFromContourSTK(sec)
	return true
}

func drawCSEMarqueeRect(img *image.RGBA, x0, y0, x1, y1 float32, dark bool) {
	if img == nil {
		return
	}
	b := img.Bounds()
	minX := max(b.Min.X, int(math.Floor(math.Min(float64(x0), float64(x1)))))
	maxX := min(b.Max.X-1, int(math.Ceil(math.Max(float64(x0), float64(x1)))))
	minY := max(b.Min.Y, int(math.Floor(math.Min(float64(y0), float64(y1)))))
	maxY := min(b.Max.Y-1, int(math.Ceil(math.Max(float64(y0), float64(y1)))))
	if maxX-minX < 2 || maxY-minY < 2 {
		return
	}
	fill := color.RGBA{R: 56, G: 189, B: 248, A: 36}
	border := color.RGBA{R: 56, G: 189, B: 248, A: 235}
	if !dark {
		fill = color.RGBA{R: 2, G: 132, B: 199, A: 30}
		border = color.RGBA{R: 2, G: 132, B: 199, A: 235}
	}
	for y := minY + 1; y < maxY; y++ {
		for x := minX + 1; x < maxX; x++ {
			drawGizmoBlendPixel(img, x, y, fill, 1.0)
		}
	}
	for x := minX; x <= maxX; x++ {
		drawGizmoBlendPixel(img, x, minY, border, 1.0)
		drawGizmoBlendPixel(img, x, maxY, border, 1.0)
	}
	for y := minY; y <= maxY; y++ {
		drawGizmoBlendPixel(img, minX, y, border, 1.0)
		drawGizmoBlendPixel(img, maxX, y, border, 1.0)
	}
}
