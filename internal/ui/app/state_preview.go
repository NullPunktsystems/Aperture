package app

import (
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	// MinScaleFactor is the minimum allowed Scale gizmo multiplier so geometry
	// can never collapse to zero, invert, or detach endcaps during preview/commit.
	MinScaleFactor = 0.05
	// MinFuselageStationGapM is the minimum axial spacing between consecutive
	// fuselage stations to guarantee strictly monotonic StationX ordering.
	MinFuselageStationGapM = 0.005
	// MinFuselageEndTipDimM is the minimum width/height allowed on fuselage end
	// stations (Sections[0] and Sections[last]) so users can close a nose or tail
	// down to a watertight pole (<= 0.002 m) without stopping at a blunt 5 cm stub.
	MinFuselageEndTipDimM = 0.001
	// MinFuselageStationDimM is the minimum width/height (m) allowed when directly
	// resizing any fuselage station (including extruded cap sections) via 3D handles.
	MinFuselageStationDimM = 0.002
)

// EnsureMonotonicFuselageStations enforces strictly increasing StationX ordering
// (>= MinFuselageStationGapM between adjacent stations) so scale drags never
// invert stations or detach endcap shrouds. anchorEnd < 0 anchors Sections[0],
// anchorEnd > 0 anchors Sections[last], and anchorEnd == 0 preserves midpoint.
func EnsureMonotonicFuselageStations(f *model.FuselageSpec, anchorEnd int) {
	if f == nil || len(f.Sections) < 2 {
		return
	}
	n := len(f.Sections)
	for i := range f.Sections {
		if math.IsNaN(f.Sections[i].StationX) || math.IsInf(f.Sections[i].StationX, 0) {
			if i == 0 {
				f.Sections[i].StationX = 0
			} else {
				f.Sections[i].StationX = f.Sections[i-1].StationX + MinFuselageStationGapM
			}
		}
	}
	if anchorEnd > 0 {
		for i := n - 2; i >= 0; i-- {
			maxAllowed := f.Sections[i+1].StationX - MinFuselageStationGapM
			if f.Sections[i].StationX > maxAllowed {
				f.Sections[i].StationX = maxAllowed
			}
		}
		return
	}
	origMid := 0.5 * (f.Sections[0].StationX + f.Sections[n-1].StationX)
	for i := 1; i < n; i++ {
		minAllowed := f.Sections[i-1].StationX + MinFuselageStationGapM
		if f.Sections[i].StationX < minAllowed {
			f.Sections[i].StationX = minAllowed
		}
	}
	if anchorEnd == 0 {
		newMid := 0.5 * (f.Sections[0].StationX + f.Sections[n-1].StationX)
		shift := origMid - newMid
		if math.Abs(shift) > 1e-12 {
			for i := range f.Sections {
				f.Sections[i].StationX += shift
			}
		}
	}
}

// SanitizePreviewModel guards transient interactive preview models against
// non-monotonic fuselage stations or collapsed/negative dimensions before meshing.
func SanitizePreviewModel(m *model.AircraftModel) {
	if m == nil {
		return
	}
	for fi := range m.Geometry.Fuselages {
		f := &m.Geometry.Fuselages[fi]
		EnsureMonotonicFuselageStations(f, -1)
		for si := range f.Sections {
			s := &f.Sections[si]
			if si == 0 || si == len(f.Sections)-1 {
				if math.IsNaN(s.Width) || math.IsInf(s.Width, 0) || s.Width <= 0 {
					s.Width = 0.05
				} else if s.Width < MinFuselageEndTipDimM {
					s.Width = MinFuselageEndTipDimM
				}
				if math.IsNaN(s.Height) || math.IsInf(s.Height, 0) || s.Height <= 0 {
					s.Height = 0.05
				} else if s.Height < MinFuselageEndTipDimM {
					s.Height = MinFuselageEndTipDimM
				}
				continue
			}
			if math.IsNaN(s.Width) || math.IsInf(s.Width, 0) || s.Width <= 0 {
				s.Width = 0.05
			} else if s.Width < MinFuselageStationDimM {
				s.Width = MinFuselageStationDimM
			}
			if math.IsNaN(s.Height) || math.IsInf(s.Height, 0) || s.Height <= 0 {
				s.Height = 0.05
			} else if s.Height < MinFuselageStationDimM {
				s.Height = MinFuselageStationDimM
			}
		}
	}
	for wi := range m.Geometry.Wings {
		w := &m.Geometry.Wings[wi]
		for si := range w.Sections {
			s := &w.Sections[si]
			if math.IsNaN(s.Chord) || math.IsInf(s.Chord, 0) || s.Chord < 0.05 {
				s.Chord = 0.05
			}
			if si > 0 {
				minSpan := w.Sections[si-1].SpanY + 0.02
				if math.IsNaN(s.SpanY) || math.IsInf(s.SpanY, 0) || s.SpanY < minSpan {
					s.SpanY = minSpan
				}
			}
		}
	}
}

// TranslatePreviewComponentInPlace performs a sub-millisecond, race-free translation
// of only the dragged component (or hardware part) directly on a shallow-cloned
// Scene snapshot, bypassing full NURBS/BVH/DFM re-tessellation during GizmoMove drags.
func (c *Controller) TranslatePreviewComponentInPlace(compID uint32, hwID string, delta math3d.Vec3) bool {
	if c == nil || (compID == 0 && hwID == "") {
		return false
	}
	var compIDs []uint32
	var hwIDs []string
	if hwID != "" {
		hwIDs = []string{hwID}
	} else {
		compIDs = []uint32{compID}
	}
	return c.translatePreviewFast(compIDs, hwIDs, delta, true)
}

// TranslatePreviewMultiInPlace performs a sub-millisecond, race-free translation
// of multiple selected airframe components and/or hardware parts directly on a
// shallow-cloned Scene snapshot during multi-part GizmoMove drags.
func (c *Controller) TranslatePreviewMultiInPlace(compIDs []uint32, hwIDs []string, delta math3d.Vec3) bool {
	if c == nil || (len(compIDs) == 0 && len(hwIDs) == 0) {
		return false
	}
	return c.translatePreviewFast(compIDs, hwIDs, delta, false)
}

func (c *Controller) translatePreviewFast(compIDs []uint32, hwIDs []string, delta math3d.Vec3, translateLoops bool) bool {
	c.mu.Lock()
	base := c.previewBaseScene
	if base == nil {
		base = c.sceneSnap.Load()
		if base == nil {
			c.mu.Unlock()
			return false
		}
		c.previewBaseScene = base
		c.previewDrag = nil
	}
	dc := c.previewDrag
	if dc != nil && dc.matches(base, compIDs, hwIDs) {
		if dc.hasLastDelta && dc.lastDelta == delta {
			c.mu.Unlock()
			return true
		}
		c.mu.Unlock()
	} else {
		hwLayout := c.LiveHardware
		cur := c.Store.Snapshot()
		c.mu.Unlock()

		dc = c.buildPreviewDragCache(base, cur, hwLayout, compIDs, hwIDs)
		c.mu.Lock()
		if c.previewBaseScene == base {
			c.previewDrag = dc
		}
		c.mu.Unlock()
	}

	sc := *base
	dx, dy, dz := float32(delta.X), float32(delta.Y), float32(delta.Z)
	movedAny := false

	if dc.vertIdx != nil {
		sc.Primary = dc.vertIdx.TranslateSnapshot(dx, dy, dz)
		movedAny = true
	}

	if len(dc.hwMatches) > 0 && len(base.HardwareParts) > 0 {
		parts := make([]scene.MovingPartMesh, len(base.HardwareParts))
		copy(parts, base.HardwareParts)
		for _, m := range dc.hwMatches {
			mp := parts[m.partIdx]
			if mp.Mesh == nil {
				continue
			}
			partDY := dy
			if m.mirrorY {
				partDY = -dy
			}
			parts[m.partIdx].Mesh = scene.TranslateMeshRigid(mp.Mesh, dx, partDY, dz)
			movedAny = true
		}
		sc.HardwareParts = parts
	}

	if !movedAny {
		return false
	}

	if base.Gizmo != nil {
		g := *base.Gizmo
		g.Origin = g.Origin.Add(delta)
		sc.Gizmo = &g
	}
	if translateLoops {
		if len(base.ActiveLoop) > 0 {
			loop := make([]math3d.Vec3, len(base.ActiveLoop))
			for i, pt := range base.ActiveLoop {
				loop[i] = pt.Add(delta)
			}
			sc.ActiveLoop = loop
		}
		if len(base.StationLoops) > 0 {
			totalPts := 0
			for _, sl := range base.StationLoops {
				totalPts += len(sl)
			}
			slab := make([]math3d.Vec3, totalPts)
			loops := make([][]math3d.Vec3, len(base.StationLoops))
			off := 0
			for i, sl := range base.StationLoops {
				n := len(sl)
				cp := slab[off : off+n : off+n]
				off += n
				for j, pt := range sl {
					cp[j] = pt.Add(delta)
				}
				loops[i] = cp
			}
			sc.StationLoops = loops
		}
	}

	c.mu.Lock()
	if c.previewDrag == dc {
		dc.hasLastDelta = true
		dc.lastDelta = delta
	}
	c.mu.Unlock()

	c.sceneSnap.Store(&sc)
	c.sceneVersion.Add(1)
	c.geomVersion.Add(1)
	c.applyPreviewDragMassDelta(dc, delta)
	c.MarkDirty(DirtySceneGeom | DirtyCamera)
	return true
}

func cloneModelWithTranslatedComps(cur *model.AircraftModel, compIDs []uint32, delta math3d.Vec3) *model.AircraftModel {
	if cur == nil || len(compIDs) == 0 {
		return cur
	}
	cp, err := cur.Clone()
	if err != nil || cp == nil {
		return cur
	}
	nFus := len(cp.Geometry.Fuselages)
	nWing := len(cp.Geometry.Wings)
	nNac := len(cp.Geometry.Nacelles)
	for _, cid := range compIDs {
		sel := int(cid)
		if sel >= 1 && sel <= nFus {
			cp.Geometry.Fuselages[sel-1].OriginCAD = cp.Geometry.Fuselages[sel-1].OriginCAD.Add(delta)
		} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
			cp.Geometry.Wings[wIdx].OriginCAD = cp.Geometry.Wings[wIdx].OriginCAD.Add(delta)
		} else if nIdx := sel - nFus - nWing - 1; nIdx >= 0 && nIdx < nNac {
			cp.Geometry.Nacelles[nIdx].OriginCAD = cp.Geometry.Nacelles[nIdx].OriginCAD.Add(delta)
		}
	}
	return cp
}

func isAirframeCompSymmetric(m *model.AircraftModel, compID uint32) bool {
	if m == nil || compID == 0 {
		return false
	}
	sel := int(compID)
	nFus := len(m.Geometry.Fuselages)
	if sel <= nFus {
		return m.Geometry.Fuselages[sel-1].Symmetric
	}
	if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		return m.Geometry.Wings[wIdx].Symmetric
	}
	if nIdx := sel - nFus - len(m.Geometry.Wings) - 1; nIdx >= 0 && nIdx < len(m.Geometry.Nacelles) {
		return m.Geometry.Nacelles[nIdx].Symmetric
	}
	return false
}

// FuselageRotationPivot returns the exact 3D rotation pivot used by the mesher
// for fuselage f (midpoint of Sections[0]..Sections[last] offset by OriginCAD).
func FuselageRotationPivot(f model.FuselageSpec) math3d.Vec3 {
	if len(f.Sections) >= 2 {
		cx := 0.5 * (f.Sections[0].StationX + f.Sections[len(f.Sections)-1].StationX)
		cz := 0.5 * (f.Sections[0].CenterZ + f.Sections[len(f.Sections)-1].CenterZ)
		return math3d.Vec3{X: f.OriginCAD.X + cx, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + cz}
	}
	if len(f.Sections) == 1 {
		return math3d.Vec3{X: f.OriginCAD.X + f.Sections[0].StationX, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + f.Sections[0].CenterZ}
	}
	return f.OriginCAD
}

// FuselageStationCenterWorld returns the exact 3D world-space centerline point
// of station sIdx on fuselage f, applying OriginCAD, OffsetY, CenterZ, and
// RotationDeg around FuselageRotationPivot(f) matching pkg/render/scene.
func FuselageStationCenterWorld(f model.FuselageSpec, sIdx int) math3d.Vec3 {
	if len(f.Sections) == 0 {
		return f.OriginCAD
	}
	if sIdx < 0 {
		sIdx = 0
	} else if sIdx >= len(f.Sections) {
		sIdx = len(f.Sections) - 1
	}
	sec := f.Sections[sIdx]
	pt := math3d.Vec3{
		X: f.OriginCAD.X + sec.StationX,
		Y: f.OriginCAD.Y + sec.OffsetY,
		Z: f.OriginCAD.Z + sec.CenterZ,
	}
	if f.RotationDeg.X != 0 || f.RotationDeg.Y != 0 || f.RotationDeg.Z != 0 {
		pivot := FuselageRotationPivot(f)
		pt = model.RotatePointAboutEulerDeg(pt, pivot, f.RotationDeg)
	}
	return pt
}

// ComponentOrientedBounds computes the tight oriented bounding box center and
// half-extents of compID's actual evaluated triangles in mb projected onto the
// orthonormal basis [b0, b1, b2]. When filterSideY != 0, only triangles whose
// centroid Y matches the sign of filterSideY are included (isolating the primary
// body of a symmetric off-center fuselage/boom).
func ComponentOrientedBounds(mb *scene.MeshBuffer, compID uint32, basis [3]math3d.Vec3, filterSideY float64) (math3d.Vec3, [3]float64, bool) {
	if mb == nil || compID == 0 || len(mb.Positions) < 9 || len(mb.Indices) < 3 {
		return math3d.Vec3{}, [3]float64{}, false
	}
	nVerts := len(mb.Positions) / 3
	nTris := min(len(mb.ComponentID), len(mb.Indices)/3)
	minP := [3]float64{1e30, 1e30, 1e30}
	maxP := [3]float64{-1e30, -1e30, -1e30}
	found := false
	for t := 0; t < nTris; t++ {
		if mb.ComponentID[t] != compID {
			continue
		}
		i0, i1, i2 := int(mb.Indices[t*3]), int(mb.Indices[t*3+1]), int(mb.Indices[t*3+2])
		if i0 < 0 || i0 >= nVerts || i1 < 0 || i1 >= nVerts || i2 < 0 || i2 >= nVerts {
			continue
		}
		if filterSideY != 0 {
			cy := (float64(mb.Positions[i0*3+1]) + float64(mb.Positions[i1*3+1]) + float64(mb.Positions[i2*3+1])) / 3.0
			if (filterSideY > 0 && cy < -1e-4) || (filterSideY < 0 && cy > 1e-4) {
				continue
			}
		}
		idxs := [3]int{i0, i1, i2}
		for _, vi := range idxs {
			v := math3d.Vec3{
				X: float64(mb.Positions[vi*3]),
				Y: float64(mb.Positions[vi*3+1]),
				Z: float64(mb.Positions[vi*3+2]),
			}
			for ax := 0; ax < 3; ax++ {
				p := v.Dot(basis[ax])
				if p < minP[ax] {
					minP[ax] = p
				}
				if p > maxP[ax] {
					maxP[ax] = p
				}
			}
		}
		found = true
	}
	if !found {
		return math3d.Vec3{}, [3]float64{}, false
	}
	var center math3d.Vec3
	var half [3]float64
	for ax := 0; ax < 3; ax++ {
		c := 0.5 * (minP[ax] + maxP[ax])
		h := 0.5 * (maxP[ax] - minP[ax])
		if h < 0.04 {
			h = 0.04
		}
		half[ax] = h
		center = center.Add(basis[ax].Scale(c))
	}
	return center, half, true
}

// HardwareOrientedBounds computes the tight oriented bounding box center and
// half-extents of a hardware item's evaluated scene meshes projected onto basis.
func HardwareOrientedBounds(parts []scene.MovingPartMesh, primaryCompID uint32, hwID string, basis [3]math3d.Vec3, filterSideY float64) (math3d.Vec3, [3]float64, bool) {
	if len(parts) == 0 || (primaryCompID == 0 && hwID == "") {
		return math3d.Vec3{}, [3]float64{}, false
	}
	minP := [3]float64{1e30, 1e30, 1e30}
	maxP := [3]float64{-1e30, -1e30, -1e30}
	found := false
	for _, mp := range parts {
		if mp.Mesh == nil || len(mp.Mesh.Positions) < 9 {
			continue
		}
		isMatch := (primaryCompID != 0 && hasMeshCompID(mp.Mesh, primaryCompID)) ||
			(primaryCompID == 0 && hwID != "" && strings.Contains(mp.Role, hwID))
		if !isMatch {
			continue
		}
		if filterSideY != 0 {
			cy := mp.Mesh.BBox.Center().Y
			if (filterSideY > 0 && cy < -1e-4) || (filterSideY < 0 && cy > 1e-4) {
				continue
			}
		}
		pos := mp.Mesh.Positions
		for i := 0; i+2 < len(pos); i += 3 {
			v := math3d.Vec3{X: float64(pos[i]), Y: float64(pos[i+1]), Z: float64(pos[i+2])}
			for ax := 0; ax < 3; ax++ {
				p := v.Dot(basis[ax])
				if p < minP[ax] {
					minP[ax] = p
				}
				if p > maxP[ax] {
					maxP[ax] = p
				}
			}
		}
		found = true
	}
	if !found {
		return math3d.Vec3{}, [3]float64{}, false
	}
	var center math3d.Vec3
	var half [3]float64
	for ax := 0; ax < 3; ax++ {
		c := 0.5 * (minP[ax] + maxP[ax])
		h := 0.5 * (maxP[ax] - minP[ax])
		if h < 0.04 {
			h = 0.04
		}
		half[ax] = h
		center = center.Add(basis[ax].Scale(c))
	}
	return center, half, true
}

func hasMeshCompID(mb *scene.MeshBuffer, compID uint32) bool {
	if mb == nil {
		return false
	}
	for _, cid := range mb.ComponentID {
		if cid == compID {
			return true
		}
	}
	return false
}
