package app

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appkit"
)

// MirrorSelected mirrors all currently selected fuselages, wings, and/or hardware
// items across the requested plane ("Y" = Left<->Right across Y=0, "X" = Fore<->Aft
// across aircraft/selection center X, "Z" = Top<->Bottom across Z=0) in ONE single
// undoable command.
func (c *Controller) MirrorSelected(planeStr string) bool {
	if c == nil || c.Store == nil {
		return false
	}
	plane := appkit.ParseMirrorPlane(planeStr)

	compIDs, hwIDs := c.SelectedSnapshots()
	if len(compIDs) == 0 && len(hwIDs) == 0 {
		return false
	}

	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	nFus := len(cur.Geometry.Fuselages)
	nWing := len(cur.Geometry.Wings)

	mirrorX := 0.0
	if plane == appkit.MirrorPlaneX {
		c.mu.RLock()
		hwSnap := c.LiveHardware
		c.mu.RUnlock()
		if cen, ok := computeSelectionCentroid(compIDs, hwIDs, cur, hwSnap, nil); ok {
			mirrorX = cen.X
		} else if len(cur.Geometry.Fuselages) > 0 {
			f0 := cur.Geometry.Fuselages[0]
			if len(f0.Sections) >= 2 {
				mirrorX = f0.OriginCAD.X + 0.5*(f0.Sections[0].StationX+f0.Sections[len(f0.Sections)-1].StationX)
			} else {
				mirrorX = f0.OriginCAD.X
			}
		}
	}

	type fusReplace struct {
		idx  int
		orig model.FuselageSpec
		next model.FuselageSpec
	}
	type wingReplace struct {
		idx  int
		orig model.WingSpec
		next model.WingSpec
	}

	var repFuses []fusReplace
	var addFuses []model.FuselageSpec
	var repWings []wingReplace
	var addWings []model.WingSpec

	for _, cid := range compIDs {
		sel := int(cid)
		if sel >= 1 && sel <= nFus {
			fIdx := sel - 1
			src := cur.Geometry.Fuselages[fIdx]
			if plane == appkit.MirrorPlaneY && math.Abs(src.OriginCAD.Y) <= 1e-3 {
				repFuses = append(repFuses, fusReplace{idx: fIdx, orig: cloneFuselageSpec(src), next: mirrorFuselageSpec(src, plane, 0)})
				continue
			}
			mir := mirrorFuselageSpec(src, plane, mirrorX)
			if plane == appkit.MirrorPlaneY {
				mir.Symmetric = false
			}
			idx := nFus + len(addFuses) + 1
			mir.ID = fmt.Sprintf("%s-mir%s-%d", src.ID, plane, idx)
			mir.Name = fmt.Sprintf("%s Mirror %s", src.Name, plane)
			addFuses = append(addFuses, mir)
		} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
			src := cur.Geometry.Wings[wIdx]
			if plane == appkit.MirrorPlaneY {
				next := cloneWingSpec(src)
				if !next.Symmetric {
					if next.OriginCAD.Y < 0 {
						next.OriginCAD.Y = -next.OriginCAD.Y
						for i := range next.Sections {
							next.Sections[i].OffsetCAD.Y = -next.Sections[i].OffsetCAD.Y
						}
					}
					next.Symmetric = true
				}
				repWings = append(repWings, wingReplace{idx: wIdx, orig: cloneWingSpec(src), next: next})
				continue
			}
			mir := mirrorWingSpec(src, plane, mirrorX)
			idx := nWing + len(addWings) + 1
			mir.ID = fmt.Sprintf("%s-mir%s-%d", src.ID, plane, idx)
			mir.Name = fmt.Sprintf("%s Mirror %s", src.Name, plane)
			addWings = append(addWings, mir)
		}
	}

	var cmd model.Command
	if len(repFuses) > 0 || len(addFuses) > 0 || len(repWings) > 0 || len(addWings) > 0 {
		addedF := len(addFuses)
		addedW := len(addWings)
		cmd = &model.FuncCommand{
			CmdID: fmt.Sprintf("mirror-%s-%d-%d", plane, len(repFuses)+addedF, len(repWings)+addedW),
			Desc:  fmt.Sprintf("Mirror %d part(s) across %s", len(compIDs)+len(hwIDs), plane),
			Paths: []string{"geometry.fuselages", "geometry.wings", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				for _, rf := range repFuses {
					if rf.idx >= 0 && rf.idx < len(m.Geometry.Fuselages) {
						m.Geometry.Fuselages[rf.idx] = cloneFuselageSpec(rf.next)
					}
				}
				for _, f := range addFuses {
					m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(f))
				}
				for _, rw := range repWings {
					if rw.idx >= 0 && rw.idx < len(m.Geometry.Wings) {
						m.Geometry.Wings[rw.idx] = cloneWingSpec(rw.next)
					}
				}
				for _, w := range addWings {
					m.Geometry.Wings = append(m.Geometry.Wings, cloneWingSpec(w))
				}
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if addedF > 0 && len(m.Geometry.Fuselages) >= addedF {
					m.Geometry.Fuselages = m.Geometry.Fuselages[:len(m.Geometry.Fuselages)-addedF]
				}
				for _, rf := range repFuses {
					if rf.idx >= 0 && rf.idx < len(m.Geometry.Fuselages) {
						m.Geometry.Fuselages[rf.idx] = cloneFuselageSpec(rf.orig)
					}
				}
				if addedW > 0 && len(m.Geometry.Wings) >= addedW {
					m.Geometry.Wings = m.Geometry.Wings[:len(m.Geometry.Wings)-addedW]
				}
				for _, rw := range repWings {
					if rw.idx >= 0 && rw.idx < len(m.Geometry.Wings) {
						m.Geometry.Wings[rw.idx] = cloneWingSpec(rw.orig)
					}
				}
				RecomputeReferenceGeom(m)
				return nil
			},
		}
	}

	var newHWIDs []string
	var hwMut func(*hardware.HardwareLayout) bool
	if len(hwIDs) > 0 {
		hwMut = func(layout *hardware.HardwareLayout) bool {
			changed := false
			pivot := 0.0
			if plane == appkit.MirrorPlaneX {
				pivot = mirrorX
			}
			for _, id := range hwIDs {
				src := layout.Find(id)
				if src == nil {
					continue
				}
				if plane == appkit.MirrorPlaneY && math.Abs(src.PositionCAD.Y) <= 1e-3 {
					src.Symmetric = !src.Symmetric
					src.RotationDeg = appkit.MirrorEulerDeg(src.RotationDeg, plane)
					newHWIDs = append(newHWIDs, src.ID)
					changed = true
					continue
				}
				mir := *src
				mir.Symmetric = false
				mir.PositionCAD = appkit.MirrorPoint(src.PositionCAD, plane, pivot)
				mir.RotationDeg = appkit.MirrorEulerDeg(src.RotationDeg, plane)
				base := fmt.Sprintf("%s_mir%s", src.ID, plane)
				newID := base
				for n := 2; layout.Find(newID) != nil; n++ {
					newID = fmt.Sprintf("%s_%d", base, n)
				}
				mir.ID = newID
				mir.Name = fmt.Sprintf("%s Mirror %s", src.Name, plane)
				layout.Items = append(layout.Items, mir)
				newHWIDs = append(newHWIDs, newID)
				changed = true
			}
			return changed
		}
	}

	if cmd == nil && hwMut == nil {
		return false
	}
	desc := fmt.Sprintf("Mirror %d part(s) across %s", len(compIDs)+len(hwIDs), plane)
	if err := c.CommitCombinedEditInteractive(cmd, desc, hwMut); err != nil {
		return false
	}

	m := c.Store.Snapshot()
	newNFus := len(m.Geometry.Fuselages)
	newNWing := len(m.Geometry.Wings)
	var nextComps []uint32
	for _, rf := range repFuses {
		nextComps = append(nextComps, uint32(rf.idx+1))
	}
	for i := 0; i < len(addFuses); i++ {
		nextComps = append(nextComps, uint32(newNFus-len(addFuses)+i+1))
	}
	for _, rw := range repWings {
		nextComps = append(nextComps, uint32(newNFus+rw.idx+1))
	}
	for i := 0; i < len(addWings); i++ {
		nextComps = append(nextComps, uint32(newNFus+newNWing-len(addWings)+i+1))
	}
	if len(nextComps) > 0 || len(newHWIDs) > 0 {
		c.SetMultiSelection(nextComps, newHWIDs, false, true)
	}
	c.LogConsole("CAD", "Mirrored %d part(s) across %s=0", len(compIDs)+len(hwIDs), plane)
	return true
}

func mirrorFuselageSpec(src model.FuselageSpec, plane appkit.MirrorPlane, mirrorX float64) model.FuselageSpec {
	out := cloneFuselageSpec(src)
	pivot := 0.0
	if plane == appkit.MirrorPlaneX {
		pivot = mirrorX
	}
	out.OriginCAD = appkit.MirrorPoint(src.OriginCAD, plane, pivot)
	out.RotationDeg = appkit.MirrorEulerDeg(src.RotationDeg, plane)
	switch plane {
	case appkit.MirrorPlaneY:
		for i := range out.Sections {
			out.Sections[i].OffsetY = -out.Sections[i].OffsetY
			if len(out.Sections[i].ContourYZ) > 0 {
				for k := range out.Sections[i].ContourYZ {
					out.Sections[i].ContourYZ[k][0] = -out.Sections[i].ContourYZ[k][0]
				}
				appkit.ReverseContour2D(out.Sections[i].ContourYZ)
			}
		}
	case appkit.MirrorPlaneX:
		n := len(out.Sections)
		for i := range out.Sections {
			out.Sections[i].StationX = -out.Sections[i].StationX
		}
		for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
			out.Sections[i], out.Sections[j] = out.Sections[j], out.Sections[i]
		}
		out.OpenNose, out.OpenAft = out.OpenAft, out.OpenNose
	case appkit.MirrorPlaneZ:
		for i := range out.Sections {
			out.Sections[i].CenterZ = -out.Sections[i].CenterZ
			if len(out.Sections[i].ContourYZ) > 0 {
				for k := range out.Sections[i].ContourYZ {
					out.Sections[i].ContourYZ[k][1] = -out.Sections[i].ContourYZ[k][1]
				}
				appkit.ReverseContour2D(out.Sections[i].ContourYZ)
			}
		}
	}
	return out
}

func mirrorWingSpec(src model.WingSpec, plane appkit.MirrorPlane, mirrorX float64) model.WingSpec {
	out := cloneWingSpec(src)
	pivot := 0.0
	if plane == appkit.MirrorPlaneX {
		pivot = mirrorX
	}
	out.OriginCAD = appkit.MirrorPoint(src.OriginCAD, plane, pivot)
	out.RotationDeg = appkit.MirrorEulerDeg(src.RotationDeg, plane)
	switch plane {
	case appkit.MirrorPlaneY:
		out.Symmetric = false
		for i := range out.Sections {
			out.Sections[i].OffsetCAD.Y = -out.Sections[i].OffsetCAD.Y
		}
	case appkit.MirrorPlaneX:
		for i := range out.Sections {
			out.Sections[i].SweepRad = -out.Sections[i].SweepRad
			out.Sections[i].OffsetCAD.X = -out.Sections[i].OffsetCAD.X
		}
	case appkit.MirrorPlaneZ:
		out.Incidence = -out.Incidence
		for i := range out.Sections {
			out.Sections[i].Dihedral = -out.Sections[i].Dihedral
			out.Sections[i].TwistRad = -out.Sections[i].TwistRad
			out.Sections[i].OffsetCAD.Z = -out.Sections[i].OffsetCAD.Z
		}
	}
	return out
}
