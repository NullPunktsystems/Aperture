package app

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// AddMassItem appends a discrete lumped mass entry to m.MassItems with Undo/Redo support
// and refreshes live CG, aero static margin, and 3D scene immediately.
func (c *Controller) AddMassItem(name, category string, dryKg, fuelKg float64, cg math3d.Vec3) bool {
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	idx := len(cur.MassItems) + 1
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("Battery / Payload %d", idx)
	}
	if strings.TrimSpace(category) == "" {
		category = "payload"
	}
	if dryKg < 0 || math.IsNaN(dryKg) || math.IsInf(dryKg, 0) {
		dryKg = 0
	}
	if fuelKg < 0 || math.IsNaN(fuelKg) || math.IsInf(fuelKg, 0) {
		fuelKg = 0
	}
	item := model.MassItem{
		ID:         fmt.Sprintf("mass_%d_%d", idx, len(cur.MassItems)+1),
		Name:       name,
		Category:   category,
		MassKg:     dryKg,
		FuelMassKg: fuelKg,
		CGCAD:      cg,
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-mass-%d", idx),
		Desc:  fmt.Sprintf("Add Mass Item %s (%.2f kg)", item.Name, item.MassKg+item.FuelMassKg),
		Paths: []string{"mass_items", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.MassItems = append(m.MassItems, item)
			syncMRCFromMassItems(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.MassItems) > 0 {
				m.MassItems = m.MassItems[:len(m.MassItems)-1]
			}
			syncMRCFromMassItems(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// UpdateMassItem updates an existing m.MassItems[idx] entry with Undo/Redo support.
func (c *Controller) UpdateMassItem(idx int, next model.MassItem) bool {
	cur := c.Store.Snapshot()
	if cur == nil || idx < 0 || idx >= len(cur.MassItems) {
		return false
	}
	if next.MassKg < 0 || math.IsNaN(next.MassKg) || math.IsInf(next.MassKg, 0) {
		next.MassKg = 0
	}
	if next.FuelMassKg < 0 || math.IsNaN(next.FuelMassKg) || math.IsInf(next.FuelMassKg, 0) {
		next.FuelMassKg = 0
	}
	prev := cur.MassItems[idx]
	if next.ID == "" {
		next.ID = prev.ID
	}
	if strings.TrimSpace(next.Name) == "" {
		next.Name = prev.Name
	}
	if strings.TrimSpace(next.Category) == "" {
		next.Category = prev.Category
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("update-mass-%d", idx),
		Desc:  fmt.Sprintf("Update Mass Item %s", next.Name),
		Paths: []string{"mass_items", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if idx < len(m.MassItems) {
				m.MassItems[idx] = next
			}
			syncMRCFromMassItems(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if idx < len(m.MassItems) {
				m.MassItems[idx] = prev
			}
			syncMRCFromMassItems(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// DeleteMassItem removes m.MassItems[idx] with Undo/Redo support.
func (c *Controller) DeleteMassItem(idx int) bool {
	cur := c.Store.Snapshot()
	if cur == nil || idx < 0 || idx >= len(cur.MassItems) {
		return false
	}
	removed := cur.MassItems[idx]
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("delete-mass-%d", idx),
		Desc:  fmt.Sprintf("Delete Mass Item %s", removed.Name),
		Paths: []string{"mass_items", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if idx < len(m.MassItems) {
				m.MassItems = append(m.MassItems[:idx], m.MassItems[idx+1:]...)
			}
			syncMRCFromMassItems(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if idx <= len(m.MassItems) {
				m.MassItems = append(m.MassItems, model.MassItem{})
				copy(m.MassItems[idx+1:], m.MassItems[idx:])
				m.MassItems[idx] = removed
			}
			syncMRCFromMassItems(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetHardwareDryMass updates DryMassKg on a placed HardwareItem with Undo/Redo support
// and schedules background physics refresh.
func (c *Controller) SetHardwareDryMass(itemID string, dryMassKg float64) bool {
	if strings.TrimSpace(itemID) == "" || math.IsNaN(dryMassKg) || math.IsInf(dryMassKg, 0) {
		return false
	}
	if dryMassKg < 0.01 {
		dryMassKg = 0.01
	}
	return c.UpdateHardwareItem(itemID, func(it *hardware.HardwareItem) {
		it.DryMassKg = dryMassKg
	})
}

func syncMRCFromMassItems(m *model.AircraftModel) {
	if m == nil || len(m.MassItems) == 0 {
		return
	}
	var totalKg float64
	var cgSum math3d.Vec3
	for _, it := range m.MassItems {
		w := it.MassKg
		if it.FuelMassKg > 0 {
			w += it.FuelMassKg
		}
		if w <= 0 {
			continue
		}
		totalKg += w
		cgSum = cgSum.Add(it.CGCAD.Scale(w))
	}
	if totalKg > 0 {
		m.Ref.MRCCAD = cgSum.Scale(1.0 / totalKg)
	}
}

// SetPropulsionType switches the primary propulsion unit to one of:
// "electric", "piston_prop", "turboprop", "turbofan", "rocket".
func (c *Controller) SetPropulsionType(propType string) bool {
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	spec := defaultPropulsionSpecForType(propType)
	prev := append([]model.PropulsionSpec(nil), cur.Propulsion...)
	cmd := &model.FuncCommand{
		CmdID: "set-prop-type-" + spec.Type,
		Desc:  fmt.Sprintf("Set Propulsion Type: %s", spec.Name),
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			if len(m.Propulsion) == 0 {
				m.Propulsion = []model.PropulsionSpec{spec}
			} else {
				spec.ThrustPointCAD = m.Propulsion[0].ThrustPointCAD
				m.Propulsion[0] = spec
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Propulsion = append([]model.PropulsionSpec(nil), prev...)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// UpdatePrimaryPropulsion mutates m.Propulsion[0] with Undo/Redo support and
// immediately refreshes LiveProp and LiveAero (including rocket wet/dry CG shift).
func (c *Controller) UpdatePrimaryPropulsion(mut func(*model.PropulsionSpec)) bool {
	cur := c.Store.Snapshot()
	if cur == nil || mut == nil {
		return false
	}
	prev := append([]model.PropulsionSpec(nil), cur.Propulsion...)
	var next model.PropulsionSpec
	if len(cur.Propulsion) > 0 {
		next = cur.Propulsion[0]
	} else {
		next = defaultPropulsionSpecForType("electric")
	}
	mut(&next)
	cmd := &model.FuncCommand{
		CmdID: "update-primary-propulsion",
		Desc:  fmt.Sprintf("Update Propulsion %s", next.Name),
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			if len(m.Propulsion) == 0 {
				m.Propulsion = []model.PropulsionSpec{next}
			} else {
				m.Propulsion[0] = next
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Propulsion = append([]model.PropulsionSpec(nil), prev...)
			return nil
		},
	}
	if c.CommitEditInteractive(cmd) != nil {
		return false
	}
	// Recompute fast algebraic propulsion cycle immediately; CommitEditInteractive
	// already rebuilt the scene once and scheduled debounced background VLM/aero refresh.
	updated := c.Store.Snapshot()
	c.mu.RLock()
	refID := c.ActiveRefID
	mach := c.AeroMach
	altM := c.PropAltM
	pla := c.PropPLA
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	c.mu.RUnlock()
	propRes := computeLiveProp(updated, refID, hwSnap, mach, altM, pla)
	c.mu.Lock()
	c.LiveProp = propRes
	c.mu.Unlock()
	return true
}

// AddNoseconePrimitive creates a parametric circular nosecone fuselage loft
// using component.BuildNoseconeSections with Undo/Redo support.
func (c *Controller) AddNoseconePrimitive(law string, lengthM, baseDiaM float64) bool {
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	if strings.TrimSpace(law) == "" {
		law = "von_karman"
	}
	if lengthM <= 0.02 {
		lengthM = 0.45
	}
	if baseDiaM <= 0.01 {
		baseDiaM = 0.12
	}
	idx := len(cur.Geometry.Fuselages) + 1
	nose := model.FuselageSpec{
		ID:               fmt.Sprintf("nosecone_%d", idx),
		Name:             fmt.Sprintf("Nosecone %d", idx),
		Role:             "nosecone",
		NoseconeLaw:      law,
		NoseconeLengthM:  lengthM,
		NoseconeBaseDiaM: baseDiaM,
		OriginCAD:        math3d.Vec3{X: 0, Y: 0, Z: 0},
		Sections:         component.BuildNoseconeSections(law, lengthM, baseDiaM, 17),
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-nosecone-%d", idx),
		Desc:  fmt.Sprintf("Add %s (%s)", nose.Name, law),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, nose)
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Fuselages) > 0 {
				m.Geometry.Fuselages = m.Geometry.Fuselages[:len(m.Geometry.Fuselages)-1]
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetFuselageNosecone regenerates nosecone loft stations for fuselage fIdx with Undo/Redo.
func (c *Controller) SetFuselageNosecone(fIdx int, law string, lengthM, baseDiaM float64) bool {
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	if strings.TrimSpace(law) == "" {
		law = "von_karman"
	}
	if lengthM <= 0.02 {
		lengthM = 0.45
	}
	if baseDiaM <= 0.01 {
		baseDiaM = 0.12
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	next := cloneFuselageSpec(orig)
	next.Role = "nosecone"
	next.NoseconeLaw = law
	next.NoseconeLengthM = lengthM
	next.NoseconeBaseDiaM = baseDiaM
	next.Sections = component.BuildNoseconeSections(law, lengthM, baseDiaM, 17)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-nosecone-%d", fIdx),
		Desc:  fmt.Sprintf("Edit Nosecone (%s, L=%.2fm, D=%.2fm)", law, lengthM, baseDiaM),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(next)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetFuselageSymmetric toggles bilateral Y -> -Y mirroring on fuselage/boom fIdx with Undo/Redo.
func (c *Controller) SetFuselageSymmetric(fIdx int, sym bool) bool {
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	prev := cur.Geometry.Fuselages[fIdx].Symmetric
	if prev == sym {
		return false
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("fus-sym-%d", fIdx),
		Desc:  fmt.Sprintf("Set Fuselage Symmetric=%v", sym),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].Symmetric = sym
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].Symmetric = prev
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetWingRadialCount sets RadialCount (1..8) on wing/fin wIdx with Undo/Redo support.
func (c *Controller) SetWingRadialCount(wIdx, count int) bool {
	cur := c.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	if count < 1 {
		count = 1
	} else if count > 8 {
		count = 8
	}
	prev := cur.Geometry.Wings[wIdx].RadialCount
	if prev == count {
		return false
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-radial-%d", wIdx),
		Desc:  fmt.Sprintf("Set Radial Fins = %d", count),
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].RadialCount = count
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].RadialCount = prev
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// UpdatePropulsionSpec mutates m.Propulsion[idx] with Undo/Redo support.
func (c *Controller) UpdatePropulsionSpec(idx int, label string, mutate func(*model.PropulsionSpec)) bool {
	cur := c.Store.Snapshot()
	if cur == nil || idx < 0 || idx >= len(cur.Propulsion) || mutate == nil {
		return false
	}
	prev := cur.Propulsion[idx]
	next := prev
	mutate(&next)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("edit-prop-%d-%s", idx, label),
		Desc:  fmt.Sprintf("Edit Propulsion %s", label),
		Paths: []string{"propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			if idx < len(m.Propulsion) {
				m.Propulsion[idx] = next
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if idx < len(m.Propulsion) {
				m.Propulsion[idx] = prev
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

func defaultPropulsionSpecForType(propType string) model.PropulsionSpec {
	t := strings.ToLower(strings.TrimSpace(propType))
	switch t {
	case "electric":
		return model.PropulsionSpec{
			ID: "prop_electric_1", Name: "Electric Brushless + BEMT Prop",
			Type: "electric", Count: 1,
			PowerW: 1200.0, PropDiamM: 0.36, PropBlades: 2,
			BatteryCapacityAh: 10.0, BatteryCellsS: 6,
		}
	case "piston_prop", "piston":
		return model.PropulsionSpec{
			ID: "prop_piston_1", Name: "Aviation Piston + BEMT Prop",
			Type: "piston_prop", Count: 1,
			PowerW: 85000.0, PropDiamM: 1.75, PropBlades: 2,
		}
	case "turboprop":
		return model.PropulsionSpec{
			ID: "prop_turboprop_1", Name: "Turboprop Engine",
			Type: "turboprop", Count: 1,
			MaxThrustN: 8000.0, OPR: 14.0, TITMaxK: 1380.0,
		}
	case "rocket":
		return model.PropulsionSpec{
			ID: "prop_rocket_1", Name: "Solid / Liquid Rocket Motor",
			Type: "rocket", Count: 1,
			MaxThrustN: 2500.0, IspS: 245.0, BurnTimeS: 12.0, PropMassKg: 12.5, IsSolid: true,
		}
	default:
		return model.PropulsionSpec{
			ID: "prop_turbofan_1", Name: "High-BPR Turbofan",
			Type: "turbofan", Count: 1,
			MaxThrustN: 32000.0, BypassRatio: 3.5, OPR: 24.0, TITMaxK: 1550.0,
		}
	}
}

// AddNacellePrimitive adds a parametric engine nacelle to m.Geometry.Nacelles.
func (c *Controller) AddNacellePrimitive() bool {
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	idx := len(cur.Geometry.Nacelles) + 1
	nac := model.NacelleSpec{
		ID:         fmt.Sprintf("nacelle_%d", idx),
		Name:       fmt.Sprintf("Engine Nacelle %d", idx),
		OriginCAD:  math3d.Vec3{X: 0.5, Y: 0.6, Z: -0.1},
		Length:     1.2,
		InletDia:   0.32,
		MaxDia:     0.38,
		ExitDia:    0.26,
		InletType:  "pitot",
		NozzleType: "convergent",
		Symmetric:  true,
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-nacelle-%d", idx),
		Desc:  fmt.Sprintf("Add %s", nac.Name),
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Nacelles = append(m.Geometry.Nacelles, nac)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Nacelles) > 0 {
				m.Geometry.Nacelles = m.Geometry.Nacelles[:len(m.Geometry.Nacelles)-1]
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// AddPropellerPrimitive adds a propeller nacelle + electric BEMT propulsion spec if none exists.
func (c *Controller) AddPropellerPrimitive() bool {
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	idx := len(cur.Geometry.Nacelles) + 1
	nac := model.NacelleSpec{
		ID:         fmt.Sprintf("propeller_%d", idx),
		Name:       fmt.Sprintf("Propeller Drive %d", idx),
		OriginCAD:  math3d.Vec3{X: 0.0, Y: 0.0, Z: 0.0},
		Length:     0.35,
		InletDia:   0.14,
		MaxDia:     0.18,
		ExitDia:    0.12,
		InletType:  "pitot",
		NozzleType: "convergent",
		Symmetric:  false,
	}
	hadProp := len(cur.Propulsion) > 0
	prevProp := append([]model.PropulsionSpec(nil), cur.Propulsion...)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-propeller-%d", idx),
		Desc:  fmt.Sprintf("Add %s", nac.Name),
		Paths: []string{"geometry.nacelles", "propulsion"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Nacelles = append(m.Geometry.Nacelles, nac)
			if !hadProp {
				m.Propulsion = []model.PropulsionSpec{defaultPropulsionSpecForType("electric")}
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
	return c.CommitEditInteractive(cmd) == nil
}

func buildScaledBEMTProp(diamM float64, blades int) prop.BEMTPropSpec {
	if diamM <= 0.05 {
		diamM = 0.40
	}
	if blades < 2 {
		blades = 2
	}
	rTip := 0.5 * diamM
	rHub := 0.15 * rTip
	fracs := [4]float64{0.26, 0.48, 0.70, 0.90}
	chords := [4]float64{0.14, 0.16, 0.14, 0.10}
	twists := [4]float64{0.62, 0.44, 0.33, 0.25}
	stations := make([]prop.BladeStation, 4)
	for i := 0; i < 4; i++ {
		stations[i] = prop.BladeStation{
			RadiusM:  fracs[i] * rTip,
			ChordM:   chords[i] * rTip,
			TwistRad: twists[i],
			ClAlpha:  5.7,
			Alpha0L:  -0.03,
			Cd0:      0.011,
			ClMax:    1.4,
		}
	}
	return prop.BEMTPropSpec{
		NumBlades: blades,
		RadiusM:   rTip,
		HubRadius: rHub,
		Stations:  stations,
	}
}

func computeElectricLiveProp(spec model.PropulsionSpec, mach, altM, pla, t0, rho, v0 float64) LivePropState {
	cnt := spec.Count
	if cnt <= 0 {
		cnt = 1
	}
	ratedW := spec.PowerW
	if ratedW <= 0 {
		ratedW = 1200.0
	}
	diamM := spec.PropDiamM
	if diamM <= 0 {
		diamM = 0.36
	}
	blades := spec.PropBlades
	if blades < 2 {
		blades = 2
	}
	capAh := spec.BatteryCapacityAh
	if capAh <= 0 {
		capAh = 10.0
	}
	cellsS := spec.BatteryCellsS
	if cellsS <= 0 {
		cellsS = 6
	}
	plaClamped := math.Min(math.Max(pla, 0.05), 1.0)

	batt := prop.BatteryPack2RC{
		CapacityAh:  capAh,
		CellsSeries: cellsS,
		CellsPar:    1,
		R0Ohm:       0.004 * float64(cellsS),
		MaxCRate:    20.0,
		SoC:         0.85,
		TempK:       t0,
	}
	reqElecW := ratedW * float64(cnt) * plaClamped / 0.88
	delivW, vTerm, currA := batt.Step(reqElecW, t0, 1.0)
	shaftWPerMotor := (delivW * 0.88) / float64(cnt)

	// Scale tip speed to ~0.45 Mach max so small UAV props spin at realistic RPM.
	rTip := 0.5 * diamM
	maxOmega := 140.0 / math.Max(rTip, 0.05)
	omega := maxOmega * (0.35 + 0.65*math.Pow(plaClamped, 0.5))
	bemt := buildScaledBEMTProp(diamM, blades)
	res := prop.SolveBEMT(bemt, math.Min(v0, 90.0), rho, omega, 0.0)
	thrustPerMotor := res.ThrustN
	if res.PowerW > 1e-3 && shaftWPerMotor > 0 {
		scale := math.Min(1.5, shaftWPerMotor/res.PowerW)
		thrustPerMotor = res.ThrustN * math.Pow(scale, 2.0/3.0)
	}
	totalThrustN := math.Max(0, thrustPerMotor*float64(cnt))
	eff := res.Efficiency
	if eff <= 0 && delivW > 1.0 {
		eff = math.Max(0, math.Min(0.92, totalThrustN*v0/delivW))
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = "Electric + BEMT Prop"
	}
	return LivePropState{
		EngineName:   name,
		ArchLabel:    "Electric Motor + 2-RC Battery + Ning BEMT Prop",
		PropType:     "electric",
		Mach:         mach,
		AltM:         altM,
		PLA:          plaClamped,
		IsElectric:   true,
		NetThrustKN:  totalThrustN / 1000.0,
		FuelFlowKgS:  0,
		TSFCgPerKNs:  0,
		ShaftPowerKW: (delivW * 0.88) / 1000.0,
		PropEff:      eff,
		BatterySoC:   batt.SoC,
		BatteryVoltV: vTerm,
		BatteryCurrA: currA,
		Note:         fmt.Sprintf("V=%.1fV | I=%.1fA | SoC=%.0f%% | RPM=%.0f | J=%.2f", vTerm, currA, batt.SoC*100.0, omega*30.0/math.Pi, res.AdvanceRatio),
	}
}

func computePistonLiveProp(spec model.PropulsionSpec, fallbackName string, mach, altM, pla, rho, v0 float64) LivePropState {
	cnt := spec.Count
	if cnt <= 0 {
		cnt = 1
	}
	ratedW := spec.PowerW
	if ratedW <= 0 {
		ratedW = 119312.0 // 160 hp default when unset
	}
	diamM := spec.PropDiamM
	if diamM <= 0 {
		diamM = 1.90
	}
	blades := spec.PropBlades
	if blades < 2 {
		blades = 2
	}
	piston := prop.PistonSpec{
		RatedPowerW:  ratedW,
		RatedRPM:     2700.0,
		CriticalAltM: 0,
		BSFCKgPerWs:  7.6e-8,
	}
	plaClamped := math.Min(math.Max(pla, 0.15), 1.0)
	pwrW, mdotF := piston.AvailablePower(rho, altM, plaClamped)
	bemt := buildScaledBEMTProp(diamM, blades)
	rpm := piston.RatedRPM * (0.55 + 0.45*plaClamped)
	omega := rpm * 2.0 * math.Pi / 60.0
	res := prop.SolveBEMT(bemt, math.Min(v0, 75.0), rho, omega, 0.0)
	thrustPer := math.Max(res.ThrustN, pwrW*0.78/math.Max(v0, 20.0))
	totalThrustN := thrustPer * float64(cnt)
	totalFuel := mdotF * float64(cnt)
	tsfc := 0.0
	if totalThrustN > 1 {
		tsfc = (totalFuel / totalThrustN) * 1e6
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = fallbackName
	}
	if name == "" {
		name = "Aviation Piston + BEMT Prop"
	}
	return LivePropState{
		EngineName:   name,
		ArchLabel:    "Naturally Aspirated Piston + Ning BEMT Propeller",
		PropType:     "piston_prop",
		Mach:         mach,
		AltM:         altM,
		PLA:          plaClamped,
		IsPiston:     true,
		NetThrustKN:  totalThrustN / 1000.0,
		FuelFlowKgS:  totalFuel,
		TSFCgPerKNs:  tsfc,
		ShaftPowerKW: (pwrW * float64(cnt)) / 1000.0,
		PropEff:      res.Efficiency,
		Note:         fmt.Sprintf("RPM=%.0f | D=%.2fm | J=%.2f | Cp=%.3f | Ct=%.3f", rpm, diamM, res.AdvanceRatio, res.CP, res.CT),
	}
}

func computeRocketLiveProp(spec model.PropulsionSpec, mach, altM, pla, p0 float64) LivePropState {
	cnt := spec.Count
	if cnt <= 0 {
		cnt = 1
	}
	ispDesign := spec.IspS
	if ispDesign <= 0 {
		if spec.IsSolid {
			ispDesign = 245.0
		} else {
			ispDesign = 310.0
		}
	}
	thrustSL := spec.MaxThrustN
	if thrustSL <= 0 {
		thrustSL = 2500.0
	}
	maxMDot := thrustSL / (ispDesign * 9.80665)
	propMass := spec.PropMassKg
	burnS := spec.BurnTimeS
	if propMass <= 0 {
		if burnS <= 0 {
			burnS = 12.0
		}
		propMass = maxMDot * burnS
	} else if burnS <= 0 {
		burnS = propMass / math.Max(maxMDot, 1e-6)
	}
	cStar := 1550.0
	cfVac := (ispDesign * 9.80665) / cStar
	exitArea := math.Max(1e-4, thrustSL/(4.5e5))

	rk := prop.RocketSpec{
		IsSolid:     spec.IsSolid,
		CStarMS:     cStar,
		CFVac:       cfVac,
		ExitAreaM2:  exitArea,
		MaxMDotKgS:  maxMDot,
		MinThrottle: 0.20,
		PropMassKg:  propMass,
	}
	plaClamped := math.Min(math.Max(pla, 0.05), 1.0)
	thrustN, ispS, mdot := rk.EvaluateRocket(p0, plaClamped, 0)
	totalThrustN := thrustN * float64(cnt)
	totalMDot := mdot * float64(cnt)
	arch := "Liquid Bipropellant Rocket"
	if spec.IsSolid {
		arch = "Solid-Grain Rocket Motor"
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = arch
	}
	return LivePropState{
		EngineName:  name,
		ArchLabel:   arch,
		PropType:    "rocket",
		Mach:        mach,
		AltM:        altM,
		PLA:         plaClamped,
		IsRocket:    true,
		NetThrustKN: totalThrustN / 1000.0,
		FuelFlowKgS: totalMDot,
		RocketIspS:  ispS,
		RocketBurnS: burnS,
		Note:        fmt.Sprintf("Isp=%.1f s | mdot=%.3f kg/s | Burn=%.1f s", ispS, totalMDot, burnS),
	}
}
