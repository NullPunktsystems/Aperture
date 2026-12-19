package app

import (
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

type liveMassState struct {
	rollup           mass.UnifiedMassRollup
	fuselageArealGm2 float64
	wingArealGm2     float64
	hwAutoDefault    bool
}

var (
	liveMassMu    sync.RWMutex
	liveMassStore = make(map[*Controller]*liveMassState)
)

func (c *Controller) liveMassEntryLocked() *liveMassState {
	st, ok := liveMassStore[c]
	if !ok {
		st = &liveMassState{}
		liveMassStore[c] = st
	}
	return st
}

func (c *Controller) storeLiveMassRollup(r mass.UnifiedMassRollup) {
	if c == nil {
		return
	}
	liveMassMu.Lock()
	c.liveMassEntryLocked().rollup = r
	liveMassMu.Unlock()
}

func (c *Controller) clearLiveMassRollup() {
	if c == nil {
		return
	}
	liveMassMu.Lock()
	if st, ok := liveMassStore[c]; ok {
		st.rollup = mass.UnifiedMassRollup{}
	}
	liveMassMu.Unlock()
}

func (c *Controller) setHardwareAutoDefault(autoDefault bool) {
	if c == nil {
		return
	}
	liveMassMu.Lock()
	c.liveMassEntryLocked().hwAutoDefault = autoDefault
	liveMassMu.Unlock()
}

func (c *Controller) isHardwareAutoDefault() bool {
	if c == nil {
		return false
	}
	liveMassMu.RLock()
	defer liveMassMu.RUnlock()
	if st, ok := liveMassStore[c]; ok {
		return st.hwAutoDefault
	}
	return false
}

// LiveMassRollup returns a race-free copy of the active unified additive mass rollup.
func (c *Controller) LiveMassRollup() mass.UnifiedMassRollup {
	if c == nil {
		return mass.UnifiedMassRollup{}
	}
	liveMassMu.RLock()
	defer liveMassMu.RUnlock()
	st, ok := liveMassStore[c]
	if !ok {
		return mass.UnifiedMassRollup{}
	}
	return cloneUnifiedRollup(st.rollup)
}

// LiveSAWEBreakdown returns a race-free copy of the SAWE RP-8A Weight, CG & Inertia table.
func (c *Controller) LiveSAWEBreakdown() mass.SAWEBreakdownTable {
	return c.LiveMassRollup().SAWE
}

// LiveCGEnvelope returns a race-free copy of the fuel/propellant/payload CG-burn envelope.
func (c *Controller) LiveCGEnvelope() mass.CGEnvelopeReport {
	return c.LiveMassRollup().CGEnvelope
}

// SetOMLArealDensity sets optional fuselage and wing OML structural areal density
// overrides (in g/m^2; 0 disables override and uses wall/skin thickness * density)
// and schedules a live physics refresh.
func (c *Controller) SetOMLArealDensity(fuselageGm2, wingGm2 float64) {
	if c == nil {
		return
	}
	if math.IsNaN(fuselageGm2) || math.IsInf(fuselageGm2, 0) || fuselageGm2 < 0 {
		fuselageGm2 = 0
	}
	if math.IsNaN(wingGm2) || math.IsInf(wingGm2, 0) || wingGm2 < 0 {
		wingGm2 = 0
	}
	liveMassMu.Lock()
	st := c.liveMassEntryLocked()
	st.fuselageArealGm2 = fuselageGm2
	st.wingArealGm2 = wingGm2
	liveMassMu.Unlock()
	c.mu.Lock()
	c.cachedStaticPhysValid = false
	c.mu.Unlock()

	c.physicsGen.Add(1)
	c.MarkDirty(DirtyLayout | DirtyCharts)
	c.ScheduleBackgroundRefresh(50 * time.Millisecond)
}

// OMLArealDensity returns the configured fuselage and wing OML areal density overrides (g/m^2).
func (c *Controller) OMLArealDensity() (fuselageGm2, wingGm2 float64) {
	if c == nil {
		return 0, 0
	}
	liveMassMu.RLock()
	defer liveMassMu.RUnlock()
	if st, ok := liveMassStore[c]; ok {
		return st.fuselageArealGm2, st.wingArealGm2
	}
	return 0, 0
}

func (c *Controller) buildLiveMassRollup(m *model.AircraftModel, hw *hardware.HardwareLayout, matID string) (mass.UnifiedMassRollup, bool) {
	fusGm2, wingGm2 := c.OMLArealDensity()
	effHW := hw
	hwIncluded := hw != nil && len(hw.Items) > 0
	// When LoadReferenceAircraft/SetModel auto-populates an illustrative
	// DefaultLayoutForModel on a preset/model that already defines explicit
	// MassItems, avoid double-counting auto-default hardware on top of those
	// MassItems until the user explicitly installs/sets a hardware layout.
	if c.isHardwareAutoDefault() && m != nil && len(m.MassItems) > 0 {
		effHW = nil
		hwIncluded = false
	}
	opts := mass.RollupOptions{
		OML: mass.OMLMassOptions{
			MaterialID:              matID,
			DefaultFuselageArealGm2: fusGm2,
			DefaultWingArealGm2:     wingGm2,
		},
		FuelFraction:  -1,
		EnvelopeSteps: 10,
	}
	return mass.BuildUnifiedMassRollup(m, effHW, opts), hwIncluded
}

// effectiveModelWithUnifiedMass aligns an ephemeral AircraftModel's MRCCAD (and
// synthesized MassItems when m.MassItems is empty) to the unified additive mass
// rollup so Aero, Structures, Flight, and Blueprints share one CG and mass truth.
func effectiveModelWithUnifiedMass(m *model.AircraftModel, rollup mass.UnifiedMassRollup) (*model.AircraftModel, bool) {
	if m == nil || !rollup.HasMass || rollup.Inertia.MassKg <= 0 {
		return m, false
	}
	cp, err := m.Clone()
	if err != nil {
		return m, false
	}
	cp.Ref.MRCCAD = rollup.Inertia.CGCAD
	if len(cp.MassItems) == 0 {
		cp.MassItems = []model.MassItem{{
			ID:          "unified_builtup_mass",
			Name:        "Unified Airframe + Hardware",
			Category:    "structure",
			MassKg:      rollup.Inertia.MassKg,
			CGCAD:       rollup.Inertia.CGCAD,
			InertiaKgM2: rollup.Inertia.I,
		}}
	}
	return cp, true
}

// recomputeRefGeomPreservingCG updates SRef, BRef, and CRef from geometry edits
// without resetting an established non-zero CG (MRCCAD) back to 25% MAC.
func recomputeRefGeomPreservingCG(m *model.AircraftModel) {
	if m == nil {
		return
	}
	origMRC := m.Ref.MRCCAD
	hasEstablishedCG := origMRC.IsFinite() && (origMRC.X != 0 || origMRC.Y != 0 || origMRC.Z != 0)
	RecomputeReferenceGeom(m)
	if hasEstablishedCG {
		m.Ref.MRCCAD = origMRC
	}
}

func cloneUnifiedRollup(r mass.UnifiedMassRollup) mass.UnifiedMassRollup {
	cp := r
	if len(r.OMLParts) > 0 {
		cp.OMLParts = append([]mass.OMLComponentMass(nil), r.OMLParts...)
	}
	if len(r.SAWE.Rows) > 0 {
		cp.SAWE.Rows = append([]mass.SAWERow(nil), r.SAWE.Rows...)
	}
	if len(r.SAWE.Groups) > 0 {
		cp.SAWE.Groups = append([]mass.SAWEGroupRow(nil), r.SAWE.Groups...)
	}
	if len(r.CGEnvelope.Points) > 0 {
		cp.CGEnvelope.Points = append([]mass.CGEnvelopePoint(nil), r.CGEnvelope.Points...)
	}
	return cp
}

// syncBuiltUpReportWithRollup aligns LiveHWMass summary fields with the unified
// additive rollup so Inspector, Viewport CG markers, and SAWE share one truth.
func syncBuiltUpReportWithRollup(rep *hardware.BuiltUpMassReport, r mass.UnifiedMassRollup) {
	if rep == nil || !r.HasMass || r.Inertia.MassKg <= 0 {
		return
	}
	rep.TotalMassKg = r.SAWE.TotalMassKg
	rep.FuelMassKg = r.SAWE.FuelMassKg
	rep.OEWKg = r.SAWE.DryMassKg
	rep.CG = r.SAWE.CGCAD
	rep.Ixx = r.SAWE.IxxKgM2
	rep.Iyy = r.SAWE.IyyKgM2
	rep.Izz = r.SAWE.IzzKgM2
	rep.Ixz = r.SAWE.IxzKgM2
}
