package app

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// MirrorSelected mirrors all currently selected fuselages, wings, and/or hardware
// items across the requested plane ("Y" = Left<->Right across Y=0, "X" = Fore<->Aft
// across aircraft/selection center X, "Z" = Top<->Bottom across Z=0) in ONE single
// undoable command.
func (c *Controller) MirrorSelected(plane string) bool {
	if c == nil || c.Store == nil {
		return false
	}
	plane = strings.ToUpper(strings.TrimSpace(plane))
	if plane != "X" && plane != "Y" && plane != "Z" {
		plane = "Y"
	}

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

	// Compute mirror plane X coordinate when mirroring Fore <-> Aft.
	mirrorX := 0.0
	if plane == "X" {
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
			switch plane {
			case "Y":
				if math.Abs(src.OriginCAD.Y) <= 1e-3 {
					// Centerline fuselage: mirror asymmetric contour/offset/rotation in-place across Y=0.
					mir := mirrorFuselageSpecY(src)
					repFuses = append(repFuses, fusReplace{idx: fIdx, orig: cloneFuselageSpec(src), next: mir})
				} else {
					mir := mirrorFuselageSpecY(src)
					mir.Symmetric = false
					idx := nFus + len(addFuses) + 1
					mir.ID = fmt.Sprintf("%s-mirY-%d", src.ID, idx)
					mir.Name = src.Name + " Mirror Y"
					addFuses = append(addFuses, mir)
				}
			case "X":
				mir := mirrorFuselageSpecX(src, mirrorX)
				idx := nFus + len(addFuses) + 1
				mir.ID = fmt.Sprintf("%s-mirX-%d", src.ID, idx)
				mir.Name = src.Name + " Mirror X"
				addFuses = append(addFuses, mir)
			case "Z":
				mir := mirrorFuselageSpecZ(src)
				idx := nFus + len(addFuses) + 1
				mir.ID = fmt.Sprintf("%s-mirZ-%d", src.ID, idx)
				mir.Name = src.Name + " Mirror Z"
				addFuses = append(addFuses, mir)
			}
		} else if wIdx := sel - nFus - 1; wIdx >= 0 && wIdx < nWing {
			src := cur.Geometry.Wings[wIdx]
			switch plane {
			case "Y":
				if !src.Symmetric && src.OriginCAD.Y >= 0 {
					next := cloneWingSpec(src)
					next.Symmetric = true
					repWings = append(repWings, wingReplace{idx: wIdx, orig: cloneWingSpec(src), next: next})
				} else {
					mir := mirrorWingSpecY(src)
					idx := nWing + len(addWings) + 1
					mir.ID = fmt.Sprintf("%s-mirY-%d", src.ID, idx)
					mir.Name = src.Name + " Mirror Y"
					addWings = append(addWings, mir)
				}
			case "X":
				mir := mirrorWingSpecX(src, mirrorX)
				idx := nWing + len(addWings) + 1
				mir.ID = fmt.Sprintf("%s-mirX-%d", src.ID, idx)
				mir.Name = src.Name + " Mirror X"
				addWings = append(addWings, mir)
			case "Z":
				mir := mirrorWingSpecZ(src)
				idx := nWing + len(addWings) + 1
				mir.ID = fmt.Sprintf("%s-mirZ-%d", src.ID, idx)
				mir.Name = src.Name + " Mirror Z"
				addWings = append(addWings, mir)
			}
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
			for _, id := range hwIDs {
				src := layout.Find(id)
				if src == nil {
					continue
				}
				if plane == "Y" && math.Abs(src.PositionCAD.Y) <= 1e-3 {
					src.Symmetric = !src.Symmetric
					src.RotationDeg.X = model.NormalizeAngleDeg(-src.RotationDeg.X)
					src.RotationDeg.Z = model.NormalizeAngleDeg(-src.RotationDeg.Z)
					newHWIDs = append(newHWIDs, src.ID)
					changed = true
					continue
				}
				mir := *src
				mir.Symmetric = false
				switch plane {
				case "Y":
					mir.PositionCAD.Y = -src.PositionCAD.Y
					mir.RotationDeg.X = model.NormalizeAngleDeg(-src.RotationDeg.X)
					mir.RotationDeg.Z = model.NormalizeAngleDeg(-src.RotationDeg.Z)
				case "X":
					mir.PositionCAD.X = 2*mirrorX - src.PositionCAD.X
					mir.RotationDeg.Y = model.NormalizeAngleDeg(-src.RotationDeg.Y)
					mir.RotationDeg.Z = model.NormalizeAngleDeg(-src.RotationDeg.Z)
				case "Z":
					mir.PositionCAD.Z = -src.PositionCAD.Z
					mir.RotationDeg.X = model.NormalizeAngleDeg(-src.RotationDeg.X)
					mir.RotationDeg.Y = model.NormalizeAngleDeg(-src.RotationDeg.Y)
				}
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

	// Select the newly mirrored copies (or updated in-place parts).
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

func reverseContourYZ(pts [][2]float64) {
	for i, j := 0, len(pts)-1; i < j; i, j = i+1, j-1 {
		pts[i], pts[j] = pts[j], pts[i]
	}
}

func mirrorFuselageSpecY(src model.FuselageSpec) model.FuselageSpec {
	out := cloneFuselageSpec(src)
	out.OriginCAD.Y = -src.OriginCAD.Y
	out.RotationDeg.X = model.NormalizeAngleDeg(-src.RotationDeg.X)
	out.RotationDeg.Z = model.NormalizeAngleDeg(-src.RotationDeg.Z)
	for i := range out.Sections {
		out.Sections[i].OffsetY = -out.Sections[i].OffsetY
		if len(out.Sections[i].ContourYZ) > 0 {
			for k := range out.Sections[i].ContourYZ {
				out.Sections[i].ContourYZ[k][0] = -out.Sections[i].ContourYZ[k][0]
			}
			// Reflecting Y reverses 2D orientation; reverse order to preserve outward CCW winding.
			reverseContourYZ(out.Sections[i].ContourYZ)
		}
	}
	return out
}

func mirrorFuselageSpecX(src model.FuselageSpec, mirrorX float64) model.FuselageSpec {
	out := cloneFuselageSpec(src)
	out.OriginCAD.X = 2*mirrorX - src.OriginCAD.X
	out.RotationDeg.Y = model.NormalizeAngleDeg(-src.RotationDeg.Y)
	out.RotationDeg.Z = model.NormalizeAngleDeg(-src.RotationDeg.Z)
	// Reflect each section's StationX around OriginCAD.X and reverse section order
	// so stations remain monotonically increasing in X (preserving outward CCW winding).
	n := len(out.Sections)
	for i := range out.Sections {
		out.Sections[i].StationX = -out.Sections[i].StationX
	}
	for i, j := 0, n-1; i < j; i, j = i+1, j-1 {
		out.Sections[i], out.Sections[j] = out.Sections[j], out.Sections[i]
	}
	out.OpenNose, out.OpenAft = out.OpenAft, out.OpenNose
	return out
}

func mirrorFuselageSpecZ(src model.FuselageSpec) model.FuselageSpec {
	out := cloneFuselageSpec(src)
	out.OriginCAD.Z = -src.OriginCAD.Z
	out.RotationDeg.X = model.NormalizeAngleDeg(-src.RotationDeg.X)
	out.RotationDeg.Y = model.NormalizeAngleDeg(-src.RotationDeg.Y)
	for i := range out.Sections {
		out.Sections[i].CenterZ = -out.Sections[i].CenterZ
		if len(out.Sections[i].ContourYZ) > 0 {
			for k := range out.Sections[i].ContourYZ {
				out.Sections[i].ContourYZ[k][1] = -out.Sections[i].ContourYZ[k][1]
			}
			// Reflecting Z reverses 2D orientation; reverse order to preserve outward CCW winding.
			reverseContourYZ(out.Sections[i].ContourYZ)
		}
	}
	return out
}

func mirrorWingSpecY(src model.WingSpec) model.WingSpec {
	out := cloneWingSpec(src)
	out.Symmetric = false
	out.OriginCAD.Y = -src.OriginCAD.Y
	out.RotationDeg.X = model.NormalizeAngleDeg(-src.RotationDeg.X)
	out.RotationDeg.Z = model.NormalizeAngleDeg(-src.RotationDeg.Z)
	return out
}

func mirrorWingSpecX(src model.WingSpec, mirrorX float64) model.WingSpec {
	out := cloneWingSpec(src)
	out.OriginCAD.X = 2*mirrorX - src.OriginCAD.X
	out.RotationDeg.Y = model.NormalizeAngleDeg(-src.RotationDeg.Y)
	out.RotationDeg.Z = model.NormalizeAngleDeg(-src.RotationDeg.Z)
	for i := range out.Sections {
		out.Sections[i].SweepRad = -out.Sections[i].SweepRad
	}
	return out
}

func mirrorWingSpecZ(src model.WingSpec) model.WingSpec {
	out := cloneWingSpec(src)
	out.OriginCAD.Z = -src.OriginCAD.Z
	out.RotationDeg.X = model.NormalizeAngleDeg(-src.RotationDeg.X)
	out.RotationDeg.Y = model.NormalizeAngleDeg(-src.RotationDeg.Y)
	for i := range out.Sections {
		out.Sections[i].Dihedral = -out.Sections[i].Dihedral
		out.Sections[i].TwistRad = -out.Sections[i].TwistRad
	}
	return out
}
