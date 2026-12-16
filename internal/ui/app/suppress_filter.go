package app

import (
	"fmt"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// FilterSuppressedAircraft returns a copy of (m, hw) with all parametrically
// suppressed features removed so Aero (VLM/Barrowman), Mass/CG, Structures,
// Flight, and DFM evaluate only active parts.
//
// Supported feature keys match the Feature Tree convention:
//   - "fus:<idx>" or "fus:<id>"
//   - "wing:<idx>" or "wing:<id>" (also strips orphaned Controls bound to suppressed wings)
//   - "nac:<idx>", "nac:<id>", or "nacelle:<id>"
//   - "hw:<id>" (strips hardware item and any matching mass item)
//   - "mass:<id>"
//
// When suppressed is empty, (m, hw) is returned directly with zero allocations.
func FilterSuppressedAircraft(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	suppressed map[string]bool,
) (*model.AircraftModel, *hardware.HardwareLayout) {
	if len(suppressed) == 0 || (m == nil && hw == nil) {
		return m, hw
	}
	anyActive := false
	for _, v := range suppressed {
		if v {
			anyActive = true
			break
		}
	}
	if !anyActive {
		return m, hw
	}

	outM := m
	if m != nil {
		cloned, err := m.Clone()
		if err != nil {
			cp := *m
			cloned = &cp
		}
		geomChanged := false

		if len(cloned.Geometry.Fuselages) > 0 {
			kept := make([]model.FuselageSpec, 0, len(cloned.Geometry.Fuselages))
			for i, f := range cloned.Geometry.Fuselages {
				if suppressed[fmt.Sprintf("fus:%d", i)] || (f.ID != "" && suppressed["fus:"+f.ID]) {
					geomChanged = true
					continue
				}
				kept = append(kept, f)
			}
			cloned.Geometry.Fuselages = kept
		}

		var suppressedWingIDs map[string]bool
		if len(cloned.Geometry.Wings) > 0 {
			kept := make([]model.WingSpec, 0, len(cloned.Geometry.Wings))
			for i, w := range cloned.Geometry.Wings {
				if suppressed[fmt.Sprintf("wing:%d", i)] || (w.ID != "" && suppressed["wing:"+w.ID]) {
					geomChanged = true
					if w.ID != "" {
						if suppressedWingIDs == nil {
							suppressedWingIDs = make(map[string]bool)
						}
						suppressedWingIDs[w.ID] = true
					}
					continue
				}
				kept = append(kept, w)
			}
			cloned.Geometry.Wings = kept
		}

		if len(suppressedWingIDs) > 0 && len(cloned.Geometry.Controls) > 0 {
			kept := make([]model.ControlSurfaceSpec, 0, len(cloned.Geometry.Controls))
			for _, cs := range cloned.Geometry.Controls {
				if suppressedWingIDs[cs.ParentID] {
					continue
				}
				kept = append(kept, cs)
			}
			cloned.Geometry.Controls = kept
		}

		if len(cloned.Geometry.Nacelles) > 0 {
			kept := make([]model.NacelleSpec, 0, len(cloned.Geometry.Nacelles))
			for i, n := range cloned.Geometry.Nacelles {
				if suppressed[fmt.Sprintf("nac:%d", i)] ||
					(n.ID != "" && (suppressed["nac:"+n.ID] || suppressed["nacelle:"+n.ID])) {
					geomChanged = true
					continue
				}
				kept = append(kept, n)
			}
			cloned.Geometry.Nacelles = kept
		}

		if len(cloned.MassItems) > 0 {
			kept := make([]model.MassItem, 0, len(cloned.MassItems))
			for _, it := range cloned.MassItems {
				if it.ID != "" && (suppressed["mass:"+it.ID] || suppressed["hw:"+it.ID]) {
					continue
				}
				kept = append(kept, it)
			}
			cloned.MassItems = kept
		}

		if geomChanged {
			if len(cloned.Geometry.Wings) == 0 && len(cloned.Geometry.Fuselages) == 0 {
				cloned.Ref.SRef = 0
				cloned.Ref.BRef = 0
				cloned.Ref.CRef = 0
			} else {
				RecomputeReferenceGeom(cloned)
			}
		}
		outM = cloned
	}

	outHW := hw
	if hw != nil && len(hw.Items) > 0 {
		needsFilter := false
		for _, it := range hw.Items {
			if suppressed["hw:"+it.ID] {
				needsFilter = true
				break
			}
		}
		if needsFilter {
			cpHW := hw.Clone()
			kept := make([]hardware.HardwareItem, 0, len(cpHW.Items))
			for _, it := range cpHW.Items {
				if suppressed["hw:"+it.ID] {
					continue
				}
				kept = append(kept, it)
			}
			cpHW.Items = kept
			outHW = cpHW
		}
	}

	return outM, outHW
}

// SuppressedFeaturesSnapshot returns a race-safe copy of currently suppressed feature keys.
func (c *Controller) SuppressedFeaturesSnapshot() map[string]bool {
	if c == nil {
		return nil
	}
	c.workstationMu.RLock()
	defer c.workstationMu.RUnlock()
	if c.workstation == nil || len(c.workstation.SuppressedFeatures) == 0 {
		return nil
	}
	out := make(map[string]bool, len(c.workstation.SuppressedFeatures))
	for k, v := range c.workstation.SuppressedFeatures {
		if v {
			out[k] = true
		}
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// ActiveAircraftForPhysicsFrom filters an already-snapshotted (m, hw) pair by
// removing all suppressed features from the Feature Tree.
func (c *Controller) ActiveAircraftForPhysicsFrom(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
) (*model.AircraftModel, *hardware.HardwareLayout) {
	if c == nil {
		return m, hw
	}
	return FilterSuppressedAircraft(m, hw, c.SuppressedFeaturesSnapshot())
}

// ActiveAircraftForPhysics returns the current AircraftModel and HardwareLayout
// with all Feature Tree suppressed parts excluded for physics, mass, structures,
// and DFM evaluation.
func (c *Controller) ActiveAircraftForPhysics() (*model.AircraftModel, *hardware.HardwareLayout) {
	if c == nil || c.Store == nil {
		return nil, nil
	}
	m := c.Store.Snapshot()
	c.mu.RLock()
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	c.mu.RUnlock()
	return c.ActiveAircraftForPhysicsFrom(m, hwSnap)
}
