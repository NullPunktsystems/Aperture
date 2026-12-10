// Package app manages Aperture's decoupled UI application state, dirty-flag
// reactive invalidation, FrameMetrics performance telemetry, lock-free SPSC
// 6-DOF telemetry ring buffer, and AI/MCP ghost-diff approval workflow.
package app

import (
	"context"
	"fmt"
	"math"
	"sync"
	"sync/atomic"
	"time"

	"github.com/cinderflaer/aperture/pkg/blueprint/dfm"
	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/aperture/pkg/kinematics"
	"github.com/cinderflaer/aperture/pkg/livery"
	"github.com/cinderflaer/aperture/pkg/mass"
	"github.com/cinderflaer/aperture/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	radarbridge "github.com/cinderflaer/aperture/pkg/radar/bridge"
	"github.com/cinderflaer/aperture/pkg/radar/ram"
	"github.com/cinderflaer/aperture/pkg/refdata"
	"github.com/cinderflaer/aperture/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/scene"
	"github.com/cinderflaer/aperture/pkg/render/swrast"
	"github.com/cinderflaer/aperture/pkg/server"
	"github.com/cinderflaer/aperture/pkg/storage"
	"github.com/cinderflaer/aperture/pkg/structures"
	structbridge "github.com/cinderflaer/aperture/pkg/structures/bridge"
)

// EngineeringMode selects one of the 7 first-class aerospace workbench modes.
type EngineeringMode uint8

const (
	ModeCAD EngineeringMode = iota
	ModeAero
	ModeStructProp
	ModeFlightFBW
	ModeBlueprint
	ModeAIMCP
	ModeStealthRadar
	ModeEvolution
)

func (m EngineeringMode) Key() string {
	switch m {
	case ModeAero:
		return "aero"
	case ModeStructProp:
		return "struct_prop"
	case ModeFlightFBW:
		return "flight_fbw"
	case ModeBlueprint:
		return "blueprint"
	case ModeAIMCP:
		return "ai_mcp"
	case ModeStealthRadar:
		return "stealth_radar"
	case ModeEvolution:
		return "evo"
	default:
		return "cad"
	}
}

func (m EngineeringMode) Label() string {
	switch m {
	case ModeAero:
		return "2:Aero"
	case ModeStructProp:
		return "3:Struct/Prop"
	case ModeFlightFBW:
		return "4:6-DOF/FBW"
	case ModeBlueprint:
		return "5:Blueprint"
	case ModeAIMCP:
		return "6:AI/MCP"
	case ModeStealthRadar:
		return "7:Stealth/Radar"
	case ModeEvolution:
		return "8:Evo/GPU"
	default:
		return "1:CAD"
	}
}

// DirtyFlags controls zero-idle reactive frame invalidation.
type DirtyFlags uint32

const (
	DirtyNone      DirtyFlags = 0
	DirtyLayout    DirtyFlags = 1 << iota
	DirtySceneGeom
	DirtySceneAero
	DirtyCamera
	DirtyCharts
	DirtyTelemetry
	DirtyMCP
	DirtyTheme
)

// FrameMetrics records per-frame UI timing & allocation telemetry for the <4ms CI gate.
type FrameMetrics struct {
	FrameID        uint64
	LayoutNs       int64
	ChartNs        int64
	ViewportBlitNs int64
	TotalNs        int64
	DirtyFlags     DirtyFlags
	HeapAllocs     uint64
}

// TelemetryFrame is a fixed-size, pointer-free 6-DOF telemetry sample (aligned with @lead-flight #21).
type TelemetryFrame struct {
	TimeSec  float64
	Quat     [4]float64
	PosLLA   [3]float64
	VelNED   [3]float64
	Vtas     float64
	Vcas     float64
	Mach     float64
	Alpha    float64
	Beta     float64
	Nz, Ny   float64
	P, Q, R  float64
	Controls [model.NumControlSlots]float64
	Thrust   float64
	Mass     float64
	CG       [3]float64
	Flags    uint32
}

// TelemetryRing is a wait-free Single-Producer Single-Consumer circular buffer.
type TelemetryRing struct {
	buf   []TelemetryFrame
	mask  uint64
	_pad0 [56]byte
	head  atomic.Uint64
	_pad1 [56]byte
	tail  atomic.Uint64
}

// NewTelemetryRing allocates a ring buffer with power-of-two capacity (default 4096).
func NewTelemetryRing(pow2Cap int) *TelemetryRing {
	capN := 4096
	if pow2Cap >= 16 && (pow2Cap&(pow2Cap-1)) == 0 {
		capN = pow2Cap
	}
	return &TelemetryRing{
		buf:  make([]TelemetryFrame, capN),
		mask: uint64(capN - 1),
	}
}

// Push writes a frame from the 6-DOF producer goroutine without blocking.
// Returns false if the ring is full (oldest unread frames preserved).
func (r *TelemetryRing) Push(f TelemetryFrame) bool {
	h := r.head.Load()
	t := r.tail.Load()
	if h-t > r.mask {
		return false
	}
	r.buf[h&r.mask] = f
	r.head.Store(h + 1)
	return true
}

// Pop reads the next available frame from the UI consumer goroutine.
func (r *TelemetryRing) Pop() (TelemetryFrame, bool) {
	t := r.tail.Load()
	h := r.head.Load()
	if t == h {
		return TelemetryFrame{}, false
	}
	f := r.buf[t&r.mask]
	r.tail.Store(t + 1)
	return f, true
}

// ProposalStatus tracks an AI/MCP proposed parameter diff.
type ProposalStatus string

const (
	ProposalPending  ProposalStatus = "pending"
	ProposalAccepted ProposalStatus = "accepted"
	ProposalRejected ProposalStatus = "rejected"
)

// Proposal represents an AI-proposed change rendered as a 3D ghost diff until approved.
type Proposal struct {
	ID        string
	BaseRev   model.RevisionID
	Rationale string
	DeltaNote string
	Cmd       model.Command
	Candidate *model.AircraftModel
	Status    ProposalStatus
	CreatedAt time.Time
}

// ActivityEntry logs MCP / Solver / Blueprint events for the IDE feed.
type ActivityEntry struct {
	Time    time.Time
	Source  string
	Message string
}

// DFMFinding represents one manufacturing rule finding for Blueprint Studio 2D<->3D sync.
type DFMFinding struct {
	RuleID   string
	Severity string // "BLOCK" | "WARN"
	PartName string
	Message  string
	Anchor3D math3d.Vec3
}

// Controller owns Aperture's immutable model store, scene snapshot, and UI state.
type Controller struct {
	Store          *model.Store
	Ring           *TelemetryRing
	Mode           EngineeringMode
	Camera         camera.State
	Shading        swrast.ShadingMode
	Colormap       string
	QuadView       bool
	SliceActive    bool
	SliceX         float32
	ShowRCSOverlay            bool
	ShowMachCone              bool
	ShowBuildabilityHighlight atomic.Bool
	IPCSocketPath             string

	// Minecraft-style decoupled client-server session (integrated localhost or remote enterprise)
	ServerClient *server.Client
	ServerLabel  string
	OnlineUsers  int

	// Active 3D viewport render backend label shown in the bottom status bar
	RenderBackendLabel string

	dirty         atomic.Uint32
	sceneVersion  atomic.Uint64
	allowHumanMCP atomic.Bool
	lastMetrics   atomic.Pointer[FrameMetrics]
	sceneSnap    atomic.Pointer[scene.Scene]
	onInvalidate func()

	mu             sync.RWMutex
	ActiveRefID    string
	AeroMach       float64
	AeroChartKind  int // 0=CL vs Alpha, 1=Drag Polar, 2=Spanload Cl(y)
	PropPLA        float64
	PropAltM       float64
	RadarBand      ram.Band
	RadarRAMName   string
	LiveMass       mass.InertiaState
	LiveAero       LiveAeroState
	LiveProp       LivePropState
	LiveVn         structures.VnEnvelope
	LiveStruct     *structbridge.AircraftStructuresReport
	LiveFlight     LiveFlightState
	LiveBlueprint    LiveBlueprintState
	LiveBuildability dfm.BuildabilityReport
	LiveRadar        *radarbridge.FighterEvalReport
	ActiveLivery   *livery.LiverySpec
	LiveEvo        LiveEvoState
	LiveCompete    LiveCompeteState
	LatestTelem    TelemetryFrame
	TelemHistory   []TelemetryFrame
	Proposals      []*Proposal
	Activity       []ActivityEntry
	DFMFindings    []DFMFinding
	AutoApproveMCP bool
	SelectedComp   uint32

	// Optional IPC-triggered UI actions applied on the next Gio frame
	PendingTheme string // "dark" | "light" | ""
	PendingUnits bool

	// Modern 5-workspace sub-tab & interactive animation state
	AnalyzeSubTab  int // 0=Aerodynamics, 1=Propulsion, 2=Structures & FSI, 3=Stealth & Radar
	ExportSubTab   int // 0=Blueprints, 1=DFM & TDP, 2=Requirements & PLM, 3=AI / MCP
	Animating      bool
	CompactModel   bool // Auto-enabled when window width < 1240dp (2-column Flyout layout)
	HideSidePanels bool // Optional user toggle to expand 3D viewport to 100% canvas

	// Desktop IDE 4-zone dock visibility & active center document tab
	ShowLeftDock   bool
	ShowBottomDock bool
	ShowRightDock  bool
	ShowLoopEditor bool
	MirrorMode     bool
	SnapMode       bool
	ActiveTool     string // "select"
	ActiveDocTab   int

	// Live Moving-Part deflection state (wired directly to pkg/kinematics)
	LiveRig         *kinematics.RigState
	LiveKinDeltas   kinematics.PhysicsDeltas
	LiveClashes     []kinematics.ClashReport
	GearDeploy01    float64 // 0=retracted, 1=deployed
	FlapDeg         float64 // 0..40 deg
	AileronDeg      float64 // -25..+25 deg
	ElevatorDeg     float64 // -25..+25 deg
	RudderDeg       float64 // -30..+30 deg
	BayDoorDeg      float64 // 0..95 deg
	CanopyDeg       float64 // 0..48 deg
	TVCPitchDeg     float64 // -20..+20 deg
	ActiveStation   int     // Selected fuselage station index for 2D/3D cross-section loop
	ActiveGizmoAxis int     // -1=none, 0=X, 1=Y, 2=Z

	// Live 3D Hardware Packaging, Built-Up Mass/CG & Aero-Propulsive Coupling (pkg/hardware)
	LiveHardware       *hardware.HardwareLayout
	LiveHWPack         hardware.PackagingReport
	LiveHWMass         hardware.BuiltUpMassReport
	LiveHWDeltas       hardware.CoupledAeroPropDeltas
	SelectedHardwareID string
	FuelFraction       float64
	baseHWCGX          float64
	baseHWCGValid      bool

	// Active project & zero-knowledge encrypted vault state (project.go).
	// Raw passwords are NEVER stored as Go heap strings — only inside off-heap PROT_NONE SecretBuf.
	ProjectPath      string
	ProjectName      string
	RemoteVaultID    string
	RemoteVaultRev   int64
	projectEncrypted atomic.Bool
	showStartScreen  atomic.Bool
	showLockModal    atomic.Bool
	vaultSecret      *storage.SecretBuf

	// Non-blocking debounced background physics solver state (async.go)
	bgMu        sync.Mutex
	bgTimer     *time.Timer
	bgCancel    context.CancelFunc
	bgSeq       atomic.Uint64
	bgComputing atomic.Bool
}

// NewController initializes the IDE controller with Ref-3 F-16 loaded from pkg/refdata
// and runs live pkg/geom meshing, L0/L2/highspeed aero, propulsion, structures,
// 6-DOF/FBW trim & eigenmodes, coupled Blueprint TDP, and Radar/Stealth evaluation.
func NewController(onInvalidate func()) (*Controller, error) {
	initial, err := refdata.Ref3F16()
	if err != nil {
		initial = defaultDemoAircraft()
	}
	store, err := model.NewStore(initial)
	if err != nil {
		return nil, err
	}
	c := &Controller{
		Store:        store,
		ActiveRefID:  "ref3_f16",
		AeroMach:     0.85,
		PropPLA:      1.0,
		PropAltM:     0.0,
		RadarBand:    ram.BandX,
		RadarRAMName: "PEC",
		Ring:         NewTelemetryRing(4096),
		Mode:         ModeCAD,
		Camera:       camera.DefaultIso(),
		Shading:      swrast.ShadingMatte,
		Colormap:     "coolwarm",
		SliceX:       6.0,
		ShowMachCone: false,
		ServerLabel:     "Local Integrated",
		OnlineUsers:     1,
		ActiveLivery:    defaultLiveryForRef("ref3_f16", initial),
		LiveRig:         kinematics.DefaultRigForModel(initial),
		LiveHardware:    hardware.DefaultLayoutForModel(initial),
		FuelFraction:    1.0,
		ActiveGizmoAxis: -1,
		ShowLeftDock:    false,
		ShowBottomDock:  false,
		ShowRightDock:   true,
		ShowLoopEditor:  false,
		MirrorMode:      true,
		SnapMode:        true,
		ActiveTool:      "select",
		onInvalidate:    onInvalidate,
	}
	c.ShowBuildabilityHighlight.Store(true)
	c.LogConsole("SYS", "Aperture IDE initialized (%s)", initial.Meta.Name)
	c.InitEvoDefaults()
	c.RefreshLivePhysics(context.Background())
	c.Camera.FitBBox(c.Scene().Primary.BBox)
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCamera)
	return c, nil
}

// MarkDirty sets dirty bits and notifies Gio to schedule a frame.
func (c *Controller) MarkDirty(flags DirtyFlags) {
	if flags == DirtyNone {
		return
	}
	c.dirty.Or(uint32(flags))
	if c.onInvalidate != nil {
		c.onInvalidate()
	}
}

// ConsumeDirty atomically reads and clears the dirty bitmask.
func (c *Controller) ConsumeDirty() DirtyFlags {
	return DirtyFlags(c.dirty.Swap(0))
}

// SceneVersion returns the monotonically increasing 3D scene version for viewport caching.
func (c *Controller) SceneVersion() uint64 {
	return c.sceneVersion.Load()
}

// SetAllowHumanMCP enables or disables external MCP human-interaction input injection.
func (c *Controller) SetAllowHumanMCP(allow bool) {
	c.allowHumanMCP.Store(allow)
}

// AllowHumanMCP reports whether external MCP human-interaction input injection is enabled.
func (c *Controller) AllowHumanMCP() bool {
	return c.allowHumanMCP.Load()
}

// RecordMetrics stores the latest frame timing snapshot.
func (c *Controller) RecordMetrics(m FrameMetrics) {
	cp := m
	c.lastMetrics.Store(&cp)
}

// LastMetrics returns the most recent FrameMetrics snapshot.
func (c *Controller) LastMetrics() FrameMetrics {
	if p := c.lastMetrics.Load(); p != nil {
		return *p
	}
	return FrameMetrics{}
}

// Scene returns the latest immutable 3D scene snapshot.
func (c *Controller) Scene() *scene.Scene {
	return c.sceneSnap.Load()
}

// SetActiveDocTab updates the active top-level document tab index in a concurrency-safe manner.
func (c *Controller) SetActiveDocTab(idx int) {
	c.mu.Lock()
	c.ActiveDocTab = idx
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// GetActiveDocTab returns the active top-level document tab index in a concurrency-safe manner.
func (c *Controller) GetActiveDocTab() int {
	c.mu.RLock()
	v := c.ActiveDocTab
	c.mu.RUnlock()
	return v
}

// ActiveFuselageIndex returns the index of the currently selected fuselage,
// or 0 if any fuselage exists in m, or -1 if the aircraft has no fuselages.
func (c *Controller) ActiveFuselageIndex(m *model.AircraftModel) int {
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return -1
	}
	if sel := int(c.SelectedComp); sel >= 1 && sel <= len(m.Geometry.Fuselages) {
		return sel - 1
	}
	return 0
}

// SetLoopEditorOpen opens or closes the left-docked 2D Cross-Section Loop Editor
// and refreshes the 3D scene so the glowing magenta station ring stays in sync.
func (c *Controller) SetLoopEditorOpen(open bool) {
	c.ShowLoopEditor = open
	if open {
		c.ShowLeftDock = false
		cur := c.Store.Snapshot()
		if len(cur.Geometry.Fuselages) > 0 {
			fIdx := c.ActiveFuselageIndex(cur)
			if fIdx >= 0 {
				c.SelectedComp = uint32(fIdx + 1)
				c.SelectedHardwareID = ""
				nSta := len(cur.Geometry.Fuselages[fIdx].Sections)
				if nSta >= 3 && (c.ActiveStation <= 0 || c.ActiveStation >= nSta-1) {
					c.ActiveStation = nSta / 2
				} else if nSta > 0 && (c.ActiveStation < 0 || c.ActiveStation >= nSta) {
					c.ActiveStation = nSta / 2
				}
			}
		}
	}
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// ToggleLoopEditor toggles the interactive 2D Cross-Section Loop Editor.
func (c *Controller) ToggleLoopEditor() {
	c.SetLoopEditorOpen(!c.ShowLoopEditor)
}

// CommitEdit applies a reversible model.Command to Store and refreshes all live physics.
func (c *Controller) CommitEdit(cmd model.Command) error {
	if _, _, err := c.Store.Commit(cmd); err != nil {
		return err
	}
	c.mu.Lock()
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "CAD",
		Message: cmd.Description(),
	})
	c.mu.Unlock()
	c.InitEvoDefaults()
	c.RefreshLivePhysics(context.Background())
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCharts)
	return nil
}

// Undo reverts the last committed model mutation and refreshes live physics.
func (c *Controller) Undo() error {
	if _, err := c.Store.Undo(); err != nil {
		return err
	}
	c.InitEvoDefaults()
	c.RefreshLivePhysics(context.Background())
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCharts)
	return nil
}

// Redo reapplies the last undone model mutation and refreshes live physics.
func (c *Controller) Redo() error {
	if _, err := c.Store.Redo(); err != nil {
		return err
	}
	c.InitEvoDefaults()
	c.RefreshLivePhysics(context.Background())
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCharts)
	return nil
}

// RebuildScene constructs a fresh immutable 3D Scene from the active AircraftModel
// via live pkg/geom meshing, live L2 VLM Cp overlay, and any pending AI ghost proposal.
func (c *Controller) RebuildScene() {
	cur := c.Store.Snapshot()
	meshBuf := BuildLiveGeomMesh(cur)

	c.mu.RLock()
	var ghost *scene.MeshBuffer
	for i := len(c.Proposals) - 1; i >= 0; i-- {
		if c.Proposals[i].Status == ProposalPending && c.Proposals[i].Candidate != nil {
			ghost = BuildLiveGeomMesh(c.Proposals[i].Candidate)
			break
		}
	}
	sel := c.SelectedComp
	aeroSt := c.LiveAero
	massSt := c.LiveMass
	hwMass := c.LiveHWMass
	var hwLayout *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwLayout = c.LiveHardware.Clone()
	}
	clashSet := make(map[string]bool, len(c.LiveHWPack.ClashIDs))
	for k, v := range c.LiveHWPack.ClashIDs {
		clashSet[k] = v
	}
	radarRep := c.LiveRadar
	showRCS := c.ShowRCSOverlay
	showCone := c.ShowMachCone
	var failingIDs []string
	if c.ShowBuildabilityHighlight.Load() && len(c.LiveBuildability.FailingComponentIDs) > 0 {
		failingIDs = append([]string(nil), c.LiveBuildability.FailingComponentIDs...)
	}
	var liv *livery.LiverySpec
	if c.ActiveLivery != nil {
		cp := c.ActiveLivery.Clone()
		liv = &cp
	}
	c.mu.RUnlock()

	var overlay *scene.AeroOverlay
	if showRCS && radarRep != nil && radarRep.RCS != nil && len(radarRep.RCS.FacetHotspotDBSM) > 0 {
		overlay = buildLiveRCSOverlay(meshBuf, radarRep.RCS.FacetHotspotDBSM)
	} else {
		overlay = buildLiveAeroOverlay(meshBuf, cur, aeroSt)
	}

	var cones []scene.MachCone
	if showCone {
		mCone := aeroSt.Mach
		if mCone <= 1.05 {
			mCone = 1.6
		}
		noseX := float32(meshBuf.BBox.Min.X)
		length := float32(math.Max(meshBuf.BBox.Max.X-meshBuf.BBox.Min.X, 12.0))
		cones = []scene.MachCone{{
			Apex:      [3]float32{noseX, 0, 0},
			Axis:      [3]float32{1, 0, 0},
			HalfAngle: float32(math.Asin(1.0 / mCone)),
			Length:    length,
		}}
	}

	// Sync moving-parts kinematics rig and build articulated 3D meshes
	movingMeshes := c.buildMovingPartSceneMeshes(cur)

	// Build 3D hardware cutaway meshes (internal & external, with clash crimson highlight)
	hwMeshes := buildHardwareSceneMeshes(hwLayout, clashSet)

	// Build 3D XYZ Translation Gizmo + Active Cross-Section Loop + Wing Control-Point Handles
	var gizmo *scene.GizmoState
	var activeLoop []math3d.Vec3
	var ctrlPts []math3d.Vec3
	if c.ActiveWorkspace() == WorkspaceModel {
		nFus := len(cur.Geometry.Fuselages)
		if c.ShowLoopEditor && nFus > 0 {
			fIdx := c.ActiveFuselageIndex(cur)
			f := cur.Geometry.Fuselages[fIdx]
			if len(f.Sections) > 0 {
				sIdx := c.ActiveStation
				if sIdx < 0 || sIdx >= len(f.Sections) {
					sIdx = len(f.Sections) / 2
				}
				sec := f.Sections[sIdx]
				gizmo = &scene.GizmoState{
					Visible:    true,
					Origin:     math3d.Vec3{X: f.OriginCAD.X + sec.StationX, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + sec.CenterZ},
					ActiveAxis: c.ActiveGizmoAxis,
				}
				activeLoop = scene.BuildFuselageStationLoop(f, sIdx, 36)
			}
		} else if sel > 0 {
			if int(sel) <= nFus {
				f := cur.Geometry.Fuselages[sel-1]
				origin := f.OriginCAD
				if len(f.Sections) > 0 {
					mid := f.Sections[len(f.Sections)/2]
					origin = math3d.Vec3{X: f.OriginCAD.X + mid.StationX, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + mid.CenterZ}
				}
				gizmo = &scene.GizmoState{
					Visible:    true,
					Origin:     origin,
					ActiveAxis: c.ActiveGizmoAxis,
				}
				if len(f.Sections) > 0 {
					sIdx := c.ActiveStation
					if sIdx < 0 || sIdx >= len(f.Sections) {
						sIdx = len(f.Sections) / 2
					}
					activeLoop = scene.BuildFuselageStationLoop(f, sIdx, 36)
				}
			} else if wIdx := int(sel) - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
				w := cur.Geometry.Wings[wIdx]
				gizmo = &scene.GizmoState{
					Visible:    true,
					Origin:     w.OriginCAD,
					ActiveAxis: c.ActiveGizmoAxis,
				}
				if len(w.Sections) >= 2 {
					s0 := w.Sections[0]
					sN := w.Sections[len(w.Sections)-1]
					dy := sN.SpanY
					dx := dy * math.Tan(s0.SweepRad)
					dz := dy * math.Tan(sN.Dihedral)
					leRoot := w.OriginCAD
					teRoot := math3d.Vec3{X: leRoot.X + s0.Chord, Y: leRoot.Y, Z: leRoot.Z}
					leTip := math3d.Vec3{X: leRoot.X + dx, Y: leRoot.Y + dy, Z: leRoot.Z + dz}
					teTip := math3d.Vec3{X: leTip.X + sN.Chord, Y: leTip.Y, Z: leTip.Z}
					ctrlPts = []math3d.Vec3{leRoot, teRoot, leTip, teTip}
				}
			}
		}
	}

	sc := &scene.Scene{
		Primary:             meshBuf,
		Ghost:               ghost,
		MovingParts:         movingMeshes,
		HardwareParts:       hwMeshes,
		Gizmo:               gizmo,
		ActiveLoop:          activeLoop,
		ControlPoints:       ctrlPts,
		Aero:                overlay,
		MachCones:           cones,
		Markers:             buildLiveMarkers(cur, massSt, hwMass, aeroSt),
		Livery:              liv,
		CompNames:           scene.BuildComponentNames(cur),
		FailingComponentIDs: failingIDs,
		FailingComps:        scene.BuildFailingCompMap(cur, failingIDs),
		SelectedComp:        sel,
	}
	c.sceneSnap.Store(sc)
	c.sceneVersion.Add(1)
	c.MarkDirty(DirtySceneGeom | DirtySceneAero)
}

// ProposeDiff queues an AI/MCP diff for ghost-preview approval (or commits if AutoApproveMCP).
func (c *Controller) ProposeDiff(id, rationale, deltaNote string, cmd model.Command) (*Proposal, error) {
	cur := c.Store.Snapshot()
	cand, _, err := cmd.Apply(cur)
	if err != nil {
		return nil, err
	}
	prop := &Proposal{
		ID:        id,
		BaseRev:   cur.Revision,
		Rationale: rationale,
		DeltaNote: deltaNote,
		Cmd:       cmd,
		Candidate: cand,
		Status:    ProposalPending,
		CreatedAt: time.Now(),
	}
	c.mu.Lock()
	c.Proposals = append(c.Proposals, prop)
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "MCP",
		Message: fmt.Sprintf("Proposed %s: %s", id, rationale),
	})
	auto := c.AutoApproveMCP
	c.mu.Unlock()

	if auto {
		if err := c.DecideProposal(id, true); err != nil {
			return prop, err
		}
		return prop, nil
	}
	c.RebuildScene()
	c.MarkDirty(DirtyMCP)
	return prop, nil
}

// DecideProposal accepts (atomic undo checkpoint) or rejects a pending MCP proposal.
func (c *Controller) DecideProposal(id string, accept bool) error {
	c.mu.Lock()
	var target *Proposal
	for _, p := range c.Proposals {
		if p.ID == id && p.Status == ProposalPending {
			target = p
			break
		}
	}
	c.mu.Unlock()
	if target == nil {
		return fmt.Errorf("proposal %q not found or already decided", id)
	}
	if accept {
		if _, _, err := c.Store.Commit(target.Cmd); err != nil {
			return err
		}
		c.mu.Lock()
		target.Status = ProposalAccepted
		c.Activity = append(c.Activity, ActivityEntry{
			Time: time.Now(), Source: "USER",
			Message: fmt.Sprintf("Accepted %s -> %s", id, c.Store.Snapshot().Revision),
		})
		c.mu.Unlock()
		c.InitEvoDefaults()
	c.RefreshLivePhysics(context.Background())
	} else {
		c.mu.Lock()
		target.Status = ProposalRejected
		c.Activity = append(c.Activity, ActivityEntry{
			Time: time.Now(), Source: "USER",
			Message: fmt.Sprintf("Rejected %s", id),
		})
		c.mu.Unlock()
		c.RebuildScene()
	}
	c.MarkDirty(DirtyMCP | DirtySceneGeom | DirtyCharts)
	return nil
}

// DrainTelemetry drains new 6-DOF frames from the lock-free ring buffer.
func (c *Controller) DrainTelemetry() int {
	count := 0
	for {
		f, ok := c.Ring.Pop()
		if !ok {
			break
		}
		c.mu.Lock()
		c.LatestTelem = f
		// Reset history on time-reversal (e.g. transitioning from pre-seeded trim preview
		// to live Play / maneuver playback) so TelemetryStrip timestamps stay strictly monotonic.
		if len(c.TelemHistory) > 0 && f.TimeSec <= c.TelemHistory[len(c.TelemHistory)-1].TimeSec {
			c.TelemHistory = c.TelemHistory[:0]
		}
		c.TelemHistory = append(c.TelemHistory, f)
		if len(c.TelemHistory) > 2000 {
			c.TelemHistory = c.TelemHistory[len(c.TelemHistory)-2000:]
		}
		c.mu.Unlock()
		count++
	}
	if count > 0 {
		c.MarkDirty(DirtyTelemetry | DirtyCharts)
	}
	return count
}

// FocusPoint aims the 3D CAD camera at a 3D point (e.g. from a Blueprint Studio DFM finding).
func (c *Controller) FocusPoint(pt math3d.Vec3) {
	c.Camera.Target = pt
	c.Camera.Distance = 4.5
	c.MarkDirty(DirtyCamera)
}

// LogConsole appends a timestamped line to the IDE console ring buffer (max 200 entries).
func (c *Controller) LogConsole(source, format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	c.mu.Lock()
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  source,
		Message: msg,
	})
	if len(c.Activity) > 200 {
		c.Activity = c.Activity[len(c.Activity)-200:]
	}
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// ClearConsole clears all lines from the IDE console ring buffer.
func (c *Controller) ClearConsole() {
	c.mu.Lock()
	c.Activity = nil
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// ConsoleSnapshot returns a thread-safe copy of the IDE console ring buffer.
func (c *Controller) ConsoleSnapshot() []ActivityEntry {
	c.mu.RLock()
	out := append([]ActivityEntry(nil), c.Activity...)
	c.mu.RUnlock()
	return out
}

// SelectedComponentLabel returns a concise label for the currently selected 3D component.
func (c *Controller) SelectedComponentLabel() string {
	m := c.Store.Snapshot()
	sel := int(c.SelectedComp)
	if sel <= 0 {
		return "Aircraft: " + c.ActiveAircraftShortName()
	}
	nFus := len(m.Geometry.Fuselages)
	if sel <= nFus {
		return "Fuselage: " + m.Geometry.Fuselages[sel-1].Name
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		return "Wing: " + m.Geometry.Wings[wIdx].Name
	}
	return "Aircraft: " + c.ActiveAircraftShortName()
}

// AddWingPrimitive appends a new wing/tail/canard primitive with full undo support.
func (c *Controller) AddWingPrimitive(role, name string, span, cRoot, cTip, sweepRad, dihedralRad float64, sym bool, orig math3d.Vec3) {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Wings) + 1
	newWing := model.WingSpec{
		ID:        fmt.Sprintf("%s-%d", role, idx),
		Name:      fmt.Sprintf("%s %d", name, idx),
		Role:      role,
		Symmetric: sym,
		OriginCAD: orig,
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: cRoot, SweepRad: sweepRad, Dihedral: dihedralRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: span, Chord: cTip, SweepRad: sweepRad, Dihedral: dihedralRad, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-wing-%d", idx),
		Desc:  "Add " + newWing.Name,
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = append(m.Geometry.Wings, newWing)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) > 0 {
				m.Geometry.Wings = m.Geometry.Wings[:len(m.Geometry.Wings)-1]
			}
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err == nil {
		m := c.Store.Snapshot()
		c.SelectedHardwareID = ""
		c.SelectedComp = uint32(len(m.Geometry.Fuselages) + len(m.Geometry.Wings))
		c.RebuildScene()
		c.LogConsole("CAD", "Added %s (%s)", newWing.Name, role)
	}
}

// AddFuselagePrimitive appends a new fuselage pod primitive with full undo support.
func (c *Controller) AddFuselagePrimitive() {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	newFus := model.FuselageSpec{
		ID:   fmt.Sprintf("pod-%d", idx),
		Name: fmt.Sprintf("Body %d", idx),
		Sections: []model.FuselageSection{
			{StationX: 4.0, Width: 0.06, Height: 0.06, CenterZ: -0.65, Shape: "point"},
			{StationX: 5.2, Width: 0.55, Height: 0.55, CenterZ: -0.65, Shape: "ellipse"},
			{StationX: 8.5, Width: 0.55, Height: 0.55, CenterZ: -0.65, Shape: "ellipse"},
			{StationX: 10.0, Width: 0.06, Height: 0.06, CenterZ: -0.65, Shape: "point"},
		},
	}
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-fus-%d", idx),
		Desc:  "Add " + newFus.Name,
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, newFus)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Fuselages) > 0 {
				m.Geometry.Fuselages = m.Geometry.Fuselages[:len(m.Geometry.Fuselages)-1]
			}
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err == nil {
		m := c.Store.Snapshot()
		c.SelectedHardwareID = ""
		c.SelectedComp = uint32(len(m.Geometry.Fuselages))
		c.RebuildScene()
		c.LogConsole("CAD", "Added %s", newFus.Name)
	}
}

// DeleteSelectedComponent removes the currently selected fuselage or wing via an
// undoable FuncCommand (supporting Ctrl+Z), clears SelectedComp, and rebuilds the scene.
func (c *Controller) DeleteSelectedComponent() bool {
	sel := int(c.SelectedComp)
	if sel <= 0 {
		return false
	}
	cur := c.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)
	if sel <= nFus {
		fIdx := sel - 1
		removed := cur.Geometry.Fuselages[fIdx]
		removed.Sections = append([]model.FuselageSection(nil), removed.Sections...)
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("del-fus-%s-%d", removed.ID, fIdx),
			Desc:  "Delete " + removed.Name,
			Paths: []string{"geometry.fuselages"},
			DoFn: func(m *model.AircraftModel) error {
				if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages = append(m.Geometry.Fuselages[:fIdx], m.Geometry.Fuselages[fIdx+1:]...)
				}
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				restored := removed
				restored.Sections = append([]model.FuselageSection(nil), removed.Sections...)
				idx := fIdx
				if idx < 0 {
					idx = 0
				}
				if idx > len(m.Geometry.Fuselages) {
					idx = len(m.Geometry.Fuselages)
				}
				m.Geometry.Fuselages = append(m.Geometry.Fuselages, model.FuselageSpec{})
				copy(m.Geometry.Fuselages[idx+1:], m.Geometry.Fuselages[idx:])
				m.Geometry.Fuselages[idx] = restored
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err == nil {
			c.SelectedComp = 0
			c.ActiveGizmoAxis = -1
			c.RebuildScene()
			c.LogConsole("CAD", "Deleted %s", removed.Name)
			return true
		}
		return false
	}

	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	removed := cur.Geometry.Wings[wIdx]
	removed.Sections = append([]model.WingSection(nil), removed.Sections...)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("del-wing-%s-%d", removed.ID, wIdx),
		Desc:  "Delete " + removed.Name,
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings = append(m.Geometry.Wings[:wIdx], m.Geometry.Wings[wIdx+1:]...)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			restored := removed
			restored.Sections = append([]model.WingSection(nil), removed.Sections...)
			idx := wIdx
			if idx < 0 {
				idx = 0
			}
			if idx > len(m.Geometry.Wings) {
				idx = len(m.Geometry.Wings)
			}
			m.Geometry.Wings = append(m.Geometry.Wings, model.WingSpec{})
			copy(m.Geometry.Wings[idx+1:], m.Geometry.Wings[idx:])
			m.Geometry.Wings[idx] = restored
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err == nil {
		c.SelectedComp = 0
		c.ActiveGizmoAxis = -1
		c.RebuildScene()
		c.LogConsole("CAD", "Deleted %s", removed.Name)
		return true
	}
	return false
}

func defaultDemoAircraft() *model.AircraftModel {
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{
			ID:             "aperture-ref3-f16",
			Name:           "Aperture Ref-3 Supersonic Fighter",
			Classification: "fighter",
		},
		Ref: model.ReferenceGeom{
			SRef:   27.87,
			BRef:   9.45,
			CRef:   3.45,
			MRCCAD: math3d.Vec3{X: 7.2, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "fuse-main", Name: "Main Fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.08, Height: 0.08, Shape: "point"},
					{StationX: 2.4, Width: 1.15, Height: 1.05, Shape: "ellipse"},
					{StationX: 5.5, Width: 1.55, Height: 1.45, Shape: "superellipse"},
					{StationX: 11.2, Width: 1.50, Height: 1.35, Shape: "ellipse"},
					{StationX: 14.8, Width: 0.95, Height: 0.95, Shape: "ellipse"},
				},
			}},
			Wings: []model.WingSpec{
				{
					ID: "wing-main", Name: "Main Wing", Role: "main_wing", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 5.4, Y: 0.65, Z: 0.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 4.95, SweepRad: 0.698, Airfoil: model.AirfoilSpec{Type: "naca6", Code: "64A204"}},
						{SpanY: 4.10, Chord: 1.15, SweepRad: 0.698, Airfoil: model.AirfoilSpec{Type: "naca6", Code: "64A204"}},
					},
				},
				{
					ID: "hstab", Name: "All-Moving Stabilator", Role: "hstab", Symmetric: true,
					OriginCAD: math3d.Vec3{X: 11.4, Y: 0.60, Z: -0.05},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 2.25, SweepRad: 0.698},
						{SpanY: 2.20, Chord: 0.85, SweepRad: 0.698},
					},
				},
			},
		},
		Structure: model.StructureSpec{
			NLimitPos: 9.0, NLimitNeg: -3.0, SafetyFactor: 1.5,
			FrontSparFrac: 0.15, RearSparFrac: 0.65, MaterialSpec: "AMS-4045 (7075-T6)",
		},
		FCS: model.FCSSpec{Architecture: "fbw_ndi"},
	}
	_ = m.Finalize()
	return m
}
