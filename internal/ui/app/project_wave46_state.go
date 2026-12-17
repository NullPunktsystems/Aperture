package app

import (
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
)

// --- Wave 4-6 Sidecar State Accessors (Persisted in ProjectBundle.Settings) ---

// Wave4ParentingSpecs returns a copy of the stored component parenting attachment specs.
func (c *Controller) Wave4ParentingSpecs() []parenting.AttachmentSpec {
	if c == nil {
		return nil
	}
	st := c.wave4State()
	st.mu.RLock()
	out := append([]parenting.AttachmentSpec(nil), st.parentingSpecs...)
	st.mu.RUnlock()
	return out
}

// SetWave4ParentingSpecs replaces the stored component parenting attachment specs.
func (c *Controller) SetWave4ParentingSpecs(specs []parenting.AttachmentSpec) {
	if c == nil {
		return
	}
	st := c.wave4State()
	st.mu.Lock()
	st.parentingSpecs = append([]parenting.AttachmentSpec(nil), specs...)
	st.mu.Unlock()
}

// Wave4Fairings returns a copy of the stored aerodynamic fairing specifications.
func (c *Controller) Wave4Fairings() []compgeom.FairingSpec {
	if c == nil {
		return nil
	}
	st := c.wave4State()
	st.mu.RLock()
	out := append([]compgeom.FairingSpec(nil), st.fairings...)
	st.mu.RUnlock()
	return out
}

// SetWave4Fairings replaces the stored aerodynamic fairing specifications.
func (c *Controller) SetWave4Fairings(specs []compgeom.FairingSpec) {
	if c == nil {
		return
	}
	st := c.wave4State()
	st.mu.Lock()
	st.fairings = append([]compgeom.FairingSpec(nil), specs...)
	st.mu.Unlock()
}

// SetWave5EquationVariable sets a parametric variable on the equation graph and persistence spec.
func (c *Controller) SetWave5EquationVariable(name string, val float64) error {
	if c == nil {
		return nil
	}
	st := c.wave5State()
	if err := st.eqGraph.SetVariable(name, val); err != nil {
		return err
	}
	st.mu.Lock()
	if st.eqSpec.Variables == nil {
		st.eqSpec.Variables = make(map[string]float64)
	}
	delete(st.eqSpec.Equations, name)
	st.eqSpec.Variables[name] = val
	st.mu.Unlock()
	return nil
}

// SetWave5EquationExpr sets a derived equation expression on the equation graph and persistence spec.
func (c *Controller) SetWave5EquationExpr(name, exprSrc string) error {
	if c == nil {
		return nil
	}
	st := c.wave5State()
	if err := st.eqGraph.SetEquation(name, exprSrc); err != nil {
		return err
	}
	st.mu.Lock()
	if st.eqSpec.Equations == nil {
		st.eqSpec.Equations = make(map[string]string)
	}
	delete(st.eqSpec.Variables, name)
	st.eqSpec.Equations[name] = exprSrc
	st.mu.Unlock()
	return nil
}

// BindWave5Equation binds a variable or equation to a model target path and persistence spec.
func (c *Controller) BindWave5Equation(varName, targetPath string) error {
	if c == nil {
		return nil
	}
	st := c.wave5State()
	if err := st.eqGraph.Bind(varName, targetPath); err != nil {
		return err
	}
	st.mu.Lock()
	st.eqSpec.Bindings = st.eqGraph.Bindings()
	st.mu.Unlock()
	return nil
}

// Wave5EquationsSnapshot returns a thread-safe copy of the persisted equation spec.
func (c *Controller) Wave5EquationsSnapshot() Wave5EquationsBundle {
	if c == nil {
		return Wave5EquationsBundle{}
	}
	st := c.wave5State()
	st.mu.RLock()
	out := snapshotWave5EquationsLocked(st)
	st.mu.RUnlock()
	return out
}

// Wave5MissionConfig returns a copy of the stored Wave 5 mission configuration.
func (c *Controller) Wave5MissionConfig() Wave5MissionBundle {
	if c == nil {
		return Wave5MissionBundle{}
	}
	st := c.wave5State()
	st.mu.RLock()
	out := st.mission
	out.Segments = append([]mission.MissionSegment(nil), st.mission.Segments...)
	if st.mission.PerfInput != nil {
		cp := *st.mission.PerfInput
		out.PerfInput = &cp
	}
	if st.mission.RocketAscent != nil {
		cp := *st.mission.RocketAscent
		out.RocketAscent = &cp
	}
	st.mu.RUnlock()
	return out
}

// SetWave5MissionConfig updates the stored Wave 5 mission configuration.
func (c *Controller) SetWave5MissionConfig(cfg Wave5MissionBundle) {
	if c == nil {
		return
	}
	st := c.wave5State()
	st.mu.Lock()
	cp := Wave5MissionBundle{
		Segments: append([]mission.MissionSegment(nil), cfg.Segments...),
	}
	if cfg.PerfInput != nil {
		p := *cfg.PerfInput
		cp.PerfInput = &p
	}
	if cfg.RocketAscent != nil {
		r := *cfg.RocketAscent
		cp.RocketAscent = &r
	}
	st.mission = cp
	st.mu.Unlock()
}

// Wave5StagingConfig returns a copy of the stored multi-stage rocket configuration.
func (c *Controller) Wave5StagingConfig() *staging.RocketConfig {
	if c == nil {
		return nil
	}
	st := c.wave5State()
	st.mu.RLock()
	defer st.mu.RUnlock()
	if st.stagingCfg == nil {
		return nil
	}
	cp := *st.stagingCfg
	cp.Stages = append([]staging.StageSpec(nil), st.stagingCfg.Stages...)
	return &cp
}

// SetWave5StagingConfig updates the stored multi-stage rocket configuration.
func (c *Controller) SetWave5StagingConfig(cfg *staging.RocketConfig) {
	if c == nil {
		return
	}
	st := c.wave5State()
	st.mu.Lock()
	if cfg == nil {
		st.stagingCfg = nil
	} else {
		cp := *cfg
		cp.Stages = append([]staging.StageSpec(nil), cfg.Stages...)
		st.stagingCfg = &cp
	}
	st.mu.Unlock()
}

// Wave5SimulationConfig returns a copy of the stored simulation flags and 6-DOF configs.
func (c *Controller) Wave5SimulationConfig() Wave5SimulationBundle {
	if c == nil {
		return Wave5SimulationBundle{}
	}
	st := c.wave5State()
	st.mu.RLock()
	out := Wave5SimulationBundle{
		RocketPadEnabled:    st.snap.RocketPadEnabled,
		ShowWakeStreamlines: st.snap.ShowWakeStreamlines,
	}
	if st.simCfg.RocketPad != nil {
		p := *st.simCfg.RocketPad
		out.RocketPad = &p
	}
	if st.simCfg.MouseYoke != nil {
		m := *st.simCfg.MouseYoke
		out.MouseYoke = &m
	}
	st.mu.RUnlock()
	return out
}

// SetWave5SimulationConfig updates the stored simulation flags and 6-DOF configs.
func (c *Controller) SetWave5SimulationConfig(cfg Wave5SimulationBundle) {
	if c == nil {
		return
	}
	st := c.wave5State()
	st.mu.Lock()
	st.snap.RocketPadEnabled = cfg.RocketPadEnabled
	st.snap.ShowWakeStreamlines = cfg.ShowWakeStreamlines
	cp := Wave5SimulationBundle{
		RocketPadEnabled:    cfg.RocketPadEnabled,
		ShowWakeStreamlines: cfg.ShowWakeStreamlines,
	}
	if cfg.RocketPad != nil {
		p := *cfg.RocketPad
		cp.RocketPad = &p
	}
	if cfg.MouseYoke != nil {
		m := *cfg.MouseYoke
		cp.MouseYoke = &m
	}
	st.simCfg = cp
	st.mu.Unlock()
}

// Wave5TraceBridgeConfig returns a copy of the stored Trace avionics bridge configuration.
func (c *Controller) Wave5TraceBridgeConfig() Wave5TraceBridgeBundle {
	if c == nil {
		return Wave5TraceBridgeBundle{}
	}
	st := c.wave5State()
	st.mu.RLock()
	var out Wave5TraceBridgeBundle
	if st.traceBridge.Mount != nil {
		m := *st.traceBridge.Mount
		out.Mount = &m
	}
	if st.traceBridge.BayEnvelope != nil {
		b := *st.traceBridge.BayEnvelope
		out.BayEnvelope = &b
	}
	if st.traceBridge.ImportOpts != nil {
		o := *st.traceBridge.ImportOpts
		out.ImportOpts = &o
	}
	st.mu.RUnlock()
	return out
}

// SetWave5TraceBridgeConfig updates the stored Trace avionics bridge configuration.
func (c *Controller) SetWave5TraceBridgeConfig(cfg Wave5TraceBridgeBundle) {
	if c == nil {
		return
	}
	st := c.wave5State()
	st.mu.Lock()
	var cp Wave5TraceBridgeBundle
	if cfg.Mount != nil {
		m := *cfg.Mount
		cp.Mount = &m
	}
	if cfg.BayEnvelope != nil {
		b := *cfg.BayEnvelope
		cp.BayEnvelope = &b
	}
	if cfg.ImportOpts != nil {
		o := *cfg.ImportOpts
		cp.ImportOpts = &o
	}
	st.traceBridge = cp
	st.mu.Unlock()
}

// Wave6HighLiftConfig returns a copy of the stored Wave 6 high-lift configuration.
func (c *Controller) Wave6HighLiftConfig() Wave6HighLiftBundle {
	if c == nil {
		return Wave6HighLiftBundle{}
	}
	st := c.wave6State()
	st.mu.RLock()
	out := Wave6HighLiftBundle{
		Devices:  append([]highlift.DeviceSpec(nil), st.highLift.Devices...),
		Spoilers: append([]highlift.SpoilerSpec(nil), st.highLift.Spoilers...),
	}
	if st.highLift.Spoileron != nil {
		s := *st.highLift.Spoileron
		out.Spoileron = &s
	}
	st.mu.RUnlock()
	return out
}

// SetWave6HighLiftConfig updates the stored Wave 6 high-lift configuration.
func (c *Controller) SetWave6HighLiftConfig(cfg Wave6HighLiftBundle) {
	if c == nil {
		return
	}
	st := c.wave6State()
	st.mu.Lock()
	cp := Wave6HighLiftBundle{
		Devices:  append([]highlift.DeviceSpec(nil), cfg.Devices...),
		Spoilers: append([]highlift.SpoilerSpec(nil), cfg.Spoilers...),
	}
	if cfg.Spoileron != nil {
		s := *cfg.Spoileron
		cp.Spoileron = &s
	}
	st.highLift = cp
	st.mu.Unlock()
}

// Wave6KinematicsConfig returns a copy of the stored Wave 6 kinematics configuration.
func (c *Controller) Wave6KinematicsConfig() Wave6KinematicsBundle {
	if c == nil {
		return Wave6KinematicsBundle{}
	}
	st := c.wave6State()
	st.mu.RLock()
	out := Wave6KinematicsBundle{
		Propulsors: append([]geomkin.VectoringPropulsor(nil), st.kinematics.Propulsors...),
	}
	if st.kinematics.VariableSweep != nil {
		v := *st.kinematics.VariableSweep
		out.VariableSweep = &v
	}
	if st.kinematics.WingFold != nil {
		w := *st.kinematics.WingFold
		out.WingFold = &w
	}
	if st.kinematics.FoldingProp != nil {
		f := *st.kinematics.FoldingProp
		out.FoldingProp = &f
	}
	st.mu.RUnlock()
	return out
}

// SetWave6KinematicsConfig updates the stored Wave 6 kinematics configuration.
func (c *Controller) SetWave6KinematicsConfig(cfg Wave6KinematicsBundle) {
	if c == nil {
		return
	}
	st := c.wave6State()
	st.mu.Lock()
	cp := Wave6KinematicsBundle{
		Propulsors: append([]geomkin.VectoringPropulsor(nil), cfg.Propulsors...),
	}
	if cfg.VariableSweep != nil {
		v := *cfg.VariableSweep
		cp.VariableSweep = &v
	}
	if cfg.WingFold != nil {
		w := *cfg.WingFold
		cp.WingFold = &w
	}
	if cfg.FoldingProp != nil {
		f := *cfg.FoldingProp
		cp.FoldingProp = &f
	}
	st.kinematics = cp
	st.mu.Unlock()
}

// SetWave6FlightPhaseSchedule upserts a flight phase schedule on the controller's PhaseBook.
func (c *Controller) SetWave6FlightPhaseSchedule(sched flightfcs.PhaseSchedule) error {
	if c == nil {
		return nil
	}
	st := c.wave6State()
	st.mu.Lock()
	err := st.phases.UpsertPhase(sched)
	st.mu.Unlock()
	return err
}

// Wave6LandingGearConfig returns a copy of the stored Wave 6 landing gear configuration.
func (c *Controller) Wave6LandingGearConfig() *gear.GearSystemConfig {
	if c == nil {
		return nil
	}
	st := c.wave6State()
	st.mu.RLock()
	defer st.mu.RUnlock()
	if st.landingGear == nil {
		return nil
	}
	cp := *st.landingGear
	cp.Assemblies = append([]gear.AssemblyConfig(nil), st.landingGear.Assemblies...)
	return &cp
}

// SetWave6LandingGearConfig updates the stored Wave 6 landing gear configuration.
func (c *Controller) SetWave6LandingGearConfig(cfg *gear.GearSystemConfig) {
	if c == nil {
		return
	}
	st := c.wave6State()
	st.mu.Lock()
	if cfg == nil {
		st.landingGear = nil
	} else {
		cp := *cfg
		cp.Assemblies = append([]gear.AssemblyConfig(nil), cfg.Assemblies...)
		st.landingGear = &cp
	}
	st.mu.Unlock()
}

// Wave6IntakesConfig returns a copy of the stored Wave 6 intake/S-duct/nozzle configuration.
func (c *Controller) Wave6IntakesConfig() Wave6IntakesBundle {
	if c == nil {
		return Wave6IntakesBundle{}
	}
	st := c.wave6State()
	st.mu.RLock()
	out := Wave6IntakesBundle{
		Intakes: append([]intake.IntakeSpec(nil), st.intakes.Intakes...),
		SDucts:  append([]intake.SDuctSpec(nil), st.intakes.SDucts...),
		Nozzles: append([]intake.NozzleSpec(nil), st.intakes.Nozzles...),
	}
	st.mu.RUnlock()
	return out
}

// SetWave6IntakesConfig updates the stored Wave 6 intake/S-duct/nozzle configuration.
func (c *Controller) SetWave6IntakesConfig(cfg Wave6IntakesBundle) {
	if c == nil {
		return
	}
	st := c.wave6State()
	st.mu.Lock()
	st.intakes = Wave6IntakesBundle{
		Intakes: append([]intake.IntakeSpec(nil), cfg.Intakes...),
		SDucts:  append([]intake.SDuctSpec(nil), cfg.SDucts...),
		Nozzles: append([]intake.NozzleSpec(nil), cfg.Nozzles...),
	}
	st.mu.Unlock()
}

// Wave6TanksConfig returns a copy of the stored Wave 6 volumetric tanks configuration.
func (c *Controller) Wave6TanksConfig() Wave6TanksBundle {
	if c == nil {
		return Wave6TanksBundle{}
	}
	st := c.wave6State()
	st.mu.RLock()
	out := Wave6TanksBundle{
		Wingbox:  append([]tanks.WingboxTankSpec(nil), st.tanks.Wingbox...),
		Fuselage: append([]tanks.FuselageTankSpec(nil), st.tanks.Fuselage...),
	}
	if st.tanks.BurnOpts != nil {
		b := *st.tanks.BurnOpts
		out.BurnOpts = &b
	}
	st.mu.RUnlock()
	return out
}

// SetWave6TanksConfig updates the stored Wave 6 volumetric tanks configuration.
func (c *Controller) SetWave6TanksConfig(cfg Wave6TanksBundle) {
	if c == nil {
		return
	}
	st := c.wave6State()
	st.mu.Lock()
	cp := Wave6TanksBundle{
		Wingbox:  append([]tanks.WingboxTankSpec(nil), cfg.Wingbox...),
		Fuselage: append([]tanks.FuselageTankSpec(nil), cfg.Fuselage...),
	}
	if cfg.BurnOpts != nil {
		b := *cfg.BurnOpts
		cp.BurnOpts = &b
	}
	st.tanks = cp
	st.mu.Unlock()
}

// Wave6FOVConfig returns a copy of the stored Wave 6 cockpit/sensor FOV configuration.
func (c *Controller) Wave6FOVConfig() Wave6FOVBundle {
	if c == nil {
		return Wave6FOVBundle{}
	}
	st := c.wave6State()
	st.mu.RLock()
	out := Wave6FOVBundle{
		Sensors: append([]fov.SensorFOVConfig(nil), st.fov.Sensors...),
	}
	if st.fov.Cockpit != nil {
		ck := *st.fov.Cockpit
		out.Cockpit = &ck
	}
	st.mu.RUnlock()
	return out
}

// SetWave6FOVConfig updates the stored Wave 6 cockpit/sensor FOV configuration.
func (c *Controller) SetWave6FOVConfig(cfg Wave6FOVBundle) {
	if c == nil {
		return
	}
	st := c.wave6State()
	st.mu.Lock()
	cp := Wave6FOVBundle{
		Sensors: append([]fov.SensorFOVConfig(nil), cfg.Sensors...),
	}
	if cfg.Cockpit != nil {
		ck := *cfg.Cockpit
		cp.Cockpit = &ck
	}
	st.fov = cp
	st.mu.Unlock()
}

// --- Exported ReferenceEnvelope Undo Command Helpers (Stage-2 Hook for wave5_seams_part2.go) ---

func (c *Controller) restoreReferenceEnvelopesSnapshot(envs []*cadimport.ReferenceEnvelope) {
	c.setReferenceEnvelopesRaw(envs)
}

// RecordReferenceEnvelopeUndo records a reversible ReferenceEnvelope mutation
// (before -> after) on undoStack and marks the project dirty.
func (c *Controller) RecordReferenceEnvelopeUndo(desc string, before, after []*cadimport.ReferenceEnvelope) {
	if c == nil {
		return
	}
	if strings.TrimSpace(desc) == "" {
		desc = "Update reference envelopes"
	}
	beforeCP := append([]*cadimport.ReferenceEnvelope(nil), before...)
	afterCP := append([]*cadimport.ReferenceEnvelope(nil), after...)

	c.mu.Lock()
	c.pushB5EditLocked(desc, &b5EditPayload{
		category: "custom",
		undoFn: func() {
			c.restoreReferenceEnvelopesSnapshot(beforeCP)
		},
		redoFn: func() {
			c.restoreReferenceEnvelopesSnapshot(afterCP)
		},
	})
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// AddReferenceEnvelopeUndoable appends or replaces env and records an Undo/Redo
// entry on undoStack while marking the project dirty.
func (c *Controller) AddReferenceEnvelopeUndoable(env *cadimport.ReferenceEnvelope) {
	if c == nil || env == nil {
		return
	}
	c.AddReferenceEnvelope(env)
}

// RemoveReferenceEnvelopeUndoable deletes envelope id and records an Undo/Redo
// entry on undoStack while marking the project dirty.
func (c *Controller) RemoveReferenceEnvelopeUndoable(id string) bool {
	if c == nil {
		return false
	}
	return c.RemoveReferenceEnvelope(id)
}
