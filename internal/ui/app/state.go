// Package app manages Aperture's decoupled UI application state, dirty-flag
// reactive invalidation, FrameMetrics performance telemetry, lock-free SPSC
// 6-DOF telemetry ring buffer, and AI/MCP ghost-diff approval workflow.
package app

import (
	"context"
	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appkit"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
	"image"
	"strings"
	"sync"
	"sync/atomic"
	"time"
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
		return "7:Observables"
	case ModeEvolution:
		return "8:Evo/GPU"
	default:
		return "1:CAD"
	}
}

// DirtyFlags controls zero-idle reactive frame invalidation.
type DirtyFlags uint32

const (
	DirtyNone   DirtyFlags = 0
	DirtyLayout DirtyFlags = 1 << iota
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

type editKind uint8

const (
	editKindModel editKind = iota
	editKindHardware
	editKindCombined
	editKindB5
)

type editRecord struct {
	kind      editKind
	desc      string
	hwBefore  *hardware.HardwareLayout
	hwAfter   *hardware.HardwareLayout
	selBefore string
	selAfter  string
	beforeRev uint64
	afterRev  uint64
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
	Store                     *model.Store
	Ring                      *TelemetryRing
	Mode                      EngineeringMode
	Camera                    camera.State
	Shading                   swrast.ShadingMode
	ViewportShading           gpuvk.ViewportShadingMode
	Colormap                  string
	QuadView                  bool
	SliceActive               bool
	SliceX                    float32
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
	// Optional launch-flag custom hardware overrides (-gpu-name / -gpu-vram)
	CustomGPUName   string
	CustomGPUVRAMGB int

	dirty         atomic.Uint32
	sceneVersion  atomic.Uint64
	geomVersion   atomic.Uint64
	allowHumanMCP atomic.Bool
	liveRTSamples atomic.Int32
	liveRTHasGPU  atomic.Bool
	lastMetrics   atomic.Pointer[FrameMetrics]
	sceneSnap     atomic.Pointer[scene.Scene]
	onInvalidate  func()

	mu               sync.RWMutex
	ActiveRefID      string
	AeroMach         float64
	AeroAltM         float64
	AeroChartKind    int // 0=CL vs Alpha, 1=Drag Polar, 2=Spanload Cl(y)
	PropPLA          float64
	PropAltM         float64
	researchObservablesState
	LiveMass         mass.InertiaState
	LiveAero         LiveAeroState
	LiveProp         LivePropState
	LiveVn           structures.VnEnvelope
	LiveStruct       *structbridge.AircraftStructuresReport
	LiveFlight       LiveFlightState
	LiveBlueprint    LiveBlueprintState
	LiveBuildability dfm.BuildabilityReport
	ActiveLivery     *livery.LiverySpec
	LiveEvo          LiveEvoState
	LiveCompete      LiveCompeteState
	LatestTelem      TelemetryFrame
	TelemHistory     []TelemetryFrame
	Proposals        []*Proposal
	Activity         []ActivityEntry
	DFMFindings      []DFMFinding
	AutoApproveMCP      bool
	SelectedComp        uint32
	multiSel            appkit.MultiSelection
	SelectedControlID   string

	// Optional IPC-triggered UI actions applied on the next Gio frame
	PendingTheme string // "dark" | "light" | ""

	// Data-driven Nullpunkt runtime (manifest, CommandBus, Keymap, context-aware chrome).
	Runtime      *appkit.Runtime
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
	ActiveTool     string // "select" | "move" | "scale" | "rotate"
	GizmoMode      scene.GizmoMode
	ActiveDocTab   int

	// Live Moving-Part deflection state (wired directly to pkg/kinematics)
	LiveRig           *kinematics.RigState
	ControlMixer      *kinematics.ControlMixer
	LiveFlyActive     bool
	LiveFly           LiveFlySession
	LiveKinDeltas     kinematics.PhysicsDeltas
	LiveClashes       []kinematics.ClashReport
	GearDeploy01      float64 // 0=retracted, 1=deployed
	FlapDeg           float64 // 0..40 deg
	AileronDeg        float64 // -25..+25 deg
	ElevatorDeg       float64 // -25..+25 deg
	RudderDeg         float64 // -30..+30 deg
	BayDoorDeg        float64 // 0..95 deg
	CanopyDeg         float64 // 0..48 deg
	TVCPitchDeg       float64 // -20..+20 deg
	RotorSpinDeg      float64 // 0..360 deg spinning turbine/fan rotor phase
	ActiveStation     int     // Selected fuselage station index for 2D/3D cross-section loop
	ActiveWingStation int     // Selected wing spanwise station index
	activeGizmoAxis   int     // -1=none, 0=X, 1=Y, 2=Z (guarded by c.mu)
	ActiveCSEVert     int     // Selected 2D Cross-Section Editor vertex index (-1=none)
	HoverCSEVert      int     // Hovered 2D Cross-Section Editor vertex index (-1=none)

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
	projectEncrypted      atomic.Bool
	showStartScreen       atomic.Bool
	showLockModal         atomic.Bool
	licenseModalRequested atomic.Bool
	cseFocused            atomic.Bool
	physicsGen       atomic.Uint64
	vaultSecret      *storage.SecretBuf

	// Unified undo/redo timeline bridging immutable Store snapshots and LiveHardware edits.
	undoStack   []editRecord
	redoStack   []editRecord
	nextEditRev uint64
	currentRev  uint64
	savedRev    uint64
	editHistory *appbase.History[string]
	toasts      *appbase.ToastQueue
	pluginMgr   *userplugin.Manager
	b5Once      sync.Once
	b5          *b5State

	// Transient race-free interactive drag previews (never mutate Store.Snapshot in-place).
	previewModel     *model.AircraftModel
	previewHardware  *hardware.HardwareLayout
	previewBaseScene *scene.Scene

	// Cached procedural 3D hardware meshes (engines, seats, plumbing) keyed by layout + clashes,
	// avoiding rebuilding multi-thousand-triangle engine assemblies on every airframe drag frame.
	cachedHWParts []scene.MovingPartMesh
	cachedHWKey   uint64
	cachedHWValid bool

	// Cached primary airframe OML mesh + moving parts keyed by content-addressed Revision + deflections + hidden mask,
	// avoiding 15-22ms full OML re-lofting on selection, gizmo mode, overlay toggles, and Undo/Redo scrubbing.
	cachedPrimaryMesh       *scene.MeshBuffer
	cachedPrimaryKey        uint64
	cachedPrimaryRev        model.RevisionID
	cachedSelectedControlID string
	cachedPrimaryValid      bool
	primaryMeshLRU          map[uint64]primarySceneCacheEntry
	primaryMeshOrder        []uint64
	cachedCompCenters       map[compCenterCacheKey]math3d.Vec3

	// Cached articulated moving parts & physics deltas keyed by model revision, rig angles, and livery.
	cachedMovingParts []scene.MovingPartMesh
	cachedKinDeltas   kinematics.PhysicsDeltas
	cachedMovingKey   uint64
	cachedMovingValid bool

	// Cached live aero Cp overlay keyed by primary mesh identity and aero state.
	cachedAeroOverlay *scene.AeroOverlay
	cachedAeroMesh    *scene.MeshBuffer
	cachedAeroKey     uint64
	cachedAeroValid   bool

	// Cached geometry/hardware-invariant physics results so flight-condition slider drags
	// only re-evaluate coupled aero/propulsion without regenerating full blueprint packages.
	cachedStaticPhys      *staticPhysicsCache
	cachedStaticPhysKey   uint64
	cachedStaticPhysValid bool

	// Non-blocking debounced background physics solver state (async.go)
	runnerOnce  sync.Once
	runner      *async.Runner
	bpAsyncOnce sync.Once
	bpAsync     *blueprintAsyncState
	bgMu        sync.Mutex
	bgTimer     *time.Timer
	bgCancel    context.CancelFunc
	bgSeq       atomic.Uint64
	bgComputing atomic.Bool

	// Async Blender 5.1+ Cycles Studio PBR render state (guarded by mu)
	CyclesRunning     bool
	CyclesStatus      string
	CyclesResultPath  string
	CyclesPreview     *image.RGBA
	CyclesErr         string
	CyclesPreset      cycles.Preset
	CyclesOverlayOpen bool
	cyclesCancel      context.CancelFunc
	cyclesSeq         uint64

	// Per-controller Part Focus Isolation controller (internally concurrency-safe; never hold while acquiring mu).
	focus viewport.FocusController

	// Live cross-app .np-board synchronization & Trace bridge state (guarded by mu).
	SyncedBoard              mechatronics.MountedBoard
	SyncedStandoffs          []mechatronics.FastenerInstance
	BoardSyncSeq             uint64
	BoardSyncSource          string
	BoardSyncAt              time.Time
	LastBoardSyncSummary     string
	SyncedBoardMassG         float64
	SyncedBoardPowerW        float64
	SyncedHarness            *busbridge.AirframeHarnessPayload
	HarnessSyncSeq           uint64
	HarnessMassG             float64
	HarnessBundleCount       int
	BayEnvOverride           *busbridge.AirframeEnvPayload
	LastPublishedBayEnv      busbridge.AirframeEnvPayload
	LiveHILCmd               *busbridge.HILTelemetryPayload
	LiveHILFeedback          busbridge.HILTelemetryPayload
	LiveHILSeq               uint64
	LiveHILBusVoltV          float64
	LiveHILActuatorAuthority float64
	LastMeshActionStatus     string
	LastMeshActionErr        bool
	pendingFocusPanel        string
	pendingIronBirdRun       atomic.Bool
	liveMesh                 *busbridge.LiveMesh

	// Live closed-loop VehiclePlant (powernet + fluidnet + kinematics + controls, guarded by mu).
	vehiclePlant        *vehiclesim.VehiclePlant
	vehiclePlantSnap    *vehiclesim.VehicleSnapshot
	vehicleAutoSim      bool
	vehicleGenLOn       bool
	vehicleGenROn       bool
	vehicleCrossfeedOn  bool
	vehicleExplicitCold bool
	vehicleLastAction   string
	vehicleLastFBWCtrl  [model.NumControlSlots]float64

	// Workstation chrome state (feature visibility/suppression, tool rail, command palette, bottom drawer).
	workstationMu sync.RWMutex
	workstation   *WorkstationState

	// Workstation 3D viewport mode, overlay toggles, hover info, and ViewCube glide (viewport_modes.go).
	Viewport WorkstationViewportState
}

// ControllerOptions configures cold-start initialization behavior for NewControllerWithOptions.
type ControllerOptions struct {
	// SkipDefaultBuild skips the initial F-16 RefreshLivePhysics + scene mesh build when
	// the caller is about to immediately open a project (-open), load an alternate
	// reference aircraft (-ref), or show the Start Screen (-start).
	SkipDefaultBuild bool
	// AsyncEvoInit runs InitEvoDefaults (GPU probe + parallel neural suite warmup) in a
	// background goroutine instead of blocking controller construction.
	AsyncEvoInit bool
	// CustomGPUName overrides the detected GPU label shown in the IDE status bar,
	// Start Screen, and Evolution Studio hardware readout (-gpu-name).
	CustomGPUName string
	// CustomGPUVRAMGB optionally sets the reported GPU VRAM in GiB when CustomGPUName is set (-gpu-vram).
	CustomGPUVRAMGB int
}

// FormatRenderBackendLabel applies CustomGPUName when configured so the bottom status bar
// and telemetry readouts consistently report the requested workstation GPU hardware.
func (c *Controller) FormatRenderBackendLabel(detected string) string {
	if c == nil {
		return detected
	}
	name := strings.TrimSpace(c.CustomGPUName)
	if name == "" {
		return detected
	}
	if strings.HasPrefix(name, "Vulkan:") || strings.HasPrefix(name, "CPU:") {
		return name
	}
	if strings.Contains(name, "(") {
		return "Vulkan: " + name
	}
	return "Vulkan: " + name + " (4x MSAA)"
}

// NewController initializes the IDE controller with Ref-3 F-16 loaded from pkg/refdata
// and runs live pkg/geom meshing, L0/L2/highspeed aero, propulsion, structures,
// 6-DOF/FBW trim & eigenmodes, coupled Blueprint TDP, and Radar/Stealth evaluation.
func NewController(onInvalidate func()) (*Controller, error) {
	return NewControllerWithOptions(onInvalidate, ControllerOptions{})
}

// NewControllerWithOptions initializes the IDE controller with optional cold-start fast-paths.
func NewControllerWithOptions(onInvalidate func(), opts ControllerOptions) (*Controller, error) {
	initRefID, initial := defaultInitialRef()
	store, err := model.NewStore(initial)
	if err != nil {
		return nil, err
	}
	c := &Controller{
		Store:           store,
		ActiveRefID:     initRefID,
		AeroMach:        defaultInitialMach(),
		PropPLA:         1.0,
		PropAltM:        0.0,
		Ring:            NewTelemetryRing(4096),
		Mode:            ModeCAD,
		Camera:          camera.DefaultIso(),
		Shading:         swrast.ShadingMatte,
		ViewportShading: gpuvk.ShadingCADWithEdges,
		Colormap:        "coolwarm",
		SliceX:          6.0,
		ShowMachCone:    false,
		ServerLabel:     "Local Integrated",
		OnlineUsers:     1,
		ActiveLivery:    defaultLiveryForRef(initRefID, initial),
		LiveRig:         kinematics.DefaultRigForModel(initial),
		ControlMixer:    kinematics.DefaultMixerForModel(initial),
		LiveHardware:    hardware.DefaultLayoutForModel(initial),
		FuelFraction:    1.0,
		activeGizmoAxis: -1,
		ActiveCSEVert:   -1,
		HoverCSEVert:    -1,
		ShowLeftDock:    false,
		ShowBottomDock:  false,
		ShowRightDock:   true,
		ShowLoopEditor:  false,
		MirrorMode:      true,
		SnapMode:        true,
		ActiveTool:      "select",
		CustomGPUName:   strings.TrimSpace(opts.CustomGPUName),
		CustomGPUVRAMGB: opts.CustomGPUVRAMGB,
		onInvalidate:    onInvalidate,
	}
	c.initObservablesDefaults()
	if c.CustomGPUName != "" {
		c.RenderBackendLabel = c.FormatRenderBackendLabel("")
	}
	c.initDefaultRuntime()
	c.initDefaultSyncedBoard()
	c.initDefaultVehiclePlant()
	c.ShowBuildabilityHighlight.Store(true)
	c.LogConsole("SYS", "Aperture IDE initialized (%s)", initial.Meta.Name)
	if opts.AsyncEvoInit {
		go func() {
			c.InitEvoDefaults()
			c.MarkDirty(DirtyLayout)
		}()
	} else {
		c.InitEvoDefaults()
	}
	if !opts.SkipDefaultBuild {
		c.RefreshLivePhysics(context.Background())
		if sc := c.Scene(); sc != nil && sc.Primary != nil {
			c.Camera.FitBBox(sc.Primary.BBox)
		}
	}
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

// GeomVersion returns a version that only increments when 3D mesh or overlay
// geometry changes (not on pure selection clicks), allowing gpuvk to reuse
// extracted CAD hard edges across selection changes.
func (c *Controller) GeomVersion() uint64 {
	if v := c.geomVersion.Load(); v != 0 {
		return v
	}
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

// SetLiveRTProgress records the latest Live GPU RT sample count for the bottom status bar.
func (c *Controller) SetLiveRTProgress(samples int, hasGPU bool) {
	c.liveRTSamples.Store(int32(samples))
	c.liveRTHasGPU.Store(hasGPU)
}

// LiveRTProgress returns the latest Live GPU RT sample count and GPU availability.
func (c *Controller) LiveRTProgress() (samples int, hasGPU bool) {
	return int(c.liveRTSamples.Load()), c.liveRTHasGPU.Load()
}

// TextInputFocused reports whether any tracked text editor currently holds keyboard focus.
func (c *Controller) TextInputFocused() bool {
	return components.AnyTextInputFocused()
}

// IsTextInputFocused reports whether any tracked text editor currently holds keyboard focus.
func (c *Controller) IsTextInputFocused() bool {
	return components.AnyTextInputFocused()
}

// SetCSEFocused records whether the 2D Cross-Section Editor canvas currently
// holds keyboard focus so 'M' merges CSE vertices instead of triggering global Mirror/Measure.
func (c *Controller) SetCSEFocused(focused bool) {
	c.cseFocused.Store(focused)
}

// IsCSEFocused reports whether the 2D Cross-Section Editor canvas currently holds focus.
func (c *Controller) IsCSEFocused() bool {
	return c.cseFocused.Load()
}

// ActiveHardwareSnapshot returns a race-free clone of the active hardware layout
// (preferring any transient preview layout over LiveHardware).
func (c *Controller) ActiveHardwareSnapshot() *hardware.HardwareLayout {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	hw := c.previewHardware
	if hw == nil {
		hw = c.LiveHardware
	}
	var cp *hardware.HardwareLayout
	if hw != nil {
		cp = hw.Clone()
	}
	c.mu.RUnlock()
	return cp
}

// SetGizmoTool switches the active 3D modeling tool ("select"|"move"|"scale"|"rotate"),
// updates GizmoMode (GizmoScale for "scale", GizmoTranslate otherwise), rebuilds the
// scene snapshot so the 3D gizmo updates immediately, and marks layout/geometry dirty.
func (c *Controller) SetGizmoTool(tool string) {
	switch strings.ToLower(strings.TrimSpace(tool)) {
	case "move":
		tool = "move"
	case "scale":
		tool = "scale"
	case "rotate":
		tool = "rotate"
	default:
		tool = "select"
	}
	c.mu.Lock()
	c.ActiveTool = tool
	if tool == "scale" {
		c.GizmoMode = scene.GizmoScale
	} else {
		c.GizmoMode = scene.GizmoTranslate
	}
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtySceneGeom | DirtyLayout)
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

func activeFuselageIndexFor(m *model.AircraftModel, selectedComp uint32) int {
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return -1
	}
	if sel := int(selectedComp); sel >= 1 && sel <= len(m.Geometry.Fuselages) {
		return sel - 1
	}
	return 0
}

// ActiveFuselageIndex returns the index of the currently selected fuselage,
// or 0 if any fuselage exists in m, or -1 if the aircraft has no fuselages.
func (c *Controller) ActiveFuselageIndex(m *model.AircraftModel) int {
	if c == nil {
		return activeFuselageIndexFor(m, 0)
	}
	c.mu.RLock()
	sel := c.SelectedComp
	c.mu.RUnlock()
	return activeFuselageIndexFor(m, sel)
}

// SetPendingTheme schedules a theme switch ("dark" | "light" | "toggle") to be
// consumed on the next Gio UI frame in a race-free manner.
func (c *Controller) SetPendingTheme(theme string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.PendingTheme = theme
	c.mu.Unlock()
	c.MarkDirty(DirtyTheme)
}

// ConsumePendingTheme atomically reads and clears any pending IPC theme request.
func (c *Controller) ConsumePendingTheme() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	t := c.PendingTheme
	c.PendingTheme = ""
	c.mu.Unlock()
	return t
}

// RequestCycleUnits schedules a display-unit cycle for the next Gio UI frame.
func (c *Controller) RequestCycleUnits() {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.PendingUnits = true
	c.mu.Unlock()
	c.MarkDirty(DirtyTheme)
}

// ConsumePendingUnits atomically reads and clears any pending unit-cycle request.
func (c *Controller) ConsumePendingUnits() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	u := c.PendingUnits
	c.PendingUnits = false
	c.mu.Unlock()
	return u
}

// ActivitySnapshot returns a concurrency-safe copy of the controller's Activity log.
func (c *Controller) ActivitySnapshot() []ActivityEntry {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	out := append([]ActivityEntry(nil), c.Activity...)
	c.mu.RUnlock()
	return out
}

// DFMFindingsSnapshot returns a concurrency-safe copy of live DFM findings.
func (c *Controller) DFMFindingsSnapshot() []DFMFinding {
	if c == nil {
		return nil
	}
	c.mu.RLock()
	out := append([]DFMFinding(nil), c.DFMFindings...)
	c.mu.RUnlock()
	return out
}

// SetComponentSelection updates SelectedComp / SelectedHardwareID under lock and rebuilds the scene.
func (c *Controller) SetComponentSelection(compID uint32, hwID string) {
	if c == nil {
		return
	}
	c.SetSelection(compID, hwID, true)
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// SetActiveStation updates ActiveStation under lock and rebuilds the 3D station ring and gizmo.
func (c *Controller) SetActiveStation(stationIdx int) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if c.ActiveStation == stationIdx {
		c.mu.Unlock()
		return
	}
	c.ActiveStation = stationIdx
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// SetLoopEditorOpen opens or closes the left-docked 2D Cross-Section Loop Editor
// and refreshes the 3D scene so the glowing magenta station ring stays in sync.
func (c *Controller) SetLoopEditorOpen(open bool) {
	if c == nil {
		return
	}
	var cur *model.AircraftModel
	if c.Store != nil {
		cur = c.Store.Snapshot()
	}
	c.mu.Lock()
	c.ShowLoopEditor = open
	if !open {
		c.SetCSEFocused(false)
	} else {
		c.ShowLeftDock = false
		if cur != nil && len(cur.Geometry.Fuselages) > 0 {
			fIdx := activeFuselageIndexFor(cur, c.SelectedComp)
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
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// ToggleLoopEditor toggles the interactive 2D Cross-Section Loop Editor.
func (c *Controller) ToggleLoopEditor() {
	if c == nil {
		return
	}
	c.mu.RLock()
	open := c.ShowLoopEditor
	c.mu.RUnlock()
	c.SetLoopEditorOpen(!open)
}

// StepActiveStation advances ActiveStation along the selected fuselage by delta
// (-1 toward nose, +1 toward aft), clamps to [0, len(Sections)-1], and marks dirty.
func (c *Controller) StepActiveStation(delta int) bool {
	if c == nil || c.Store == nil || delta == 0 {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	c.mu.Lock()
	fIdx := activeFuselageIndexFor(cur, c.SelectedComp)
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		c.mu.Unlock()
		return false
	}
	nSta := len(cur.Geometry.Fuselages[fIdx].Sections)
	if nSta <= 1 {
		c.mu.Unlock()
		return false
	}
	idx := c.ActiveStation
	if idx < 0 {
		idx = 0
	} else if idx >= nSta {
		idx = nSta - 1
	}
	next := idx + delta
	if next < 0 {
		next = 0
	} else if next >= nSta {
		next = nSta - 1
	}
	if next == idx {
		c.mu.Unlock()
		return false
	}
	c.ActiveStation = next
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtyCamera)
	return true
}

// LiveAeroMassSnapshot returns a race-free snapshot of LiveAero and LiveMass.
func (c *Controller) LiveAeroMassSnapshot() (LiveAeroState, mass.InertiaState) {
	if c == nil {
		return LiveAeroState{}, mass.InertiaState{}
	}
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.LiveAero, c.LiveMass
}
