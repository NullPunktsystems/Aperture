package app

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func defaultControlSurfaceSpec(w model.WingSpec, surfType string, id string) model.ControlSurfaceSpec {
	t := strings.ToLower(strings.TrimSpace(surfType))
	deg := math.Pi / 180.0
	spec := model.ControlSurfaceSpec{
		ID:           id,
		ParentID:     w.ID,
		Type:         t,
		Slot:         model.SlotFlap,
		EtaIn:        0.12,
		EtaOut:       0.52,
		HingeFracIn:  0.72,
		HingeFracOut: 0.72,
		MinDeflRad:   -25.0 * deg,
		MaxDeflRad:   25.0 * deg,
		Symmetric:    w.Symmetric,
		AntiSym:      false,
	}
	switch t {
	case "flap":
		spec.Slot = model.SlotFlap
		spec.EtaIn, spec.EtaOut = 0.12, 0.52
		spec.HingeFracIn, spec.HingeFracOut = 0.72, 0.72
		spec.MinDeflRad, spec.MaxDeflRad = 0, 35.0*deg
	case "aileron":
		spec.Slot = model.SlotAileron
		spec.EtaIn, spec.EtaOut = 0.56, 0.92
		spec.HingeFracIn, spec.HingeFracOut = 0.74, 0.74
		spec.AntiSym = true
	case "elevator":
		spec.Slot = model.SlotElevator
		spec.EtaIn, spec.EtaOut = 0.08, 0.92
		spec.HingeFracIn, spec.HingeFracOut = 0.68, 0.68
	case "rudder":
		spec.Slot = model.SlotRudder
		spec.EtaIn, spec.EtaOut = 0.08, 0.92
		spec.HingeFracIn, spec.HingeFracOut = 0.66, 0.66
		spec.MinDeflRad, spec.MaxDeflRad = -30.0*deg, 30.0*deg
	case "elevon":
		spec.Slot = model.SlotRightElevon
		spec.EtaIn, spec.EtaOut = 0.14, 0.88
		spec.HingeFracIn, spec.HingeFracOut = 0.72, 0.72
		spec.Symmetric = false
	case "ruddervator":
		spec.Slot = model.SlotAux0
		spec.EtaIn, spec.EtaOut = 0.08, 0.92
		spec.HingeFracIn, spec.HingeFracOut = 0.70, 0.70
		spec.MinDeflRad, spec.MaxDeflRad = -30.0*deg, 30.0*deg
	case "split_rudder", "drag_rudder", "split_drag_rudder":
		spec.Type = "split_rudder"
		spec.Slot = model.SlotLeftSpoiler
		spec.EtaIn, spec.EtaOut = 0.65, 0.96
		spec.HingeFracIn, spec.HingeFracOut = 0.75, 0.75
		spec.MinDeflRad, spec.MaxDeflRad = 0, 45.0*deg
	case "crow":
		spec.Type = "crow"
		spec.Slot = model.SlotFlap
		spec.EtaIn, spec.EtaOut = 0.12, 0.55
		spec.HingeFracIn, spec.HingeFracOut = 0.72, 0.72
		spec.MinDeflRad, spec.MaxDeflRad = 0, 35.0*deg
	case "slat":
		spec.Slot = model.SlotSlat
		spec.EtaIn, spec.EtaOut = 0.12, 0.88
		spec.HingeFracIn, spec.HingeFracOut = 0.16, 0.16
		spec.MinDeflRad, spec.MaxDeflRad = 0, 20.0*deg
	default:
		spec.Type = "flap"
	}
	return spec
}

func normalizeControlSurfaceSpec(cs *model.ControlSurfaceSpec) {
	if cs == nil {
		return
	}
	if cs.EtaIn < 0.02 {
		cs.EtaIn = 0.02
	}
	if cs.EtaIn > 0.92 {
		cs.EtaIn = 0.92
	}
	if cs.EtaOut < cs.EtaIn+0.04 {
		cs.EtaOut = cs.EtaIn + 0.04
	}
	if cs.EtaOut > 0.98 {
		cs.EtaOut = 0.98
		if cs.EtaIn > cs.EtaOut-0.04 {
			cs.EtaIn = cs.EtaOut - 0.04
		}
	}
	t := strings.ToLower(strings.TrimSpace(cs.Type))
	if t == "slat" {
		if cs.HingeFracIn < 0.08 {
			cs.HingeFracIn = 0.08
		}
		if cs.HingeFracIn > 0.32 {
			cs.HingeFracIn = 0.32
		}
		cs.HingeFracOut = cs.HingeFracIn
	} else {
		if cs.HingeFracIn < 0.50 {
			cs.HingeFracIn = 0.50
		}
		if cs.HingeFracIn > 0.90 {
			cs.HingeFracIn = 0.90
		}
		cs.HingeFracOut = cs.HingeFracIn
	}
	switch t {
	case "aileron":
		cs.Slot = model.SlotAileron
		cs.AntiSym = true
	case "elevator":
		cs.Slot = model.SlotElevator
		cs.AntiSym = false
	case "elevon":
		if cs.Slot != model.SlotLeftElevon && cs.Slot != model.SlotRightElevon {
			cs.Slot = model.SlotRightElevon
		}
		cs.AntiSym = false
	case "ruddervator":
		if cs.Slot != model.SlotAux0 && cs.Slot != model.SlotAux1 {
			cs.Slot = model.SlotAux0
		}
		cs.AntiSym = false
	case "split_rudder", "drag_rudder", "split_drag_rudder":
		if cs.Slot != model.SlotLeftSpoiler && cs.Slot != model.SlotRightSpoiler {
			cs.Slot = model.SlotLeftSpoiler
		}
		cs.AntiSym = false
	case "rudder":
		cs.Slot = model.SlotRudder
		cs.AntiSym = false
	case "flap", "crow":
		cs.Slot = model.SlotFlap
		cs.AntiSym = false
	case "slat":
		cs.Slot = model.SlotSlat
		cs.AntiSym = false
	}
}

// SetSelectedControlID sets the active highlighted control surface ID and rebuilds the scene.
func (c *Controller) SetSelectedControlID(id string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	changed := c.SelectedControlID != id
	c.SelectedControlID = id
	c.mu.Unlock()
	if changed {
		c.RebuildScene()
		c.MarkDirty(DirtyLayout | DirtySceneGeom)
	}
}

// SelectedControlIDSnapshot returns the currently selected control surface ID.
func (c *Controller) SelectedControlIDSnapshot() string {
	if c == nil {
		return ""
	}
	c.mu.RLock()
	id := c.SelectedControlID
	c.mu.RUnlock()
	return id
}

// AddWingControlSurface appends a real ControlSurfaceSpec bound to wing wIdx
// with Undo/Redo support.
func (c *Controller) AddWingControlSurface(wIdx int, surfType string) (string, bool) {
	cur := c.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return "", false
	}
	w := cur.Geometry.Wings[wIdx]
	t := strings.ToLower(strings.TrimSpace(surfType))
	if t == "" {
		t = "flap"
	}
	baseID := fmt.Sprintf("%s-%s", w.ID, t)
	newID := baseID
	exists := func(id string) bool {
		for _, cs := range cur.Geometry.Controls {
			if cs.ID == id {
				return true
			}
		}
		return false
	}
	for n := 2; exists(newID); n++ {
		newID = fmt.Sprintf("%s-%d", baseID, n)
	}
	if t == "elevon" && w.Symmetric {
		leftID := newID + "-l"
		rightID := newID + "-r"
		for n := 2; exists(leftID) || exists(rightID); n++ {
			leftID = fmt.Sprintf("%s-%d-l", baseID, n)
			rightID = fmt.Sprintf("%s-%d-r", baseID, n)
		}
		leftSpec := defaultControlSurfaceSpec(w, t, leftID)
		leftSpec.Slot = model.SlotLeftElevon
		leftSpec.Symmetric = false
		normalizeControlSurfaceSpec(&leftSpec)
		rightSpec := defaultControlSurfaceSpec(w, t, rightID)
		rightSpec.Slot = model.SlotRightElevon
		rightSpec.Symmetric = false
		normalizeControlSurfaceSpec(&rightSpec)

		cmd := &model.FuncCommand{
			CmdID: "add-ctrl-" + leftID,
			Desc:  fmt.Sprintf("Add paired elevons on %s", w.Name),
			Paths: []string{"geometry.controls"},
			DoFn: func(m *model.AircraftModel) error {
				m.Geometry.Controls = append(m.Geometry.Controls, leftSpec, rightSpec)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				filtered := m.Geometry.Controls[:0]
				for _, cs := range m.Geometry.Controls {
					if cs.ID == leftSpec.ID || cs.ID == rightSpec.ID {
						continue
					}
					filtered = append(filtered, cs)
				}
				m.Geometry.Controls = filtered
				return nil
			},
		}
		c.mu.Lock()
		c.SelectedControlID = leftSpec.ID
		c.mu.Unlock()
		if err := c.CommitEditInteractive(cmd); err != nil {
			return "", false
		}
		c.LogConsole("CAD", "Added paired elevons (%d%%..%d%% span) on %s", int(math.Round(leftSpec.EtaIn*100)), int(math.Round(leftSpec.EtaOut*100)), w.Name)
		return leftSpec.ID, true
	}

	spec := defaultControlSurfaceSpec(w, t, newID)
	normalizeControlSurfaceSpec(&spec)

	cmd := &model.FuncCommand{
		CmdID: "add-ctrl-" + newID,
		Desc:  fmt.Sprintf("Add %s on %s", spec.Type, w.Name),
		Paths: []string{"geometry.controls"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Controls = append(m.Geometry.Controls, spec)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			for i := len(m.Geometry.Controls) - 1; i >= 0; i-- {
				if m.Geometry.Controls[i].ID == spec.ID {
					m.Geometry.Controls = append(m.Geometry.Controls[:i], m.Geometry.Controls[i+1:]...)
					break
				}
			}
			return nil
		},
	}
	c.mu.Lock()
	c.SelectedControlID = spec.ID
	c.mu.Unlock()
	if err := c.CommitEditInteractive(cmd); err != nil {
		return "", false
	}
	c.LogConsole("CAD", "Added %s (%d%%..%d%% span) on %s", spec.Type, int(math.Round(spec.EtaIn*100)), int(math.Round(spec.EtaOut*100)), w.Name)
	return spec.ID, true
}

// UpdateControlSurface edits an existing ControlSurfaceSpec by ID with Undo/Redo.
func (c *Controller) UpdateControlSurface(ctrlID, desc string, mut func(*model.ControlSurfaceSpec)) bool {
	cur := c.Store.Snapshot()
	if cur == nil || ctrlID == "" || mut == nil {
		return false
	}
	idx := -1
	for i, cs := range cur.Geometry.Controls {
		if cs.ID == ctrlID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	oldSpec := cur.Geometry.Controls[idx]
	newSpec := oldSpec
	mut(&newSpec)
	normalizeControlSurfaceSpec(&newSpec)
	if newSpec == oldSpec {
		return false
	}
	if desc == "" {
		desc = fmt.Sprintf("Edit control surface %s", ctrlID)
	}
	cmd := &model.FuncCommand{
		CmdID: "edit-ctrl-" + ctrlID,
		Desc:  desc,
		Paths: []string{"geometry.controls"},
		DoFn: func(m *model.AircraftModel) error {
			for i := range m.Geometry.Controls {
				if m.Geometry.Controls[i].ID == ctrlID {
					m.Geometry.Controls[i] = newSpec
					break
				}
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			for i := range m.Geometry.Controls {
				if m.Geometry.Controls[i].ID == ctrlID {
					m.Geometry.Controls[i] = oldSpec
					break
				}
			}
			return nil
		},
	}
	c.mu.Lock()
	c.SelectedControlID = ctrlID
	c.mu.Unlock()
	return c.CommitEditInteractive(cmd) == nil
}

// RemoveControlSurface deletes a ControlSurfaceSpec by ID with Undo/Redo.
func (c *Controller) RemoveControlSurface(ctrlID string) bool {
	cur := c.Store.Snapshot()
	if cur == nil || ctrlID == "" {
		return false
	}
	idx := -1
	for i, cs := range cur.Geometry.Controls {
		if cs.ID == ctrlID {
			idx = i
			break
		}
	}
	if idx < 0 {
		return false
	}
	removed := cur.Geometry.Controls[idx]
	cmd := &model.FuncCommand{
		CmdID: "rm-ctrl-" + ctrlID,
		Desc:  fmt.Sprintf("Remove %s (%s)", removed.Type, removed.ID),
		Paths: []string{"geometry.controls"},
		DoFn: func(m *model.AircraftModel) error {
			for i := range m.Geometry.Controls {
				if m.Geometry.Controls[i].ID == ctrlID {
					m.Geometry.Controls = append(m.Geometry.Controls[:i], m.Geometry.Controls[i+1:]...)
					break
				}
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			ins := idx
			if ins > len(m.Geometry.Controls) {
				ins = len(m.Geometry.Controls)
			}
			m.Geometry.Controls = append(m.Geometry.Controls, model.ControlSurfaceSpec{})
			copy(m.Geometry.Controls[ins+1:], m.Geometry.Controls[ins:])
			m.Geometry.Controls[ins] = removed
			return nil
		},
	}
	c.mu.Lock()
	if c.SelectedControlID == ctrlID {
		c.SelectedControlID = ""
	}
	c.mu.Unlock()
	if err := c.CommitEditInteractive(cmd); err != nil {
		return false
	}
	c.LogConsole("CAD", "Removed control surface %s (%s)", removed.Type, removed.ID)
	return true
}
