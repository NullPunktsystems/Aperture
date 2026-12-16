package app

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// NacelleCompID returns the canonical 1-based scene ComponentID for m.Geometry.Nacelles[nIdx].
// Returns 0 if nIdx is out of range.
func (c *Controller) NacelleCompID(nIdx int) uint32 {
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) {
		return 0
	}
	return uint32(len(cur.Geometry.Fuselages) + len(cur.Geometry.Wings) + nIdx + 1)
}

// ResolveNacelleIndex maps a 1-based scene ComponentID to an index in m.Geometry.Nacelles.
func (c *Controller) ResolveNacelleIndex(compID uint32) (int, bool) {
	cur := c.Store.Snapshot()
	if cur == nil || compID == 0 {
		return -1, false
	}
	base := uint32(len(cur.Geometry.Fuselages) + len(cur.Geometry.Wings) + 1)
	if compID < base {
		return -1, false
	}
	idx := int(compID - base)
	if idx < 0 || idx >= len(cur.Geometry.Nacelles) {
		return -1, false
	}
	return idx, true
}

// SelectNacelle selects m.Geometry.Nacelles[nIdx] in the 3D viewport and Inspector.
func (c *Controller) SelectNacelle(nIdx int) bool {
	cid := c.NacelleCompID(nIdx)
	if cid == 0 {
		return false
	}
	c.SelectedHardwareID = ""
	c.SelectedComp = cid
	c.RebuildScene()
	c.MarkDirty(DirtyLayout)
	return true
}

// ListNacelles returns a snapshot copy of m.Geometry.Nacelles.
func (c *Controller) ListNacelles() []model.NacelleSpec {
	cur := c.Store.Snapshot()
	if cur == nil || len(cur.Geometry.Nacelles) == 0 {
		return nil
	}
	out := make([]model.NacelleSpec, len(cur.Geometry.Nacelles))
	copy(out, cur.Geometry.Nacelles)
	return out
}

// MoveNacelle translates m.Geometry.Nacelles[nIdx].OriginCAD by delta with Undo/Redo support.
func (c *Controller) MoveNacelle(nIdx int, delta math3d.Vec3) bool {
	if math.IsNaN(delta.X) || math.IsInf(delta.X, 0) ||
		math.IsNaN(delta.Y) || math.IsInf(delta.Y, 0) ||
		math.IsNaN(delta.Z) || math.IsInf(delta.Z, 0) {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) {
		return false
	}
	return c.SetNacelleOrigin(nIdx, cur.Geometry.Nacelles[nIdx].OriginCAD.Add(delta))
}

// SetNacelleOrigin sets m.Geometry.Nacelles[nIdx].OriginCAD with Undo/Redo support.
func (c *Controller) SetNacelleOrigin(nIdx int, origin math3d.Vec3) bool {
	if math.IsNaN(origin.X) || math.IsInf(origin.X, 0) ||
		math.IsNaN(origin.Y) || math.IsInf(origin.Y, 0) ||
		math.IsNaN(origin.Z) || math.IsInf(origin.Z, 0) {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) {
		return false
	}
	prev := cur.Geometry.Nacelles[nIdx].OriginCAD
	name := cur.Geometry.Nacelles[nIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("move-nacelle-%d", nIdx),
		Desc:  fmt.Sprintf("Move %s", name),
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].OriginCAD = origin
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].OriginCAD = prev
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// ScaleNacelle scales a nacelle's axial length and diameters with Undo/Redo support.
func (c *Controller) ScaleNacelle(nIdx int, scaleX, scaleDia float64) bool {
	if math.IsNaN(scaleX) || math.IsInf(scaleX, 0) || scaleX <= 0.05 ||
		math.IsNaN(scaleDia) || math.IsInf(scaleDia, 0) || scaleDia <= 0.05 {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) {
		return false
	}
	prev := cur.Geometry.Nacelles[nIdx]
	next := prev
	next.Length = math.Max(0.05, prev.Length*scaleX)
	next.InletDia = math.Max(0.02, prev.InletDia*scaleDia)
	next.MaxDia = math.Max(0.02, prev.MaxDia*scaleDia)
	next.ExitDia = math.Max(0.02, prev.ExitDia*scaleDia)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("scale-nacelle-%d", nIdx),
		Desc:  fmt.Sprintf("Scale %s", prev.Name),
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx] = next
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx] = prev
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// DeleteNacelle removes m.Geometry.Nacelles[nIdx] with Undo/Redo support.
func (c *Controller) DeleteNacelle(nIdx int) bool {
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) {
		return false
	}
	removed := cur.Geometry.Nacelles[nIdx]
	removedCompID := c.NacelleCompID(nIdx)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("delete-nacelle-%d", nIdx),
		Desc:  fmt.Sprintf("Delete %s", removed.Name),
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles = append(m.Geometry.Nacelles[:nIdx], m.Geometry.Nacelles[nIdx+1:]...)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if nIdx <= len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles = append(m.Geometry.Nacelles, model.NacelleSpec{})
				copy(m.Geometry.Nacelles[nIdx+1:], m.Geometry.Nacelles[nIdx:])
				m.Geometry.Nacelles[nIdx] = removed
			}
			return nil
		},
	}
	if c.CommitEditInteractive(cmd) != nil {
		return false
	}
	if c.SelectedComp == removedCompID {
		c.SelectedComp = 0
		c.RebuildScene()
	}
	return true
}

// AddParametricPropeller adds a parametric 3D propeller/rotor nacelle with
// explicit Diameter, Pitch, Blades, Spinner diameter, and Tractor/Pusher config.
func (c *Controller) AddParametricPropeller(diamM, pitchM float64, blades int, spinnerDiaM float64, config string) bool {
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	if math.IsNaN(diamM) || math.IsInf(diamM, 0) || diamM <= 0.05 {
		diamM = 0.45
	}
	if math.IsNaN(pitchM) || math.IsInf(pitchM, 0) || pitchM <= 0.02 {
		pitchM = 0.60 * diamM
	}
	if blades < 2 {
		blades = 2
	} else if blades > 8 {
		blades = 8
	}
	if math.IsNaN(spinnerDiaM) || math.IsInf(spinnerDiaM, 0) || spinnerDiaM <= 0.01 {
		spinnerDiaM = 0.16 * diamM
	}
	cfg := strings.ToLower(strings.TrimSpace(config))
	if cfg != component.PropConfigPusher {
		cfg = component.PropConfigTractor
	}
	idx := len(cur.Geometry.Nacelles) + 1
	nac := model.NacelleSpec{
		ID:         fmt.Sprintf("propeller_%d", idx),
		Name:       fmt.Sprintf("Propeller Drive %d", idx),
		OriginCAD:  math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
		Length:     math.Max(0.20, 1.8*spinnerDiaM),
		InletDia:   spinnerDiaM,
		MaxDia:     math.Max(spinnerDiaM*1.15, 0.10),
		ExitDia:    math.Max(spinnerDiaM*0.85, 0.08),
		InletType:  cfg,
		NozzleType: component.EncodePropellerNacelleParams(diamM, pitchM, blades),
		Symmetric:  false,
	}
	hadProp := len(cur.Propulsion) > 0
	prevProp := append([]model.PropulsionSpec(nil), cur.Propulsion...)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-propeller-%d", idx),
		Desc:  fmt.Sprintf("Add %s (D=%.2fm, %d-blade %s)", nac.Name, diamM, blades, cfg),
		Paths: []string{"geometry.nacelles", "propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Nacelles = append(m.Geometry.Nacelles, nac)
			if !hadProp {
				p := defaultPropulsionSpecForType("electric")
				p.PropDiamM = diamM
				p.PropBlades = blades
				m.Propulsion = []model.PropulsionSpec{p}
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Nacelles) > 0 {
				m.Geometry.Nacelles = m.Geometry.Nacelles[:len(m.Geometry.Nacelles)-1]
			}
			m.Propulsion = append([]model.PropulsionSpec(nil), prevProp...)
			return nil
		},
	}
	if c.CommitEditInteractive(cmd) != nil {
		return false
	}
	c.SelectNacelle(idx - 1)
	return true
}

// UpdatePropellerParams updates Diameter, Pitch, Blades, Spinner diameter, and
// Tractor/Pusher configuration on a propeller-drive nacelle with Undo/Redo support.
func (c *Controller) UpdatePropellerParams(nIdx int, diamM, pitchM float64, blades int, spinnerDiaM float64, config string) bool {
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) {
		return false
	}
	if math.IsNaN(diamM) || math.IsInf(diamM, 0) || diamM <= 0.05 {
		return false
	}
	if math.IsNaN(pitchM) || math.IsInf(pitchM, 0) || pitchM <= 0.02 {
		pitchM = 0.60 * diamM
	}
	if blades < 2 {
		blades = 2
	} else if blades > 8 {
		blades = 8
	}
	if math.IsNaN(spinnerDiaM) || math.IsInf(spinnerDiaM, 0) || spinnerDiaM <= 0.01 {
		spinnerDiaM = 0.16 * diamM
	}
	cfg := strings.ToLower(strings.TrimSpace(config))
	if cfg != component.PropConfigPusher {
		cfg = component.PropConfigTractor
	}
	prev := cur.Geometry.Nacelles[nIdx]
	next := prev
	next.InletDia = spinnerDiaM
	next.InletType = cfg
	next.NozzleType = component.EncodePropellerNacelleParams(diamM, pitchM, blades)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("update-propeller-%d", nIdx),
		Desc:  fmt.Sprintf("Update %s (D=%.2fm, P=%.2fm, %d-bld %s)", prev.Name, diamM, pitchM, blades, cfg),
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx] = next
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx] = prev
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}
