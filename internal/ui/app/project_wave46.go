package app

import (
	"encoding/json"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
	tracebridge "github.com/NullPunktsystems/Aperture/pkg/bridge/trace"
	cadimport "github.com/NullPunktsystems/Aperture/pkg/cad/import"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model/equations"
	"github.com/NullPunktsystems/Aperture/pkg/structures/composites"
)

// ProjectBundle.Settings keys for all 16 Wave 4-6 sidecar state structs.
// Wave 1-3 .aperture files omit all w46.* keys and cleanly load with defaults.
const (
	bundleSettingW46Parenting    = "w46.parenting"
	bundleSettingW46Fairings     = "w46.fairings"
	bundleSettingW46Envelopes    = "w46.envelopes"
	bundleSettingW46Equations    = "w46.equations"
	bundleSettingW46HighLift     = "w46.highlift"
	bundleSettingW46Kinematics   = "w46.kinematics"
	bundleSettingW46FlightPhases = "w46.flight_phases"
	bundleSettingW46MixerConfig  = "w46.mixer_config"
	bundleSettingW46LandingGear  = "w46.landing_gear"
	bundleSettingW46Intakes      = "w46.intakes"
	bundleSettingW46Tanks        = "w46.tanks"
	bundleSettingW46Composites   = "w46.composites"
	bundleSettingW46FOV          = "w46.fov"
	bundleSettingW46Mission      = "w46.mission"
	bundleSettingW46Staging      = "w46.staging"
	bundleSettingW46Simulation   = "w46.simulation"
	bundleSettingW46TraceBridge  = "w46.trace_bridge"
)

// Wave5EquationsBundle serializes parametric variables, equation expressions, and model bindings.
type Wave5EquationsBundle struct {
	Variables map[string]float64  `json:"variables,omitempty"`
	Equations map[string]string   `json:"equations,omitempty"`
	Bindings  []equations.Binding `json:"bindings,omitempty"`
}

// Wave6HighLiftBundle serializes high-lift flap/slat devices, spoilers, and spoileron config.
type Wave6HighLiftBundle struct {
	Devices   []highlift.DeviceSpec     `json:"devices,omitempty"`
	Spoilers  []highlift.SpoilerSpec    `json:"spoilers,omitempty"`
	Spoileron *highlift.SpoileronConfig `json:"spoileron,omitempty"`
}

// Wave6KinematicsBundle serializes 3D mechanism and tilt/TVC propulsor configurations.
type Wave6KinematicsBundle struct {
	VariableSweep *geomkin.VariableSweepConfig `json:"variable_sweep,omitempty"`
	WingFold      *geomkin.WingFoldConfig      `json:"wing_fold,omitempty"`
	FoldingProp   *geomkin.FoldingPropConfig   `json:"folding_prop,omitempty"`
	Propulsors    []geomkin.VectoringPropulsor `json:"propulsors,omitempty"`
}

// Wave6FlightPhasesBundle serializes the PhaseBook schedules and active phase state.
type Wave6FlightPhasesBundle struct {
	ActivePhaseID flightfcs.PhaseID         `json:"active_phase_id,omitempty"`
	BlendProgress float64                   `json:"blend_progress,omitempty"`
	Schedules     []flightfcs.PhaseSchedule `json:"schedules,omitempty"`
}

// Wave6IntakesBundle serializes parametric air intakes, S-ducts, and nozzles.
type Wave6IntakesBundle struct {
	Intakes []intake.IntakeSpec `json:"intakes,omitempty"`
	SDucts  []intake.SDuctSpec  `json:"sducts,omitempty"`
	Nozzles []intake.NozzleSpec `json:"nozzles,omitempty"`
}

// Wave6TanksBundle serializes volumetric wingbox/fuselage tanks and burn sequence options.
type Wave6TanksBundle struct {
	Wingbox  []tanks.WingboxTankSpec    `json:"wingbox,omitempty"`
	Fuselage []tanks.FuselageTankSpec   `json:"fuselage,omitempty"`
	BurnOpts *tanks.BurnSequenceOptions `json:"burn_opts,omitempty"`
}

// Wave6FOVBundle serializes cockpit visibility and 3D sensor FOV configurations.
type Wave6FOVBundle struct {
	Cockpit *fov.CockpitConfig    `json:"cockpit,omitempty"`
	Sensors []fov.SensorFOVConfig `json:"sensors,omitempty"`
}

// Wave5MissionBundle serializes mission segments, performance inputs, and rocket ascent config.
type Wave5MissionBundle struct {
	Segments     []mission.MissionSegment     `json:"segments,omitempty"`
	PerfInput    *mission.MissionPerfInput    `json:"perf_input,omitempty"`
	RocketAscent *mission.RocketAscentConfig  `json:"rocket_ascent,omitempty"`
}

// Wave5SimulationBundle serializes Wave 5/6 simulation flags and 6-DOF pad/input configs.
type Wave5SimulationBundle struct {
	RocketPadEnabled    bool                     `json:"rocket_pad_enabled,omitempty"`
	ShowWakeStreamlines bool                     `json:"show_wake_streamlines,omitempty"`
	RocketPad           *sim6dof.RocketPadConfig `json:"rocket_pad,omitempty"`
	MouseYoke           *sim6dof.MouseYokeConfig `json:"mouse_yoke,omitempty"`
}

// Wave5TraceBridgeBundle serializes Trace avionics mount, bay cooling envelope, and import options.
type Wave5TraceBridgeBundle struct {
	Mount       *tracebridge.MountSpec               `json:"mount,omitempty"`
	BayEnvelope *tracebridge.BayCoolingAndEnvelope   `json:"bay_envelope,omitempty"`
	ImportOpts  *tracebridge.ImportOptions           `json:"import_opts,omitempty"`
}

// clearWave46Stores evicts all per-Controller Wave 4-6 sync.Map entries so
// Project A sidecar state never leaks into Project B on ApplyProjectBundle,
// SetModel, LoadReferenceAircraft, or LockVaultAndReturnToStart.
func (c *Controller) clearWave46Stores() {
	if c == nil {
		return
	}
	var prevEnvListener func([]*cadimport.ReferenceEnvelope)
	if v, ok := wave4AppStore.LoadAndDelete(c); ok && v != nil {
		st := v.(*wave4AppState)
		st.mu.RLock()
		prevEnvListener = st.envListener
		st.mu.RUnlock()
	}
	wave5AppStore.Delete(c)
	wave6AppStore.Delete(c)
	ClearCadInteropStore(c)
	c.clearPrimarySceneCache()
	c.mu.Lock()
	c.cachedStaticPhys = nil
	c.cachedStaticPhysKey = 0
	c.cachedStaticPhysValid = false
	c.mu.Unlock()
	if prevEnvListener != nil {
		c.SetReferenceEnvelopeListener(prevEnvListener)
		c.NotifyReferenceEnvelopesChanged()
	}
}

func marshalSettingJSON(settings map[string]string, key string, val any) {
	if b, err := json.Marshal(val); err == nil && len(b) > 0 {
		settings[key] = string(b)
	}
}

// marshalWave46Settings serializes all populated Wave 4-6 sidecar state structs into settings.
func (c *Controller) marshalWave46Settings(settings map[string]string) {
	if c == nil || settings == nil {
		return
	}

	// 1 & 2. Wave 4: Parenting & Fairings.
	if v, ok := wave4AppStore.Load(c); ok && v != nil {
		st4 := v.(*wave4AppState)
		st4.mu.RLock()
		if len(st4.parentingSpecs) > 0 {
			marshalSettingJSON(settings, bundleSettingW46Parenting, st4.parentingSpecs)
		}
		if len(st4.fairings) > 0 {
			marshalSettingJSON(settings, bundleSettingW46Fairings, st4.fairings)
		}
		st4.mu.RUnlock()
	}

	// 3. KeepIn/KeepOut Reference Envelopes.
	if envs := c.ReferenceEnvelopesSnapshot(); len(envs) > 0 {
		marshalSettingJSON(settings, bundleSettingW46Envelopes, envs)
	}

	// 4, 13, 14, 15, 16. Wave 5: Equations, Mission, Staging, Simulation, TraceBridge.
	if v, ok := wave5AppStore.Load(c); ok && v != nil {
		st5 := v.(*wave5AppState)
		st5.mu.RLock()
		eqBundle := snapshotWave5EquationsLocked(st5)
		missionCfg := st5.mission
		stagingCfg := st5.stagingCfg
		simCfg := Wave5SimulationBundle{
			RocketPadEnabled:    st5.snap.RocketPadEnabled,
			ShowWakeStreamlines: st5.snap.ShowWakeStreamlines,
			RocketPad:           st5.simCfg.RocketPad,
			MouseYoke:           st5.simCfg.MouseYoke,
		}
		traceCfg := st5.traceBridge
		st5.mu.RUnlock()

		if len(eqBundle.Variables) > 0 || len(eqBundle.Equations) > 0 || len(eqBundle.Bindings) > 0 {
			marshalSettingJSON(settings, bundleSettingW46Equations, eqBundle)
		}
		if len(missionCfg.Segments) > 0 || missionCfg.PerfInput != nil || missionCfg.RocketAscent != nil {
			marshalSettingJSON(settings, bundleSettingW46Mission, missionCfg)
		}
		if stagingCfg != nil {
			marshalSettingJSON(settings, bundleSettingW46Staging, stagingCfg)
		}
		if simCfg.RocketPadEnabled || simCfg.ShowWakeStreamlines || simCfg.RocketPad != nil || simCfg.MouseYoke != nil {
			marshalSettingJSON(settings, bundleSettingW46Simulation, simCfg)
		}
		if traceCfg.Mount != nil || traceCfg.BayEnvelope != nil || traceCfg.ImportOpts != nil {
			marshalSettingJSON(settings, bundleSettingW46TraceBridge, traceCfg)
		}
	}

	// 5, 6, 7, 8, 9, 10, 11, 12. Wave 6: HighLift, Kinematics, FlightPhases/MixerConfig,
	// LandingGear, Intakes, Tanks, Composites, FOV.
	if v, ok := wave6AppStore.Load(c); ok && v != nil {
		st6 := v.(*wave6AppState)
		st6.mu.RLock()
		hl := st6.highLift
		kin := st6.kinematics
		var phasesBundle Wave6FlightPhasesBundle
		if st6.phases != nil {
			phasesBundle = Wave6FlightPhasesBundle{
				ActivePhaseID: st6.phases.ActivePhaseID(),
				BlendProgress: st6.phases.TransitionProgress(),
				Schedules:     st6.phases.ListPhases(),
			}
		}
		mixer := st6.mixer
		gearCfg := st6.landingGear
		intakesCfg := st6.intakes
		tanksCfg := st6.tanks
		var lams map[string]composites.Laminate
		if len(st6.laminates) > 0 {
			lams = make(map[string]composites.Laminate, len(st6.laminates))
			for k, lam := range st6.laminates {
				lams[k] = cloneWave6Laminate(lam)
			}
		}
		fovCfg := st6.fov
		st6.mu.RUnlock()

		if len(hl.Devices) > 0 || len(hl.Spoilers) > 0 || hl.Spoileron != nil {
			marshalSettingJSON(settings, bundleSettingW46HighLift, hl)
		}
		if kin.VariableSweep != nil || kin.WingFold != nil || kin.FoldingProp != nil || len(kin.Propulsors) > 0 {
			marshalSettingJSON(settings, bundleSettingW46Kinematics, kin)
		}
		if len(phasesBundle.Schedules) > 0 || phasesBundle.ActivePhaseID != "" {
			marshalSettingJSON(settings, bundleSettingW46FlightPhases, phasesBundle)
		}
		marshalSettingJSON(settings, bundleSettingW46MixerConfig, mixer)
		if gearCfg != nil {
			marshalSettingJSON(settings, bundleSettingW46LandingGear, gearCfg)
		}
		if len(intakesCfg.Intakes) > 0 || len(intakesCfg.SDucts) > 0 || len(intakesCfg.Nozzles) > 0 {
			marshalSettingJSON(settings, bundleSettingW46Intakes, intakesCfg)
		}
		if len(tanksCfg.Wingbox) > 0 || len(tanksCfg.Fuselage) > 0 || tanksCfg.BurnOpts != nil {
			marshalSettingJSON(settings, bundleSettingW46Tanks, tanksCfg)
		}
		if len(lams) > 0 {
			marshalSettingJSON(settings, bundleSettingW46Composites, lams)
		}
		if fovCfg.Cockpit != nil || len(fovCfg.Sensors) > 0 {
			marshalSettingJSON(settings, bundleSettingW46FOV, fovCfg)
		}
	}
}

func snapshotWave5EquationsLocked(st5 *wave5AppState) Wave5EquationsBundle {
	out := Wave5EquationsBundle{}
	if len(st5.eqSpec.Variables) > 0 {
		out.Variables = make(map[string]float64, len(st5.eqSpec.Variables))
		for k, v := range st5.eqSpec.Variables {
			out.Variables[k] = v
		}
	}
	if len(st5.eqSpec.Equations) > 0 {
		out.Equations = make(map[string]string, len(st5.eqSpec.Equations))
		for k, v := range st5.eqSpec.Equations {
			out.Equations[k] = v
		}
	}
	if len(st5.eqSpec.Bindings) > 0 {
		out.Bindings = append([]equations.Binding(nil), st5.eqSpec.Bindings...)
	}
	// Also capture any variables/bindings added directly via c.EquationGraph().
	if st5.eqGraph != nil {
		if order, err := st5.eqGraph.TopologicalOrder(); err == nil {
			for _, name := range order {
				if _, isEq := out.Equations[name]; isEq {
					continue
				}
				if val, ok := st5.eqGraph.Value(name); ok {
					if out.Variables == nil {
						out.Variables = make(map[string]float64)
					}
					out.Variables[name] = val
				}
			}
		}
		if bindings := st5.eqGraph.Bindings(); len(bindings) > 0 {
			out.Bindings = bindings
		}
	}
	return out
}

// restoreWave46Settings restores any persisted Wave 4-6 sidecar state structs from settings.
// Missing or empty keys (e.g. Wave 1-3 .aperture files) are skipped cleanly with zero errors.
func (c *Controller) restoreWave46Settings(settings map[string]string) {
	if c == nil || len(settings) == 0 {
		return
	}

	// 1. Parenting.
	if raw, ok := settings[bundleSettingW46Parenting]; ok && strings.TrimSpace(raw) != "" {
		var specs []parenting.AttachmentSpec
		if err := json.Unmarshal([]byte(raw), &specs); err == nil && len(specs) > 0 {
			c.SetWave4ParentingSpecs(specs)
		}
	}

	// 2. Fairings.
	if raw, ok := settings[bundleSettingW46Fairings]; ok && strings.TrimSpace(raw) != "" {
		var fairings []compgeom.FairingSpec
		if err := json.Unmarshal([]byte(raw), &fairings); err == nil && len(fairings) > 0 {
			c.SetWave4Fairings(fairings)
		}
	}

	// 3. KeepIn/KeepOut Reference Envelopes.
	if raw, ok := settings[bundleSettingW46Envelopes]; ok && strings.TrimSpace(raw) != "" {
		var envs []*cadimport.ReferenceEnvelope
		if err := json.Unmarshal([]byte(raw), &envs); err == nil {
			c.setReferenceEnvelopesRaw(envs)
		}
	}

	// 4. Equations.
	if raw, ok := settings[bundleSettingW46Equations]; ok && strings.TrimSpace(raw) != "" {
		var eq Wave5EquationsBundle
		if err := json.Unmarshal([]byte(raw), &eq); err == nil {
			c.restoreWave5Equations(eq)
		}
	}

	// 5. HighLift.
	if raw, ok := settings[bundleSettingW46HighLift]; ok && strings.TrimSpace(raw) != "" {
		var hl Wave6HighLiftBundle
		if err := json.Unmarshal([]byte(raw), &hl); err == nil {
			c.SetWave6HighLiftConfig(hl)
		}
	}

	// 6. Kinematics.
	if raw, ok := settings[bundleSettingW46Kinematics]; ok && strings.TrimSpace(raw) != "" {
		var kin Wave6KinematicsBundle
		if err := json.Unmarshal([]byte(raw), &kin); err == nil {
			c.SetWave6KinematicsConfig(kin)
		}
	}

	// 7a. FlightPhases.
	if raw, ok := settings[bundleSettingW46FlightPhases]; ok && strings.TrimSpace(raw) != "" {
		var pbBundle Wave6FlightPhasesBundle
		if err := json.Unmarshal([]byte(raw), &pbBundle); err == nil {
			c.restoreWave6FlightPhases(pbBundle)
		}
	}

	// 7b. MixerConfig.
	if raw, ok := settings[bundleSettingW46MixerConfig]; ok && strings.TrimSpace(raw) != "" {
		var mix flightfcs.MixerConfig
		if err := json.Unmarshal([]byte(raw), &mix); err == nil {
			if mix.Validate() == nil {
				st6 := c.wave6State()
				st6.mu.Lock()
				st6.mixer = mix
				st6.mu.Unlock()
			}
		}
	}

	// 8. LandingGear.
	if raw, ok := settings[bundleSettingW46LandingGear]; ok && strings.TrimSpace(raw) != "" {
		var g gear.GearSystemConfig
		if err := json.Unmarshal([]byte(raw), &g); err == nil {
			c.SetWave6LandingGearConfig(&g)
		}
	}

	// 9. Intakes.
	if raw, ok := settings[bundleSettingW46Intakes]; ok && strings.TrimSpace(raw) != "" {
		var in Wave6IntakesBundle
		if err := json.Unmarshal([]byte(raw), &in); err == nil {
			c.SetWave6IntakesConfig(in)
		}
	}

	// 10. Tanks.
	if raw, ok := settings[bundleSettingW46Tanks]; ok && strings.TrimSpace(raw) != "" {
		var tk Wave6TanksBundle
		if err := json.Unmarshal([]byte(raw), &tk); err == nil {
			c.SetWave6TanksConfig(tk)
		}
	}

	// 11. Composites.
	if raw, ok := settings[bundleSettingW46Composites]; ok && strings.TrimSpace(raw) != "" {
		var lams map[string]composites.Laminate
		if err := json.Unmarshal([]byte(raw), &lams); err == nil && len(lams) > 0 {
			st6 := c.wave6State()
			st6.mu.Lock()
			st6.laminates = make(map[string]composites.Laminate, len(lams))
			for k, lam := range lams {
				st6.laminates[k] = cloneWave6Laminate(lam)
			}
			st6.mu.Unlock()
		}
	}

	// 12. FOV.
	if raw, ok := settings[bundleSettingW46FOV]; ok && strings.TrimSpace(raw) != "" {
		var fv Wave6FOVBundle
		if err := json.Unmarshal([]byte(raw), &fv); err == nil {
			c.SetWave6FOVConfig(fv)
		}
	}

	// 13. Mission.
	if raw, ok := settings[bundleSettingW46Mission]; ok && strings.TrimSpace(raw) != "" {
		var ms Wave5MissionBundle
		if err := json.Unmarshal([]byte(raw), &ms); err == nil {
			c.SetWave5MissionConfig(ms)
		}
	}

	// 14. Staging.
	if raw, ok := settings[bundleSettingW46Staging]; ok && strings.TrimSpace(raw) != "" {
		var sc staging.RocketConfig
		if err := json.Unmarshal([]byte(raw), &sc); err == nil {
			c.SetWave5StagingConfig(&sc)
		}
	}

	// 15. Simulation.
	if raw, ok := settings[bundleSettingW46Simulation]; ok && strings.TrimSpace(raw) != "" {
		var sim Wave5SimulationBundle
		if err := json.Unmarshal([]byte(raw), &sim); err == nil {
			c.SetWave5SimulationConfig(sim)
		}
	}

	// 16. TraceBridge.
	if raw, ok := settings[bundleSettingW46TraceBridge]; ok && strings.TrimSpace(raw) != "" {
		var tb Wave5TraceBridgeBundle
		if err := json.Unmarshal([]byte(raw), &tb); err == nil {
			c.SetWave5TraceBridgeConfig(tb)
		}
	}
}

func (c *Controller) restoreWave5Equations(eq Wave5EquationsBundle) {
	g := equations.NewGraph()
	for k, v := range eq.Variables {
		_ = g.SetVariable(k, v)
	}
	for k, expr := range eq.Equations {
		_ = g.SetEquation(k, expr)
	}
	for _, b := range eq.Bindings {
		_ = g.Bind(b.Variable, b.Target)
	}
	_, _ = g.Evaluate()

	st5 := c.wave5State()
	st5.mu.Lock()
	st5.eqGraph = g
	st5.eqSpec = Wave5EquationsBundle{
		Variables: eq.Variables,
		Equations: eq.Equations,
		Bindings:  append([]equations.Binding(nil), eq.Bindings...),
	}
	st5.mu.Unlock()
}

func (c *Controller) restoreWave6FlightPhases(pbBundle Wave6FlightPhasesBundle) {
	pb := flightfcs.DefaultPhaseBook()
	for _, sched := range pbBundle.Schedules {
		_ = pb.UpsertPhase(sched)
	}
	if pbBundle.ActivePhaseID != "" {
		_ = pb.SwitchTo(pbBundle.ActivePhaseID, 0)
	}
	st6 := c.wave6State()
	st6.mu.Lock()
	st6.phases = pb
	if pbBundle.ActivePhaseID != "" {
		st6.snap.ActivePhaseID = pbBundle.ActivePhaseID
	}
	if pbBundle.BlendProgress >= 0 && pbBundle.BlendProgress <= 1 {
		st6.snap.BlendProgress = pbBundle.BlendProgress
	}
	st6.mu.Unlock()
}

