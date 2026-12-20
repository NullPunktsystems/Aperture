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

func (c *Controller) recordWave46B5Undo(desc string, undoFn, redoFn func()) {
	c.mu.Lock()
	c.pushB5EditLocked(desc, &b5EditPayload{
		category: "custom",
		undoFn:   undoFn,
		redoFn:   redoFn,
	})
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

func cloneWave5Mission(cfg Wave5MissionBundle) Wave5MissionBundle {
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
	return cp
}

func cloneWave5Staging(cfg *staging.RocketConfig) *staging.RocketConfig {
	if cfg == nil {
		return nil
	}
	cp := *cfg
	cp.Stages = append([]staging.StageSpec(nil), cfg.Stages...)
	return &cp
}

func cloneWave5Simulation(cfg Wave5SimulationBundle) Wave5SimulationBundle {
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
	return cp
}

func cloneWave5TraceBridge(cfg Wave5TraceBridgeBundle) Wave5TraceBridgeBundle {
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
	return cp
}

func cloneWave6HighLift(cfg Wave6HighLiftBundle) Wave6HighLiftBundle {
	cp := Wave6HighLiftBundle{
		Devices:  append([]highlift.DeviceSpec(nil), cfg.Devices...),
		Spoilers: append([]highlift.SpoilerSpec(nil), cfg.Spoilers...),
	}
	if cfg.Spoileron != nil {
		s := *cfg.Spoileron
		cp.Spoileron = &s
	}
	return cp
}

func cloneWave6Kinematics(cfg Wave6KinematicsBundle) Wave6KinematicsBundle {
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
	return cp
}

func cloneWave6LandingGear(cfg *gear.GearSystemConfig) *gear.GearSystemConfig {
	if cfg == nil {
		return nil
	}
	cp := *cfg
	cp.Assemblies = append([]gear.AssemblyConfig(nil), cfg.Assemblies...)
	return &cp
}

func cloneWave6Intakes(cfg Wave6IntakesBundle) Wave6IntakesBundle {
	return Wave6IntakesBundle{
		Intakes: append([]intake.IntakeSpec(nil), cfg.Intakes...),
		SDucts:  append([]intake.SDuctSpec(nil), cfg.SDucts...),
		Nozzles: append([]intake.NozzleSpec(nil), cfg.Nozzles...),
	}
}

func cloneWave6Tanks(cfg Wave6TanksBundle) Wave6TanksBundle {
	cp := Wave6TanksBundle{
		Wingbox:  append([]tanks.WingboxTankSpec(nil), cfg.Wingbox...),
		Fuselage: append([]tanks.FuselageTankSpec(nil), cfg.Fuselage...),
	}
	if cfg.BurnOpts != nil {
		b := *cfg.BurnOpts
		cp.BurnOpts = &b
	}
	return cp
}

func cloneWave6FOV(cfg Wave6FOVBundle) Wave6FOVBundle {
	cp := Wave6FOVBundle{
		Sensors: append([]fov.SensorFOVConfig(nil), cfg.Sensors...),
	}
	if cfg.Cockpit != nil {
		ck := *cfg.Cockpit
		cp.Cockpit = &ck
	}
	return cp
}

func (c *Controller) setWave4ParentingSpecsRaw(specs []parenting.AttachmentSpec) {
	st := c.wave4State()
	st.mu.Lock()
	st.parentingSpecs = append([]parenting.AttachmentSpec(nil), specs...)
	st.mu.Unlock()
}

// SetWave4ParentingSpecs replaces the stored component parenting attachment specs.
func (c *Controller) SetWave4ParentingSpecs(specs []parenting.AttachmentSpec) {
	if c == nil {
		return
	}
	st := c.wave4State()
	st.mu.Lock()
	prev := append([]parenting.AttachmentSpec(nil), st.parentingSpecs...)
	next := append([]parenting.AttachmentSpec(nil), specs...)
	st.parentingSpecs = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update parenting attachments",
		func() { c.setWave4ParentingSpecsRaw(prev) },
		func() { c.setWave4ParentingSpecsRaw(next) },
	)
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
	prev := append([]compgeom.FairingSpec(nil), st.fairings...)
	next := append([]compgeom.FairingSpec(nil), specs...)
	st.fairings = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update fairings",
		func() {
			s := c.wave4State()
			s.mu.Lock()
			s.fairings = append([]compgeom.FairingSpec(nil), prev...)
			s.mu.Unlock()
		},
		func() {
			s := c.wave4State()
			s.mu.Lock()
			s.fairings = append([]compgeom.FairingSpec(nil), next...)
			s.mu.Unlock()
		},
	)
}

// SetWave5EquationVariable sets a parametric variable on the equation graph and persistence spec.
func (c *Controller) SetWave5EquationVariable(name string, val float64) error {
	if c == nil {
		return nil
	}
	st := c.wave5State()
	st.mu.RLock()
	prev := snapshotWave5EquationsLocked(st)
	st.mu.RUnlock()
	if err := st.eqGraph.SetVariable(name, val); err != nil {
		return err
	}
	st.mu.Lock()
	if st.eqSpec.Variables == nil {
		st.eqSpec.Variables = make(map[string]float64)
	}
	delete(st.eqSpec.Equations, name)
	st.eqSpec.Variables[name] = val
	next := snapshotWave5EquationsLocked(st)
	st.mu.Unlock()
	c.recordWave46B5Undo("Set equation variable "+name,
		func() { c.restoreWave5Equations(prev) },
		func() { c.restoreWave5Equations(next) },
	)
	return nil
}

// SetWave5EquationExpr sets a derived equation expression on the equation graph and persistence spec.
func (c *Controller) SetWave5EquationExpr(name, exprSrc string) error {
	if c == nil {
		return nil
	}
	st := c.wave5State()
	st.mu.RLock()
	prev := snapshotWave5EquationsLocked(st)
	st.mu.RUnlock()
	if err := st.eqGraph.SetEquation(name, exprSrc); err != nil {
		return err
	}
	st.mu.Lock()
	if st.eqSpec.Equations == nil {
		st.eqSpec.Equations = make(map[string]string)
	}
	delete(st.eqSpec.Variables, name)
	st.eqSpec.Equations[name] = exprSrc
	next := snapshotWave5EquationsLocked(st)
	st.mu.Unlock()
	c.recordWave46B5Undo("Set equation "+name,
		func() { c.restoreWave5Equations(prev) },
		func() { c.restoreWave5Equations(next) },
	)
	return nil
}

// BindWave5Equation binds a variable or equation to a model target path and persistence spec.
func (c *Controller) BindWave5Equation(varName, targetPath string) error {
	if c == nil {
		return nil
	}
	st := c.wave5State()
	st.mu.RLock()
	prev := snapshotWave5EquationsLocked(st)
	st.mu.RUnlock()
	if err := st.eqGraph.Bind(varName, targetPath); err != nil {
		return err
	}
	st.mu.Lock()
	st.eqSpec.Bindings = st.eqGraph.Bindings()
	next := snapshotWave5EquationsLocked(st)
	st.mu.Unlock()
	c.recordWave46B5Undo("Bind equation "+varName,
		func() { c.restoreWave5Equations(prev) },
		func() { c.restoreWave5Equations(next) },
	)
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
	prev := cloneWave5Mission(st.mission)
	next := cloneWave5Mission(cfg)
	st.mission = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update mission configuration",
		func() {
			s := c.wave5State()
			s.mu.Lock()
			s.mission = cloneWave5Mission(prev)
			s.mu.Unlock()
		},
		func() {
			s := c.wave5State()
			s.mu.Lock()
			s.mission = cloneWave5Mission(next)
			s.mu.Unlock()
		},
	)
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
	prev := cloneWave5Staging(st.stagingCfg)
	next := cloneWave5Staging(cfg)
	st.stagingCfg = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update staging configuration",
		func() {
			s := c.wave5State()
			s.mu.Lock()
			s.stagingCfg = cloneWave5Staging(prev)
			s.mu.Unlock()
		},
		func() {
			s := c.wave5State()
			s.mu.Lock()
			s.stagingCfg = cloneWave5Staging(next)
			s.mu.Unlock()
		},
	)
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
	prev := cloneWave5Simulation(st.simCfg)
	prev.RocketPadEnabled = st.snap.RocketPadEnabled
	prev.ShowWakeStreamlines = st.snap.ShowWakeStreamlines
	next := cloneWave5Simulation(cfg)
	st.snap.RocketPadEnabled = next.RocketPadEnabled
	st.snap.ShowWakeStreamlines = next.ShowWakeStreamlines
	st.simCfg = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update simulation configuration",
		func() {
			s := c.wave5State()
			s.mu.Lock()
			p := cloneWave5Simulation(prev)
			s.snap.RocketPadEnabled = p.RocketPadEnabled
			s.snap.ShowWakeStreamlines = p.ShowWakeStreamlines
			s.simCfg = p
			s.mu.Unlock()
		},
		func() {
			s := c.wave5State()
			s.mu.Lock()
			n := cloneWave5Simulation(next)
			s.snap.RocketPadEnabled = n.RocketPadEnabled
			s.snap.ShowWakeStreamlines = n.ShowWakeStreamlines
			s.simCfg = n
			s.mu.Unlock()
		},
	)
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
	prev := cloneWave5TraceBridge(st.traceBridge)
	next := cloneWave5TraceBridge(cfg)
	st.traceBridge = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update Trace bridge configuration",
		func() {
			s := c.wave5State()
			s.mu.Lock()
			s.traceBridge = cloneWave5TraceBridge(prev)
			s.mu.Unlock()
		},
		func() {
			s := c.wave5State()
			s.mu.Lock()
			s.traceBridge = cloneWave5TraceBridge(next)
			s.mu.Unlock()
		},
	)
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
	prev := cloneWave6HighLift(st.highLift)
	next := cloneWave6HighLift(cfg)
	st.highLift = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update high-lift configuration",
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.highLift = cloneWave6HighLift(prev)
			s.mu.Unlock()
		},
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.highLift = cloneWave6HighLift(next)
			s.mu.Unlock()
		},
	)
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
	prev := cloneWave6Kinematics(st.kinematics)
	next := cloneWave6Kinematics(cfg)
	st.kinematics = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update kinematics configuration",
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.kinematics = cloneWave6Kinematics(prev)
			s.mu.Unlock()
		},
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.kinematics = cloneWave6Kinematics(next)
			s.mu.Unlock()
		},
	)
}

// SetWave6FlightPhaseSchedule upserts a flight phase schedule on the controller's PhaseBook.
func (c *Controller) SetWave6FlightPhaseSchedule(sched flightfcs.PhaseSchedule) error {
	if c == nil {
		return nil
	}
	st := c.wave6State()
	st.mu.Lock()
	prev := Wave6FlightPhasesBundle{
		ActivePhaseID: st.phases.ActivePhaseID(),
		BlendProgress: st.phases.TransitionProgress(),
		Schedules:     st.phases.ListPhases(),
	}
	err := st.phases.UpsertPhase(sched)
	var next Wave6FlightPhasesBundle
	if err == nil {
		next = Wave6FlightPhasesBundle{
			ActivePhaseID: st.phases.ActivePhaseID(),
			BlendProgress: st.phases.TransitionProgress(),
			Schedules:     st.phases.ListPhases(),
		}
	}
	st.mu.Unlock()
	if err != nil {
		return err
	}
	c.recordWave46B5Undo("Update flight phase schedule",
		func() { c.restoreWave6FlightPhases(prev) },
		func() { c.restoreWave6FlightPhases(next) },
	)
	return nil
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
	prev := cloneWave6LandingGear(st.landingGear)
	next := cloneWave6LandingGear(cfg)
	st.landingGear = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update landing gear configuration",
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.landingGear = cloneWave6LandingGear(prev)
			s.mu.Unlock()
		},
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.landingGear = cloneWave6LandingGear(next)
			s.mu.Unlock()
		},
	)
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
	prev := cloneWave6Intakes(st.intakes)
	next := cloneWave6Intakes(cfg)
	st.intakes = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update intakes configuration",
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.intakes = cloneWave6Intakes(prev)
			s.mu.Unlock()
		},
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.intakes = cloneWave6Intakes(next)
			s.mu.Unlock()
		},
	)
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
	prev := cloneWave6Tanks(st.tanks)
	next := cloneWave6Tanks(cfg)
	st.tanks = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update tanks configuration",
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.tanks = cloneWave6Tanks(prev)
			s.mu.Unlock()
		},
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.tanks = cloneWave6Tanks(next)
			s.mu.Unlock()
		},
	)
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
	prev := cloneWave6FOV(st.fov)
	next := cloneWave6FOV(cfg)
	st.fov = next
	st.mu.Unlock()
	c.recordWave46B5Undo("Update FOV configuration",
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.fov = cloneWave6FOV(prev)
			s.mu.Unlock()
		},
		func() {
			s := c.wave6State()
			s.mu.Lock()
			s.fov = cloneWave6FOV(next)
			s.mu.Unlock()
		},
	)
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
