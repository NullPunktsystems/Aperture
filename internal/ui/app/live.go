package app

import (
	"context"
	"fmt"
	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/blueprint/vector"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"math"
	"strings"
	"sync"
	"time"
)

// LiveAeroState holds live L0 + L2 VLM + High-Speed aerodynamic results for the active aircraft.
type LiveAeroState struct {
	Mach            float64
	AltM            float64
	VelocityMS      float64
	SRefM2          float64
	MAC             float64
	Reynolds        float64
	XCG             float64
	XNP             float64
	StaticMarginPct float64
	Cm0             float64
	CnBeta          float64
	ClBeta          float64
	TrimAlphaDeg    float64
	TrimDeflDeg     float64
	TrimCL          float64
	TrimCD          float64
	TrimConverged   bool
	TrimSlotName    string
	// Sounding rocket Barrowman / supersonic stability & drag fields
	RocketMode               bool
	RocketXCP                float64
	RocketXCGWet             float64
	RocketXCGDry             float64
	RocketCaliberD           float64
	RocketStaticMarginWetCal float64
	RocketStaticMarginDryCal float64
	RocketCDBase             float64
	RocketCNAlpha            float64
	AlphaDeg                 []float64
	CL              []float64
	CDi             []float64
	CDTotal         []float64
	SpanY           []float64
	SpanCl          []float64
	CLAlpha         float64
	CmAlpha         float64
	OswaldE         float64
	CruiseCL        float64
	CruiseCDi       float64
	CD0Total        float64
	CD0Comp         float64
	CD0Leak         float64
	LDMax           float64
	Mdd             float64
	CDWave          float64
	InBuffet        bool
	PolhamusCLPot   float64
	PolhamusCLVort  float64
	VortexBreakdown bool
	PanelDCp        []float64
	PanelSpanN      int
	PanelChordN     int
	FieldMesh         *aero.AeroFieldMesh
	ElapsedMs         float64
	SolverError       string
	SolverWarning     string
	FailedAlphas      []float64
	StructSolverError string
	Diagnostics       []SolverDiagnostic
}

// LivePropState holds live pkg/prop cycle evaluation results for Mode 3.
type LivePropState struct {
	EngineName   string
	ArchLabel    string
	PropType     string
	Mach         float64
	AltM         float64
	PLA          float64
	IsPiston     bool
	IsElectric   bool
	IsRocket     bool
	Stations     []prop.StationState
	NetThrustKN  float64
	FuelFlowKgS  float64
	TSFCgPerKNs  float64
	ShaftPowerKW float64
	PropEff      float64
	BatterySoC   float64
	BatteryVoltV float64
	BatteryCurrA float64
	RocketIspS   float64
	RocketBurnS  float64
	ABActive     bool
	Note         string
}

// LiveFlightState holds live 6-DOF trim, linearized eigenmodes, FBW stability margins,
// and interactive RK4 flight test state for Mode 4.
type LiveFlightState struct {
	Coupled        *flightbridge.CoupledAircraft
	TrimRes        *flight.TrimResult
	HQ             *flight.HQReport
	Margins        fcs.StabilityMargins
	EnvLimits      fcs.EnvelopeLimits
	SimState       flight.State6DOF
	SimControl     flight.ControlInput
	SimRunning     bool
	ActiveManeuver string
	ManeuverStartT float64
	TrimError      string
}

// LiveBlueprintState holds live pkg/blueprint SheetDocuments, DFM report, and TDP status.
type LiveBlueprintState struct {
	Sheets       []*vector.SheetDocument
	ActiveSheet  int
	DFMSummary   string
	TDPArchive   []byte
	TDPSHA256    string
	LastExported string
}

var refModelFactories = func() map[string]func() (*model.AircraftModel, error) {
	m := map[string]func() (*model.AircraftModel, error){
		"blank": func() (*model.AircraftModel, error) {
			return buildCleanBlankStarterAircraft(), nil
		},
		"ref1_c172": refdata.Ref1C172,
		"ref2_b747": refdata.Ref2B747,
		"ref4_hale": refdata.Ref4HALE,
	}
	registerResearchRefFactories(m)
	return m
}()

// LoadReferenceAircraft switches the active workbench model to one of the
// built-in validated reference aircraft defined in internal/ui/manifest/presets.json
// and recomputes all live physics subsystems.
func (c *Controller) LoadReferenceAircraft(refID string) error {
	preset, ok := manifest.FindPreset(refID)
	if !ok {
		preset, _ = manifest.FindPreset(defaultFallbackRefID())
	}
	canonicalID := preset.ID
	if canonicalID == "" {
		canonicalID = defaultFallbackRefID()
	}
	factory, ok := refModelFactories[canonicalID]
	if !ok {
		factory = defaultFallbackRefModel
	}
	m, err := factory()
	if err != nil {
		return err
	}
	refID = canonicalID
	defaultMach := preset.DefaultMach
	if defaultMach <= 0 {
		defaultMach = defaultInitialMach()
	}
	defaultRAM := preset.DefaultRAM
	if defaultRAM == "" {
		defaultRAM = "PEC"
	}
	store, err := model.NewStore(m)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.Store = store
	c.ActiveRefID = refID
	c.AeroMach = defaultMach
	c.setRadarRAMName(defaultRAM)
	c.ActiveLivery = defaultLiveryForRef(refID, m)
	c.LiveRig = kinematics.DefaultRigForModel(m)
	c.LiveKinDeltas = kinematics.ComputePhysicsDeltas(m, c.LiveRig)
	c.LiveClashes = nil
	c.LiveHardware = hardware.DefaultLayoutForModel(m)
	c.setHardwareAutoDefault(true)
	c.FuelFraction = 1.0
	c.SelectedHardwareID = ""
	c.baseHWCGValid = false
	c.GearDeploy01 = 0
	c.FlapDeg = 0
	c.AileronDeg = 0
	c.ElevatorDeg = 0
	c.RudderDeg = 0
	c.BayDoorDeg = 0
	c.CanopyDeg = 0
	c.TVCPitchDeg = 0
	c.SelectedComp = 0
	c.clearMultiSelectionLocked()
	c.resetUndoAndDirtyLocked()
	c.Proposals = nil
	c.physicsGen.Add(1)
	c.mu.Unlock()

	c.clearWave46Stores()
	c.RefreshLivePhysics(context.Background())
	if sc := c.Scene(); sc != nil && sc.Primary != nil {
		c.Camera.FitBBox(sc.Primary.BBox)
	}
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCamera | DirtyCharts)
	return nil
}

// buildCleanBlankStarterAircraft returns a well-proportioned trainer starter airframe
// without fighter TVC nozzle paddles or supersonic afterburning propulsion defaults.
func buildCleanBlankStarterAircraft() *model.AircraftModel {
	return kinematics.NewBlankAircraft("New Custom Aircraft", "trainer")
}

// SetModel replaces the active aircraft model in-place (preserving camera and UI mode),
// rebuilds the 3D scene immediately, and schedules an asynchronous physics refresh.
func (c *Controller) SetModel(m *model.AircraftModel) error {
	if m == nil {
		return fmt.Errorf("app: cannot set nil aircraft model")
	}
	cp, err := m.Clone()
	if err != nil {
		return fmt.Errorf("app: clone aircraft model: %w", err)
	}
	if err := cp.Finalize(); err != nil {
		return fmt.Errorf("app: finalize aircraft model: %w", err)
	}
	store, err := model.NewStore(cp)
	if err != nil {
		return fmt.Errorf("app: create model store: %w", err)
	}
	c.mu.Lock()
	prevID := ""
	if c.Store != nil {
		if prev := c.Store.Snapshot(); prev != nil {
			prevID = strings.TrimSpace(prev.Meta.ID)
		}
	}
	c.Store = store
	nextID := strings.TrimSpace(cp.Meta.ID)
	modelChanged := nextID != "" && nextID != prevID
	if nextID != "" && !isBuiltInRefID(nextID) {
		c.ActiveRefID = nextID
	}
	if modelChanged {
		c.ActiveLivery = defaultLiveryForRef(nextID, cp)
		if isUnpoweredModel(cp, c.ActiveRefID, nil) {
			c.LiveHardware = &hardware.HardwareLayout{FuelFraction: 1.0}
			c.setHardwareAutoDefault(false)
			c.LiveProp = LivePropState{EngineName: "Unpowered", ArchLabel: "none"}
			c.LiveMass = mass.InertiaState{}
			c.LiveHWMass = hardware.BuiltUpMassReport{}
			c.LiveHWDeltas = hardware.CoupledAeroPropDeltas{}
			c.clearLiveMassRollup()
		} else {
			c.LiveHardware = hardware.DefaultLayoutForModel(cp)
			c.setHardwareAutoDefault(true)
		}
	} else if c.ActiveLivery == nil || c.ActiveLivery.ID == "blank" || c.ActiveLivery.ID == "nasa_flight_test" {
		c.ActiveLivery = defaultLiveryForRef("", cp)
	}
	c.LiveRig = kinematics.DefaultRigForModel(cp)
	c.LiveKinDeltas = kinematics.ComputePhysicsDeltas(cp, c.LiveRig)
	c.baseHWCGValid = false
	c.resetUndoAndDirtyLocked()
	c.Proposals = nil
	c.physicsGen.Add(1)
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	c.mu.Unlock()

	c.clearWave46Stores()
	buildRep := dfm.EvaluateBuildability(cp, hwSnap)
	c.mu.Lock()
	c.LiveBuildability = buildRep
	c.mu.Unlock()

	c.RebuildScene()
	dirty := DirtySceneGeom | DirtySceneAero | DirtyLayout | DirtyCharts
	isBlank := len(cp.Geometry.Fuselages) == 0 && len(cp.Geometry.Wings) == 0
	if modelChanged || isBlank {
		if sc := c.Scene(); sc != nil && sc.Primary != nil {
			c.Camera.FitBBox(sc.Primary.BBox)
			dirty |= DirtyCamera
		}
	}
	c.MarkDirty(dirty)
	c.ScheduleBackgroundRefresh(50 * time.Millisecond)
	return nil
}

// SetHardwareLayout updates the live hardware packaging layout, rebuilds the 3D scene,
// and schedules an asynchronous physics refresh.
func (c *Controller) SetHardwareLayout(hw *hardware.HardwareLayout) {
	if hw == nil {
		return
	}
	cloned := hw.Clone()
	c.mu.Lock()
	c.LiveHardware = cloned
	c.setHardwareAutoDefault(false)
	c.FuelFraction = cloned.FuelFraction
	st := c.Store
	c.mu.Unlock()

	if st != nil {
		buildRep := dfm.EvaluateBuildability(st.Snapshot(), cloned)
		c.mu.Lock()
		c.LiveBuildability = buildRep
		c.mu.Unlock()
	}

	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtySceneAero | DirtyLayout | DirtyCharts)
	c.ScheduleBackgroundRefresh(50 * time.Millisecond)
}

// ModelAndHardwareSnapshot returns a race-free snapshot of the current model and hardware layout.
func (c *Controller) ModelAndHardwareSnapshot() (*model.AircraftModel, *hardware.HardwareLayout) {
	c.mu.RLock()
	st := c.Store
	var hw *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hw = c.LiveHardware.Clone()
	}
	c.mu.RUnlock()
	var m *model.AircraftModel
	if st != nil {
		m = st.Snapshot()
	}
	return m, hw
}

// GetSelection returns the currently selected component and hardware IDs under c.mu.
func (c *Controller) GetSelection() (uint32, string) {
	c.mu.RLock()
	compID, hwID := c.SelectedComp, c.SelectedHardwareID
	c.mu.RUnlock()
	return compID, hwID
}

// SetSelection updates the active selection under c.mu and optionally rebuilds the 3D scene.
func (c *Controller) SetSelection(compID uint32, hwID string, rebuild bool) {
	c.mu.Lock()
	c.setSingleSelectionLocked(compID, hwID)
	c.mu.Unlock()
	if rebuild {
		c.rebuildSceneSelectionOnly()
	}
}

// SetFuselageAxisDimension resizes a fuselage, canopy, or nacelle along a single
// axis (0 = Length X, 1 = Width Y, 2 = Height Z) to targetM meters with single-Undo
// support, scaling custom ContourYZ vertices proportionally.
func (c *Controller) SetFuselageAxisDimension(fIdx, axis int, targetM float64) bool {
	if axis < 0 || axis > 2 || math.IsNaN(targetM) || math.IsInf(targetM, 0) {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) == 0 {
		return false
	}
	next := cloneFuselageSpec(orig)
	var axisLabel string
	switch axis {
	case 0:
		if len(orig.Sections) < 2 {
			return false
		}
		axisLabel = "length"
		minX, maxX := orig.Sections[0].StationX, orig.Sections[len(orig.Sections)-1].StationX
		cx := 0.5 * (minX + maxX)
		origLen := math.Max(maxX-minX, 0.08)
		newLen := math.Max(0.15, targetM)
		if math.Abs(newLen-origLen) < 1e-4 {
			return false
		}
		factor := newLen / origLen
		for i := range next.Sections {
			next.Sections[i].StationX = cx + (orig.Sections[i].StationX-cx)*factor
		}
	case 1:
		axisLabel = "width"
		maxW := 0.08
		for _, s := range orig.Sections {
			if s.Width > maxW {
				maxW = s.Width
			}
		}
		newW := math.Max(0.08, targetM)
		if math.Abs(newW-maxW) < 1e-4 {
			return false
		}
		factor := newW / maxW
		for i := range next.Sections {
			minDim := 0.05
			if i == 0 || i == len(next.Sections)-1 {
				minDim = MinFuselageEndTipDimM
			}
			next.Sections[i].Width = math.Max(minDim, orig.Sections[i].Width*factor)
			for k := range next.Sections[i].ContourYZ {
				next.Sections[i].ContourYZ[k][0] *= factor
			}
		}
	case 2:
		axisLabel = "height"
		maxH := 0.08
		for _, s := range orig.Sections {
			if s.Height > maxH {
				maxH = s.Height
			}
		}
		newH := math.Max(0.08, targetM)
		if math.Abs(newH-maxH) < 1e-4 {
			return false
		}
		factor := newH / maxH
		for i := range next.Sections {
			minDim := 0.05
			if i == 0 || i == len(next.Sections)-1 {
				minDim = MinFuselageEndTipDimM
			}
			next.Sections[i].Height = math.Max(minDim, orig.Sections[i].Height*factor)
			for k := range next.Sections[i].ContourYZ {
				next.Sections[i].ContourYZ[k][1] *= factor
			}
		}
	}

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("resize-fus-%d-%s", fIdx, axisLabel),
		Desc:  fmt.Sprintf("Set %s %s to %.2fm", orig.Name, axisLabel, targetM),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(next)
			}
			recomputeRefGeomPreservingCG(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			recomputeRefGeomPreservingCG(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// ScaleFuselageUniform scales a fuselage, canopy, or nacelle uniformly across
// X, Y, and Z by factor with single-Undo support.
func (c *Controller) ScaleFuselageUniform(fIdx int, factor float64) bool {
	if math.IsNaN(factor) || math.IsInf(factor, 0) || factor <= 0 || math.Abs(factor-1.0) < 1e-4 {
		return false
	}
	if factor < 0.1 {
		factor = 0.1
	} else if factor > 10.0 {
		factor = 10.0
	}
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) == 0 {
		return false
	}
	next := cloneFuselageSpec(orig)
	cx := 0.5 * (orig.Sections[0].StationX + orig.Sections[len(orig.Sections)-1].StationX)
	meanZ := 0.0
	for _, s := range orig.Sections {
		meanZ += s.CenterZ
	}
	meanZ /= float64(len(orig.Sections))
	for i := range next.Sections {
		minDim := 0.05
		if i == 0 || i == len(next.Sections)-1 {
			minDim = MinFuselageEndTipDimM
		}
		next.Sections[i].StationX = cx + (orig.Sections[i].StationX-cx)*factor
		next.Sections[i].Width = math.Max(minDim, orig.Sections[i].Width*factor)
		next.Sections[i].Height = math.Max(minDim, orig.Sections[i].Height*factor)
		next.Sections[i].CenterZ = meanZ + (orig.Sections[i].CenterZ-meanZ)*factor
		for k := range next.Sections[i].ContourYZ {
			next.Sections[i].ContourYZ[k][0] *= factor
			next.Sections[i].ContourYZ[k][1] *= factor
		}
	}

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("scale-fus-uniform-%d", fIdx),
		Desc:  fmt.Sprintf("Scale %s ×%.2f", orig.Name, factor),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(next)
			}
			recomputeRefGeomPreservingCG(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			recomputeRefGeomPreservingCG(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetFuselageOrigin updates a fuselage, canopy, or nacelle's OriginCAD position
// with single-Undo support.
func (c *Controller) SetFuselageOrigin(fIdx int, origin math3d.Vec3) bool {
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cur.Geometry.Fuselages[fIdx].OriginCAD
	if math.Abs(origin.X-orig.X) < 1e-4 && math.Abs(origin.Y-orig.Y) < 1e-4 && math.Abs(origin.Z-orig.Z) < 1e-4 {
		return false
	}
	name := cur.Geometry.Fuselages[fIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("move-fus-origin-%d", fIdx),
		Desc:  fmt.Sprintf("Move %s origin", name),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].OriginCAD = origin
			}
			recomputeRefGeomPreservingCG(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].OriginCAD = orig
			}
			recomputeRefGeomPreservingCG(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// RefreshLivePhysics runs live pkg/mass, pkg/geom, pkg/aero (L0+L2+HighSpeed),
// pkg/prop, pkg/structures/bridge, pkg/flight/bridge, pkg/blueprint/bridge, and pkg/radar/bridge.
func (c *Controller) RefreshLivePhysics(ctx context.Context) {
	if ctx.Err() != nil {
		return
	}
	startGen := c.physicsGen.Load()
	m := c.Store.Snapshot()
	suppressed := c.SuppressedFeaturesSnapshot()

	c.mu.RLock()
	refID := c.ActiveRefID
	mach := c.AeroMach
	aeroAltM := c.AeroAltM
	pla := c.PropPLA
	altM := c.PropAltM
	matID := ""
	if c.ActiveLivery != nil {
		matID = c.ActiveLivery.ComponentMaterials["fuselage"]
	}
	baseCGX := c.baseHWCGX
	baseCGValid := c.baseHWCGValid
	staticKey, canCacheStatic := staticPhysicsCacheKey(m, c.LiveHardware, matID, refID, suppressed)
	var hitStatic *staticPhysicsCache
	if canCacheStatic && c.cachedStaticPhysValid && c.cachedStaticPhysKey == staticKey && c.cachedStaticPhys != nil {
		hitStatic = c.cachedStaticPhys
	}
	var hwSnap *hardware.HardwareLayout
	if hitStatic == nil && c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	c.mu.RUnlock()

	if mach <= 0 {
		mach = 0.65
	}

	var (
		origHW          *hardware.HardwareLayout
		effM            *model.AircraftModel
		hwPack          hardware.PackagingReport
		hwMass          hardware.BuiltUpMassReport
		hwDeltas        hardware.CoupledAeroPropDeltas
		rollup          mass.UnifiedMassRollup
		hwIncluded      bool
		usedUnified     bool
		aeroRes         LiveAeroState
		propRes         LivePropState
		structRep       *structbridge.AircraftStructuresReport
		structErr       string
		flightRes       LiveFlightState
		initTelem       TelemetryFrame
		bpRes           LiveBlueprintState
		baseDFMFindings []DFMFinding
		buildabilityRes dfm.BuildabilityReport
		obsRes          any
	)

	if hitStatic != nil {
		m, effM, hwSnap = hitStatic.m, hitStatic.effM, hitStatic.hwSnap
		hwPack, hwMass, rollup = hitStatic.hwPack, hitStatic.hwMass, hitStatic.rollup
		hwIncluded, usedUnified = hitStatic.hwIncluded, hitStatic.usedUnified
		structRep, structErr = hitStatic.structRep, hitStatic.structErr
		flightRes, initTelem = hitStatic.flightRes, hitStatic.initTelem
		bpRes, baseDFMFindings, buildabilityRes = hitStatic.bpRes, hitStatic.baseDFMFindings, hitStatic.buildabilityRes
		hwDeltas, aeroRes, propRes, obsRes, baseCGX, baseCGValid = c.evalDynamicPhysicsFromStaticCache(
			ctx, hitStatic, refID, mach, aeroAltM, altM, pla, baseCGX, baseCGValid,
		)
	} else {
		if hwSnap == nil {
			hwSnap = hardware.DefaultLayoutForModel(m)
		}
		origHW = hwSnap
		m, hwSnap = FilterSuppressedAircraft(m, hwSnap, suppressed)

		// Phase A: run independent hardware packaging, built-up mass, and coupled delta audits in parallel.
		var wgA sync.WaitGroup
		wgA.Add(3)
		go func() {
			defer wgA.Done()
			hwPack = hardware.AuditPackaging(m, hwSnap)
		}()
		go func() {
			defer wgA.Done()
			hwMass = hardware.ComputeBuiltUpMass(m, hwSnap, matID)
		}()
		go func() {
			defer wgA.Done()
			hwDeltas = hardware.ComputeCoupledDeltas(m, hwSnap, mach)
		}()
		wgA.Wait()

		if !baseCGValid && hwMass.TotalMassKg > 1.0 {
			baseCGX = hwMass.CG.X
			baseCGValid = true
		}
		cgShiftX := 0.0
		if baseCGValid && hwMass.TotalMassKg > 1.0 {
			cgShiftX = hwMass.CG.X - baseCGX
		}

		rollup, hwIncluded = c.buildLiveMassRollup(m, hwSnap, matID)
		if len(m.MassItems) == 0 && rollup.HasMass {
			syncBuiltUpReportWithRollup(&hwMass, rollup)
		}
		effM, usedUnified = effectiveModelWithUnifiedMass(m, rollup)
		aeroCGShiftX := cgShiftX
		if usedUnified && hwIncluded {
			aeroCGShiftX = 0
		}
		massSt := rollup.Inertia

		// Phase B: run independent physics, structures, flight, blueprint, buildability, and observables in parallel.
		var wgB sync.WaitGroup
		wgB.Add(6)
		go func() {
			defer wgB.Done()
			aeroRes = computeLiveAero(ctx, effM, mach, aeroAltM, hwDeltas, aeroCGShiftX, massSt.CGCAD, massSt.MassKg > 0)
		}()
		go func() {
			defer wgB.Done()
			propRes = computeLiveProp(effM, refID, hwSnap, mach, altM, pla)
		}()
		go func() {
			defer wgB.Done()
			adb, adbErr := flightbridge.BuildAeroDBForModel(effM)
			var wgSF sync.WaitGroup
			wgSF.Add(2)
			go func() {
				defer wgSF.Done()
				structRep, structErr = computeLiveStructures(ctx, effM, adb, adbErr)
			}()
			go func() {
				defer wgSF.Done()
				flightRes, initTelem = computeLiveFlight(ctx, effM, refID, hwSnap, adb)
			}()
			wgSF.Wait()
		}()
		go func() {
			defer wgB.Done()
			bpRes, baseDFMFindings = computeLiveBlueprint(ctx, effM, hwSnap)
		}()
		go func() {
			defer wgB.Done()
			buildabilityRes = dfm.EvaluateBuildability(effM, hwSnap)
		}()
		go func() {
			defer wgB.Done()
			obsRes = c.computeObservablesSnapshot(ctx, effM, refID, hwDeltas.DeltaRCSdB)
		}()
		wgB.Wait()
	}

	massSt := rollup.Inertia
	solverDiags := collectSolverDiagnostics(effM, aeroRes, structErr)
	aeroRes.StructSolverError = structErr
	aeroRes.Diagnostics = solverDiags
	dfmFindings := baseDFMFindings
	if len(solverDiags) > 0 {
		dfmFindings = make([]DFMFinding, len(baseDFMFindings)+len(solverDiags))
		copy(dfmFindings, baseDFMFindings)
		copy(dfmFindings[len(baseDFMFindings):], solverDiagnosticsToDFMFindings(solverDiags))
	}

	var vnRes structures.VnEnvelope
	if structRep != nil && len(structRep.Vn.ManeuverPos) > 0 {
		vnRes = structRep.Vn
	} else {
		vnRes = computeLiveVn(effM, aeroRes.CLAlpha)
	}

	if ctx.Err() != nil || c.physicsGen.Load() != startGen {
		return
	}
	c.mu.Lock()
	if ctx.Err() != nil || c.physicsGen.Load() != startGen {
		c.mu.Unlock()
		return
	}
	if c.LiveHardware == nil && origHW != nil {
		c.LiveHardware = origHW
	}
	if hitStatic == nil {
		c.storeStaticPhysicsCacheLocked(
			m, effM, hwSnap, matID, refID, suppressed,
			hwPack, hwMass, rollup, hwIncluded, usedUnified,
			structRep, structErr, flightRes, initTelem,
			bpRes, baseDFMFindings, buildabilityRes, obsRes, hwDeltas.DeltaRCSdB,
		)
	}
	if baseCGValid && !c.baseHWCGValid {
		c.baseHWCGX = baseCGX
		c.baseHWCGValid = true
	}
	c.LiveHWPack = hwPack
	c.LiveHWMass = hwMass
	c.LiveHWDeltas = hwDeltas
	c.LiveMass = massSt
	c.storeLiveMassRollup(rollup)
	c.LiveAero = aeroRes
	c.LiveProp = propRes
	c.LiveStruct = structRep
	c.LiveVn = vnRes
	if hitStatic == nil || c.LiveFlight.Coupled == nil {
		c.LiveFlight = flightRes
		c.LatestTelem = initTelem
		c.TelemHistory = seedTrimTelemetryHistory(&c.LiveFlight, initTelem)
	}
	c.LiveBlueprint = bpRes
	c.LiveBuildability = buildabilityRes
	c.applyObservablesLocked(obsRes)
	c.DFMFindings = dfmFindings
	c.mu.Unlock()

	if hitStatic == nil {
		_, _ = c.RefreshCompGeom(m)
	}
	c.RebuildScene()
}

// LivePhysicsSnapshot is a race-free copy of live physics/telemetry/DFM fields
// safe to read from IPC handlers while RefreshLivePhysics runs in the background.
type LivePhysicsSnapshot struct {
	LiveHWMass     hardware.BuiltUpMassReport
	LiveMass       mass.InertiaState
	LiveSAWE       mass.SAWEBreakdownTable
	LiveCGEnvelope mass.CGEnvelopeReport
	LiveAero       LiveAeroState
	LiveProp       LivePropState
	LiveStruct     *structbridge.AircraftStructuresReport
	LiveFlight     LiveFlightState
	LatestTelem    TelemetryFrame
	TelemHistory   []TelemetryFrame
	PropAltM       float64
	AeroMach       float64
	DFMFindings    []DFMFinding
	HardwareCopy   []hardware.HardwareItem
}

// SnapshotLivePhysics returns a race-free snapshot of live physics and hardware data.
func (c *Controller) SnapshotLivePhysics() LivePhysicsSnapshot {
	if c == nil {
		return LivePhysicsSnapshot{}
	}
	rollup := c.LiveMassRollup()
	c.mu.RLock()
	defer c.mu.RUnlock()
	snap := LivePhysicsSnapshot{
		LiveHWMass:     c.LiveHWMass,
		LiveMass:       c.LiveMass,
		LiveSAWE:       rollup.SAWE,
		LiveCGEnvelope: rollup.CGEnvelope,
		LiveAero:       c.LiveAero,
		LiveProp:       c.LiveProp,
		LiveStruct:     c.LiveStruct,
		LiveFlight:     c.LiveFlight,
		LatestTelem:    c.LatestTelem,
		PropAltM:       c.PropAltM,
		AeroMach:       c.AeroMach,
	}
	if len(c.TelemHistory) > 0 {
		snap.TelemHistory = append([]TelemetryFrame(nil), c.TelemHistory...)
	}
	if len(c.DFMFindings) > 0 {
		snap.DFMFindings = append([]DFMFinding(nil), c.DFMFindings...)
	}
	if c.LiveHardware != nil && len(c.LiveHardware.Items) > 0 {
		snap.HardwareCopy = append([]hardware.HardwareItem(nil), c.LiveHardware.Items...)
	}
	return snap
}

// SetAeroMach updates the interactive wind-tunnel Mach number immediately and
// schedules a debounced background VLM/aero/propulsion refresh off the UI thread.
func (c *Controller) SetAeroMach(mach float64) {
	if math.IsNaN(mach) || math.IsInf(mach, 0) {
		return
	}
	mach = math.Max(0.02, math.Min(5.0, mach))
	c.mu.Lock()
	c.AeroMach = mach
	altM := c.AeroAltM
	aSound := atmo.DefaultISA().Sample(altM).SpeedOfSound
	if aSound < 1.0 {
		aSound = 340.294
	}
	c.LiveAero.Mach = mach
	c.LiveAero.AltM = altM
	c.LiveAero.VelocityMS = mach * aSound
	c.physicsGen.Add(1)
	c.mu.Unlock()

	c.MarkDirty(DirtyLayout | DirtyCharts)
	c.ScheduleBackgroundRefresh(120 * time.Millisecond)
}

// SetAeroAltM updates the active flight altitude (0..25000 m) and re-runs live aero + propulsion.
func (c *Controller) SetAeroAltM(altM float64) {
	if math.IsNaN(altM) || math.IsInf(altM, 0) {
		return
	}
	altM = math.Max(0.0, math.Min(25000.0, altM))
	c.mu.Lock()
	c.AeroAltM = altM
	c.PropAltM = altM
	mach := c.AeroMach
	c.mu.Unlock()
	c.SetAeroMach(mach)
}

// SetAeroVelocityMS updates the active true airspeed (m/s), converts to Mach at active ISA altitude,
// and re-runs live aero + propulsion.
func (c *Controller) SetAeroVelocityMS(velMS float64) {
	if math.IsNaN(velMS) || math.IsInf(velMS, 0) || velMS <= 0 {
		return
	}
	c.mu.RLock()
	altM := c.AeroAltM
	c.mu.RUnlock()
	aSound := atmo.DefaultISA().Sample(altM).SpeedOfSound
	if aSound < 1.0 {
		aSound = 340.294
	}
	c.SetAeroMach(velMS / aSound)
}

// SetPropCondition updates throttle (PLA) and altitude (m) and re-runs live pkg/prop cycle.
func (c *Controller) SetPropCondition(pla, altM float64) {
	m := c.Store.Snapshot()
	c.mu.Lock()
	c.PropPLA = pla
	c.PropAltM = altM
	refID := c.ActiveRefID
	mach := c.AeroMach
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	c.mu.Unlock()

	propRes := computeLiveProp(m, refID, hwSnap, mach, altM, pla)
	c.mu.Lock()
	c.LiveProp = propRes
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// ResetFlightTrim resets the Mode 4 6-DOF simulator to its trimmed equilibrium state.
func (c *Controller) ResetFlightTrim() {
	c.mu.Lock()
	lf := &c.LiveFlight
	if lf.TrimRes != nil {
		lf.SimState = lf.TrimRes.State
		lf.SimControl = lf.TrimRes.Input
	}
	lf.SimRunning = false
	lf.ActiveManeuver = "Trim"
	lf.ManeuverStartT = lf.SimState.TimeS
	tf := stateToTelemetry(lf.SimState, lf.SimControl, lf.Coupled)
	c.LatestTelem = tf
	c.TelemHistory = seedTrimTelemetryHistory(lf, tf)
	c.mu.Unlock()
	c.MarkDirty(DirtyTelemetry | DirtyCharts | DirtyLayout)
}

// ToggleFlightPlay toggles live 6-DOF RK4 flight test playback.
func (c *Controller) ToggleFlightPlay() {
	c.mu.Lock()
	c.LiveFlight.SimRunning = !c.LiveFlight.SimRunning
	c.mu.Unlock()
	c.MarkDirty(DirtyTelemetry | DirtyLayout)
}

// TriggerFlightManeuver injects a real flight-test maneuver input and immediately steps a short
// burst of RK4 frames so the telemetry strip updates visibly even before continuous playback.
func (c *Controller) TriggerFlightManeuver(kind string) {
	c.mu.Lock()
	c.LiveFlight.ActiveManeuver = kind
	c.LiveFlight.ManeuverStartT = c.LiveFlight.SimState.TimeS
	c.LiveFlight.SimRunning = true
	c.mu.Unlock()
	c.StepFlightSim(0.6)
}

// StepFlightSim advances the real 6-DOF aircraft by durationSec using fixed 0.02s RK4 substeps
// and pushes each resulting frame through the lock-free SPSC TelemetryRing.
func (c *Controller) StepFlightSim(durationSec float64) {
	c.mu.Lock()
	lf := &c.LiveFlight
	if lf.Coupled == nil || lf.Coupled.Sim == nil {
		c.mu.Unlock()
		return
	}
	const dt = 0.02
	steps := int(math.Max(1, math.Round(durationSec/dt)))
	for i := 0; i < steps; i++ {
		u := lf.SimControl
		tRel := lf.SimState.TimeS - lf.ManeuverStartT
		switch lf.ActiveManeuver {
		case "Pitch Doublet":
			u.Controls[model.SlotElevator] += flight.EvalManeuverInput(flight.ManeuverDoublet, tRel, 0.05, 0.6, -0.06)
		case "4g Pull-Up":
			if tRel < 3.0 {
				u.Controls[model.SlotElevator] -= 0.11
			}
		case "Roll Input":
			u.Controls[model.SlotAileron] += flight.EvalManeuverInput(flight.ManeuverStep, tRel, 0.05, 0.8, 0.09)
		}
		lf.Coupled.Sim.StepRK4(&lf.SimState, &u, dt)
		// Guard against numerical divergence during aggressive open-loop inputs
		if math.IsNaN(lf.SimState.VelBody.X) || math.IsInf(lf.SimState.VelBody.X, 0) || lf.SimState.AltM < 10 {
			if lf.TrimRes != nil {
				lf.SimState = lf.TrimRes.State
				lf.SimControl = lf.TrimRes.Input
			}
			lf.SimRunning = false
			break
		}
		tf := stateToTelemetry(lf.SimState, u, lf.Coupled)
		_ = c.Ring.Push(tf)
	}
	c.mu.Unlock()
	c.DrainTelemetry()
}
