package app

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	// MinStationDimM allows sub-meter micro-UAV cross-sections down to 5 mm.
	MinStationDimM = 0.005
	defaultContourN = 16
)

// AdaptiveFuselageStationBounds returns UAV-scale-aware slider bounds for a
// fuselage's axial StationX [minX, maxX] and cross-section Width/Height [MinStationDimM, maxDim].
func AdaptiveFuselageStationBounds(f model.FuselageSpec) (minX, maxX, maxDim float64) {
	if len(f.Sections) == 0 {
		return -1.0, 2.0, 1.0
	}
	minX, maxX = f.Sections[0].StationX, f.Sections[0].StationX
	maxW, maxH := f.Sections[0].Width, f.Sections[0].Height
	for _, s := range f.Sections[1:] {
		if s.StationX < minX {
			minX = s.StationX
		}
		if s.StationX > maxX {
			maxX = s.StationX
		}
		if s.Width > maxW {
			maxW = s.Width
		}
		if s.Height > maxH {
			maxH = s.Height
		}
	}
	spanX := maxX - minX
	if spanX < 0.05 {
		spanX = math.Max(0.25, math.Max(maxW, maxH)*2.0)
	}
	padX := math.Max(0.05, spanX*0.25)
	minX -= padX
	maxX += padX
	maxDim = math.Max(0.05, math.Max(maxW, maxH)*2.2)
	return minX, maxX, maxDim
}

// GenerateFuselagePresetContour builds a CCW 2D (Y, Z) cross-section contour
// whose bounding box matches width x height 1:1.
func GenerateFuselagePresetContour(preset string, width, height float64, nPts int) ([][2]float64, string, float64, float64) {
	if nPts < 8 {
		nPts = defaultContourN
	}
	w := math.Max(MinStationDimM, width)
	h := math.Max(MinStationDimM, height)
	ry := w * 0.5
	rz := h * 0.5

	p := strings.ToLower(strings.TrimSpace(preset))
	var shape string
	expTop, expBot := 2.0, 2.0
	switch p {
	case "chine":
		shape = "chine"
		pts := [][2]float64{
			{0, rz},
			{ry * 0.48, rz * 0.86},
			{ry * 0.88, rz * 0.42},
			{ry, 0},
			{ry * 0.86, -rz * 0.62},
			{ry * 0.45, -rz * 0.94},
			{0, -rz},
			{-ry * 0.45, -rz * 0.94},
			{-ry * 0.86, -rz * 0.62},
			{-ry, 0},
			{-ry * 0.88, rz * 0.42},
			{-ry * 0.48, rz * 0.86},
		}
		return pts, shape, 2.0, 2.0
	case "super", "superellipse":
		shape = "superellipse"
		expTop, expBot = 3.2, 2.6
	case "square", "rect", "box":
		shape = "superellipse"
		expTop, expBot = 6.0, 6.0
	default:
		shape = "ellipse"
		expTop, expBot = 2.0, 2.0
	}

	pts := make([][2]float64, nPts)
	for i := 0; i < nPts; i++ {
		// Start at TDC (0, +rz) and proceed clockwise/CCW consistently with angle from +Z.
		theta := 2.0 * math.Pi * float64(i) / float64(nPts)
		sinT := math.Sin(theta)
		cosT := math.Cos(theta)
		exp := expTop
		if cosT < 0 {
			exp = expBot
		}
		invE := 2.0 / exp
		y := math.Copysign(math.Pow(math.Abs(sinT), invE), sinT) * ry
		z := math.Copysign(math.Pow(math.Abs(cosT), invE), cosT) * rz
		pts[i] = [2]float64{y, z}
	}
	return pts, shape, expTop, expBot
}

// EnsureSectionContourYZ materializes a ContourYZ on sec if it has fewer than 3 points.
func EnsureSectionContourYZ(sec *model.FuselageSection, nPts int) {
	if sec == nil || len(sec.ContourYZ) >= 3 {
		return
	}
	pts, _, _, _ := GenerateFuselagePresetContour(sec.Shape, sec.Width, sec.Height, nPts)
	sec.ContourYZ = pts
}

func syncSectionDimsFromContour(sec *model.FuselageSection) {
	if sec == nil {
		return
	}
	minY, maxY, minZ, maxZ, ok := contourBoundsYZ(sec.ContourYZ)
	if !ok {
		return
	}
	if w := maxY - minY; w >= MinStationDimM {
		sec.Width = w
	} else {
		sec.Width = MinStationDimM
	}
	if h := maxZ - minZ; h >= MinStationDimM {
		sec.Height = h
	} else {
		sec.Height = MinStationDimM
	}
}

func scaleSectionContourToDims(sec *model.FuselageSection, targetW, targetH float64) {
	if sec == nil {
		return
	}
	w := math.Max(MinStationDimM, targetW)
	h := math.Max(MinStationDimM, targetH)
	sec.Width = w
	sec.Height = h
	minY, maxY, minZ, maxZ, ok := contourBoundsYZ(sec.ContourYZ)
	if !ok {
		return
	}
	cw := maxY - minY
	ch := maxZ - minZ
	cy := 0.5 * (minY + maxY)
	cz := 0.5 * (minZ + maxZ)
	if cw > 1e-9 {
		sy := w / cw
		for i := range sec.ContourYZ {
			sec.ContourYZ[i][0] = cy + (sec.ContourYZ[i][0]-cy)*sy
		}
	}
	if ch > 1e-9 {
		sz := h / ch
		for i := range sec.ContourYZ {
			sec.ContourYZ[i][1] = cz + (sec.ContourYZ[i][1]-cz)*sz
		}
	}
}

// EditFuselageStationTracked mutates station sIdx of fuselage fIdx in pre-sort
// order, re-sorts sections while tracking the edited station's new index,
// commits through CommitEditInteractive with single-Undo support, and updates
// ActiveStation to the tracked post-sort index.
func (c *Controller) EditFuselageStationTracked(fIdx, sIdx int, desc string, mut func(*model.FuselageSection)) (int, bool) {
	if c == nil || c.Store == nil || mut == nil {
		return -1, false
	}
	if c.HasPreviewModel() {
		c.ClearPreview()
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return -1, false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if sIdx < 0 || sIdx >= len(orig.Sections) {
		return -1, false
	}
	updated := cloneFuselageSpec(orig)
	mut(&updated.Sections[sIdx])
	newActive := updated.SortSections(sIdx)
	if newActive < 0 {
		newActive = sIdx
	}
	if desc == "" {
		desc = fmt.Sprintf("Edit %s station %d", orig.Name, sIdx+1)
	}
	cmdID := fmt.Sprintf("edit-fus-sta-%d-%d-%d", fIdx, sIdx, newActive)
	if !c.commitFuselageStationUpdate(fIdx, newActive, cmdID, desc, orig, updated) {
		return -1, false
	}
	return newActive, true
}

// MoveFuselageStationX moves station sIdx to newX, stably re-sorting sections
// while tracking the moved station so crossing a neighbor never overwrites it.
func (c *Controller) MoveFuselageStationX(fIdx, sIdx int, newX float64) (int, bool) {
	if math.IsNaN(newX) || math.IsInf(newX, 0) {
		return -1, false
	}
	return c.EditFuselageStationTracked(fIdx, sIdx, "Move fuselage station X", func(sec *model.FuselageSection) {
		sec.StationX = newX
	})
}

// SetFuselageStationDims updates station sIdx Width and Height (down to 5 mm)
// and keeps ContourYZ scaled 1:1 with Width/Height.
func (c *Controller) SetFuselageStationDims(fIdx, sIdx int, width, height float64) bool {
	if math.IsNaN(width) || math.IsInf(width, 0) || math.IsNaN(height) || math.IsInf(height, 0) {
		return false
	}
	_, ok := c.EditFuselageStationTracked(fIdx, sIdx, "Resize fuselage station", func(sec *model.FuselageSection) {
		scaleSectionContourToDims(sec, width, height)
	})
	return ok
}

// ApplyFuselageStationPreset replaces station sIdx's shape and ContourYZ with a
// canonical preset ("ellipse", "chine", "super", "square") preserving Width/Height 1:1.
func (c *Controller) ApplyFuselageStationPreset(fIdx, sIdx int, preset string) bool {
	_, ok := c.EditFuselageStationTracked(fIdx, sIdx, "Apply CSE preset "+preset, func(sec *model.FuselageSection) {
		pts, shape, eTop, eBot := GenerateFuselagePresetContour(preset, sec.Width, sec.Height, defaultContourN)
		sec.Shape = shape
		sec.ExpTop = eTop
		sec.ExpBot = eBot
		sec.ContourYZ = pts
		syncSectionDimsFromContour(sec)
	})
	return ok
}

// MoveFuselageContourVertex moves contour vertex vIdx to (y, z), optionally
// mirroring its symmetric Y-partner across Y=0, and syncs Width/Height 1:1.
func (c *Controller) MoveFuselageContourVertex(fIdx, sIdx, vIdx int, y, z float64, mirrorY bool) bool {
	if math.IsNaN(y) || math.IsInf(y, 0) || math.IsNaN(z) || math.IsInf(z, 0) {
		return false
	}
	_, ok := c.EditFuselageStationTracked(fIdx, sIdx, "Move CSE contour vertex", func(sec *model.FuselageSection) {
		EnsureSectionContourYZ(sec, defaultContourN)
		n := len(sec.ContourYZ)
		if vIdx < 0 || vIdx >= n {
			return
		}
		orig := sec.ContourYZ[vIdx]
		sec.ContourYZ[vIdx] = [2]float64{y, z}
		if mirrorY && math.Abs(orig[0]) > 1e-4 {
			bestIdx := -1
			bestDist := 1e9
			for j, pt := range sec.ContourYZ {
				if j == vIdx {
					continue
				}
				d := math.Hypot(pt[0]+orig[0], pt[1]-orig[1])
				if d < bestDist {
					bestDist = d
					bestIdx = j
				}
			}
			if bestIdx >= 0 && bestDist < math.Max(0.05, math.Max(sec.Width, sec.Height)*0.25) {
				sec.ContourYZ[bestIdx] = [2]float64{-y, z}
			}
		}
		syncSectionDimsFromContour(sec)
	})
	return ok
}

// InsertFuselageContourVertex inserts a midpoint vertex after edge afterIdx.
func (c *Controller) InsertFuselageContourVertex(fIdx, sIdx, afterIdx int) (int, bool) {
	insertedIdx := -1
	_, ok := c.EditFuselageStationTracked(fIdx, sIdx, "Insert CSE contour vertex", func(sec *model.FuselageSection) {
		EnsureSectionContourYZ(sec, defaultContourN)
		n := len(sec.ContourYZ)
		if n < 3 {
			return
		}
		if afterIdx < 0 {
			afterIdx = 0
		} else if afterIdx >= n {
			afterIdx = n - 1
		}
		nextIdx := (afterIdx + 1) % n
		mid := [2]float64{
			0.5 * (sec.ContourYZ[afterIdx][0] + sec.ContourYZ[nextIdx][0]),
			0.5 * (sec.ContourYZ[afterIdx][1] + sec.ContourYZ[nextIdx][1]),
		}
		out := make([][2]float64, 0, n+1)
		out = append(out, sec.ContourYZ[:afterIdx+1]...)
		out = append(out, mid)
		out = append(out, sec.ContourYZ[afterIdx+1:]...)
		sec.ContourYZ = out
		insertedIdx = afterIdx + 1
		syncSectionDimsFromContour(sec)
	})
	return insertedIdx, ok && insertedIdx >= 0
}

// DeleteFuselageContourVertex removes contour vertex vIdx while preserving >= 3 vertices.
func (c *Controller) DeleteFuselageContourVertex(fIdx, sIdx, vIdx int) bool {
	deleted := false
	_, ok := c.EditFuselageStationTracked(fIdx, sIdx, "Delete CSE contour vertex", func(sec *model.FuselageSection) {
		EnsureSectionContourYZ(sec, defaultContourN)
		n := len(sec.ContourYZ)
		if n <= 3 || vIdx < 0 || vIdx >= n {
			return
		}
		out := make([][2]float64, 0, n-1)
		out = append(out, sec.ContourYZ[:vIdx]...)
		out = append(out, sec.ContourYZ[vIdx+1:]...)
		sec.ContourYZ = out
		deleted = true
		syncSectionDimsFromContour(sec)
	})
	return ok && deleted
}

// MirrorFuselageContourY enforces exact Y-symmetry by mirroring the +Y half
// onto the -Y half across the vertical centerline (Y=0).
func (c *Controller) MirrorFuselageContourY(fIdx, sIdx int) bool {
	_, ok := c.EditFuselageStationTracked(fIdx, sIdx, "Mirror CSE contour Y", func(sec *model.FuselageSection) {
		EnsureSectionContourYZ(sec, defaultContourN)
		pts := sec.ContourYZ
		if len(pts) < 3 {
			return
		}
		// Keep centerline & +Y side vertices in order, then mirror strictly-positive Y back.
		var half [][2]float64
		for _, p := range pts {
			if p[0] >= -1e-6 {
				y := p[0]
				if math.Abs(y) < 1e-6 {
					y = 0
				}
				half = append(half, [2]float64{y, p[1]})
			}
		}
		if len(half) < 2 {
			return
		}
		out := make([][2]float64, 0, len(half)*2)
		out = append(out, half...)
		for i := len(half) - 1; i >= 0; i-- {
			if half[i][0] > 1e-6 {
				out = append(out, [2]float64{-half[i][0], half[i][1]})
			}
		}
		if len(out) >= 3 {
			sec.ContourYZ = out
			syncSectionDimsFromContour(sec)
		}
	})
	return ok
}

// SelectionBBox returns the world-space bounding box of currently selected
// airframe components and hardware items, or an empty bbox when nothing is selected.
func (c *Controller) SelectionBBox() (math3d.BBox3, bool) {
	if c == nil || c.SelectionCount() == 0 {
		return math3d.EmptyBBox3(), false
	}
	comps, hws := c.SelectedSnapshots()
	bbox := math3d.EmptyBBox3()
	hasAny := false

	if sc := c.Scene(); sc != nil && sc.Primary != nil && len(comps) > 0 {
		for _, id := range comps {
			expandMeshBBox(&bbox, sc.Primary, id)
		}
		if !bbox.IsEmpty() {
			hasAny = true
		}
	}
	if len(hws) > 0 {
		if hw := c.ActiveHardwareSnapshot(); hw != nil {
			for _, id := range hws {
				if it := hw.Find(id); it != nil {
					hx := math.Max(0.05, it.LengthM*0.5)
					hy := math.Max(0.05, it.WidthM*0.5)
					hz := math.Max(0.05, it.HeightM*0.5)
					bbox.Expand(math3d.Vec3{X: it.PositionCAD.X - hx, Y: it.PositionCAD.Y - hy, Z: it.PositionCAD.Z - hz})
					bbox.Expand(math3d.Vec3{X: it.PositionCAD.X + hx, Y: it.PositionCAD.Y + hy, Z: it.PositionCAD.Z + hz})
					hasAny = true
				}
			}
		}
	}
	if !hasAny || bbox.IsEmpty() {
		return math3d.EmptyBBox3(), false
	}
	return bbox, true
}

// FitCameraToSelectionOrScene frames the selected component(s) if any are
// selected, or the entire aircraft scene otherwise, preserving the active
// Perspective or Orthographic projection mode.
func (c *Controller) FitCameraToSelectionOrScene(aspect float64) bool {
	if c == nil {
		return false
	}
	if !(aspect > 0.05) || math.IsInf(aspect, 0) || math.IsNaN(aspect) {
		aspect = 1.0
	}
	bbox, ok := c.SelectionBBox()
	if !ok {
		sc := c.Scene()
		if sc == nil || sc.Primary == nil || sc.Primary.BBox.IsEmpty() {
			return false
		}
		bbox = sc.Primary.BBox
	}
	c.StopViewportCameraGlide()
	proj := c.Camera.Proj
	c.Camera.FitBBoxAspect(bbox, aspect)
	c.Camera.Proj = proj
	c.Camera.OffsetX = 0
	c.Camera.OffsetY = 0
	c.MarkDirty(DirtyCamera)
	return true
}
