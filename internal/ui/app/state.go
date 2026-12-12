// Package app manages Aperture's decoupled UI application state, dirty-flag
// reactive invalidation, FrameMetrics performance telemetry, lock-free SPSC
// 6-DOF telemetry ring buffer, and AI/MCP ghost-diff approval workflow.
package app

import (
	"context"
	"encoding/binary"
	"fmt"
	"hash/fnv"
	"image"
	"math"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/blueprint/dfm"
	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appkit"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	radarbridge "github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Aperture/pkg/server"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	structbridge "github.com/NullPunktsystems/Aperture/pkg/structures/bridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/vehiclesim"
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
)

type editRecord struct {
	kind      editKind
	desc      string
	hwBefore  *hardware.HardwareLayout
	hwAfter   *hardware.HardwareLayout
	selBefore string
	selAfter  string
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
	allowHumanMCP atomic.Bool
	liveRTSamples atomic.Int32
	liveRTHasGPU  atomic.Bool
	lastMetrics   atomic.Pointer[FrameMetrics]
	sceneSnap     atomic.Pointer[scene.Scene]
	onInvalidate  func()

	mu               sync.RWMutex
	ActiveRefID      string
	AeroMach         float64
	AeroChartKind    int // 0=CL vs Alpha, 1=Drag Polar, 2=Spanload Cl(y)
	PropPLA          float64
	PropAltM         float64
	RadarBand        ram.Band
	RadarRAMName     string
	LiveMass         mass.InertiaState
	LiveAero         LiveAeroState
	LiveProp         LivePropState
	LiveVn           structures.VnEnvelope
	LiveStruct       *structbridge.AircraftStructuresReport
	LiveFlight       LiveFlightState
	LiveBlueprint    LiveBlueprintState
	LiveBuildability dfm.BuildabilityReport
	LiveRadar        *radarbridge.FighterEvalReport
	ActiveLivery     *livery.LiverySpec
	LiveEvo          LiveEvoState
	LiveCompete      LiveCompeteState
	LatestTelem      TelemetryFrame
	TelemHistory     []TelemetryFrame
	Proposals        []*Proposal
	Activity         []ActivityEntry
	DFMFindings      []DFMFinding
	AutoApproveMCP   bool
	SelectedComp     uint32

	// Optional IPC-triggered UI actions applied on the next Gio frame
	PendingTheme string // "dark" | "light" | ""

	// Data-driven Nullpunkt runtime (manifest, CommandBus, Keymap, context-aware chrome, Discord RPC).
	Runtime *appkit.Runtime

	// Non-blocking Discord Rich Presence state (delegated to Runtime)
	discord discordRPCState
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
	ActiveGizmoAxis   int     // -1=none, 0=X, 1=Y, 2=Z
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
	projectEncrypted atomic.Bool
	showStartScreen  atomic.Bool
	showLockModal    atomic.Bool
	textInputFocused atomic.Bool
	vaultSecret      *storage.SecretBuf

	// Unified undo/redo timeline bridging immutable Store snapshots and LiveHardware edits.
	undoStack []editRecord
	redoStack []editRecord

	// Transient race-free interactive drag previews (never mutate Store.Snapshot in-place).
	previewModel     *model.AircraftModel
	previewHardware  *hardware.HardwareLayout
	previewBaseScene *scene.Scene

	// Cached procedural 3D hardware meshes (engines, seats, plumbing) keyed by layout + clashes,
	// avoiding rebuilding multi-thousand-triangle engine assemblies on every airframe drag frame.
	cachedHWParts []scene.MovingPartMesh
	cachedHWKey   uint64
	cachedHWValid bool

	// Non-blocking debounced background physics solver state (async.go)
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

	// Per-controller Part Focus Isolation state (guarded by focusMu; never hold focusMu while acquiring mu).
	focusMu sync.Mutex
	focus   *focusState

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
	initial, err := refdata.Ref3F16()
	if err != nil {
		initial = defaultDemoAircraft()
	}
	store, err := model.NewStore(initial)
	if err != nil {
		return nil, err
	}
	c := &Controller{
		Store:           store,
		ActiveRefID:     "ref3_f16",
		AeroMach:        0.85,
		PropPLA:         1.0,
		PropAltM:        0.0,
		RadarBand:       ram.BandX,
		RadarRAMName:    "PEC",
		Ring:            NewTelemetryRing(4096),
		Mode:            ModeCAD,
		Camera:          camera.DefaultIso(),
		Shading:         swrast.ShadingMatte,
		ViewportShading: gpuvk.ShadingPBR,
		Colormap:        "coolwarm",
		SliceX:          6.0,
		ShowMachCone:    false,
		ServerLabel:     "Local Integrated",
		OnlineUsers:     1,
		ActiveLivery:    defaultLiveryForRef("ref3_f16", initial),
		LiveRig:         kinematics.DefaultRigForModel(initial),
		ControlMixer:    kinematics.DefaultMixerForModel(initial),
		LiveHardware:    hardware.DefaultLayoutForModel(initial),
		FuelFraction:    1.0,
		ActiveGizmoAxis: -1,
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

// SetTextInputFocused records whether a text editor currently holds keyboard focus
// so single-letter global shortcuts (G/S/R/E/F/X/W) do not intercept typing.
func (c *Controller) SetTextInputFocused(focused bool) {
	c.textInputFocused.Store(focused)
}

// IsTextInputFocused reports whether a text editor currently holds keyboard focus.
func (c *Controller) IsTextInputFocused() bool {
	return c.textInputFocused.Load()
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

// StepActiveStation advances ActiveStation along the selected fuselage by delta
// (-1 toward nose, +1 toward aft), clamps to [0, len(Sections)-1], and marks dirty.
func (c *Controller) StepActiveStation(delta int) bool {
	if c == nil || delta == 0 {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil {
		return false
	}
	fIdx := c.ActiveFuselageIndex(cur)
	if fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	nSta := len(cur.Geometry.Fuselages[fIdx].Sections)
	if nSta <= 1 {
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
		return false
	}
	c.ActiveStation = next
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtyCamera)
	return true
}

// CommitEdit applies a reversible model.Command to Store and refreshes all live physics.
func (c *Controller) CommitEdit(cmd model.Command) error {
	cur, _, err := c.Store.Commit(cmd)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.LiveRig = kinematics.DefaultRigForModel(cur)
	c.undoStack = append(c.undoStack, editRecord{kind: editKindModel, desc: cmd.Description()})
	c.redoStack = c.redoStack[:0]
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

// Undo reverts the last committed model or hardware mutation and refreshes live physics.
func (c *Controller) Undo() error {
	c.mu.Lock()
	if n := len(c.undoStack); n > 0 && c.undoStack[n-1].kind == editKindHardware {
		rec := c.undoStack[n-1]
		c.undoStack = c.undoStack[:n-1]
		c.redoStack = append(c.redoStack, rec)
		c.LiveHardware = rec.hwBefore.Clone()
		c.SelectedHardwareID = rec.selBefore
		c.mu.Unlock()
		c.refreshHardwareCoupling(c.Store.Snapshot())
		return nil
	}
	hasModelRec := len(c.undoStack) > 0 && c.undoStack[len(c.undoStack)-1].kind == editKindModel
	var popped editRecord
	if hasModelRec {
		popped = c.undoStack[len(c.undoStack)-1]
		c.undoStack = c.undoStack[:len(c.undoStack)-1]
	}
	c.mu.Unlock()

	cur, err := c.Store.Undo()
	if err != nil {
		if hasModelRec {
			c.mu.Lock()
			c.undoStack = append(c.undoStack, popped)
			c.mu.Unlock()
		}
		return err
	}
	c.mu.Lock()
	if hasModelRec {
		c.redoStack = append(c.redoStack, popped)
	}
	c.LiveRig = kinematics.DefaultRigForModel(cur)
	c.mu.Unlock()
	c.InitEvoDefaults()
	c.RefreshLivePhysics(context.Background())
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCharts)
	return nil
}

// Redo reapplies the last undone model or hardware mutation and refreshes live physics.
func (c *Controller) Redo() error {
	c.mu.Lock()
	if n := len(c.redoStack); n > 0 && c.redoStack[n-1].kind == editKindHardware {
		rec := c.redoStack[n-1]
		c.redoStack = c.redoStack[:n-1]
		c.undoStack = append(c.undoStack, rec)
		c.LiveHardware = rec.hwAfter.Clone()
		c.SelectedHardwareID = rec.selAfter
		c.mu.Unlock()
		c.refreshHardwareCoupling(c.Store.Snapshot())
		return nil
	}
	hasModelRec := len(c.redoStack) > 0 && c.redoStack[len(c.redoStack)-1].kind == editKindModel
	var popped editRecord
	if hasModelRec {
		popped = c.redoStack[len(c.redoStack)-1]
		c.redoStack = c.redoStack[:len(c.redoStack)-1]
	}
	c.mu.Unlock()

	cur, err := c.Store.Redo()
	if err != nil {
		if hasModelRec {
			c.mu.Lock()
			c.redoStack = append(c.redoStack, popped)
			c.mu.Unlock()
		}
		return err
	}
	c.mu.Lock()
	if hasModelRec {
		c.undoStack = append(c.undoStack, popped)
	}
	c.LiveRig = kinematics.DefaultRigForModel(cur)
	c.mu.Unlock()
	c.InitEvoDefaults()
	c.RefreshLivePhysics(context.Background())
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCharts)
	return nil
}

// SetPreviewModel installs a transient cloned model for race-free interactive
// gizmo/loop drag previews without mutating Store.Snapshot or touching Undo/Redo.
func (c *Controller) SetPreviewModel(m *model.AircraftModel) {
	c.mu.Lock()
	c.previewModel = m
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// SetPreviewHardware installs a transient cloned hardware layout for race-free
// interactive gizmo drag previews without mutating LiveHardware or touching Undo/Redo.
func (c *Controller) SetPreviewHardware(hw *hardware.HardwareLayout) {
	c.mu.Lock()
	c.previewHardware = hw
	c.mu.Unlock()
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
}

// TranslatePreviewComponentInPlace performs a sub-millisecond, race-free translation
// of only the dragged component (or hardware part) directly on a shallow-cloned
// Scene snapshot, bypassing full NURBS/BVH/DFM re-tessellation during GizmoMove drags.
func (c *Controller) TranslatePreviewComponentInPlace(compID uint32, hwID string, delta math3d.Vec3) bool {
	if c == nil || (compID == 0 && hwID == "") {
		return false
	}
	c.mu.Lock()
	base := c.previewBaseScene
	if base == nil {
		base = c.sceneSnap.Load()
		if base == nil {
			c.mu.Unlock()
			return false
		}
		c.previewBaseScene = base
	}
	hwTargetCompID := uint32(0)
	if hwID != "" && c.LiveHardware != nil {
		hwTargetCompID = resolveCompIDInHardwareLayout(c.LiveHardware, hwID)
	}
	c.mu.Unlock()

	sc := *base
	dx, dy, dz := float32(delta.X), float32(delta.Y), float32(delta.Z)

	if hwID != "" && len(base.HardwareParts) > 0 {
		parts := make([]scene.MovingPartMesh, len(base.HardwareParts))
		copy(parts, base.HardwareParts)
		matched := false
		for i := range parts {
			mp := parts[i]
			if mp.Mesh == nil {
				continue
			}
			isMatch := (hwTargetCompID != 0 && hasMeshCompID(mp.Mesh, hwTargetCompID)) ||
				strings.Contains(mp.Role, hwID)
			if !isMatch {
				continue
			}
			parts[i].Mesh = translateMeshAllVerts(mp.Mesh, dx, dy, dz)
			matched = true
		}
		if !matched {
			return false
		}
		sc.HardwareParts = parts
	} else if compID > 0 && base.Primary != nil {
		sc.Primary = translateMeshByCompID(base.Primary, compID, dx, dy, dz)
	} else {
		return false
	}

	if base.Gizmo != nil {
		g := *base.Gizmo
		g.Origin = g.Origin.Add(delta)
		sc.Gizmo = &g
	}
	if len(base.ActiveLoop) > 0 {
		loop := make([]math3d.Vec3, len(base.ActiveLoop))
		for i, pt := range base.ActiveLoop {
			loop[i] = pt.Add(delta)
		}
		sc.ActiveLoop = loop
	}
	if len(base.StationLoops) > 0 {
		loops := make([][]math3d.Vec3, len(base.StationLoops))
		for i, sl := range base.StationLoops {
			cp := make([]math3d.Vec3, len(sl))
			for j, pt := range sl {
				cp[j] = pt.Add(delta)
			}
			loops[i] = cp
		}
		sc.StationLoops = loops
	}

	c.sceneSnap.Store(&sc)
	c.sceneVersion.Add(1)
	c.MarkDirty(DirtySceneGeom | DirtyCamera)
	return true
}

func hasMeshCompID(mb *scene.MeshBuffer, compID uint32) bool {
	if mb == nil {
		return false
	}
	for _, cid := range mb.ComponentID {
		if cid == compID {
			return true
		}
	}
	return false
}

func translateMeshAllVerts(src *scene.MeshBuffer, dx, dy, dz float32) *scene.MeshBuffer {
	cp := *src
	pos := make([]float32, len(src.Positions))
	for i := 0; i+2 < len(src.Positions); i += 3 {
		pos[i] = src.Positions[i] + dx
		pos[i+1] = src.Positions[i+1] + dy
		pos[i+2] = src.Positions[i+2] + dz
	}
	cp.Positions = pos
	cp.ComputeBBox()
	return &cp
}

func translateMeshByCompID(src *scene.MeshBuffer, compID uint32, dx, dy, dz float32) *scene.MeshBuffer {
	cp := *src
	pos := make([]float32, len(src.Positions))
	copy(pos, src.Positions)
	nVerts := len(pos) / 3
	moved := make([]bool, nVerts)
	nTris := min(len(src.ComponentID), len(src.Indices)/3)
	for t := 0; t < nTris; t++ {
		if src.ComponentID[t] != compID {
			continue
		}
		for k := 0; k < 3; k++ {
			vi := int(src.Indices[t*3+k])
			if vi >= 0 && vi < nVerts && !moved[vi] {
				moved[vi] = true
				pos[vi*3] += dx
				pos[vi*3+1] += dy
				pos[vi*3+2] += dz
			}
		}
	}
	cp.Positions = pos
	cp.ComputeBBox()
	return &cp
}

// HasPreviewModel reports whether a transient interactive drag preview is active.
func (c *Controller) HasPreviewModel() bool {
	c.mu.RLock()
	has := c.previewModel != nil || c.previewHardware != nil || c.previewBaseScene != nil
	c.mu.RUnlock()
	return has
}

// ClearPreview removes any transient interactive drag preview and refreshes the scene.
func (c *Controller) ClearPreview() {
	c.mu.Lock()
	had := c.previewModel != nil || c.previewHardware != nil || c.previewBaseScene != nil
	base := c.previewBaseScene
	c.previewModel = nil
	c.previewHardware = nil
	c.previewBaseScene = nil
	c.mu.Unlock()
	if had {
		if base != nil {
			c.sceneSnap.Store(base)
			c.sceneVersion.Add(1)
			c.MarkDirty(DirtyLayout | DirtySceneGeom)
		} else {
			c.RebuildScene()
			c.MarkDirty(DirtyLayout | DirtySceneGeom)
		}
	}
}

// RebuildScene constructs a fresh immutable 3D Scene from the active AircraftModel
// via live pkg/geom meshing, live L2 VLM Cp overlay, and any pending AI ghost proposal.
func (c *Controller) RebuildScene() {
	c.mu.RLock()
	isPreview := c.previewModel != nil
	cur := c.previewModel
	if cur == nil {
		cur = c.Store.Snapshot()
	}
	shading := c.Shading
	cachedHWParts := c.cachedHWParts
	cachedHWKey := c.cachedHWKey
	cachedHWValid := c.cachedHWValid
	var ghost *scene.MeshBuffer
	for i := len(c.Proposals) - 1; i >= 0; i-- {
		if c.Proposals[i].Status == ProposalPending && c.Proposals[i].Candidate != nil {
			ghost = BuildLiveGeomMesh(c.Proposals[i].Candidate)
			break
		}
	}
	sel := c.SelectedComp
	selHWID := c.SelectedHardwareID
	gizmoMode := c.GizmoMode
	aeroSt := c.LiveAero
	massSt := c.LiveMass
	hwMass := c.LiveHWMass
	var hwLayout *hardware.HardwareLayout
	if c.previewHardware != nil {
		hwLayout = c.previewHardware.Clone()
	} else if c.LiveHardware != nil {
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
	if c.ShowBuildabilityHighlight.Load() && c.ActiveRefID != "blank" && len(c.LiveBuildability.FailingComponentIDs) > 0 {
		failingIDs = append([]string(nil), c.LiveBuildability.FailingComponentIDs...)
	}
	var liv *livery.LiverySpec
	if c.ActiveLivery != nil {
		cp := c.ActiveLivery.Clone()
		if cp.ID == "blank" && len(cp.ComponentMaterials) > 0 {
			cp.ID = "blank_alloy"
		}
		liv = &cp
	}
	liveFlyActive := c.LiveFly.Initialized
	flapDeg := c.FlapDeg
	aileronDeg := c.AileronDeg
	elevatorDeg := c.ElevatorDeg
	rudderDeg := c.RudderDeg
	slatDeg := flapDeg * (18.0 / 35.0)
	if slatDeg < 0 {
		slatDeg = 0
	}
	speedbrakeDeg := 0.0
	if liveFlyActive {
		speedbrakeDeg = c.LiveFly.Input.Airbrake * 55.0
	}
	var syncedHarness *busbridge.AirframeHarnessPayload
	if c.SyncedHarness != nil {
		cp := busbridge.CloneHarnessPayload(*c.SyncedHarness)
		syncedHarness = &cp
	}
	syncedBoardPos := c.SyncedBoard.PositionCAD
	c.mu.RUnlock()

	cur = c.FilterModelForVisibility(cur)
	hwLayout = c.FilterHardwareForVisibility(hwLayout)

	var meshBuf *scene.MeshBuffer
	if liveFlyActive || math.Abs(flapDeg) > 0.05 || math.Abs(aileronDeg) > 0.05 || math.Abs(elevatorDeg) > 0.05 || math.Abs(rudderDeg) > 0.05 {
		meshBuf = scene.BuildAircraftPreviewMeshWithControls(cur, scene.ControlDeflections{
			FlapDeg:       flapDeg,
			SlatDeg:       slatDeg,
			AileronDeg:    aileronDeg,
			ElevatorDeg:   elevatorDeg,
			RudderDeg:     rudderDeg,
			SpeedbrakeDeg: speedbrakeDeg,
		})
	} else {
		meshBuf = BuildLiveGeomMesh(cur)
	}

	var overlay *scene.AeroOverlay
	if !(isPreview && (shading == swrast.ShadingMatte || shading == swrast.ShadingPathTrace)) {
		if showRCS && radarRep != nil && radarRep.RCS != nil && len(radarRep.RCS.FacetHotspotDBSM) > 0 {
			overlay = buildLiveRCSOverlay(meshBuf, radarRep.RCS.FacetHotspotDBSM)
		} else {
			overlay = buildLiveAeroOverlay(meshBuf, cur, aeroSt)
		}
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

	// Reuse cached 3D hardware cutaway meshes when layout, clashes, and custom overrides are unchanged.
	hwKey := hardwareCacheKey(hwLayout, clashSet)
	var hwMeshes []scene.MovingPartMesh
	if cachedHWValid && hwKey == cachedHWKey {
		hwMeshes = cachedHWParts
	} else {
		hwMeshes = buildHardwareSceneMeshes(hwLayout, clashSet)
		c.mu.Lock()
		c.cachedHWParts = hwMeshes
		c.cachedHWKey = hwKey
		c.cachedHWValid = true
		c.mu.Unlock()
	}
	if syncedHarness != nil {
		harnessParts := scene.BuildAvionicsHarnessParts(syncedBoardPos, syncedHarness)
		if len(harnessParts) > 0 {
			combined := make([]scene.MovingPartMesh, 0, len(hwMeshes)+len(harnessParts))
			combined = append(combined, hwMeshes...)
			combined = append(combined, harnessParts...)
			hwMeshes = combined
		}
	}

	// Build 3D XYZ Gizmo + Station Cross-Section Loops + Wing Control-Point Handles
	var gizmo *scene.GizmoState
	var stationLoops [][]math3d.Vec3
	var activeLoop []math3d.Vec3
	var ctrlPts []math3d.Vec3
	sceneSel := sel
	if sel == 0 && selHWID != "" && hwLayout != nil {
		if cid := resolveCompIDInHardwareLayout(hwLayout, selHWID); cid != 0 {
			sceneSel = cid
		}
	}
	if c.ActiveWorkspace() == WorkspaceModel {
		nFus := len(cur.Geometry.Fuselages)
		if sel == 0 && selHWID != "" && hwLayout != nil {
			if it := hwLayout.Find(selHWID); it != nil {
				gizmo = &scene.GizmoState{
					Visible:    true,
					Origin:     it.PositionCAD,
					ActiveAxis: c.ActiveGizmoAxis,
					Mode:       gizmoMode,
				}
			}
		} else if c.ShowLoopEditor && nFus > 0 {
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
					Mode:       gizmoMode,
				}
				stationLoops = scene.BuildAllFuselageStationLoops(f, 32)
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
				bb := math3d.EmptyBBox3()
				expandMeshBBox(&bb, meshBuf, sel)
				if !bb.IsEmpty() {
					origin = bb.Center()
				}
				gizmo = &scene.GizmoState{
					Visible:    true,
					Origin:     origin,
					ActiveAxis: c.ActiveGizmoAxis,
					Mode:       gizmoMode,
				}
				if len(f.Sections) > 0 {
					sIdx := c.ActiveStation
					if sIdx < 0 || sIdx >= len(f.Sections) {
						sIdx = len(f.Sections) / 2
					}
					stationLoops = scene.BuildAllFuselageStationLoops(f, 32)
					activeLoop = scene.BuildFuselageStationLoop(f, sIdx, 36)
				}
			} else if wIdx := int(sel) - nFus - 1; wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
				w := cur.Geometry.Wings[wIdx]
				origin := w.OriginCAD
				bb := math3d.EmptyBBox3()
				expandMeshBBox(&bb, meshBuf, sel)
				if !bb.IsEmpty() {
					origin = bb.Center()
				}
				gizmo = &scene.GizmoState{
					Visible:    true,
					Origin:     origin,
					ActiveAxis: c.ActiveGizmoAxis,
					Mode:       gizmoMode,
				}
				if len(w.Sections) >= 2 {
					const maxSweepRad = 88.0 * math.Pi / 180.0
					dih0 := w.Sections[0].Dihedral
					if math.Abs(dih0) < 1e-9 && math.Abs(w.Sections[1].Dihedral) >= 1e-9 {
						dih0 = w.Sections[1].Dihedral
					}
					if math.Abs(dih0) < 1e-9 && (w.Role == "vstab" || (w.Role == "vtail" && !w.Symmetric)) {
						dih0 = math.Pi * 0.5
					}
					sinD0, cosD0 := math.Sincos(dih0)
					xLE := w.OriginCAD.X
					yLE := w.OriginCAD.Y + w.Sections[0].SpanY*cosD0
					zLE := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0
					ctrlPts = make([]math3d.Vec3, 0, len(w.Sections)*2)
					p0 := math3d.Vec3{
						X: xLE + w.Sections[0].OffsetCAD.X,
						Y: yLE + w.Sections[0].OffsetCAD.Y,
						Z: zLE + w.Sections[0].OffsetCAD.Z,
					}
					ctrlPts = append(ctrlPts, p0, math3d.Vec3{X: p0.X + w.Sections[0].Chord, Y: p0.Y, Z: p0.Z})
					for i := 0; i < len(w.Sections)-1; i++ {
						s0, s1 := w.Sections[i], w.Sections[i+1]
						ds := s1.SpanY - s0.SpanY
						sweep := s1.SweepRad
						if math.Abs(sweep) < 1e-12 && math.Abs(s0.SweepRad) >= 1e-12 {
							sweep = s0.SweepRad
						}
						sweep = math.Max(-maxSweepRad, math.Min(maxSweepRad, sweep))
						dx := ds*math.Tan(sweep) + s1.SweepFrac*(s0.Chord-s1.Chord)
						dih := s1.Dihedral
						if math.Abs(dih) < 1e-9 {
							dih = dih0
						}
						sinD, cosD := math.Sincos(dih)
						xLE += dx
						yLE += ds * cosD
						zLE += ds * sinD
						p := math3d.Vec3{
							X: xLE + s1.OffsetCAD.X,
							Y: yLE + s1.OffsetCAD.Y,
							Z: zLE + s1.OffsetCAD.Z,
						}
						ctrlPts = append(ctrlPts, p, math3d.Vec3{X: p.X + s1.Chord, Y: p.Y, Z: p.Z})
					}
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
		StationLoops:        stationLoops,
		ActiveLoop:          activeLoop,
		ControlPoints:       ctrlPts,
		Aero:                overlay,
		MachCones:           cones,
		Markers:             buildLiveMarkers(cur, massSt, hwMass, aeroSt),
		Livery:              liv,
		CompNames:           scene.BuildComponentNames(cur),
		FailingComponentIDs: failingIDs,
		FailingComps:        scene.BuildFailingCompMap(cur, failingIDs),
		SelectedComp:        sceneSel,
	}
	c.sceneSnap.Store(sc)
	c.sceneVersion.Add(1)
	c.MarkDirty(DirtySceneGeom | DirtySceneAero)
}

const hwCompIDBase uint32 = 1000

func resolveCompIDInHardwareLayout(layout *hardware.HardwareLayout, hwID string) uint32 {
	if layout == nil || hwID == "" {
		return 0
	}
	nextID := hwCompIDBase
	for _, it := range layout.Items {
		count := uint32(len(it.InstanceCenters()))
		if count == 0 {
			count = 1
		}
		if it.ID == hwID {
			return nextID
		}
		nextID += count
	}
	return 0
}

// ResolveHardwareIDByCompID maps a 3D picked hardware ComponentID (>= 1000,
// matching scene.BuildHardwareParts numbering) back to its HardwareItem.ID.
// Returns "" if compID is not an editable hardware item.
func (c *Controller) ResolveHardwareIDByCompID(compID uint32) string {
	if compID < hwCompIDBase {
		return ""
	}
	c.mu.RLock()
	hwLayout := c.previewHardware
	if hwLayout == nil {
		hwLayout = c.LiveHardware
	}
	if hwLayout == nil {
		c.mu.RUnlock()
		return ""
	}
	nextID := hwCompIDBase
	for _, it := range hwLayout.Items {
		count := uint32(len(it.InstanceCenters()))
		if count == 0 {
			count = 1
		}
		if compID >= nextID && compID < nextID+count {
			id := it.ID
			c.mu.RUnlock()
			return id
		}
		nextID += count
	}
	c.mu.RUnlock()
	return ""
}

// ResolveCompIDByHardwareID returns the primary 3D scene ComponentID (>= 1000)
// for a placed hardware item ID, or 0 if not found.
func (c *Controller) ResolveCompIDByHardwareID(hwID string) uint32 {
	if hwID == "" {
		return 0
	}
	c.mu.RLock()
	hwLayout := c.previewHardware
	if hwLayout == nil {
		hwLayout = c.LiveHardware
	}
	cid := resolveCompIDInHardwareLayout(hwLayout, hwID)
	c.mu.RUnlock()
	return cid
}

func hardwareCacheKey(layout *hardware.HardwareLayout, clashSet map[string]bool) uint64 {
	h := fnv.New64a()
	var buf [8]byte
	writeU64 := func(v uint64) {
		binary.LittleEndian.PutUint64(buf[:], v)
		_, _ = h.Write(buf[:])
	}
	writeStr := func(s string) {
		writeU64(uint64(len(s)))
		_, _ = h.Write([]byte(s))
	}
	writeBool := func(b bool) {
		if b {
			_, _ = h.Write([]byte{1})
			return
		}
		_, _ = h.Write([]byte{0})
	}

	if layout == nil {
		writeBool(false)
		return h.Sum64()
	}
	writeBool(true)
	writeU64(math.Float64bits(layout.FuelFraction))
	writeU64(uint64(len(layout.Items)))
	for _, it := range layout.Items {
		writeStr(it.ID)
		writeStr(it.CatalogID)
		writeStr(string(it.Category))
		writeStr(string(it.Mount))
		writeBool(it.Symmetric)
		writeU64(math.Float64bits(it.PositionCAD.X))
		writeU64(math.Float64bits(it.PositionCAD.Y))
		writeU64(math.Float64bits(it.PositionCAD.Z))
		writeU64(math.Float64bits(it.RotationDeg.X))
		writeU64(math.Float64bits(it.RotationDeg.Y))
		writeU64(math.Float64bits(it.RotationDeg.Z))
		writeU64(math.Float64bits(it.LengthM))
		writeU64(math.Float64bits(it.WidthM))
		writeU64(math.Float64bits(it.HeightM))
		writeU64(math.Float64bits(it.FuelCapacityKg))
		writeU64(math.Float64bits(it.FuelFraction))
		writeU64(math.Float64bits(it.CaptureAreaM2))
		writeU64(math.Float64bits(it.DuctBendDeg))
		writeBool(clashSet != nil && clashSet[it.ID])
		writeStr(scene.GetCustomHardwareMeshOverride(it.ID))
	}
	return h.Sum64()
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

// RecomputeReferenceGeom recalculates aerodynamic reference geometry (SRef, BRef,
// CRef/MAC, and MRCCAD) from the active aircraft's lifting surfaces or fuselage so
// live aero, stability, and structures solvers stay synchronized after geometry edits.
func RecomputeReferenceGeom(m *model.AircraftModel) {
	if m == nil {
		return
	}

	var primary *model.WingSpec
	for i := range m.Geometry.Wings {
		w := &m.Geometry.Wings[i]
		if len(w.Sections) < 2 {
			continue
		}
		if w.Role == "main_wing" {
			primary = w
			break
		}
		if primary == nil {
			primary = w
		}
	}

	if primary != nil {
		const maxSweepRad = 88.0 * math.Pi / 180.0
		var halfArea, macNum, mrcXNum float64
		maxSpanY := 0.0
		xLE := primary.OriginCAD.X
		for i := 0; i < len(primary.Sections)-1; i++ {
			s0, s1 := primary.Sections[i], primary.Sections[i+1]
			ds := math.Abs(s1.SpanY - s0.SpanY)
			if ds < 1e-6 {
				continue
			}
			c0 := math.Max(s0.Chord, 0.05)
			c1 := math.Max(s1.Chord, 0.05)
			panelArea := 0.5 * (c0 + c1) * ds
			macPanel := (2.0 / 3.0) * (c0*c0 + c0*c1 + c1*c1) / (c0 + c1)
			sweep := s1.SweepRad
			if math.Abs(sweep) < 1e-12 && math.Abs(s0.SweepRad) >= 1e-12 {
				sweep = s0.SweepRad
			}
			sweep = math.Max(-maxSweepRad, math.Min(maxSweepRad, sweep))
			dx := ds*math.Tan(sweep) + s1.SweepFrac*(c0-c1)
			xQuarter := xLE + 0.5*dx + 0.25*0.5*(c0+c1)

			halfArea += panelArea
			macNum += macPanel * panelArea
			mrcXNum += xQuarter * panelArea
			xLE += dx
			if s1.SpanY > maxSpanY {
				maxSpanY = s1.SpanY
			}
		}

		sRef := halfArea
		bRef := maxSpanY
		if primary.Symmetric {
			sRef = 2.0 * halfArea
			bRef = 2.0 * (primary.OriginCAD.Y + maxSpanY)
		}
		cRef := 1.0
		mrcX := primary.OriginCAD.X + 0.25*math.Max(primary.Sections[0].Chord, 0.2)
		if halfArea > 1e-6 {
			cRef = macNum / halfArea
			mrcX = mrcXNum / halfArea
		}
		m.Ref.SRef = math.Max(sRef, 0.1)
		m.Ref.BRef = math.Max(bRef, 0.1)
		m.Ref.CRef = math.Max(cRef, 0.1)
		m.Ref.MRCCAD = math3d.Vec3{X: mrcX, Y: 0, Z: primary.OriginCAD.Z}
		return
	}

	if f, ok := primaryFuselage(m); ok {
		x0 := f.OriginCAD.X + f.Sections[0].StationX
		x1 := f.OriginCAD.X + f.Sections[len(f.Sections)-1].StationX
		fLen := math.Max(x1-x0, 1.0)
		maxW := 0.5
		zSum := 0.0
		for _, s := range f.Sections {
			if s.Width > maxW {
				maxW = s.Width
			}
			zSum += f.OriginCAD.Z + s.CenterZ
		}
		m.Ref.SRef = math.Max(fLen*maxW, 1.0)
		m.Ref.BRef = math.Max(maxW, 0.5)
		m.Ref.CRef = math.Max(fLen*0.25, 0.5)
		m.Ref.MRCCAD = math3d.Vec3{X: x0 + 0.45*fLen, Y: 0, Z: zSum / float64(len(f.Sections))}
		return
	}

	m.Ref.SRef = 1.0
	m.Ref.BRef = 1.0
	m.Ref.CRef = 1.0
	m.Ref.MRCCAD = math3d.Vec3{}
}

func primaryFuselage(m *model.AircraftModel) (model.FuselageSpec, bool) {
	if m == nil || len(m.Geometry.Fuselages) == 0 {
		return model.FuselageSpec{}, false
	}
	for _, f := range m.Geometry.Fuselages {
		if len(f.Sections) >= 2 && !f.IsCanopy() {
			return f, true
		}
	}
	for _, f := range m.Geometry.Fuselages {
		if len(f.Sections) >= 2 {
			return f, true
		}
	}
	return m.Geometry.Fuselages[0], true
}

func sampleFuselageAtFrac(f model.FuselageSpec, frac float64) (x, width, height, centerZ float64) {
	if len(f.Sections) == 0 {
		return f.OriginCAD.X, 1.0, 1.0, f.OriginCAD.Z
	}
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	sFirst := f.Sections[0]
	sLast := f.Sections[len(f.Sections)-1]
	targetStation := sFirst.StationX + frac*(sLast.StationX-sFirst.StationX)
	x = f.OriginCAD.X + targetStation
	if len(f.Sections) == 1 {
		return x, math.Max(sFirst.Width, 0.1), math.Max(sFirst.Height, 0.1), f.OriginCAD.Z + sFirst.CenterZ
	}
	for i := 0; i < len(f.Sections)-1; i++ {
		a, b := f.Sections[i], f.Sections[i+1]
		if targetStation <= b.StationX || i == len(f.Sections)-2 {
			t := 0.0
			if span := b.StationX - a.StationX; span > 1e-6 {
				t = math.Max(0, math.Min(1, (targetStation-a.StationX)/span))
			}
			w := a.Width + t*(b.Width-a.Width)
			h := a.Height + t*(b.Height-a.Height)
			cz := a.CenterZ + t*(b.CenterZ-a.CenterZ)
			return x, math.Max(w, 0.1), math.Max(h, 0.1), f.OriginCAD.Z + cz
		}
	}
	return x, math.Max(sLast.Width, 0.1), math.Max(sLast.Height, 0.1), f.OriginCAD.Z + sLast.CenterZ
}

func dynamicWingOrigin(m *model.AircraftModel, role string, sym bool) math3d.Vec3 {
	f, ok := primaryFuselage(m)
	if !ok || len(f.Sections) < 2 {
		if role == "vstab" {
			return math3d.Vec3{X: 0, Y: 0, Z: 0.25}
		}
		return math3d.Vec3{}
	}

	fracX := 0.38
	zFactor := 0.0
	useRootY := sym
	switch role {
	case "canard":
		fracX = 0.20
		zFactor = 0.10
	case "hstab":
		fracX = 0.78
		zFactor = -0.05
	case "vstab":
		fracX = 0.76
		zFactor = 0.45
		useRootY = false
	case "vtail":
		fracX = 0.78
		zFactor = 0.30
	}

	x, fW, fH, cz := sampleFuselageAtFrac(f, fracX)
	y := 0.0
	if useRootY {
		y = 0.42 * fW
	}
	return math3d.Vec3{X: x, Y: y, Z: cz + zFactor*fH}
}

func cloneFuselageSpec(f model.FuselageSpec) model.FuselageSpec {
	cp := f
	cp.Sections = make([]model.FuselageSection, len(f.Sections))
	for i, s := range f.Sections {
		sc := s
		if len(s.ContourYZ) > 0 {
			sc.ContourYZ = append([][2]float64(nil), s.ContourYZ...)
		}
		cp.Sections[i] = sc
	}
	return cp
}

func cloneWingSpec(w model.WingSpec) model.WingSpec {
	cp := w
	cp.Sections = append([]model.WingSection(nil), w.Sections...)
	return cp
}

// AddWingPrimitive appends a new wing/tail/canard primitive dynamically attached to
// the active primary fuselage (or origin on a 0-part blank canvas) with single Undo.
func (c *Controller) AddWingPrimitive(role, name string, span, cRoot, cTip, sweepRad, dihedralRad float64, sym bool, _ math3d.Vec3) {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Wings) + 1
	orig := dynamicWingOrigin(cur, role, sym)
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
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = append(m.Geometry.Wings, cloneWingSpec(newWing))
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) > 0 {
				m.Geometry.Wings = m.Geometry.Wings[:len(m.Geometry.Wings)-1]
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err == nil {
		m := c.Store.Snapshot()
		c.SelectedHardwareID = ""
		c.SelectedComp = uint32(len(m.Geometry.Fuselages) + len(m.Geometry.Wings))
		c.ActiveWingStation = 0
		c.RebuildScene()
		c.LogConsole("CAD", "Added %s (%s)", newWing.Name, role)
	}
}

// makeCircularContourYZ generates n evenly spaced CCW (Y, Z) vertices anchored
// at top dead center (Y=0, Z=+height/2) for immediate Tab Cross-Section editing.
func makeCircularContourYZ(verts int, width, height float64) [][2]float64 {
	if verts < 8 {
		verts = 16
	}
	rx := width * 0.5
	rz := height * 0.5
	pts := make([][2]float64, verts)
	for i := 0; i < verts; i++ {
		// Start at TDC (Y=0, Z=+rz) and sweep CCW in the (Y, Z) plane.
		ang := math.Pi*0.5 + 2.0*math.Pi*float64(i)/float64(verts)
		pts[i] = [2]float64{rx * math.Cos(ang), rz * math.Sin(ang)}
	}
	return pts
}

// AddFuselagePrimitive appends a clean 32-vertex open procedural fuselage ring
// centered at (0, 0, 0) ready for Tab Cross-Section editing.
func (c *Controller) AddFuselagePrimitive() {
	c.AddFuselageRingPrimitive(32, true)
}

// AddFuselageRingPrimitive appends a clean, short, neutral cylindrical fuselage ring
// with verts (16/32/64) ContourYZ vertices per loop, centered at (0, 0, 0).
func (c *Controller) AddFuselageRingPrimitive(verts int, open bool) {
	if verts != 16 && verts != 32 && verts != 64 {
		verts = 32
	}
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	ringType := "Open Ring"
	if !open {
		ringType = "Cylinder"
	}
	contourA := makeCircularContourYZ(verts, 1.2, 1.2)
	contourB := makeCircularContourYZ(verts, 1.2, 1.2)
	newFus := model.FuselageSpec{
		ID:              fmt.Sprintf("fuselage-%d", idx),
		Name:            fmt.Sprintf("Fuselage %d (%dv %s)", idx, verts, ringType),
		Role:            "fuselage",
		OriginCAD:       math3d.Vec3{},
		OpenNose:        open,
		OpenAft:         open,
		ShellThicknessM: 0.03,
		SkinThicknessMM: 30.0,
		Sections: []model.FuselageSection{
			{StationX: -0.6, Width: 1.2, Height: 1.2, CenterZ: 0.0, Shape: "ellipse", ContourYZ: contourA},
			{StationX: 0.6, Width: 1.2, Height: 1.2, CenterZ: 0.0, Shape: "ellipse", ContourYZ: contourB},
		},
	}
	c.commitNewFuselage(newFus, fmt.Sprintf("add-fus-%d", idx))
}

// AddNoseConePrimitive appends a clean tapered nose cone ready for CSE editing.
func (c *Controller) AddNoseConePrimitive() {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	newFus := model.FuselageSpec{
		ID:              fmt.Sprintf("nose-%d", idx),
		Name:            fmt.Sprintf("Nose Cone %d", idx),
		Role:            "fuselage",
		OriginCAD:       math3d.Vec3{},
		OpenAft:         true,
		ShellThicknessM: 0.03,
		SkinThicknessMM: 30.0,
		Sections: []model.FuselageSection{
			{StationX: -1.2, Width: 0.06, Height: 0.06, CenterZ: 0.0, Shape: "point", ContourYZ: makeCircularContourYZ(32, 0.06, 0.06)},
			{StationX: 0.0, Width: 0.82, Height: 0.82, CenterZ: 0.0, Shape: "ellipse", ContourYZ: makeCircularContourYZ(32, 0.82, 0.82)},
			{StationX: 0.6, Width: 1.2, Height: 1.2, CenterZ: 0.0, Shape: "ellipse", ContourYZ: makeCircularContourYZ(32, 1.2, 1.2)},
		},
	}
	c.commitNewFuselage(newFus, fmt.Sprintf("add-nose-%d", idx))
}

// AddIntakeDuctPrimitive appends a clean open intake duct ring ready for CSE editing.
func (c *Controller) AddIntakeDuctPrimitive() {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	newFus := model.FuselageSpec{
		ID:              fmt.Sprintf("intake-%d", idx),
		Name:            fmt.Sprintf("Intake Duct %d", idx),
		Role:            "intake",
		OriginCAD:       math3d.Vec3{X: 0, Y: 0.8, Z: -0.15},
		OpenNose:        true,
		OpenAft:         true,
		ShellThicknessM: 0.025,
		SkinThicknessMM: 25.0,
		Sections: []model.FuselageSection{
			{StationX: -0.9, Width: 0.65, Height: 0.55, CenterZ: 0.0, Shape: "superellipse", ContourYZ: makeCircularContourYZ(32, 0.65, 0.55)},
			{StationX: 0.9, Width: 0.65, Height: 0.55, CenterZ: 0.0, Shape: "superellipse", ContourYZ: makeCircularContourYZ(32, 0.65, 0.55)},
		},
	}
	c.commitNewFuselage(newFus, fmt.Sprintf("add-intake-%d", idx))
}

// AddDropTankPrimitive appends a clean streamlined external drop tank pod.
func (c *Controller) AddDropTankPrimitive() {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1
	newFus := model.FuselageSpec{
		ID:        fmt.Sprintf("tank-%d", idx),
		Name:      fmt.Sprintf("Drop Tank %d", idx),
		Role:      "pod",
		OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: -0.95},
		Sections: []model.FuselageSection{
			{StationX: -1.6, Width: 0.05, Height: 0.05, CenterZ: 0.0, Shape: "point"},
			{StationX: -0.9, Width: 0.52, Height: 0.52, CenterZ: 0.0, Shape: "ellipse"},
			{StationX: 0.9, Width: 0.52, Height: 0.52, CenterZ: 0.0, Shape: "ellipse"},
			{StationX: 1.6, Width: 0.05, Height: 0.05, CenterZ: 0.0, Shape: "point"},
		},
	}
	c.commitNewFuselage(newFus, fmt.Sprintf("add-tank-%d", idx))
}

func (c *Controller) commitNewFuselage(newFus model.FuselageSpec, cmdID string) {
	cmd := &model.FuncCommand{
		CmdID: cmdID,
		Desc:  "Add " + newFus.Name,
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(newFus))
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
	if err := c.CommitEditInteractive(cmd); err == nil {
		m := c.Store.Snapshot()
		c.SelectedHardwareID = ""
		c.SelectedComp = uint32(len(m.Geometry.Fuselages))
		c.ActiveStation = 0
		c.RebuildScene()
		c.LogConsole("CAD", "Added %s", newFus.Name)
	}
}

// AddCanopyPrimitive spawns an open half-shell canopy seated atop the primary
// fuselage (or at {0, 0, 0.45} on a 0-part blank canvas) with single Undo.
func (c *Controller) AddCanopyPrimitive() {
	cur := c.Store.Snapshot()
	idx := len(cur.Geometry.Fuselages) + 1

	orig := math3d.Vec3{X: 0, Y: 0, Z: 0.45}
	cLen, cW, cH := 2.6, 0.90, 0.56
	if f, ok := primaryFuselage(cur); ok && len(cur.Geometry.Fuselages) > 0 && len(f.Sections) >= 2 {
		fLen := math.Max(f.Sections[len(f.Sections)-1].StationX-f.Sections[0].StationX, 2.0)
		cLen = math.Max(2.2, math.Min(0.28*fLen, 3.6))
		xMid, fW, fH, cz := sampleFuselageAtFrac(f, 0.28)
		cW = math.Max(0.70, math.Min(0.72*fW, 1.25))
		cH = math.Max(0.45, 0.62*cW)
		orig = math3d.Vec3{
			X: xMid - 0.5*cLen,
			Y: f.OriginCAD.Y,
			Z: cz + 0.42*fH,
		}
	}

	canopy := model.FuselageSpec{
		ID:              fmt.Sprintf("canopy-%d", idx),
		Name:            fmt.Sprintf("Canopy %d", idx),
		Role:            "canopy",
		OriginCAD:       orig,
		OpenLoop:        true,
		OpenArcStartDeg: 0,
		OpenArcEndDeg:   180,
		ShellThicknessM: 0.035,
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: cW * 0.20, Height: cH * 0.18, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
			{StationX: cLen * 0.28, Width: cW * 0.92, Height: cH * 0.95, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
			{StationX: cLen * 0.62, Width: cW, Height: cH, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
			{StationX: cLen, Width: cW * 0.24, Height: cH * 0.20, Shape: "ellipse", OpenLoop: true, OpenArcStartDeg: 0, OpenArcEndDeg: 180},
		},
	}

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("add-canopy-%d", idx),
		Desc:  "Add " + canopy.Name,
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(canopy))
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
	if err := c.CommitEditInteractive(cmd); err == nil {
		m := c.Store.Snapshot()
		c.SelectedHardwareID = ""
		c.SelectedComp = uint32(len(m.Geometry.Fuselages))
		c.ActiveStation = len(canopy.Sections) / 2
		c.RebuildScene()
		c.LogConsole("CAD", "Added %s (open half-shell)", canopy.Name)
	}
}

// ExtrudeSelected extends the currently selected fuselage by duplicating its active
// (or last) cross-section station +0.5m aft, or splits the active (or last) span
// segment of the currently selected wing into two stations. Single Undo.
func (c *Controller) ExtrudeSelected() bool {
	sel := int(c.SelectedComp)
	if sel <= 0 {
		return false
	}
	cur := c.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)

	if sel <= nFus {
		fIdx := sel - 1
		origFus := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
		if len(origFus.Sections) == 0 {
			return false
		}
		srcIdx := c.ActiveStation
		if srcIdx < 0 || srcIdx >= len(origFus.Sections) {
			srcIdx = len(origFus.Sections) - 1
		}
		dupSec := origFus.Sections[srcIdx]
		if len(dupSec.ContourYZ) > 0 {
			dupSec.ContourYZ = append([][2]float64(nil), dupSec.ContourYZ...)
		}
		dupSec.StationX += 0.5

		nextFus := cloneFuselageSpec(origFus)
		nextFus.Sections = append(nextFus.Sections, dupSec)
		newActive := nextFus.SortSections(len(nextFus.Sections) - 1)

		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("extrude-fus-%s-%d", origFus.ID, len(nextFus.Sections)),
			Desc:  "Extrude " + origFus.Name,
			Paths: []string{"geometry.fuselages", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				if fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(nextFus)
				}
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				if fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(origFus)
				}
				RecomputeReferenceGeom(m)
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err == nil {
			if newActive >= 0 {
				c.ActiveStation = newActive
			}
			c.RebuildScene()
			c.LogConsole("CAD", "Extruded %s station -> X=%.2fm", origFus.Name, dupSec.StationX)
			return true
		}
		return false
	}

	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	origWing := cloneWingSpec(cur.Geometry.Wings[wIdx])
	if len(origWing.Sections) < 2 {
		return false
	}
	segIdx := c.ActiveWingStation
	if segIdx < 0 || segIdx >= len(origWing.Sections)-1 {
		segIdx = len(origWing.Sections) - 2
	}
	s0, s1 := origWing.Sections[segIdx], origWing.Sections[segIdx+1]
	mid := model.WingSection{
		SpanY:     0.5 * (s0.SpanY + s1.SpanY),
		Chord:     0.5 * (s0.Chord + s1.Chord),
		SweepRad:  0.5 * (s0.SweepRad + s1.SweepRad),
		Dihedral:  0.5 * (s0.Dihedral + s1.Dihedral),
		TwistRad:  0.5 * (s0.TwistRad + s1.TwistRad),
		Airfoil:   s0.Airfoil,
		SweepFrac: 0.5 * (s0.SweepFrac + s1.SweepFrac),
		OffsetCAD: math3d.Vec3{
			X: 0.5 * (s0.OffsetCAD.X + s1.OffsetCAD.X),
			Y: 0.5 * (s0.OffsetCAD.Y + s1.OffsetCAD.Y),
			Z: 0.5 * (s0.OffsetCAD.Z + s1.OffsetCAD.Z),
		},
	}
	nextWing := cloneWingSpec(origWing)
	nextWing.Sections = append(nextWing.Sections, model.WingSection{})
	copy(nextWing.Sections[segIdx+2:], nextWing.Sections[segIdx+1:])
	nextWing.Sections[segIdx+1] = mid

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("extrude-wing-%s-%d", origWing.ID, len(nextWing.Sections)),
		Desc:  "Split Station " + origWing.Name,
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(nextWing)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(origWing)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err == nil {
		c.ActiveWingStation = segIdx + 1
		c.RebuildScene()
		c.LogConsole("CAD", "Split %s wing station at y=%.2fm", origWing.Name, mid.SpanY)
		return true
	}
	return false
}

// DuplicateSelectedComponent duplicates the selected fuselage, wing, or hardware
// item with a +0.5m X offset and single Undo support.
func (c *Controller) DuplicateSelectedComponent() bool {
	sel := int(c.SelectedComp)
	if sel == 0 && c.SelectedHardwareID != "" {
		id := c.SelectedHardwareID
		var newID string
		ok := c.commitHardwareEdit("Duplicate Hardware", func(layout *hardware.HardwareLayout) bool {
			src := layout.Find(id)
			if src == nil {
				return false
			}
			dup := *src
			dup.PositionCAD.X += 0.5
			dup.Name = src.Name + " Copy"
			base := src.ID + "_copy"
			newID = base
			for n := 2; layout.Find(newID) != nil; n++ {
				newID = fmt.Sprintf("%s_%d", base, n)
			}
			dup.ID = newID
			layout.Items = append(layout.Items, dup)
			return true
		}, &newID)
		return ok
	}
	if sel <= 0 {
		return false
	}

	cur := c.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)
	if sel <= nFus {
		src := cur.Geometry.Fuselages[sel-1]
		dup := cloneFuselageSpec(src)
		idx := len(cur.Geometry.Fuselages) + 1
		dup.ID = fmt.Sprintf("%s-copy-%d", src.ID, idx)
		dup.Name = src.Name + " Copy"
		dup.OriginCAD.X += 0.5

		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("dup-fus-%s-%d", src.ID, idx),
			Desc:  "Duplicate " + src.Name,
			Paths: []string{"geometry.fuselages", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				m.Geometry.Fuselages = append(m.Geometry.Fuselages, cloneFuselageSpec(dup))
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
		if err := c.CommitEditInteractive(cmd); err == nil {
			m := c.Store.Snapshot()
			c.mu.Lock()
			c.SelectedHardwareID = ""
			c.SelectedComp = uint32(len(m.Geometry.Fuselages))
			c.mu.Unlock()
			c.RebuildScene()
			c.LogConsole("CAD", "Duplicated %s", src.Name)
			return true
		}
		return false
	}

	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	src := cur.Geometry.Wings[wIdx]
	dup := cloneWingSpec(src)
	idx := len(cur.Geometry.Wings) + 1
	dup.ID = fmt.Sprintf("%s-copy-%d", src.ID, idx)
	dup.Name = src.Name + " Copy"
	dup.OriginCAD.X += 0.5

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("dup-wing-%s-%d", src.ID, idx),
		Desc:  "Duplicate " + src.Name,
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings = append(m.Geometry.Wings, cloneWingSpec(dup))
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if len(m.Geometry.Wings) > 0 {
				m.Geometry.Wings = m.Geometry.Wings[:len(m.Geometry.Wings)-1]
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err == nil {
		m := c.Store.Snapshot()
		c.mu.Lock()
		c.SelectedHardwareID = ""
		c.SelectedComp = uint32(len(m.Geometry.Fuselages) + len(m.Geometry.Wings))
		c.mu.Unlock()
		c.RebuildScene()
		c.LogConsole("CAD", "Duplicated %s", src.Name)
		return true
	}
	return false
}

// ToggleMirrorSelected flips the Symmetric flag of the currently selected wing or
// hardware item with single Undo support.
func (c *Controller) ToggleMirrorSelected() bool {
	sel := int(c.SelectedComp)
	if sel == 0 && c.SelectedHardwareID != "" {
		id := c.SelectedHardwareID
		return c.UpdateHardwareItem(id, func(it *hardware.HardwareItem) {
			it.Symmetric = !it.Symmetric
		})
	}
	if sel <= 0 {
		return false
	}

	cur := c.Store.Snapshot()
	nFus := len(cur.Geometry.Fuselages)
	wIdx := sel - nFus - 1
	if wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	oldSym := cur.Geometry.Wings[wIdx].Symmetric
	newSym := !oldSym
	name := cur.Geometry.Wings[wIdx].Name

	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("mirror-wing-%s-%t", cur.Geometry.Wings[wIdx].ID, newSym),
		Desc:  "Toggle Mirror " + name,
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].Symmetric = newSym
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].Symmetric = oldSym
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	if err := c.CommitEditInteractive(cmd); err == nil {
		c.RebuildScene()
		c.LogConsole("CAD", "Toggled mirror on %s -> %t", name, newSym)
		return true
	}
	return false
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
		removed := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("del-fus-%s-%d", removed.ID, fIdx),
			Desc:  "Delete " + removed.Name,
			Paths: []string{"geometry.fuselages", "ref"},
			DoFn: func(m *model.AircraftModel) error {
				if fIdx >= 0 && fIdx < len(m.Geometry.Fuselages) {
					m.Geometry.Fuselages = append(m.Geometry.Fuselages[:fIdx], m.Geometry.Fuselages[fIdx+1:]...)
				}
				RecomputeReferenceGeom(m)
				return nil
			},
			UndoFn: func(m *model.AircraftModel) error {
				restored := cloneFuselageSpec(removed)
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
				RecomputeReferenceGeom(m)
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
	removed := cloneWingSpec(cur.Geometry.Wings[wIdx])
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("del-wing-%s-%d", removed.ID, wIdx),
		Desc:  "Delete " + removed.Name,
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings = append(m.Geometry.Wings[:wIdx], m.Geometry.Wings[wIdx+1:]...)
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			restored := cloneWingSpec(removed)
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
			RecomputeReferenceGeom(m)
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

// HardwareTelemetrySnapshot returns a concurrency-safe copy of the live
// built-up mass, packaging report, coupled aero/prop deltas, and fuel fraction.
func (c *Controller) HardwareTelemetrySnapshot() (hardware.BuiltUpMassReport, hardware.PackagingReport, hardware.CoupledAeroPropDeltas, float64) {
	c.mu.RLock()
	hm := c.LiveHWMass
	hp := c.LiveHWPack
	hd := c.LiveHWDeltas
	ff := c.FuelFraction
	if len(hp.Issues) > 0 {
		hp.Issues = append([]hardware.PackagingIssue(nil), hp.Issues...)
	}
	if len(hp.Protrusions) > 0 {
		hp.Protrusions = append([]hardware.PackagingIssue(nil), hp.Protrusions...)
	}
	if len(hp.Clashes) > 0 {
		hp.Clashes = append([]hardware.PackagingIssue(nil), hp.Clashes...)
	}
	if len(hp.ClashIDs) > 0 {
		cp := make(map[string]bool, len(hp.ClashIDs))
		for k, v := range hp.ClashIDs {
			cp[k] = v
		}
		hp.ClashIDs = cp
	}
	c.mu.RUnlock()
	return hm, hp, hd, ff
}

func normalizeVec3Angles(r math3d.Vec3) math3d.Vec3 {
	return math3d.Vec3{
		X: model.NormalizeAngleDeg(r.X),
		Y: model.NormalizeAngleDeg(r.Y),
		Z: model.NormalizeAngleDeg(r.Z),
	}
}

// SetFuselageRotation updates a fuselage/canopy/nacelle's Euler XYZ RotationDeg
// with reversible Undo/Redo and live 3D scene refresh.
func (c *Controller) SetFuselageRotation(fIdx int, rotDeg math3d.Vec3) bool {
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	nextRot := normalizeVec3Angles(rotDeg)
	origRot := cur.Geometry.Fuselages[fIdx].RotationDeg
	if nextRot == origRot {
		return false
	}
	name := cur.Geometry.Fuselages[fIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("rot-fus-%d", fIdx),
		Desc:  fmt.Sprintf("Rotate %s (%.0f°, %.0f°, %.0f°)", name, nextRot.X, nextRot.Y, nextRot.Z),
		Paths: []string{"geometry.fuselages", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].RotationDeg = nextRot
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].RotationDeg = origRot
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetWingRotation updates a wing/tail/canard's Euler XYZ RotationDeg
// with reversible Undo/Redo and live 3D scene refresh.
func (c *Controller) SetWingRotation(wIdx int, rotDeg math3d.Vec3) bool {
	cur := c.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) {
		return false
	}
	nextRot := normalizeVec3Angles(rotDeg)
	origRot := cur.Geometry.Wings[wIdx].RotationDeg
	if nextRot == origRot {
		return false
	}
	name := cur.Geometry.Wings[wIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("rot-wing-%d", wIdx),
		Desc:  fmt.Sprintf("Rotate %s (%.0f°, %.0f°, %.0f°)", name, nextRot.X, nextRot.Y, nextRot.Z),
		Paths: []string{"geometry.wings", "ref"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].RotationDeg = nextRot
			}
			RecomputeReferenceGeom(m)
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].RotationDeg = origRot
			}
			RecomputeReferenceGeom(m)
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetNacelleRotation updates a NacelleSpec's Euler XYZ RotationDeg with Undo/Redo.
func (c *Controller) SetNacelleRotation(nIdx int, rotDeg math3d.Vec3) bool {
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) {
		return false
	}
	nextRot := normalizeVec3Angles(rotDeg)
	origRot := cur.Geometry.Nacelles[nIdx].RotationDeg
	if nextRot == origRot {
		return false
	}
	name := cur.Geometry.Nacelles[nIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("rot-nac-%d", nIdx),
		Desc:  fmt.Sprintf("Rotate %s (%.0f°, %.0f°, %.0f°)", name, nextRot.X, nextRot.Y, nextRot.Z),
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].RotationDeg = nextRot
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].RotationDeg = origRot
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetHardwareRotation updates a placed hardware item's Euler XYZ RotationDeg
// with reversible Undo/Redo and live 3D scene/DFM refresh.
func (c *Controller) SetHardwareRotation(id string, rotDeg math3d.Vec3) bool {
	nextRot := normalizeVec3Angles(rotDeg)
	return c.UpdateHardwareItem(id, func(it *hardware.HardwareItem) {
		it.RotationDeg = nextRot
	})
}

// SetFuselageWallThicknessMM updates a fuselage/canopy/nacelle's structural wall
// thickness (mm), syncing both ShellThicknessM and SkinThicknessMM with Undo/Redo.
func (c *Controller) SetFuselageWallThicknessMM(fIdx int, mm float64) bool {
	cur := c.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return false
	}
	if mm < 0.5 {
		mm = 0.5
	} else if mm > 150.0 {
		mm = 150.0
	}
	origShell := cur.Geometry.Fuselages[fIdx].ShellThicknessM
	origSkin := cur.Geometry.Fuselages[fIdx].SkinThicknessMM
	if math.Abs(cur.Geometry.Fuselages[fIdx].EffectiveWallThicknessMM()-mm) < 1e-4 && origShell > 0 && origSkin > 0 {
		return false
	}
	name := cur.Geometry.Fuselages[fIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wall-thick-fus-%d", fIdx),
		Desc:  fmt.Sprintf("Set %s wall thickness to %.1f mm", name, mm),
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].SetWallThicknessMM(mm)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx].ShellThicknessM = origShell
				m.Geometry.Fuselages[fIdx].SkinThicknessMM = origSkin
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetWingSkinThicknessMM updates a wing/tail/canard's structural skin gauge (mm)
// with Undo/Redo and live mass/DFM recalculation.
func (c *Controller) SetWingSkinThicknessMM(wIdx int, mm float64) bool {
	cur := c.Store.Snapshot()
	if cur == nil || wIdx < 0 || wIdx >= len(cur.Geometry.Wings) || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return false
	}
	if mm < 0.5 {
		mm = 0.5
	} else if mm > 150.0 {
		mm = 150.0
	}
	origSkin := cur.Geometry.Wings[wIdx].SkinThicknessMM
	if math.Abs(origSkin-mm) < 1e-4 {
		return false
	}
	name := cur.Geometry.Wings[wIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("skin-thick-wing-%d", wIdx),
		Desc:  fmt.Sprintf("Set %s skin thickness to %.1f mm", name, mm),
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].SetSkinThicknessMM(mm)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx].SkinThicknessMM = origSkin
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetNacelleWallThicknessMM updates a NacelleSpec's structural wall thickness (mm).
func (c *Controller) SetNacelleWallThicknessMM(nIdx int, mm float64) bool {
	cur := c.Store.Snapshot()
	if cur == nil || nIdx < 0 || nIdx >= len(cur.Geometry.Nacelles) || math.IsNaN(mm) || math.IsInf(mm, 0) {
		return false
	}
	if mm < 0.5 {
		mm = 0.5
	} else if mm > 150.0 {
		mm = 150.0
	}
	origShell := cur.Geometry.Nacelles[nIdx].ShellThicknessM
	origSkin := cur.Geometry.Nacelles[nIdx].SkinThicknessMM
	name := cur.Geometry.Nacelles[nIdx].Name
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wall-thick-nac-%d", nIdx),
		Desc:  fmt.Sprintf("Set %s wall thickness to %.1f mm", name, mm),
		Paths: []string{"geometry.nacelles"},
		DoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].SetWallThicknessMM(mm)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if nIdx < len(m.Geometry.Nacelles) {
				m.Geometry.Nacelles[nIdx].ShellThicknessM = origShell
				m.Geometry.Nacelles[nIdx].SkinThicknessMM = origSkin
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}
