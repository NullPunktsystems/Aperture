package app

import (
	"bytes"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Ingeniumware/aperture/pkg/aero/db"
	"github.com/Ingeniumware/aperture/pkg/aero/highspeed"
	"github.com/Ingeniumware/aperture/pkg/aero/l0"
	"github.com/Ingeniumware/aperture/pkg/aero/l2"
	"github.com/Ingeniumware/aperture/pkg/atmo"
	"github.com/Ingeniumware/aperture/pkg/blueprint"
	bpbridge "github.com/Ingeniumware/aperture/pkg/blueprint/bridge"
	"github.com/Ingeniumware/aperture/pkg/blueprint/dfm"
	"github.com/Ingeniumware/gongjang-core/pkg/blueprint/standards"
	"github.com/Ingeniumware/gongjang-core/pkg/blueprint/vector"
	"github.com/Ingeniumware/aperture/pkg/fcs"
	"github.com/Ingeniumware/aperture/pkg/flight"
	flightbridge "github.com/Ingeniumware/aperture/pkg/flight/bridge"
	"github.com/Ingeniumware/aperture/pkg/hardware"
	"github.com/Ingeniumware/aperture/pkg/kinematics"
	"github.com/Ingeniumware/aperture/pkg/livery"
	"github.com/Ingeniumware/aperture/pkg/mass"
	"github.com/Ingeniumware/gongjang-core/pkg/materials"
	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
	"github.com/Ingeniumware/aperture/pkg/model"
	"github.com/Ingeniumware/aperture/pkg/prop"
	radarbridge "github.com/Ingeniumware/aperture/pkg/radar/bridge"
	"github.com/Ingeniumware/aperture/pkg/radar/ram"
	"github.com/Ingeniumware/aperture/pkg/radar/rcs"
	"github.com/Ingeniumware/aperture/pkg/refdata"
	"github.com/Ingeniumware/aperture/pkg/render/scene"
	"github.com/Ingeniumware/aperture/pkg/structures"
	structbridge "github.com/Ingeniumware/aperture/pkg/structures/bridge"
)

// LiveAeroState holds live L0 + L2 VLM + High-Speed aerodynamic results for the active aircraft.
type LiveAeroState struct {
	Mach            float64
	AlphaDeg        []float64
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
	ElapsedMs       float64
}

// LivePropState holds live pkg/prop cycle evaluation results for Mode 3.
type LivePropState struct {
	EngineName   string
	ArchLabel    string
	Mach         float64
	AltM         float64
	PLA          float64
	IsPiston     bool
	Stations     []prop.StationState
	NetThrustKN  float64
	FuelFlowKgS  float64
	TSFCgPerKNs  float64
	ShaftPowerKW float64
	PropEff      float64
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

// LoadReferenceAircraft switches the active workbench model to one of the 5
// built-in validated reference aircraft ("ref1_c172", "ref2_b747", "ref3_f16", "ref4_hale", "5thgen")
// and recomputes all live physics subsystems.
func (c *Controller) LoadReferenceAircraft(refID string) error {
	var m *model.AircraftModel
	var err error
	defaultMach := 0.85
	defaultRAM := "PEC"
	switch refID {
	case "blank", "new_blank":
		refID = "blank"
		defaultMach = 0.55
		m = buildCleanBlankStarterAircraft()
	case "ref1_c172", "c172":
		refID = "ref1_c172"
		defaultMach = 0.25
		m, err = refdata.Ref1C172()
	case "ref2_b747", "b747":
		refID = "ref2_b747"
		defaultMach = 0.85
		m, err = refdata.Ref2B747()
	case "ref4_hale", "hale":
		refID = "ref4_hale"
		defaultMach = 0.65
		m, err = refdata.Ref4HALE()
	case "5thgen", "ref5_5thgen":
		refID = "5thgen"
		defaultMach = 1.20
		defaultRAM = "Ferrite"
		m, err = radarbridge.Build5thGenStealthFighter()
	case "arrow-x1", "arrow_x1", "arrow", "the_arrow", "the arrow":
		refID = "arrow-x1"
		defaultMach = 1.20
		defaultRAM = "Ferrite"
		m, err = refdata.ArrowX1()
	default:
		refID = "ref3_f16"
		defaultMach = 0.85
		m, err = refdata.Ref3F16()
	}
	if err != nil {
		return err
	}
	store, err := model.NewStore(m)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.Store = store
	c.ActiveRefID = refID
	c.AeroMach = defaultMach
	c.RadarRAMName = defaultRAM
	c.ActiveLivery = defaultLiveryForRef(refID, m)
	c.LiveRig = kinematics.DefaultRigForModel(m)
	c.LiveKinDeltas = kinematics.ComputePhysicsDeltas(m, c.LiveRig)
	c.LiveClashes = nil
	c.LiveHardware = hardware.DefaultLayoutForModel(m)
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
	c.Proposals = nil
	c.mu.Unlock()

	c.RefreshLivePhysics(context.Background())
	c.Camera.FitBBox(c.Scene().Primary.BBox)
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
		c.LiveHardware = hardware.DefaultLayoutForModel(cp)
	} else if c.ActiveLivery == nil || c.ActiveLivery.ID == "blank" || c.ActiveLivery.ID == "nasa_flight_test" {
		c.ActiveLivery = defaultLiveryForRef("", cp)
	}
	c.LiveRig = kinematics.DefaultRigForModel(cp)
	c.LiveKinDeltas = kinematics.ComputePhysicsDeltas(cp, c.LiveRig)
	c.baseHWCGValid = false
	c.Proposals = nil
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	c.mu.Unlock()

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
	c.SelectedComp = compID
	c.SelectedHardwareID = hwID
	c.mu.Unlock()
	if rebuild {
		c.RebuildScene()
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
			next.Sections[i].Width = math.Max(0.05, orig.Sections[i].Width*factor)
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
			next.Sections[i].Height = math.Max(0.05, orig.Sections[i].Height*factor)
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
		next.Sections[i].StationX = cx + (orig.Sections[i].StationX-cx)*factor
		next.Sections[i].Width = math.Max(0.05, orig.Sections[i].Width*factor)
		next.Sections[i].Height = math.Max(0.05, orig.Sections[i].Height*factor)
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
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].OriginCAD = orig
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// RefreshLivePhysics runs live pkg/mass, pkg/geom, pkg/aero (L0+L2+HighSpeed),
// pkg/prop, pkg/structures/bridge, pkg/flight/bridge, pkg/blueprint/bridge, and pkg/radar/bridge.
func (c *Controller) RefreshLivePhysics(ctx context.Context) {
	m := c.Store.Snapshot()
	c.mu.RLock()
	refID := c.ActiveRefID
	mach := c.AeroMach
	pla := c.PropPLA
	altM := c.PropAltM
	band := c.RadarBand
	ramName := c.RadarRAMName
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	matID := ""
	if c.ActiveLivery != nil {
		matID = c.ActiveLivery.ComponentMaterials["fuselage"]
	}
	baseCGX := c.baseHWCGX
	baseCGValid := c.baseHWCGValid
	c.mu.RUnlock()
	if hwSnap == nil {
		hwSnap = hardware.DefaultLayoutForModel(m)
	}
	if mach <= 0 {
		mach = 0.65
	}
	if band == "" {
		band = ram.BandX
	}

	hwPack := hardware.AuditPackaging(m, hwSnap)
	hwMass := hardware.ComputeBuiltUpMass(m, hwSnap, matID)
	if !baseCGValid && hwMass.TotalMassKg > 1.0 {
		baseCGX = hwMass.CG.X
		baseCGValid = true
	}
	cgShiftX := 0.0
	if baseCGValid && hwMass.TotalMassKg > 1.0 {
		cgShiftX = hwMass.CG.X - baseCGX
	}
	hwDeltas := hardware.ComputeCoupledDeltas(m, hwSnap, mach)

	effM, usedBuiltUp := effectiveModelWithHardwareMass(m, hwSnap, hwMass)
	aeroCGShiftX := cgShiftX
	if usedBuiltUp {
		aeroCGShiftX = 0
	}

	massSt := computeLiveMass(effM, hwSnap)
	aeroRes := computeLiveAero(ctx, effM, mach, hwDeltas, aeroCGShiftX)
	propRes := computeLiveProp(effM, refID, hwSnap, mach, altM, pla)

	adb, _ := flightbridge.BuildAeroDBForModel(effM)
	structRep := computeLiveStructures(ctx, effM, adb)
	var vnRes structures.VnEnvelope
	if structRep != nil && len(structRep.Vn.ManeuverPos) > 0 {
		vnRes = structRep.Vn
	} else {
		vnRes = computeLiveVn(effM, aeroRes.CLAlpha)
	}

	flightRes, initTelem := computeLiveFlight(ctx, effM, refID, hwSnap, adb)
	bpRes, dfmFindings := computeLiveBlueprint(ctx, effM, hwSnap)
	buildabilityRes := dfm.EvaluateBuildability(effM, hwSnap)
	radarRes := computeLiveRadar(ctx, effM, refID, band, ramName, hwDeltas.DeltaRCSdB)

	c.mu.Lock()
	if c.LiveHardware == nil {
		c.LiveHardware = hwSnap
	}
	if baseCGValid && !c.baseHWCGValid {
		c.baseHWCGX = baseCGX
		c.baseHWCGValid = true
	}
	c.LiveHWPack = hwPack
	c.LiveHWMass = hwMass
	c.LiveHWDeltas = hwDeltas
	c.LiveMass = massSt
	c.LiveAero = aeroRes
	c.LiveProp = propRes
	c.LiveStruct = structRep
	c.LiveVn = vnRes
	c.LiveFlight = flightRes
	c.LatestTelem = initTelem
	c.TelemHistory = seedTrimTelemetryHistory(&c.LiveFlight, initTelem)
	c.LiveBlueprint = bpRes
	c.LiveBuildability = buildabilityRes
	c.LiveRadar = radarRes
	c.DFMFindings = dfmFindings
	c.mu.Unlock()

	c.RebuildScene()
}

// SetAeroMach updates the interactive wind-tunnel Mach number and re-runs live aero + propulsion.
func (c *Controller) SetAeroMach(mach float64) {
	m := c.Store.Snapshot()
	c.mu.Lock()
	c.AeroMach = mach
	refID := c.ActiveRefID
	pla := c.PropPLA
	altM := c.PropAltM
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	hwMass := c.LiveHWMass
	cgShiftX := 0.0
	if c.baseHWCGValid && hwMass.TotalMassKg > 1.0 {
		cgShiftX = hwMass.CG.X - c.baseHWCGX
	}
	c.mu.Unlock()

	hwDeltas := hardware.ComputeCoupledDeltas(m, hwSnap, mach)
	effM, usedBuiltUp := effectiveModelWithHardwareMass(m, hwSnap, hwMass)
	aeroCGShiftX := cgShiftX
	if usedBuiltUp {
		aeroCGShiftX = 0
	}
	aeroRes := computeLiveAero(context.Background(), effM, mach, hwDeltas, aeroCGShiftX)
	propRes := computeLiveProp(effM, refID, hwSnap, mach, altM, pla)

	c.mu.Lock()
	c.LiveHWDeltas = hwDeltas
	c.LiveAero = aeroRes
	c.LiveProp = propRes
	c.mu.Unlock()

	c.RebuildScene()
	c.MarkDirty(DirtySceneAero | DirtyCharts | DirtyLayout)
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

// SetRadarConfig updates IEEE radar band and RAM coating and re-runs live RCS + BVR evaluation.
func (c *Controller) SetRadarConfig(band ram.Band, ramName string) {
	m := c.Store.Snapshot()
	c.mu.Lock()
	c.RadarBand = band
	c.RadarRAMName = ramName
	refID := c.ActiveRefID
	deltaRCS := c.LiveHWDeltas.DeltaRCSdB
	c.mu.Unlock()

	rep := computeLiveRadar(context.Background(), m, refID, band, ramName, deltaRCS)
	c.mu.Lock()
	c.LiveRadar = rep
	c.mu.Unlock()

	c.RebuildScene()
	c.MarkDirty(DirtyCharts | DirtySceneAero | DirtyLayout)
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

// CreateSweepOptProposal creates a real AI/MCP ghost-diff proposal that increases main wing
// sweep by +4 deg to reduce transonic/supersonic wave drag, showing a live translucent violet
// 3D ghost overlay and real computed delta-CD0/CDw readout.
func (c *Controller) CreateSweepOptProposal() (*Proposal, error) {
	cur := c.Store.Snapshot()
	if len(cur.Geometry.Wings) == 0 || len(cur.Geometry.Wings[0].Sections) < 2 {
		return nil, fmt.Errorf("active aircraft has no main wing to optimize")
	}
	oldSweep := cur.Geometry.Wings[0].Sections[0].SweepRad
	newSweep := oldSweep + 4.0*math.Pi/180.0
	if newSweep > 65.0*math.Pi/180.0 {
		newSweep = oldSweep - 4.0*math.Pi/180.0
	}
	c.mu.RLock()
	mach := c.AeroMach
	baseCDw := c.LiveAero.CDWave
	nProps := len(c.Proposals)
	c.mu.RUnlock()

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("ai-sweep-opt-%d", nProps+1),
		Desc:  fmt.Sprintf("Sweep main wing %.1f -> %.1f deg", oldSweep*180/math.Pi, newSweep*180/math.Pi),
		Paths: []string{"geometry.wings[0].sections[*].sweep_rad"},
		DoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) == 0 {
				return nil
			}
			for i := range m.Geometry.Wings[0].Sections {
				m.Geometry.Wings[0].Sections[i].SweepRad = newSweep
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) == 0 {
				return nil
			}
			for i := range m.Geometry.Wings[0].Sections {
				m.Geometry.Wings[0].Sections[i].SweepRad = oldSweep
			}
			return nil
		},
	}

	// Evaluate real transonic wave drag delta at current Mach
	trNew := highspeed.EvaluateTransonic(math.Max(mach, 0.85), 0.35, 0.06, newSweep, true)
	deltaCDw := trNew.CDWave - baseCDw
	propID := fmt.Sprintf("mcp-sweep-%02d", nProps+1)
	rationale := fmt.Sprintf("Transonic/Supersonic Wave-Drag Sweep Optimization (%.1f deg -> %.1f deg @ M=%.2f)",
		oldSweep*180/math.Pi, newSweep*180/math.Pi, math.Max(mach, 0.85))
	deltaNote := fmt.Sprintf("Delta CDw = %+.4f | Mdd -> %.3f | Reversible Undo Checkpoint", deltaCDw, trNew.Mdd)
	return c.ProposeDiff(propID, rationale, deltaNote, cmd)
}

// BuildLiveGeomMesh meshes m directly via scene.BuildAircraftPreviewMesh
// (64-seg Fritsch-Carlson monotone cubic Class-A fuselages, open-arc cockpit bays,
// open shrouds, 40-pt cosine airfoils, and precomputed 42-deg SmoothNormals).
func BuildLiveGeomMesh(m *model.AircraftModel) *scene.MeshBuffer {
	return scene.BuildAircraftPreviewMesh(m)
}

// effectiveModelWithHardwareMass synthesizes a built-up mass item and MRC from
// installed hardware whenever m has no explicit MassItems (blank/MCP aircraft),
// keeping Inspector mass, static margin, 6-DOF flight, and Blueprints DFM aligned.
func effectiveModelWithHardwareMass(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	hwMass hardware.BuiltUpMassReport,
) (*model.AircraftModel, bool) {
	if m == nil || len(m.MassItems) > 0 || hw == nil || len(hw.Items) == 0 || hwMass.TotalMassKg <= 1.0 {
		return m, false
	}
	mm := flightbridge.BuildMassModelWithHardware(m, hw)
	st, err := mm.Compute()
	if err != nil || st.MassKg <= 1.0 {
		return m, false
	}
	cp, err := m.Clone()
	if err != nil {
		return m, false
	}
	cp.MassItems = []model.MassItem{{
		ID:          "builtup_hardware",
		Name:        "Built-Up Airframe + Hardware",
		Category:    "structure",
		MassKg:      st.MassKg,
		CGCAD:       st.CGCAD,
		InertiaKgM2: st.I,
	}}
	cp.Ref.MRCCAD = st.CGCAD
	return cp, true
}

func computeLiveMass(m *model.AircraftModel, hw *hardware.HardwareLayout) mass.InertiaState {
	mm := flightbridge.BuildMassModelWithHardware(m, hw)
	st, err := mm.Compute()
	if err != nil || st.MassKg <= 0 {
		return mass.InertiaState{MassKg: 11200.0, CGCAD: m.Ref.MRCCAD}
	}
	return st
}

func computeLiveAero(ctx context.Context, m *model.AircraftModel, mach float64, hwDeltas hardware.CoupledAeroPropDeltas, cgShiftX float64) LiveAeroState {
	span := m.Ref.BRef
	if span <= 0.5 {
		span = 10.0
	}
	cRoot := m.Ref.CRef * 1.25
	cTip := m.Ref.CRef * 0.65
	sweepRad := 0.0
	if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
		w0 := m.Geometry.Wings[0]
		s0 := w0.Sections[0]
		sLast := w0.Sections[len(w0.Sections)-1]
		cRoot = math.Max(s0.Chord, 0.2)
		cTip = math.Max(sLast.Chord, 0.1)
		sweepRad = s0.SweepRad
		if sweepRad == 0 && sLast.SweepRad != 0 {
			sweepRad = sLast.SweepRad
		}
	}
	sweepTan := math.Tan(sweepRad)
	halfSpan := span * 0.5
	const nSpan, nChord = 8, 4
	vlm := l2.BuildPlanformMesh(
		m.Meta.ID,
		span,
		nSpan, nChord,
		func(eta float64) float64 { return cRoot + (cTip-cRoot)*eta },
		func(eta float64) float64 { return eta * halfSpan * sweepTan },
	)
	// Align VLM moment reference center with the aircraft's actual CG relative to
	// the main wing root LE so Cm_alpha and Static Margin reflect true CG placement
	// and live hardware/fuel CG shifts (including forward-swept wings where sweepTan < 0
	// and dxCG can be negative relative to wing0.OriginCAD.X).
	if len(m.Geometry.Wings) > 0 {
		dxCG := (m.Ref.MRCCAD.X + cgShiftX) - m.Geometry.Wings[0].OriginCAD.X
		tipLE := halfSpan * sweepTan
		minX := math.Min(0, tipLE)
		maxX := math.Max(cRoot, tipLE+cTip)
		if dxCG >= minX-0.5*cRoot && dxCG <= maxX+0.5*cRoot {
			vlm.Ref.MRCCAD.X = dxCG
		}
	}

	// Level-0 parasite drag buildup at selected Mach
	isa := atmo.DefaultISA()
	atmoSt := isa.Sample(6000.0)
	sRef := math.Max(m.Ref.SRef, 5.0)
	ar := span * span / sRef
	fuseLen := 12.0
	fuseDiam := 1.4
	if len(m.Geometry.Fuselages) > 0 && len(m.Geometry.Fuselages[0].Sections) >= 2 {
		secs := m.Geometry.Fuselages[0].Sections
		fuseLen = math.Max(secs[len(secs)-1].StationX-secs[0].StationX, 2.0)
		for _, s := range secs {
			if s.Width > fuseDiam {
				fuseDiam = s.Width
			}
		}
	}
	absSweep := math.Abs(sweepRad)
	l0Res := l0.Compute(l0.Config{
		SRef:          sRef,
		AspectRatio:   ar,
		SweepQuarterC: absSweep,
		SweepLE:       absSweep * 1.1,
		Components: []l0.ComponentSpec{
			{Name: "MainWing", Kind: l0.CompWing, WetArea: sRef * 2.04, CharLength: math.Max(m.Ref.CRef, 0.5), ThickRatio: 0.08, MaxThickXC: 0.35, SweepMaxThick: absSweep, InterferenceQ: 1.0},
			{Name: "Fuselage", Kind: l0.CompFuselage, WetArea: math.Pi * fuseDiam * fuseLen * 0.78, CharLength: fuseLen, FinenessRatio: fuseLen / math.Max(fuseDiam, 0.2), InterferenceQ: 1.0},
			{Name: "Empennage", Kind: l0.CompTail, WetArea: sRef * 0.45, CharLength: math.Max(m.Ref.CRef*0.5, 0.3), ThickRatio: 0.06, MaxThickXC: 0.30, SweepMaxThick: absSweep, InterferenceQ: 1.04},
		},
		LeakProtFrac: 0.05,
	}, mach, atmoSt)

	// High-speed transonic/supersonic wave drag & Polhamus vortex lift
	tc := 0.09
	supercrit := m.Meta.Classification == "airliner"
	if m.Meta.Classification == "fighter" {
		tc = 0.045
		supercrit = true
	}
	trRes := highspeed.EvaluateTransonic(mach, 0.35, tc, absSweep, supercrit)
	cdWave := trRes.CDWave
	if mach > 1.05 {
		// Supersonic wave drag scaling for slender body + thin wing
		beta := math.Sqrt(mach*mach - 1.0)
		cdWave = math.Max(cdWave, 4.0*tc*tc/math.Max(beta, 0.35)*0.45)
	}
	polh := highspeed.PolhamusVortexLift(12.0*math.Pi/180.0, 2.2, 3.1, math.Max(absSweep, 0.35))

	cd0Total := l0Res.CD0Total + hwDeltas.DeltaCD0
	cdWaveTotal := cdWave + hwDeltas.DeltaCDWave
	ldMax := l0Res.LDMax
	if hwDeltas.DeltaCD0 > 0 && l0Res.CD0Total > 0 && cd0Total > 0 {
		ldMax = l0Res.LDMax * math.Sqrt(l0Res.CD0Total/cd0Total)
	}

	// Prandtl-Glauert VLM Mach is clamped below 0.85 so linear potential panel method stays well-posed
	vlmMach := math.Min(mach, 0.85)
	alphas := []float64{-4, 0, 4, 8, 12}
	st := LiveAeroState{
		Mach:            mach,
		AlphaDeg:        alphas,
		CL:              make([]float64, len(alphas)),
		CDi:             make([]float64, len(alphas)),
		CDTotal:         make([]float64, len(alphas)),
		CD0Total:        cd0Total,
		CD0Comp:         l0Res.CD0Comp,
		CD0Leak:         l0Res.CD0LeakProt,
		LDMax:           ldMax,
		Mdd:             trRes.Mdd,
		CDWave:          cdWaveTotal,
		InBuffet:        trRes.InBuffet,
		PolhamusCLPot:   polh.CLPotential,
		PolhamusCLVort:  polh.CLVortex,
		VortexBreakdown: polh.VortexBreakdown,
		PanelSpanN:      nSpan,
		PanelChordN:     nChord,
	}
	// Fuselage-wing interference & viscous lift-dependent drag factor (Nita & Scholz)
	// converts inviscid wing-alone VLM span efficiency into realistic total aircraft Oswald e.
	dfOverB := math.Min(fuseDiam/math.Max(span, 1.0), 0.35)
	kFuse := 1.0 - 2.0*dfOverB*dfOverB
	kVisc := 0.90
	if m.Meta.Classification == "uav" {
		kVisc = 0.93
	}
	// Compute horizontal tail / V-tail / canard longitudinal stability contribution
	// so total aircraft CL_alpha, Cm_alpha, and Static Margin account for empennage
	// (critical for forward-swept wings, conventional tailed aircraft, and canard layouts).
	empDCLa, empDCma := computeEmpennageLongitudinalDerivs(m, sRef, vlm.Ref.CRef, cgShiftX)

	for i, aDeg := range alphas {
		sol, err := l2.Solve(ctx, vlm, l2.Config{
			Formulation:   l2.FormHorseshoe,
			Mach:          vlmMach,
			Alpha:         aDeg * math.Pi / 180.0,
			ComputeDerivs: i == 2,
		})
		if err != nil {
			continue
		}
		eInv := math.Min(sol.OswaldE, 1.0)
		if eInv <= 0 {
			eInv = l0Res.OswaldE
		}
		eAircraft := math.Max(0.65, math.Min(0.96, eInv*kFuse*kVisc))
		cdiAdj := sol.CDiTrefftz
		if sol.OswaldE > 0 && eAircraft > 0 {
			cdiAdj = sol.CDiTrefftz * (sol.OswaldE / eAircraft)
		}
		st.CL[i] = sol.CL
		st.CDi[i] = cdiAdj
		st.CDTotal[i] = cd0Total + cdWaveTotal + cdiAdj
		if i == 2 {
			st.CruiseCL = sol.CL
			st.CruiseCDi = cdiAdj
			st.OswaldE = eAircraft
			st.CLAlpha = sol.Derivs.CLAlpha + empDCLa
			st.CmAlpha = sol.Derivs.CmAlpha + empDCma
			st.PanelDCp = sol.PanelDCp
			st.SpanY = sol.SpanLoad.Y
			st.SpanCl = sol.SpanLoad.Cl
			st.ElapsedMs = float64(sol.Diag.ElapsedNs) / 1e6
		}
	}
	return st
}

// computeEmpennageLongitudinalDerivs evaluates the horizontal-projection CL_alpha and
// Cm_alpha contributions of secondary lifting surfaces (hstab, vtail, canard) using
// Helmbold finite-wing lift-curve slope and Roskam tail efficiency / downwash factors.
func computeEmpennageLongitudinalDerivs(m *model.AircraftModel, sRef, cMAC, cgShiftX float64) (dCLa, dCma float64) {
	if m == nil || len(m.Geometry.Wings) < 2 || sRef <= 0.1 || cMAC <= 0.1 {
		return 0, 0
	}
	cgX := m.Ref.MRCCAD.X + cgShiftX
	for idx := 1; idx < len(m.Geometry.Wings); idx++ {
		w := m.Geometry.Wings[idx]
		if len(w.Sections) < 2 {
			continue
		}
		role := strings.ToLower(strings.TrimSpace(w.Role))
		if role != "hstab" && role != "vtail" && role != "canard" {
			continue
		}
		s0 := w.Sections[0]
		sLast := w.Sections[len(w.Sections)-1]
		cRoot := math.Max(s0.Chord, 0.1)
		cTip := math.Max(sLast.Chord, 0.05)
		halfSpan := math.Abs(sLast.SpanY - s0.SpanY)
		if halfSpan <= 0.05 {
			continue
		}
		dihedral := s0.Dihedral
		if dihedral == 0 {
			dihedral = sLast.Dihedral
		}
		cosD := math.Cos(dihedral)
		cos2D := cosD * cosD
		if cos2D < 0.05 {
			continue
		}
		sweep := s0.SweepRad
		if sweep == 0 {
			sweep = sLast.SweepRad
		}
		mult := 1.0
		if w.Symmetric {
			mult = 2.0
		}
		area := mult * 0.5 * (cRoot + cTip) * halfSpan
		effArea := area * cos2D
		fullSpan := mult * halfSpan
		ar := (fullSpan * fullSpan) / math.Max(area, 0.1)
		tanSw := math.Tan(sweep)
		clAlphaSurf := (2.0 * math.Pi * ar) / (2.0 + math.Sqrt(4.0+ar*ar*(1.0+tanSw*tanSw)))

		xAC := w.OriginCAD.X + 0.25*cRoot + 0.45*halfSpan*tanSw
		arm := xAC - cgX
		if math.Abs(arm) < 0.05 {
			continue
		}
		// Aft tail sees dynamic pressure loss + wing downwash (~0.85 * 0.56); forward canard sees clean/upwash flow.
		effFactor := 0.48
		if arm < 0 || role == "canard" {
			effFactor = 0.95
		}
		surfCLa := effFactor * (effArea / sRef) * clAlphaSurf
		dCLa += surfCLa
		dCma -= surfCLa * (arm / cMAC)
	}
	return dCLa, dCma
}

func cycleFromPropulsionSpecs(specs []model.PropulsionSpec) (prop.CycleConfig, bool, bool) {
	if len(specs) == 0 {
		return prop.CycleConfig{}, false, false
	}
	primary := specs[0]
	totalCount := 0
	totalDryN := 0.0
	totalABN := 0.0
	for _, s := range specs {
		cnt := s.Count
		if cnt <= 0 {
			cnt = 1
		}
		totalCount += cnt
		if s.MaxThrustN > 0 {
			totalDryN += s.MaxThrustN * float64(cnt)
		}
		if s.MaxABThrustN > 0 {
			totalABN += s.MaxABThrustN * float64(cnt)
		}
	}
	if totalCount <= 0 {
		totalCount = 1
	}

	name := strings.TrimSpace(primary.Name)
	if name == "" {
		name = "Configured Propulsion Cycle"
	}
	if totalCount > 1 && !strings.Contains(strings.ToLower(name), fmt.Sprintf("x%d", totalCount)) {
		name = fmt.Sprintf("%s (x%d)", name, totalCount)
	}

	typ := strings.ToLower(strings.TrimSpace(primary.Type))
	switch {
	case strings.Contains(typ, "piston"):
		return prop.CycleConfig{Name: name}, true, true
	case strings.Contains(typ, "turboprop"):
		opr := primary.OPR
		if opr <= 0 {
			opr = 14.0
		}
		tit := primary.TITMaxK
		if tit <= 0 {
			tit = 1380.0
		}
		mdot := 4.5 * float64(totalCount)
		if totalDryN > 0 {
			mdot = math.Max(totalDryN/550.0, 2.0)
		}
		return prop.CycleConfig{
			Name: name, Arch: prop.ArchTurboprop, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
			DesignMassFlowKgS: mdot, OPR: opr, Tt4MaxK: tit, PropEta: 0.82,
		}, false, true
	case strings.Contains(typ, "turbojet"):
		opr := primary.OPR
		if opr <= 0 {
			opr = 16.0
		}
		tit := primary.TITMaxK
		if tit <= 0 {
			tit = 1520.0
		}
		hasAB := totalABN > totalDryN || strings.Contains(typ, "_ab")
		mdot := 45.0 * float64(totalCount)
		if totalDryN > 0 {
			mdot = math.Max(totalDryN/680.0, 5.0)
		}
		return prop.CycleConfig{
			Name: name, Arch: prop.ArchTurbojet, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.2},
			DesignMassFlowKgS: mdot, OPR: opr, Tt4MaxK: tit, Tt7MaxK: 2100.0, HasAfterburner: hasAB,
		}, false, true
	case strings.Contains(typ, "low_bpr") || strings.Contains(typ, "_ab") || totalABN > totalDryN || (primary.BypassRatio > 0 && primary.BypassRatio < 1.2):
		bpr := primary.BypassRatio
		if bpr <= 0 {
			bpr = 0.30
		}
		opr := primary.OPR
		if opr <= 0 {
			opr = 30.0
		}
		tit := primary.TITMaxK
		if tit <= 0 {
			tit = 1780.0
		}
		mdot := 112.0 * float64(totalCount)
		if totalDryN > 0 {
			mdot = math.Max(totalDryN/780.0, 15.0)
		} else if totalABN > 0 {
			mdot = math.Max(totalABN/1200.0, 15.0)
		}
		return prop.CycleConfig{
			Name: name, Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.985, PiN: 0.98, AreaRatioMax: 2.4},
			DesignMassFlowKgS: mdot, BPR: bpr, FPR: 3.8, OPR: opr,
			Tt4MaxK: tit, Tt7MaxK: 2150.0, HasAfterburner: true,
		}, false, true
	default:
		bpr := primary.BypassRatio
		if bpr <= 0 {
			bpr = 3.5
		}
		opr := primary.OPR
		if opr <= 0 {
			opr = 24.0
		}
		tit := primary.TITMaxK
		if tit <= 0 {
			tit = 1550.0
		}
		mdot := 60.0 * float64(totalCount)
		if totalDryN > 0 {
			mdot = math.Max(totalDryN/320.0, 10.0)
		}
		return prop.CycleConfig{
			Name: name, Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
			BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
			DesignMassFlowKgS: mdot, BPR: bpr, FPR: 1.60, OPR: opr, Tt4MaxK: tit,
		}, false, true
	}
}

func cycleFromHardwareEngines(hw *hardware.HardwareLayout, classification string) (prop.CycleConfig, bool, bool) {
	if hw == nil || len(hw.Items) == 0 {
		return prop.CycleConfig{}, false, false
	}
	var totalThrustKN, bestThrustKN float64
	var engineCount int
	var primaryName, primaryCatID string
	for _, it := range hw.Items {
		if it.Category != hardware.CategoryEngine || it.ThrustSLkN <= 0 {
			continue
		}
		cnt := it.InstanceCount()
		totalThrustKN += it.ThrustSLkN * float64(cnt)
		engineCount += cnt
		if it.ThrustSLkN > bestThrustKN {
			bestThrustKN = it.ThrustSLkN
			primaryName = it.Name
			primaryCatID = strings.ToLower(it.CatalogID)
		}
	}
	if totalThrustKN <= 0 || engineCount == 0 {
		return prop.CycleConfig{}, false, false
	}
	if primaryName == "" {
		primaryName = "Installed Engine"
	}
	if engineCount > 1 {
		primaryName = fmt.Sprintf("%s (x%d)", primaryName, engineCount)
	}
	isPiston := bestThrustKN < 5.0 && (strings.Contains(primaryCatID, "piston") || strings.Contains(primaryCatID, "lycoming") || strings.Contains(primaryCatID, "rotax"))
	if isPiston {
		return prop.CycleConfig{Name: primaryName}, true, true
	}
	isAfterburning := strings.EqualFold(classification, "fighter") ||
		strings.Contains(primaryCatID, "f119") ||
		strings.Contains(primaryCatID, "f100") ||
		strings.Contains(primaryCatID, "f110") ||
		strings.Contains(primaryCatID, "f414") ||
		strings.Contains(primaryCatID, "ej200")
	if isAfterburning {
		mdot := math.Max(totalThrustKN*1000.0/1250.0, 20.0)
		return prop.CycleConfig{
			Name: primaryName, Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.985, PiN: 0.98, AreaRatioMax: 2.5},
			DesignMassFlowKgS: mdot, BPR: 0.25, FPR: 4.1, OPR: 34.0,
			Tt4MaxK: 1850.0, Tt7MaxK: 2200.0, HasAfterburner: true,
		}, false, true
	}
	mdot := math.Max(totalThrustKN*1000.0/320.0, 15.0)
	return prop.CycleConfig{
		Name: primaryName, Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
		Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
		Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
		BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
		DesignMassFlowKgS: mdot, BPR: 4.5, FPR: 1.60, OPR: 24.0, Tt4MaxK: 1550.0,
	}, false, true
}

func isStarterPlaceholderPropulsion(specs []model.PropulsionSpec) bool {
	return len(specs) == 1 && specs[0].ID == "starter_engine" && specs[0].Count <= 1 && specs[0].MaxThrustN <= 15000.0 && specs[0].MaxABThrustN == 0
}

func engineCycleForAircraft(m *model.AircraftModel, refID string, hw *hardware.HardwareLayout) (prop.CycleConfig, bool) {
	if m != nil {
		if len(m.Propulsion) > 0 && !isStarterPlaceholderPropulsion(m.Propulsion) {
			if cfg, isPiston, ok := cycleFromPropulsionSpecs(m.Propulsion); ok {
				return cfg, isPiston
			}
		}
		if cfg, isPiston, ok := cycleFromHardwareEngines(hw, m.Meta.Classification); ok {
			return cfg, isPiston
		}
		if len(m.Propulsion) > 0 {
			if cfg, isPiston, ok := cycleFromPropulsionSpecs(m.Propulsion); ok {
				return cfg, isPiston
			}
		}
		switch m.Meta.Classification {
		case "ga":
			return prop.CycleConfig{Name: "Lycoming O-320 + McCauley BEMT Prop"}, true
		case "airliner":
			return prop.CycleConfig{
				Name: "JT9D-7A High-BPR Turbofan (x4)", Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
				Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
				BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
				DesignMassFlowKgS: 680.0, BPR: 5.0, FPR: 1.58, OPR: 24.5, Tt4MaxK: 1580.0,
			}, false
		case "uav":
			return prop.CycleConfig{
				Name: "HALE High-Alt Turboprop", Arch: prop.ArchTurboprop, Fuel: prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
				Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
				DesignMassFlowKgS: 4.5, OPR: 14.0, Tt4MaxK: 1380.0, PropEta: 0.82,
			}, false
		case "fighter":
			if refID == "5thgen" {
				return prop.CycleConfig{
					Name: "F119-Class Low-BPR Supercruise AB Turbofan", Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
					Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
					Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.985, PiN: 0.98, AreaRatioMax: 2.5},
					DesignMassFlowKgS: 122.0, BPR: 0.25, FPR: 4.1, OPR: 34.0,
					Tt4MaxK: 1850.0, Tt7MaxK: 2200.0, HasAfterburner: true,
				}, false
			}
			return prop.CycleConfig{
				Name: "F100-PW-229 Low-BPR AB Fighter Turbofan", Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
				Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.3},
				DesignMassFlowKgS: 112.0, BPR: 0.36, FPR: 3.8, OPR: 30.0,
				Tt4MaxK: 1750.0, Tt7MaxK: 2150.0, HasAfterburner: true,
			}, false
		case "trainer":
			return prop.CycleConfig{
				Name: "FJ44-Class Light Trainer Turbofan", Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
				Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.985},
				Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.985},
				BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.985},
				DesignMassFlowKgS: 28.0, BPR: 3.3, FPR: 1.65, OPR: 16.0, Tt4MaxK: 1380.0,
			}, false
		}
	}
	switch refID {
	case "blank":
		return prop.CycleConfig{
			Name: "FJ44-Class Light Trainer Turbofan", Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.985},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.985},
			BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.985},
			DesignMassFlowKgS: 28.0, BPR: 3.3, FPR: 1.65, OPR: 16.0, Tt4MaxK: 1380.0,
		}, false
	case "ref1_c172":
		return prop.CycleConfig{Name: "Lycoming O-320 + McCauley BEMT Prop"}, true
	case "ref2_b747":
		return prop.CycleConfig{
			Name: "JT9D-7A High-BPR Turbofan (x4)", Arch: prop.ArchSeparateTurbofan, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.99},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
			BypassNozzle:      prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.985, PiN: 0.99},
			DesignMassFlowKgS: 680.0, BPR: 5.0, FPR: 1.58, OPR: 24.5, Tt4MaxK: 1580.0,
		}, false
	case "ref4_hale":
		return prop.CycleConfig{
			Name: "HALE High-Alt Turboprop", Arch: prop.ArchTurboprop, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
			DesignMassFlowKgS: 4.5, OPR: 14.0, Tt4MaxK: 1380.0, PropEta: 0.82,
		}, false
	case "arrow-x1":
		return prop.CycleConfig{
			Name: "GE F414-GE-400 Low-BPR TVC AB Turbofan (x2)", Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.985, PiN: 0.98, AreaRatioMax: 2.4},
			DesignMassFlowKgS: 77.1, BPR: 0.25, FPR: 4.0, OPR: 30.0,
			Tt4MaxK: 1850.0, Tt7MaxK: 2180.0, HasAfterburner: true,
		}, false
	case "5thgen":
		return prop.CycleConfig{
			Name: "F119-Class Low-BPR Supercruise AB Turbofan", Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.985, PiN: 0.98, AreaRatioMax: 2.5},
			DesignMassFlowKgS: 122.0, BPR: 0.25, FPR: 4.1, OPR: 34.0,
			Tt4MaxK: 1850.0, Tt7MaxK: 2200.0, HasAfterburner: true,
		}, false
	default:
		return prop.CycleConfig{
			Name: "F100-PW-229 Low-BPR AB Fighter Turbofan", Arch: prop.ArchMixedTurbofanAB, Fuel: prop.FuelJetA,
			Inlet:             prop.InletSpec{Type: prop.InletMIL5008B, PiDMax: 0.97},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleCD, Cfg: 0.98, PiN: 0.98, AreaRatioMax: 2.3},
			DesignMassFlowKgS: 112.0, BPR: 0.36, FPR: 3.8, OPR: 30.0,
			Tt4MaxK: 1750.0, Tt7MaxK: 2150.0, HasAfterburner: true,
		}, false
	}
}

func computeLiveProp(m *model.AircraftModel, refID string, hw *hardware.HardwareLayout, mach, altM, pla float64) LivePropState {
	t0, p0, rho := prop.ISAQuick(altM)
	a0 := math.Sqrt(1.4 * 287.05 * t0)
	v0 := math.Max(mach*a0, 5.0)
	cfg, isPiston := engineCycleForAircraft(m, refID, hw)
	if isPiston {
		piston := prop.PistonSpec{
			RatedPowerW:  119312.0, // 160 hp
			RatedRPM:     2700.0,
			CriticalAltM: 0,
			BSFCKgPerWs:  7.6e-8,
		}
		plaClamped := math.Min(math.Max(pla, 0.15), 1.0)
		pwrW, mdotF := piston.AvailablePower(rho, altM, plaClamped)
		bemt := prop.BEMTPropSpec{
			NumBlades: 2, RadiusM: 0.95, HubRadius: 0.14,
			Stations: []prop.BladeStation{
				{RadiusM: 0.25, ChordM: 0.14, TwistRad: 0.62, ClAlpha: 5.7, Alpha0L: -0.03, Cd0: 0.012, ClMax: 1.4},
				{RadiusM: 0.45, ChordM: 0.16, TwistRad: 0.44, ClAlpha: 5.7, Alpha0L: -0.03, Cd0: 0.011, ClMax: 1.4},
				{RadiusM: 0.65, ChordM: 0.14, TwistRad: 0.33, ClAlpha: 5.7, Alpha0L: -0.03, Cd0: 0.010, ClMax: 1.4},
				{RadiusM: 0.85, ChordM: 0.10, TwistRad: 0.25, ClAlpha: 5.7, Alpha0L: -0.03, Cd0: 0.010, ClMax: 1.4},
			},
		}
		rpm := piston.RatedRPM * (0.55 + 0.45*plaClamped)
		omega := rpm * 2.0 * math.Pi / 60.0
		res := prop.SolveBEMT(bemt, math.Min(v0, 75.0), rho, omega, 0.0)
		thrustN := math.Max(res.ThrustN, pwrW*0.78/math.Max(v0, 20.0))
		tsfc := 0.0
		if thrustN > 1 {
			tsfc = (mdotF / thrustN) * 1e6 // g/(kN*s)
		}
		return LivePropState{
			EngineName:   cfg.Name,
			ArchLabel:    "Naturally Aspirated Piston + Ning BEMT Propeller",
			Mach:         mach,
			AltM:         altM,
			PLA:          plaClamped,
			IsPiston:     true,
			NetThrustKN:  thrustN / 1000.0,
			FuelFlowKgS:  mdotF,
			TSFCgPerKNs:  tsfc,
			ShaftPowerKW: pwrW / 1000.0,
			PropEff:      res.Efficiency,
			Note:         fmt.Sprintf("RPM=%.0f | J=%.2f | Cp=%.3f | Ct=%.3f", rpm, res.AdvanceRatio, res.CP, res.CT),
		}
	}

	effPLA := pla
	if !cfg.HasAfterburner && effPLA > 1.0 {
		effPLA = 1.0
	}
	res, err := prop.SolveBraytonPoint(cfg, mach, t0, p0, effPLA, 0, 0)
	if err != nil || res == nil {
		return LivePropState{
			EngineName: cfg.Name,
			ArchLabel:  string(cfg.Arch),
			Mach:       mach,
			AltM:       altM,
			PLA:        effPLA,
			Note:       fmt.Sprintf("Cycle error: %v", err),
		}
	}
	return LivePropState{
		EngineName:   cfg.Name,
		ArchLabel:    string(cfg.Arch),
		Mach:         mach,
		AltM:         altM,
		PLA:          effPLA,
		Stations:     res.Stations,
		NetThrustKN:  res.InstalledN / 1000.0,
		FuelFlowKgS:  res.FuelFlowKgS,
		TSFCgPerKNs:  res.TSFC * 1e6,
		ShaftPowerKW: res.ShaftPowerW / 1000.0,
		PropEff:      res.PropulsiveEff,
		ABActive:     res.ABActive,
		Note:         fmt.Sprintf("SpThrust=%.1f N*s/kg | ThermalEff=%.1f%%", res.SpecificThrust, res.ThermalEff*100),
	}
}

func computeLiveStructures(ctx context.Context, m *model.AircraftModel, adb *db.AeroDB) *structbridge.AircraftStructuresReport {
	if adb == nil {
		return nil
	}
	rep, err := structbridge.SizeAircraftStructures(ctx, m, adb, structbridge.SizingOptions{AutoSizeMoS: true})
	if err != nil {
		return nil
	}
	return rep
}

func computeLiveFlight(ctx context.Context, m *model.AircraftModel, refID string, hw *hardware.HardwareLayout, adb *db.AeroDB) (LiveFlightState, TelemetryFrame) {
	var lf LiveFlightState
	lf.EnvLimits = fcs.EnvelopeLimits{
		AlphaMaxRad: 25.0 * math.Pi / 180.0,
		AlphaMinRad: -10.0 * math.Pi / 180.0,
		NzMax:       math.Max(m.Structure.NLimitPos, 3.8),
		NzMin:       math.Min(m.Structure.NLimitNeg, -1.5),
		RollRateMax: 220.0 * math.Pi / 180.0,
		VmoMS:       410.0,
	}
	if m.Meta.Classification == "ga" {
		lf.EnvLimits.AlphaMaxRad = 15.0 * math.Pi / 180.0
		lf.EnvLimits.RollRateMax = 60.0 * math.Pi / 180.0
		lf.EnvLimits.VmoMS = 82.0
	} else if m.Meta.Classification == "airliner" {
		lf.EnvLimits.AlphaMaxRad = 16.0 * math.Pi / 180.0
		lf.EnvLimits.RollRateMax = 35.0 * math.Pi / 180.0
		lf.EnvLimits.VmoMS = 225.0
	}

	if adb == nil {
		return lf, TelemetryFrame{}
	}

	cfg, isPiston := engineCycleForAircraft(m, refID, hw)
	if isPiston {
		cfg = prop.CycleConfig{
			Name: "GA-Prop-Eq", Arch: prop.ArchTurboprop, Fuel: prop.FuelAvGas,
			Inlet:             prop.InletSpec{Type: prop.InletSubsonic, PiDMax: 0.98},
			Nozzle:            prop.NozzleSpec{Type: prop.NozzleConvergent, Cfg: 0.98, PiN: 0.98},
			DesignMassFlowKgS: 1.8, OPR: 6.5, Tt4MaxK: 1180.0, PropEta: 0.80,
		}
	}
	plas := []float64{0.1, 0.5, 1.0}
	if cfg.HasAfterburner {
		plas = []float64{0.1, 0.5, 1.0, 2.0}
	}
	deck, err := prop.GenerateEngineDeck(ctx, cfg, prop.DeckGrid{
		Machs: []float64{0.0, 0.5, 1.0, 1.8},
		AltsM: []float64{0.0, 6000.0, 12000.0},
		PLAs:  plas,
	})
	if err != nil {
		lf.TrimError = err.Error()
		return lf, TelemetryFrame{}
	}

	fcsGraph := &fcs.FCSGraph{
		Name: "PitchSAS",
		Nodes: []fcs.BlockNode{
			{ID: "q", Type: fcs.BlockInput, Signal: "q"},
			{ID: "stick", Type: fcs.BlockInput, Signal: "stick_pitch"},
			{ID: "kq", Type: fcs.BlockGain, Param0: -0.25},
			{ID: "sum", Type: fcs.BlockSum, Signs: []float64{1, 1}},
			{ID: "de", Type: fcs.BlockOutput, Signal: "de_cmd"},
		},
		Edges: []fcs.SignalEdge{
			{FromID: "q", ToID: "kq"},
			{FromID: "stick", ToID: "sum"},
			{FromID: "kq", ToID: "sum"},
			{FromID: "sum", ToID: "de"},
		},
	}

	coupled, err := flightbridge.NewCoupledAircraft(m, adb, deck, fcsGraph)
	if err != nil {
		lf.TrimError = err.Error()
		return lf, TelemetryFrame{}
	}
	lf.Coupled = coupled

	trimReq := flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 240.0, AltM: 6000.0}
	switch m.Meta.Classification {
	case "ga":
		trimReq = flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 55.0, AltM: 1500.0}
	case "airliner":
		trimReq = flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 235.0, AltM: 10000.0}
	case "uav":
		trimReq = flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 120.0, AltM: 12000.0}
	case "trainer", "custom":
		trimReq = flight.TrimRequest{Mode: flight.TrimLevelCruise, TAS: 140.0, AltM: 3000.0}
	}

	trimRes, _, hq, err := coupled.TrimAndAudit(trimReq)
	if err != nil {
		lf.TrimError = err.Error()
	} else {
		lf.TrimRes = trimRes
		lf.HQ = hq
		lf.SimState = trimRes.State
		lf.SimControl = trimRes.Input
		lf.ActiveManeuver = "Trim"
	}

	// Compute live broken-loop Bode Gain/Phase stability margins from pkg/fcs
	wn := 3.2
	zeta := 0.65
	if hq != nil {
		for _, md := range hq.Modes {
			if md.Name == "ShortPeriod" && md.OmegaN > 0.2 {
				wn = md.OmegaN
				zeta = math.Max(md.Zeta, 0.25)
				break
			}
		}
	}
	lf.Margins = fcs.AnalyzeBode(func(s complex128) complex128 {
		// Standard pitch-loop L(s) = K * (s + z) / (s * (s^2 + 2*zeta*wn*s + wn^2)) * act(20/(s+20))
		k := complex(wn*wn*0.85, 0)
		num := k * (s + complex(1.2, 0)) * complex(20.0, 0)
		den := s * (s*s + complex(2*zeta*wn, 0)*s + complex(wn*wn, 0)) * (s + complex(20.0, 0))
		return num / den
	}, 0.1, 100.0, 200)

	tf := stateToTelemetry(lf.SimState, lf.SimControl, coupled)
	return lf, tf
}

// seedTrimTelemetryHistory generates a 2.0 s (21-sample) baseline 6-DOF RK4
// telemetry trace with a subtle 0.2 s pitch check pulse so opening the Flight
// tab immediately shows a live damped engineering response instead of a 1-sample line.
// It runs on a local copy of SimState so the controller remains parked cleanly at trim.
func seedTrimTelemetryHistory(lf *LiveFlightState, base TelemetryFrame) []TelemetryFrame {
	const (
		totalSamples = 21
		sampleDt     = 0.10
		subSteps     = 5 // 0.02 s RK4 substeps
		dt           = sampleDt / subSteps
	)
	frames := make([]TelemetryFrame, 0, totalSamples)
	frames = append(frames, base)
	if lf == nil || lf.Coupled == nil || lf.Coupled.Sim == nil {
		for i := 1; i < totalSamples; i++ {
			f := base
			f.TimeSec = base.TimeSec + float64(i)*sampleDt
			frames = append(frames, f)
		}
		return frames
	}
	st := lf.SimState
	uBase := lf.SimControl
	for s := 1; s < totalSamples; s++ {
		for k := 0; k < subSteps; k++ {
			u := uBase
			tRel := st.TimeS - base.TimeSec
			// Subtle 0.2 s pitch check doublet (0.2s..0.4s) to reveal natural short-period damping
			if tRel >= 0.20 && tRel < 0.30 {
				u.Controls[model.SlotElevator] -= 0.015
			} else if tRel >= 0.30 && tRel < 0.40 {
				u.Controls[model.SlotElevator] += 0.015
			}
			lf.Coupled.Sim.StepRK4(&st, &u, dt)
			if math.IsNaN(st.VelBody.X) || math.IsInf(st.VelBody.X, 0) || st.AltM < 10 {
				// Fallback to clean steady-trim multi-point series
				frames = frames[:1]
				for i := 1; i < totalSamples; i++ {
					f := base
					f.TimeSec = base.TimeSec + float64(i)*sampleDt
					frames = append(frames, f)
				}
				return frames
			}
		}
		frames = append(frames, stateToTelemetry(st, uBase, lf.Coupled))
	}
	return frames
}

func stateToTelemetry(st flight.State6DOF, u flight.ControlInput, coupled *flightbridge.CoupledAircraft) TelemetryFrame {
	tas := math.Sqrt(st.VelBody.X*st.VelBody.X + st.VelBody.Y*st.VelBody.Y + st.VelBody.Z*st.VelBody.Z)
	if tas < 1e-3 {
		tas = 1e-3
	}
	alpha := math.Atan2(st.VelBody.Z, math.Max(math.Abs(st.VelBody.X), 1e-3))
	beta := math.Asin(math.Max(-1, math.Min(1, st.VelBody.Y/tas)))
	isa := atmo.DefaultISA()
	at := isa.Sample(math.Max(st.AltM, 0))
	mach := tas / math.Max(at.SpeedOfSound, 200.0)
	vcas := atmo.CASFromTAS(tas, at)

	nz := 1.0
	massKg := 11200.0
	thrustN := 0.0
	if coupled != nil {
		massKg = coupled.Inertia.MassKg
		if coupled.Sim != nil && coupled.AeroDB != nil {
			qbar := 0.5 * at.Rho * tas * tas
			var coeffs db.AeroCoeffs
			q := db.AeroQuery{
				Mach:     mach,
				Alpha:    alpha,
				Beta:     beta,
				Controls: u.Controls,
			}
			_ = coupled.AeroDB.Lookup(&q, &coeffs)
			liftN := qbar * math.Max(coupled.Model.Ref.SRef, 5.0) * coeffs.CL
			nz = liftN / math.Max(massKg*9.80665, 1.0)
		}
		if coupled.Prop != nil {
			var ps prop.PropState
			pq := prop.PropQuery{
				Mach:    mach,
				AltGeom: math.Max(st.AltM, 0),
				Atmo:    prop.AtmoSample{T: at.T, P: at.P, Rho: at.Rho},
				PLA:     u.PLA,
			}
			if err := coupled.Prop.Evaluate(&pq, &ps); err == nil {
				thrustN = ps.NetThrustN
			}
		}
	}
	return TelemetryFrame{
		TimeSec: st.TimeS,
		Quat:    [4]float64{st.Quat.W, st.Quat.X, st.Quat.Y, st.Quat.Z},
		PosLLA:  [3]float64{st.LatRad, st.LonRad, st.AltM},
		Vtas:    tas,
		Vcas:    vcas,
		Mach:    mach,
		Alpha:   alpha,
		Beta:    beta,
		Nz:      nz,
		P:       st.OmegaBody.X,
		Q:       st.OmegaBody.Y,
		R:       st.OmegaBody.Z,
		Thrust:  thrustN,
		Mass:    massKg,
	}
}

func computeLiveVn(m *model.AircraftModel, clAlpha float64) structures.VnEnvelope {
	massKg := 0.0
	for _, it := range m.MassItems {
		massKg += it.MassKg
	}
	if massKg <= 10 {
		massKg = 11200.0
	}
	if clAlpha <= 0.5 {
		clAlpha = 4.8
	}
	std := structures.StdFAR23Normal
	vc, vd := 60.0, 82.0
	switch m.Meta.Classification {
	case "fighter":
		std = structures.StdMILA8861Fighter
		vc, vd = 290.0, 410.0
	case "airliner":
		std = structures.StdFAR25Transport
		vc, vd = 180.0, 225.0
	}
	return structures.GenerateVnEnvelope(structures.VnInput{
		Standard:   std,
		MassKg:     massKg,
		WingAreaM2: math.Max(m.Ref.SRef, 5.0),
		MAC:        math.Max(m.Ref.CRef, 0.5),
		AltGeomM:   0,
		RhoKgM3:    1.225,
		CLAlpha:    clAlpha,
		CLMaxPos:   1.55,
		CLMaxNeg:   1.0,
		VCEAS:      vc,
		VDEAS:      vd,
		CustomNMax: m.Structure.NLimitPos,
		CustomNMin: m.Structure.NLimitNeg,
	})
}

func computeLiveBlueprint(ctx context.Context, m *model.AircraftModel, hw *hardware.HardwareLayout) (LiveBlueprintState, []DFMFinding) {
	// Primary coupled pipeline: pkg/geom + pkg/mass + pkg/structures -> MIL-DTL-31000B TDP
	res, err := bpbridge.ExportModelTDP(ctx, m, bpbridge.ExportOptions{
		SheetFormat:          standards.FormatISOA1,
		Units:                standards.UnitsMM,
		Projection:           standards.ProjectionThirdAngle,
		AllowPrototypeWaiver: true,
		AirfoilPoints:        41,
		FuselageCircPoints:   24,
	})
	var pkg *blueprint.TDPPackage
	if err == nil && res != nil && res.Package != nil {
		pkg = res.Package
	} else {
		pkg, err = blueprint.ExportTDP(ctx, m, blueprint.TDPConfig{
			SheetFormat:          standards.FormatISOA1,
			Units:                standards.UnitsMM,
			Projection:           standards.ProjectionThirdAngle,
			AllowPrototypeWaiver: true,
		})
	}
	if err != nil || pkg == nil {
		return LiveBlueprintState{DFMSummary: fmt.Sprintf("Blueprint error: %v", err)}, nil
	}
	allSheets := pkg.Sheets
	if complete, cErr := bpbridge.BuildCompleteDrawingSet(m, hw); cErr == nil && len(complete) > 0 {
		allSheets = complete
	}
	bp := LiveBlueprintState{
		Sheets:     allSheets,
		DFMSummary: pkg.DFMReport.SummaryLine(),
	}
	if pkg.Bundle != nil {
		bp.TDPArchive = pkg.Bundle.ArchiveBytes
		bp.TDPSHA256 = pkg.Bundle.ArchiveSHA
	}
	findings := make([]DFMFinding, 0, len(pkg.DFMReport.Findings))
	for _, f := range pkg.DFMReport.Findings {
		findings = append(findings, DFMFinding{
			RuleID:   f.RuleID,
			Severity: string(f.Severity),
			PartName: f.PartNumber,
			Message:  f.Message,
			Anchor3D: f.WorldPosM,
		})
	}
	return bp, findings
}

// ExportTDPToTemp writes the active MIL-DTL-31000B TDP ZIP to a deterministic temp path.
func (c *Controller) ExportTDPToTemp() (string, error) {
	c.mu.RLock()
	data := c.LiveBlueprint.TDPArchive
	sha := c.LiveBlueprint.TDPSHA256
	c.mu.RUnlock()
	if len(data) == 0 {
		return "", fmt.Errorf("no TDP archive built yet")
	}
	shaShort := sha
	if len(shaShort) > 12 {
		shaShort = shaShort[:12]
	}
	outPath := filepath.Join(os.TempDir(), fmt.Sprintf("%s_TDP_%s.zip", c.Store.Snapshot().Meta.ID, shaShort))
	if err := os.WriteFile(outPath, data, 0o644); err != nil {
		return "", err
	}
	c.mu.Lock()
	c.LiveBlueprint.LastExported = outPath
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
	return outPath, nil
}

// buildLiveAeroOverlay projects live L2 VLM PanelDCp values spatially onto the 3D MeshBuffer
// triangles using each triangle's (X, Y) centroid relative to the main wing planform.
func buildLiveAeroOverlay(meshBuf *scene.MeshBuffer, m *model.AircraftModel, aero LiveAeroState) *scene.AeroOverlay {
	nTris := meshBuf.TriangleCount()
	vals := make([]float32, nTris)
	if nTris == 0 {
		return &scene.AeroOverlay{Channel: scene.ChannelCp, Values: vals, PerPanel: true, MinVal: -1.0, MaxVal: 1.0}
	}

	// Determine main wing spatial extent for (eta, xi) mapping
	wingOrigX := 5.0
	halfSpan := math.Max(m.Ref.BRef*0.5, 1.0)
	cRoot := math.Max(m.Ref.CRef*1.25, 0.5)
	cTip := math.Max(m.Ref.CRef*0.65, 0.2)
	sweepTan := 0.0
	if len(m.Geometry.Wings) > 0 && len(m.Geometry.Wings[0].Sections) >= 2 {
		w0 := m.Geometry.Wings[0]
		wingOrigX = w0.OriginCAD.X
		s0 := w0.Sections[0]
		sLast := w0.Sections[len(w0.Sections)-1]
		cRoot = math.Max(s0.Chord, 0.2)
		cTip = math.Max(sLast.Chord, 0.1)
		sweepTan = math.Tan(s0.SweepRad)
		if sLast.SpanY > 0.2 {
			halfSpan = w0.OriginCAD.Y + sLast.SpanY
		}
	}

	nSpan := aero.PanelSpanN
	nChord := aero.PanelChordN
	if nSpan <= 0 || nChord <= 0 {
		nSpan, nChord = 8, 4
	}
	nFus := uint32(len(m.Geometry.Fuselages))

	minV, maxV := float32(1e9), float32(-1e9)
	hasPanel := len(aero.PanelDCp) > 0
	for i := 0; i < nTris; i++ {
		i0 := int(meshBuf.Indices[3*i]) * 3
		i1 := int(meshBuf.Indices[3*i+1]) * 3
		i2 := int(meshBuf.Indices[3*i+2]) * 3
		cx := float64(meshBuf.Positions[i0]+meshBuf.Positions[i1]+meshBuf.Positions[i2]) / 3.0
		cy := float64(meshBuf.Positions[i0+1]+meshBuf.Positions[i1+1]+meshBuf.Positions[i2+1]) / 3.0

		var v float32
		if hasPanel {
			eta := math.Abs(cy) / halfSpan
			if eta > 1.0 {
				eta = 1.0
			}
			xLE := wingOrigX + eta*halfSpan*sweepTan
			chord := cRoot + (cTip-cRoot)*eta
			xi := (cx - xLE) / math.Max(chord, 0.1)
			if xi < 0 {
				xi = 0
			} else if xi > 0.999 {
				xi = 0.999
			}
			jSpan := int(eta * float64(nSpan-1))
			iChord := int(xi * float64(nChord-1))
			// BuildPlanformMesh generates 2*nSpan spanwise strips (port + starboard), nChord chordwise
			totalStrips := len(aero.PanelDCp) / max(nChord, 1)
			var panelIdx int
			if totalStrips >= 2*nSpan {
				strip := nSpan + jSpan
				if cy < 0 {
					strip = nSpan - 1 - jSpan
				}
				if strip < 0 {
					strip = 0
				}
				if strip >= totalStrips {
					strip = totalStrips - 1
				}
				panelIdx = strip*nChord + iChord
			} else {
				panelIdx = jSpan*nChord + iChord
			}
			if panelIdx < 0 {
				panelIdx = 0
			}
			if panelIdx >= len(aero.PanelDCp) {
				panelIdx = len(aero.PanelDCp) - 1
			}
			v = float32(-aero.PanelDCp[panelIdx])
			// Attenuate fuselage Cp smoothly so wing suction peak stands out physically
			if i < len(meshBuf.ComponentID) && meshBuf.ComponentID[i] <= nFus {
				v *= 0.25
			}
		} else {
			v = float32(-0.5 * (1.0 - math.Min(1.0, math.Abs(cy)/halfSpan)))
		}
		vals[i] = v
		if v < minV {
			minV = v
		}
		if v > maxV {
			maxV = v
		}
	}
	if maxV <= minV+1e-4 {
		minV, maxV = -1.0, 1.0
	}
	return &scene.AeroOverlay{
		Channel:  scene.ChannelCp,
		Values:   vals,
		PerPanel: true,
		MinVal:   minV,
		MaxVal:   maxV,
	}
}

func buildLiveMarkers(m *model.AircraftModel, massSt mass.InertiaState, hwMass hardware.BuiltUpMassReport, aero LiveAeroState) []scene.Marker {
	cg := m.Ref.MRCCAD
	if hwMass.TotalMassKg > 1.0 && !math.IsNaN(hwMass.CG.X) {
		cg = hwMass.CG
	} else if massSt.MassKg > 1.0 {
		cg = massSt.CGCAD
	}
	// Static Margin SM = -Cm_alpha / CL_alpha; x_NP = x_CG + SM * MAC
	sm := 0.08
	if aero.CLAlpha > 0.2 && !math.IsNaN(aero.CmAlpha) && !math.IsInf(aero.CmAlpha, 0) {
		sm = -aero.CmAlpha / aero.CLAlpha
		if sm < -0.5 || sm > 0.8 {
			sm = 0.08
		}
	}
	np := cg.Add(math3d.Vec3{X: sm * math.Max(m.Ref.CRef, 0.5)})
	return []scene.Marker{
		{Kind: scene.MarkerCG, Label: "CG", Position: cg, Color: color.RGBA{R: 234, G: 179, B: 8, A: 255}},
		{Kind: scene.MarkerNP, Label: "NP", Position: np, Color: color.RGBA{R: 59, G: 130, B: 246, A: 255}},
	}
}

func freqForBand(b ram.Band) float64 {
	switch b {
	case ram.BandVHF:
		return 150e6
	case ram.BandL:
		return 1.3e9
	case ram.BandS:
		return 3.0e9
	case ram.BandC:
		return 6.0e9
	case ram.BandKu:
		return 15.0e9
	default:
		return 10.0e9 // X-Band
	}
}

func ramStackForName(name string, freqHz float64) *ram.Stack {
	switch name {
	case "Ferrite":
		return ram.CarbonylIronRAM(0.0022)
	case "Salisbury":
		return ram.SalisburyScreen(freqHz, 4.0)
	case "Jaumann":
		return ram.JaumannAbsorber(freqHz, 3)
	case "Broadband":
		return ram.BroadbandStealthRAM()
	default:
		return nil // PEC
	}
}

func computeLiveRadar(ctx context.Context, m *model.AircraftModel, refID string, band ram.Band, ramName string, deltaRCSdB float64) *radarbridge.FighterEvalReport {
	cfg := radarbridge.Default4thGenEvalConfig()
	if refID == "5thgen" || refID == "ref5_5thgen" {
		cfg = radarbridge.DefaultStealthEvalConfig()
	}
	cfg.FreqHz = freqForBand(band)
	if ramName != "" {
		if ramName == "PEC" {
			cfg.RAMStack = nil
			cfg.EdgeRAMFactor = 1.0
		} else {
			cfg.RAMStack = ramStackForName(ramName, cfg.FreqHz)
			cfg.EdgeRAMFactor = 0.25
		}
	}
	rep, err := radarbridge.EvaluateFighterRadarStealth(ctx, m, cfg)
	if err != nil {
		return nil
	}
	if rep != nil && rep.RCS != nil && deltaRCSdB > 1e-6 {
		linScale := math.Pow(10.0, deltaRCSdB/10.0)
		applySector := func(b *rcs.SectorBudget) {
			b.MedianM2 *= linScale
			b.MedianDBSM += deltaRCSdB
			b.MeanM2 *= linScale
			b.MeanDBSM += deltaRCSdB
			b.PeakM2 *= linScale
			b.PeakDBSM += deltaRCSdB
		}
		applySector(&rep.RCS.Frontal)
		applySector(&rep.RCS.Beam)
		applySector(&rep.RCS.Rear)
		applySector(&rep.RCS.AllAspect)
		for i := range rep.RCS.Samples {
			rep.RCS.Samples[i].TotalM2 *= linScale
			rep.RCS.Samples[i].TotalDBSM += deltaRCSdB
		}
	}
	return rep
}

func buildLiveRCSOverlay(meshBuf *scene.MeshBuffer, hotspotDBSM []float32) *scene.AeroOverlay {
	nTris := meshBuf.TriangleCount()
	vals := make([]float32, nTris)
	if nTris == 0 || len(hotspotDBSM) == 0 {
		return &scene.AeroOverlay{Channel: scene.ChannelVorticity, Values: vals, PerPanel: true, MinVal: -50, MaxVal: 0}
	}
	for i := 0; i < nTris; i++ {
		vals[i] = hotspotDBSM[i%len(hotspotDBSM)]
	}
	// Auto-scale [MinVal, MaxVal] to [p10, p99] of the active aircraft's actual dBsm distribution
	// so both 4th-gen (+10 dBsm) and 5th-gen stealth (-55 dBsm) hot spots pop cleanly!
	sorted := make([]float64, len(hotspotDBSM))
	for i, v := range hotspotDBSM {
		sorted[i] = float64(v)
	}
	sort.Float64s(sorted)
	p10 := sorted[len(sorted)*10/100]
	p99 := sorted[min(len(sorted)-1, len(sorted)*99/100)]
	if p99-p10 < 12.0 {
		mid := 0.5 * (p10 + p99)
		p10 = mid - 6.0
		p99 = mid + 6.0
	}
	return &scene.AeroOverlay{
		Channel:  scene.ChannelVorticity, // Scalar hot-spot overlay rendered with Turbo LUT
		Values:   vals,
		PerPanel: true,
		MinVal:   float32(p10),
		MaxVal:   float32(p99),
	}
}

func defaultLiveryForRef(refID string, m *model.AircraftModel) *livery.LiverySpec {
	var presetID string
	switch strings.ToLower(strings.TrimSpace(refID)) {
	case "", "blank", "new_blank", "custom":
		return &livery.LiverySpec{
			ID:         "blank",
			Name:       "Bare Aerospace Alloy",
			BaseScheme: "bare_metal",
		}
	case "arrow-x1", "arrow_x1", "arrow", "the_arrow", "the arrow":
		liv := livery.ArrowX1Livery(refdata.ArrowFinLogoPNG())
		return &liv
	case "5thgen", "ref5_5thgen":
		presetID = "have_glass_v"
	case "ref3_f16", "f16":
		presetID = "compass_ghost"
	case "ref2_b747", "b747":
		presetID = "commercial_airline"
	case "ref1_c172", "c172", "ref4_hale", "hale":
		presetID = "nasa_flight_test"
	}
	if presetID != "" {
		if liv, ok := livery.PresetByID(presetID); ok {
			cp := liv.Clone()
			// Strip low-res per-vertex decals on default presets so wing/tail/nacelle
			// skins stay crisp; users can still add explicit decals in the Paint tab.
			cp.Decals = nil
			return &cp
		}
	}
	return &livery.LiverySpec{
		ID:         "blank",
		Name:       "Bare Aerospace Alloy",
		BaseScheme: "bare_metal",
	}
}

// ApplyLiveryPreset switches the active aircraft's exterior PBR material & decal preset live.
func (c *Controller) ApplyLiveryPreset(presetID string) {
	liv, ok := livery.PresetByID(presetID)
	if !ok {
		return
	}
	cp := liv.Clone()
	c.mu.Lock()
	c.ActiveLivery = &cp
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtyLayout)
}

// CycleComponentMaterial cycles a component role ("fuselage", "main_wing", "vstab", "hstab")
// through all 12 aerospace materials in pkg/materials.Catalog().
func (c *Controller) CycleComponentMaterial(role string) {
	cat := materials.Catalog()
	if len(cat) == 0 {
		return
	}
	c.mu.Lock()
	if c.ActiveLivery == nil {
		liv := livery.DefaultForAircraft(c.Store.Snapshot())
		c.ActiveLivery = &liv
	}
	if c.ActiveLivery.ComponentMaterials == nil {
		c.ActiveLivery.ComponentMaterials = make(map[string]string)
	}
	curID := c.ActiveLivery.ComponentMaterials[role]
	nextIdx := 0
	for i, mat := range cat {
		if mat.ID == curID {
			nextIdx = (i + 1) % len(cat)
			break
		}
	}
	nextID := cat[nextIdx].ID
	c.ActiveLivery.ComponentMaterials[role] = nextID
	if role == "vstab" {
		c.ActiveLivery.ComponentMaterials["hstab"] = nextID
		c.ActiveLivery.ComponentMaterials["vtail"] = nextID
	}
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtyLayout)
}

// AddLiveryDecal projects a procedural marking or custom Aperture PNG logo onto the active aircraft.
func (c *Controller) AddLiveryDecal(kind string) {
	m := c.Store.Snapshot()
	bbox := math3d.EmptyBBox3()
	if sc := c.Scene(); sc != nil && sc.Primary != nil {
		bbox = sc.Primary.BBox
	}
	lenX := math.Max(bbox.Max.X-bbox.Min.X, 10.0)
	midX := bbox.Min.X + 0.48*lenX
	aftX := bbox.Min.X + 0.80*lenX
	halfSpan := math.Max(m.Ref.BRef*0.5, 4.0)

	var d livery.DecalSpec
	switch kind {
	case livery.DecalStarAndBarsLowVis:
		d = livery.DecalSpec{
			ID:        "decal-star-lowvis",
			Kind:      livery.DecalStarAndBarsLowVis,
			Surface:   livery.SurfaceWingUpper,
			AnchorCAD: math3d.Vec3{X: midX + 0.6, Y: halfSpan * 0.55, Z: 0.2},
			SizeM:     [2]float64{1.2, 0.7},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 185, G: 192, B: 200, A: 255},
			Opacity:   0.88,
		}
	case livery.DecalRoundelTactical:
		d = livery.DecalSpec{
			ID:        "decal-roundel",
			Kind:      livery.DecalRoundelTactical,
			Surface:   livery.SurfaceWingUpper,
			AnchorCAD: math3d.Vec3{X: midX + 0.6, Y: halfSpan * 0.55, Z: 0.2},
			SizeM:     [2]float64{1.1, 1.1},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 70, G: 130, B: 220, A: 255},
			Opacity:   0.92,
		}
	case livery.DecalTailChevron:
		d = livery.DecalSpec{
			ID:        "decal-tail-chevron",
			Kind:      livery.DecalTailChevron,
			Surface:   livery.SurfaceTailFin,
			AnchorCAD: math3d.Vec3{X: aftX, Y: 0.0, Z: bbox.Max.Z * 0.55},
			SizeM:     [2]float64{1.4, 0.9},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 245, G: 158, B: 11, A: 255},
			Opacity:   0.95,
		}
	case livery.DecalDangerIntake:
		d = livery.DecalSpec{
			ID:        "decal-danger-intake",
			Kind:      livery.DecalDangerIntake,
			Surface:   livery.SurfaceFuselageSide,
			AnchorCAD: math3d.Vec3{X: bbox.Min.X + 0.30*lenX, Y: 0.7, Z: 0.0},
			SizeM:     [2]float64{0.9, 0.45},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 239, G: 68, B: 68, A: 255},
			Opacity:   0.95,
		}
	case livery.DecalCustomPNGLogo:
		d = livery.DecalSpec{
			ID:        "decal-aperture-logo",
			Kind:      livery.DecalCustomPNGLogo,
			Surface:   livery.SurfaceFuselageSide,
			AnchorCAD: math3d.Vec3{X: bbox.Min.X + 0.24*lenX, Y: 0.7, Z: 0.1},
			SizeM:     [2]float64{1.3, 0.8},
			MirrorLR:  true,
			Tint:      color.RGBA{R: 255, G: 255, B: 255, A: 255},
			Opacity:   0.96,
			CustomPNG: generateApertureLogoPNG(),
		}
	default:
		return
	}

	c.mu.Lock()
	if c.ActiveLivery == nil {
		liv := livery.DefaultForAircraft(m)
		c.ActiveLivery = &liv
	}
	c.ActiveLivery.Decals = append(c.ActiveLivery.Decals, d)
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtyLayout)
}

// ClearLiveryDecals removes all exterior markings/logos from the active livery.
func (c *Controller) ClearLiveryDecals() {
	c.mu.Lock()
	if c.ActiveLivery != nil {
		c.ActiveLivery.Decals = nil
	}
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtyLayout)
}

// generateApertureLogoPNG creates a crisp 128x64 transparent-background aerospace delta-wing emblem PNG.
func generateApertureLogoPNG() []byte {
	const w, h = 128, 64
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	blue := color.RGBA{R: 47, G: 129, B: 247, A: 255}
	amber := color.RGBA{R: 245, G: 158, B: 11, A: 255}
	white := color.RGBA{R: 238, G: 244, B: 250, A: 255}
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			nx := float64(x)/float64(w)*2.0 - 1.0
			ny := float64(y)/float64(h)*2.0 - 1.0
			// Sleek swept aerospace delta chevron + Mach ring
			if nx > -0.85 && nx < 0.85 {
				wingH := (0.85 - nx) * 0.45
				if math.Abs(ny) < wingH && math.Abs(ny) > wingH-0.18 {
					img.SetRGBA(x, y, blue)
				} else if math.Abs(ny) < wingH-0.22 && nx > -0.25 {
					img.SetRGBA(x, y, white)
				}
			}
			// Accent Mach stripe
			if math.Abs(ny) < 0.08 && nx > -0.75 && nx < 0.90 {
				img.SetRGBA(x, y, amber)
			}
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
