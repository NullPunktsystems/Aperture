package app

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/appmesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

const (
	syncedBoardHardwareID   = "np_board_fc"
	syncedHarnessHardwareID = "np_avionics_harness"
	maxBoardFileBytes       = 4 << 20 // 4 MiB safety cap for .np-board JSON import
)

// SyncedBoardState is a race-free immutable snapshot of Aperture's mounted
// .np-board PCB, generated 3D M3 standoffs, synced 3D wire harness, live bay
// environment, Virtual HIL status, and cross-app Trace link status.
type SyncedBoardState struct {
	Mounted              mechatronics.MountedBoard
	Standoffs            []mechatronics.FastenerInstance
	Seq                  uint64
	Source               string
	SyncedAt             time.Time
	Summary              string
	TotalMassG           float64
	PowerBudgetW         float64
	HarnessSystemID      string
	HarnessMassG         float64
	HarnessBundleCount   int
	HarnessBoardCount    int
	HarnessSeq           uint64
	BayEnv               busbridge.AirframeEnvPayload
	HILActive            bool
	HILSeq               uint64
	HILArch              string
	HILFaultActive       bool
	HILFaultKind         string
	HILPeakJunctionC     float64
	HILBusVoltV          float64
	HILActuatorAuthority float64
	HILThrottle          float64
	LastActionStatus     string
	LastActionErr        bool
	MeshActive           bool
	TraceConnected       bool
}

// ValidateBoardPackage verifies that a .np-board package has finite, physically
// valid dimensions, mass, mounting holes, power rails, and thermal nodes.
func ValidateBoardPackage(bp *mechatronics.BoardPackage) error {
	if bp == nil {
		return fmt.Errorf("np-board: package is nil")
	}
	if strings.TrimSpace(bp.ID) == "" {
		return fmt.Errorf("np-board: id is required")
	}
	if !isFinitePositive(bp.LengthMM) || !isFinitePositive(bp.WidthMM) || !isFinitePositive(bp.ThicknessMM) {
		return fmt.Errorf("np-board %q: length_mm, width_mm, and thickness_mm must be finite and > 0", bp.ID)
	}
	if math.IsNaN(bp.ComponentMaxHeightMM) || math.IsInf(bp.ComponentMaxHeightMM, 0) || bp.ComponentMaxHeightMM < 0 {
		return fmt.Errorf("np-board %q: component_max_height_mm must be finite and >= 0", bp.ID)
	}
	if math.IsNaN(bp.MassG) || math.IsInf(bp.MassG, 0) || bp.MassG < 0 {
		return fmt.Errorf("np-board %q: mass_g must be finite and >= 0", bp.ID)
	}
	for i, h := range bp.MountingHoles {
		if !isFinite(h.LocalXMM) || !isFinite(h.LocalYMM) || !isFinitePositive(h.DrillDiaMM) {
			return fmt.Errorf("np-board %q: mounting_holes[%d] has non-finite or non-positive geometry", bp.ID, i)
		}
	}
	for i, r := range bp.PowerRails {
		if !isFinitePositive(r.NominalVoltV) || !isFinite(r.MaxCurrentA) || r.MaxCurrentA < 0 ||
			!isFinite(r.SeriesOhm) || r.SeriesOhm < 0 || !isFinite(r.BrownoutVoltV) || r.BrownoutVoltV < 0 {
			return fmt.Errorf("np-board %q: power_rails[%d] (%s) has invalid electrical parameters", bp.ID, i, r.Name)
		}
	}
	for i, n := range bp.ThermalNodes {
		if !isFinite(n.QuiescentW) || n.QuiescentW < 0 || !isFinite(n.RdsOnOhm) || n.RdsOnOhm < 0 ||
			!isFinite(n.ThermalRJaCW) || n.ThermalRJaCW < 0 || !isFinite(n.MaxJunctionC) || !isFinite(n.CurrentTempC) {
			return fmt.Errorf("np-board %q: thermal_nodes[%d] (%s) has invalid thermal parameters", bp.ID, i, n.ID)
		}
	}
	return nil
}

// LoadBoardPackageFile reads and validates a .np-board JSON file from disk.
func LoadBoardPackageFile(path string) (mechatronics.BoardPackage, error) {
	clean := strings.TrimSpace(path)
	if clean == "" {
		return mechatronics.BoardPackage{}, fmt.Errorf("np-board path is empty")
	}
	f, err := os.Open(clean)
	if err != nil {
		return mechatronics.BoardPackage{}, fmt.Errorf("open np-board %s: %w", filepath.Base(clean), err)
	}
	defer f.Close()

	raw, err := io.ReadAll(io.LimitReader(f, maxBoardFileBytes+1))
	if err != nil {
		return mechatronics.BoardPackage{}, fmt.Errorf("read np-board %s: %w", filepath.Base(clean), err)
	}
	if len(raw) > maxBoardFileBytes {
		return mechatronics.BoardPackage{}, fmt.Errorf("np-board %s exceeds %d byte limit", filepath.Base(clean), maxBoardFileBytes)
	}
	var bp mechatronics.BoardPackage
	if err := json.Unmarshal(raw, &bp); err != nil {
		return mechatronics.BoardPackage{}, fmt.Errorf("parse np-board JSON: %w", err)
	}
	if err := ValidateBoardPackage(&bp); err != nil {
		return mechatronics.BoardPackage{}, err
	}
	return bp, nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFinitePositive(v float64) bool {
	return isFinite(v) && v > 0
}

func cloneBoardPackage(bp mechatronics.BoardPackage) mechatronics.BoardPackage {
	out := bp
	if len(bp.MountingHoles) > 0 {
		out.MountingHoles = append([]mechatronics.BoardMountingHole(nil), bp.MountingHoles...)
	}
	if len(bp.PowerRails) > 0 {
		out.PowerRails = append([]mechatronics.PowerRailSpec(nil), bp.PowerRails...)
	}
	if len(bp.Connectors) > 0 {
		out.Connectors = append([]mechatronics.BoardConnector(nil), bp.Connectors...)
	}
	if len(bp.ThermalNodes) > 0 {
		out.ThermalNodes = append([]mechatronics.BoardThermalNode(nil), bp.ThermalNodes...)
	}
	return out
}

func (c *Controller) initDefaultSyncedBoard() {
	if c.shouldSkipDefaultSyncedBoard() {
		c.initEmptySyncedBoardLocked()
		return
	}
	bp := mechatronics.DefaultFlightControllerBoard()
	mb := mechatronics.MountedBoard{
		InstanceID:  bp.ID,
		ParentID:    "avionics_tray_fwd",
		PositionCAD: math3d.Vec3{X: 2.1, Y: 0.0, Z: 0.05},
		StandoffMM:  6.0,
		Board:       bp,
	}
	standoffs := mb.GenerateStandoffFasteners()
	totalMassG, powerW := computeBoardMassAndPower(bp, standoffs)

	c.SyncedBoard = mb
	c.SyncedStandoffs = standoffs
	c.BoardSyncSeq = 1
	c.BoardSyncSource = "default"
	c.BoardSyncAt = time.Now()
	c.SyncedBoardMassG = totalMassG
	c.SyncedBoardPowerW = powerW
	c.LiveHILBusVoltV = 28.0
	c.LiveHILActuatorAuthority = 1.0
	c.LastBoardSyncSummary = formatBoardSyncSummary(bp, len(standoffs), totalMassG)
}

// AttachLiveMesh binds Aperture's active zero-daemon LiveMesh instance to the Controller
// so UI panels can invoke Trace actions and publish board updates without blocking Gio.
func (c *Controller) AttachLiveMesh(lm *busbridge.LiveMesh) {
	if c == nil {
		return
	}
	c.mu.Lock()
	c.liveMesh = lm
	c.mu.Unlock()
}

// ApplySyncedBoard validates and mounts a live .np-board update from Trace or disk,
// regenerates 3D M3 standoff fasteners, updates the avionics mass/power budget,
// and rebuilds Aperture's 3D scene and UI state thread-safely.
func (c *Controller) ApplySyncedBoard(bp mechatronics.BoardPackage, source string) error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	if err := ValidateBoardPackage(&bp); err != nil {
		return err
	}
	if strings.TrimSpace(source) == "" {
		source = "trace-live"
	}
	cleanBP := cloneBoardPackage(bp)

	c.mu.Lock()
	pos := c.SyncedBoard.PositionCAD
	if pos == (math3d.Vec3{}) {
		pos = math3d.Vec3{X: 2.1, Y: 0.0, Z: 0.05}
	}
	standoffMM := c.SyncedBoard.StandoffMM
	if standoffMM <= 0 {
		standoffMM = 6.0
	}
	parentID := c.SyncedBoard.ParentID
	if parentID == "" {
		parentID = "avionics_tray_fwd"
	}
	mb := mechatronics.MountedBoard{
		InstanceID:  cleanBP.ID,
		ParentID:    parentID,
		PositionCAD: pos,
		StandoffMM:  standoffMM,
		Board:       cleanBP,
	}
	standoffs := mb.GenerateStandoffFasteners()
	totalMassG, powerW := computeBoardMassAndPower(cleanBP, standoffs)

	c.SyncedBoard = mb
	c.SyncedStandoffs = standoffs
	c.BoardSyncSeq++
	c.BoardSyncSource = source
	c.BoardSyncAt = time.Now()
	c.SyncedBoardMassG = totalMassG
	c.SyncedBoardPowerW = powerW
	c.LastBoardSyncSummary = formatBoardSyncSummary(cleanBP, len(standoffs), totalMassG)

	// Couple board geometry, mass, and electrical/thermal budget into LiveHardware.
	if c.LiveHardware == nil {
		c.LiveHardware = &hardware.HardwareLayout{FuelFraction: 1.0}
	}
	upsertBoardHardwareItem(c.LiveHardware, mb, totalMassG/1000.0, powerW/1000.0)
	c.setHardwareAutoDefault(false)
	hwSnap := c.LiveHardware.Clone()
	c.cachedHWValid = false
	st := c.Store
	c.mu.Unlock()

	if st != nil {
		m := st.Snapshot()
		c.mu.RLock()
		mach := c.AeroMach
		matID := ""
		if c.ActiveLivery != nil {
			matID = c.ActiveLivery.ComponentMaterials["fuselage"]
		}
		c.mu.RUnlock()
		if mach <= 0 {
			mach = 0.65
		}
		packRep := hardware.AuditPackaging(m, hwSnap)
		hwMassRep := hardware.ComputeBuiltUpMass(m, hwSnap, matID)
		hwDeltas := hardware.ComputeCoupledDeltas(m, hwSnap, mach)
		massSt := computeLiveMass(m, hwSnap)
		c.mu.Lock()
		c.LiveMass = massSt
		c.LiveHWPack = packRep
		c.LiveHWMass = hwMassRep
		c.LiveHWDeltas = hwDeltas
		c.mu.Unlock()
	}

	c.RebuildScene()
	c.LogConsole("BOARD", "Synced .np-board %s (%s): %.1fx%.1f mm, %.1f g, %d standoffs, %d rails",
		cleanBP.ID, source, cleanBP.LengthMM, cleanBP.WidthMM, totalMassG, len(standoffs), len(cleanBP.PowerRails))
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	return nil
}

// SyncedBoardSnapshot returns a thread-safe deep copy of the active mounted board,
// standoff fasteners, and live Trace link status.
func (c *Controller) SyncedBoardSnapshot() SyncedBoardState {
	if c == nil {
		return SyncedBoardState{}
	}
	c.mu.RLock()
	if c.isBlankDefaultBoardLocked() {
		lm := c.liveMesh
		snap := SyncedBoardState{
			HILBusVoltV:          c.LiveHILBusVoltV,
			HILActuatorAuthority: c.LiveHILActuatorAuthority,
			MeshActive:           lm != nil,
		}
		c.mu.RUnlock()
		return snap
	}
	mb := c.SyncedBoard
	mb.Board = cloneBoardPackage(mb.Board)
	standoffs := append([]mechatronics.FastenerInstance(nil), c.SyncedStandoffs...)
	lm := c.liveMesh
	snap := SyncedBoardState{
		Mounted:              mb,
		Standoffs:            standoffs,
		Seq:                  c.BoardSyncSeq,
		Source:               c.BoardSyncSource,
		SyncedAt:             c.BoardSyncAt,
		Summary:              c.LastBoardSyncSummary,
		TotalMassG:           c.SyncedBoardMassG,
		PowerBudgetW:         c.SyncedBoardPowerW,
		HarnessMassG:         c.HarnessMassG,
		HarnessBundleCount:   c.HarnessBundleCount,
		HarnessSeq:           c.HarnessSyncSeq,
		HILSeq:               c.LiveHILSeq,
		HILBusVoltV:          c.LiveHILBusVoltV,
		HILActuatorAuthority: c.LiveHILActuatorAuthority,
		LastActionStatus:     c.LastMeshActionStatus,
		LastActionErr:        c.LastMeshActionErr,
		MeshActive:           lm != nil,
	}
	if c.SyncedHarness != nil {
		snap.HarnessSystemID = c.SyncedHarness.SystemID
		snap.HarnessBoardCount = len(c.SyncedHarness.Boards)
	}
	if c.LiveHILCmd != nil {
		snap.HILActive = true
		snap.HILArch = c.LiveHILCmd.Arch
		snap.HILFaultActive = c.LiveHILCmd.FaultActive
		snap.HILFaultKind = c.LiveHILCmd.FaultKind
		snap.HILPeakJunctionC = c.LiveHILCmd.PeakJunctionC
		snap.HILThrottle = c.LiveHILCmd.Throttle
	}
	c.mu.RUnlock()
	snap.BayEnv = c.ComputeAirframeEnv()

	if lm != nil {
		for _, fm := range lm.CachedForeignMenus() {
			if strings.EqualFold(fm.TargetAppID, "trace") || strings.HasPrefix(strings.ToLower(fm.ID), "trace.") {
				if fm.Running {
					snap.TraceConnected = true
					break
				}
			}
		}
	}
	return snap
}

// SyncedBoardSeq returns the monotonic update sequence counter for the synced .np-board.
func (c *Controller) SyncedBoardSeq() uint64 {
	if c == nil {
		return 0
	}
	c.mu.RLock()
	seq := c.BoardSyncSeq
	c.mu.RUnlock()
	return seq
}

// RequestIronBirdFocusAndRun switches the active workspace to Flight/Iron-Bird,
// queues focusing the Iron-Bird & Bus Studio panel, and triggers an immediate bench run.
func (c *Controller) RequestIronBirdFocusAndRun() {
	if c == nil {
		return
	}
	c.SetWorkspace(WorkspaceFly)
	c.SetActiveDocTab(5)
	c.mu.Lock()
	c.pendingFocusPanel = "ironbird_studio"
	c.mu.Unlock()
	c.pendingIronBirdRun.Store(true)
	c.MarkDirty(DirtyLayout | DirtyCharts)
}

// ConsumePendingIronBirdRun atomically checks and clears a queued Iron-Bird run request.
func (c *Controller) ConsumePendingIronBirdRun() bool {
	if c == nil {
		return false
	}
	return c.pendingIronBirdRun.Swap(false)
}

// ConsumePendingFocusPanel atomically reads and clears any queued dock panel focus target.
func (c *Controller) ConsumePendingFocusPanel() string {
	if c == nil {
		return ""
	}
	c.mu.Lock()
	target := c.pendingFocusPanel
	c.pendingFocusPanel = ""
	c.mu.Unlock()
	return target
}

// InvokeForeignApp invokes a sibling app menu action (e.g. "trace.edit_pcb" or
// "trace.open_harness") asynchronously without blocking Gio's UI goroutine.
func (c *Controller) InvokeForeignApp(menuID, targetType, targetID string) {
	if c == nil {
		return
	}
	if strings.TrimSpace(targetID) == "" {
		targetID = c.SyncedBoardSnapshot().Mounted.Board.ID
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
		defer cancel()
		_, _ = c.InvokeForeignAppSync(ctx, menuID, targetType, targetID)
	}()
}

// InvokeForeignAppSync invokes a sibling app menu action synchronously with ctx,
// recording status feedback and marking the UI dirty.
func (c *Controller) InvokeForeignAppSync(ctx context.Context, menuID, targetType, targetID string) (appmesh.ActionResult, error) {
	if c == nil {
		return appmesh.ActionResult{}, fmt.Errorf("controller is nil")
	}
	c.mu.RLock()
	lm := c.liveMesh
	c.mu.RUnlock()
	if lm == nil {
		err := fmt.Errorf("live cross-app mesh unavailable")
		c.setMeshActionStatus(fmt.Sprintf("Action %s failed: %v", menuID, err), true)
		c.LogConsole("MESH", "Invoke %q failed: %v", menuID, err)
		return appmesh.ActionResult{}, err
	}
	res, err := lm.InvokeForeignMenu(ctx, menuID, targetType, targetID)
	if err != nil {
		c.setMeshActionStatus(fmt.Sprintf("%s unavailable: %v", menuID, err), true)
		c.LogConsole("MESH", "Invoke %q (target=%s) failed: %v", menuID, targetID, err)
		return res, err
	}
	msg := fmt.Sprintf("Focused %s on %s", menuID, targetID)
	if res.Launched {
		msg = fmt.Sprintf("Launched %s on %s", menuID, targetID)
	}
	if strings.TrimSpace(res.Message) != "" {
		msg = res.Message
	}
	c.setMeshActionStatus(msg, false)
	c.LogConsole("MESH", "%s", msg)
	return res, nil
}

// SyncBoardToTrace broadcasts Aperture's current flight-controller .np-board to
// Trace over the live mesh without blocking Gio's UI thread.
func (c *Controller) SyncBoardToTrace() {
	if c == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_ = c.SyncBoardToTraceSync(ctx)
	}()
}

// SyncBoardToTraceSync broadcasts Aperture's current .np-board to Trace synchronously.
func (c *Controller) SyncBoardToTraceSync(ctx context.Context) error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	c.mu.RLock()
	lm := c.liveMesh
	bp := cloneBoardPackage(c.SyncedBoard.Board)
	c.mu.RUnlock()
	if lm == nil {
		err := fmt.Errorf("live cross-app mesh unavailable")
		c.setMeshActionStatus("Sync -> Trace failed: mesh unavailable", true)
		c.LogConsole("MESH", "Sync board -> Trace failed: %v", err)
		return err
	}
	if err := lm.PublishBoardLive(ctx, bp); err != nil {
		c.setMeshActionStatus(fmt.Sprintf("Sync -> Trace failed: %v", err), true)
		c.LogConsole("MESH", "Sync board %q -> Trace failed: %v", bp.ID, err)
		return err
	}
	msg := fmt.Sprintf("Broadcast %s (%.1fx%.1f mm, %.1f g) -> Trace", bp.ID, bp.LengthMM, bp.WidthMM, bp.MassG)
	c.setMeshActionStatus(msg, false)
	c.LogConsole("MESH", "%s", msg)
	return nil
}

func (c *Controller) setMeshActionStatus(msg string, isErr bool) {
	c.mu.Lock()
	c.LastMeshActionStatus = msg
	c.LastMeshActionErr = isErr
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

func computeBoardMassAndPower(bp mechatronics.BoardPackage, standoffs []mechatronics.FastenerInstance) (massG float64, powerW float64) {
	massG = bp.MassG
	for _, st := range standoffs {
		if spec, ok := mechatronics.LookupFastener(st.StandardID); ok {
			massG += mechatronics.FastenerUnitMassGrams(spec, st.LengthMM, st.MaterialID)
		} else {
			massG += 2.2
		}
	}
	for _, tn := range bp.ThermalNodes {
		powerW += tn.QuiescentW
	}
	if powerW <= 0 {
		for _, r := range bp.PowerRails {
			powerW += r.NominalVoltV * r.MaxCurrentA * 0.15
		}
	}
	return massG, powerW
}

func formatBoardSyncSummary(bp mechatronics.BoardPackage, standoffCount int, totalMassG float64) string {
	return fmt.Sprintf("%s · %.0f×%.0f mm · %.1f g · %d× M3 · %d rails",
		bp.ID, bp.LengthMM, bp.WidthMM, totalMassG, standoffCount, len(bp.PowerRails))
}

func upsertBoardHardwareItem(hw *hardware.HardwareLayout, mb mechatronics.MountedBoard, massKg, powerKW float64) {
	if hw == nil {
		return
	}
	bp := mb.Board
	name := strings.TrimSpace(bp.Name)
	if name == "" {
		name = bp.ID
	}
	lenM := math.Max(bp.LengthMM/1000.0, 0.02)
	widM := math.Max(bp.WidthMM/1000.0, 0.02)
	hgtM := math.Max((bp.ThicknessMM+bp.ComponentMaxHeightMM+mb.StandoffMM)/1000.0, 0.01)

	for i := range hw.Items {
		if hw.Items[i].ID == syncedBoardHardwareID {
			hw.Items[i].Name = name
			hw.Items[i].LengthM = lenM
			hw.Items[i].WidthM = widM
			hw.Items[i].HeightM = hgtM
			hw.Items[i].DryMassKg = massKg
			hw.Items[i].PowerDrawKW = powerKW
			hw.Items[i].HeatRejectKW = powerKW * 0.85
			return
		}
	}
	hw.Items = append(hw.Items, hardware.HardwareItem{
		ID:           syncedBoardHardwareID,
		CatalogID:    "flight_control_computer",
		Name:         name,
		Category:     hardware.CategoryAvionics,
		Mount:        hardware.MountInternal,
		Symmetric:    false,
		PositionCAD:  mb.PositionCAD,
		LengthM:      lenM,
		WidthM:       widM,
		HeightM:      hgtM,
		DryMassKg:    massKg,
		PowerDrawKW:  powerKW,
		HeatRejectKW: powerKW * 0.85,
	})
}

// ApplySyncedHarness stores a live aperture-harness/v1 3D wire bundle payload
// from Trace, adds its exact copper+ETFE harness mass to Aperture's CG/mass
// budget, and rebuilds the 3D scene so the wire bundles render inside the bay.
func (c *Controller) ApplySyncedHarness(payload busbridge.AirframeHarnessPayload, source string) error {
	if c == nil {
		return fmt.Errorf("controller is nil")
	}
	if strings.TrimSpace(payload.SystemID) == "" {
		return fmt.Errorf("aperture-harness: system_id is required")
	}
	if strings.TrimSpace(source) == "" {
		source = "trace-live"
	}

	cloned := busbridge.CloneHarnessPayload(payload)
	harnessMassG := cloned.TotalHarnessMassG
	if harnessMassG <= 0 {
		for _, b := range cloned.Bundles {
			if isFinite(b.MassG) && b.MassG > 0 {
				harnessMassG += b.MassG
			}
		}
	}
	if !isFinite(harnessMassG) || harnessMassG < 0 {
		return fmt.Errorf("aperture-harness: invalid harness mass")
	}

	c.mu.Lock()
	c.SyncedHarness = &cloned
	c.HarnessSyncSeq++
	c.HarnessMassG = harnessMassG
	c.HarnessBundleCount = len(cloned.Bundles)

	if c.LiveHardware == nil {
		c.LiveHardware = &hardware.HardwareLayout{FuelFraction: 1.0}
	}
	bayOrigin := c.SyncedBoard.PositionCAD
	if bayOrigin == (math3d.Vec3{}) {
		bayOrigin = math3d.Vec3{X: 2.1, Y: 0.0, Z: 0.05}
	}
	upsertHarnessHardwareItem(c.LiveHardware, bayOrigin, cloned, harnessMassG/1000.0)
	c.setHardwareAutoDefault(false)
	hwSnap := c.LiveHardware.Clone()
	c.cachedHWValid = false
	st := c.Store
	c.mu.Unlock()

	if st != nil {
		m := st.Snapshot()
		c.mu.RLock()
		mach := c.AeroMach
		matID := ""
		if c.ActiveLivery != nil {
			matID = c.ActiveLivery.ComponentMaterials["fuselage"]
		}
		c.mu.RUnlock()
		if mach <= 0 {
			mach = 0.65
		}
		packRep := hardware.AuditPackaging(m, hwSnap)
		hwMassRep := hardware.ComputeBuiltUpMass(m, hwSnap, matID)
		hwDeltas := hardware.ComputeCoupledDeltas(m, hwSnap, mach)
		massSt := computeLiveMass(m, hwSnap)
		if harnessMassG > 0 && len(m.MassItems) > 0 {
			hKg := harnessMassG / 1000.0
			if it := hwSnap.Find(syncedHarnessHardwareID); it != nil {
				oldM := massSt.MassKg
				newM := oldM + hKg
				if newM > 0 {
					massSt.CGCAD = math3d.Vec3{
						X: (massSt.CGCAD.X*oldM + it.PositionCAD.X*hKg) / newM,
						Y: (massSt.CGCAD.Y*oldM + it.PositionCAD.Y*hKg) / newM,
						Z: (massSt.CGCAD.Z*oldM + it.PositionCAD.Z*hKg) / newM,
					}
					massSt.MassKg = newM
				}
			}
		}
		c.mu.Lock()
		c.LiveMass = massSt
		c.LiveHWPack = packRep
		c.LiveHWMass = hwMassRep
		c.LiveHWDeltas = hwDeltas
		c.mu.Unlock()
	}

	c.RebuildScene()
	c.setMeshActionStatus(fmt.Sprintf("Synced 3D Harness %s (%d bundles, %.1f g Cu+ETFE)", cloned.SystemID, len(cloned.Bundles), harnessMassG), false)
	c.LogConsole("HARNESS", "Synced 3D avionics harness %s (%s): %d boards, %d bundles, %.1f g",
		cloned.SystemID, source, len(cloned.Boards), len(cloned.Bundles), harnessMassG)
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	return nil
}

// SetBayEnvelopeMM sets an explicit avionics bay interior envelope (mm) used for
// airframe-env/v1 broadcasts to Trace's 3D enclosure clash checker.
func (c *Controller) SetBayEnvelopeMM(lengthMM, widthMM, roofHeightMM float64) {
	if c == nil || !isFinitePositive(lengthMM) || !isFinitePositive(widthMM) || !isFinitePositive(roofHeightMM) {
		return
	}
	c.mu.Lock()
	if c.BayEnvOverride == nil {
		base := c.computeAirframeEnvLocked()
		c.BayEnvOverride = &base
	}
	c.BayEnvOverride.BayLengthMM = lengthMM
	c.BayEnvOverride.BayWidthMM = widthMM
	c.BayEnvOverride.BayRoofHeightMM = roofHeightMM
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetFlightConditionForEnv updates the flight altitude/Mach/ambient/airflow used for
// airframe-env/v1 broadcasts to Trace's live PDE thermal solver.
func (c *Controller) SetFlightConditionForEnv(altKM, mach, ambientC, airflowMPS float64) {
	if c == nil || !isFinite(altKM) || !isFinite(mach) || !isFinite(ambientC) || !isFinite(airflowMPS) {
		return
	}
	c.mu.Lock()
	c.PropAltM = altKM * 1000.0
	if mach >= 0 {
		c.AeroMach = mach
	}
	if c.BayEnvOverride == nil {
		base := c.computeAirframeEnvLocked()
		c.BayEnvOverride = &base
	}
	c.BayEnvOverride.AltitudeKM = altKM
	c.BayEnvOverride.Mach = mach
	c.BayEnvOverride.AmbientTempC = ambientC
	c.BayEnvOverride.BayAirflowMPS = airflowMPS
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// ComputeAirframeEnv computes the current airframe-env/v1 payload from Aperture's
// fuselage avionics bay geometry, live flight condition, and 28V bus load.
func (c *Controller) ComputeAirframeEnv() busbridge.AirframeEnvPayload {
	if c == nil {
		return busbridge.AirframeEnvPayload{
			SchemaVersion:   busbridge.TopicAirframeEnvV1,
			AircraftID:      "aperture-airframe",
			BayID:           "avionics_bay_fwd",
			BayLengthMM:     240.0,
			BayWidthMM:      160.0,
			BayRoofHeightMM: 32.0,
			AltitudeKM:      0.0,
			Mach:            0.65,
			AmbientTempC:    25.0,
			BayAirflowMPS:   2.0,
			GLoad:           1.0,
			BusCurrentA:     4.0,
		}
	}
	c.mu.RLock()
	env := c.computeAirframeEnvLocked()
	c.mu.RUnlock()
	return env
}

func (c *Controller) computeAirframeEnvLocked() busbridge.AirframeEnvPayload {
	acID := "aperture-airframe"
	acName := "Aperture Airframe"
	bayLenMM := 240.0
	bayWidMM := 160.0
	bayRoofMM := 32.0

	if c.Store != nil {
		if m := c.Store.Snapshot(); m != nil {
			if strings.TrimSpace(m.Meta.ID) != "" {
				acID = m.Meta.ID
			}
			if strings.TrimSpace(m.Meta.Name) != "" {
				acName = m.Meta.Name
			}
			if len(m.Geometry.Fuselages) > 0 && len(m.Geometry.Fuselages[0].Sections) >= 2 {
				f := m.Geometry.Fuselages[0]
				sec := f.Sections[len(f.Sections)/4]
				if sec.Width > 0.1 {
					bayWidMM = math.Max(120.0, math.Min(sec.Width*400.0, 480.0))
				}
				if sec.Height > 0.1 {
					bayRoofMM = math.Max(18.0, math.Min(sec.Height*120.0, 80.0))
				}
			}
		}
	}

	altKM := c.PropAltM / 1000.0
	if !isFinite(altKM) || altKM < 0 {
		altKM = 0.0
	}
	mach := c.AeroMach
	if !isFinite(mach) || mach <= 0 {
		mach = 0.65
	}
	// ISA ambient temperature with avionics bay self-heating (+15 C over OAT, min 15 C).
	oatC := 15.0 - 6.5*math.Min(altKM, 11.0)
	bayTempC := math.Max(15.0, oatC+20.0)
	airflowMPS := math.Max(0.2, 2.5*math.Exp(-altKM/10.0))
	gLoad := 1.0
	if isFinite(c.LatestTelem.Nz) && c.LatestTelem.Nz > 0.1 {
		gLoad = c.LatestTelem.Nz
	}
	busCurrentA := math.Max(c.SyncedBoardPowerW/28.0, 2.5)
	if c.LiveHILCmd != nil && c.LiveHILCmd.PeakCurrentA > busCurrentA {
		busCurrentA = c.LiveHILCmd.PeakCurrentA
	}

	env := busbridge.AirframeEnvPayload{
		SchemaVersion:   busbridge.TopicAirframeEnvV1,
		AircraftID:      acID,
		AircraftName:    acName,
		BayID:           c.SyncedBoard.ParentID,
		BayLengthMM:     math.Round(bayLenMM*10.0) / 10.0,
		BayWidthMM:      math.Round(bayWidMM*10.0) / 10.0,
		BayRoofHeightMM: math.Round(bayRoofMM*10.0) / 10.0,
		AltitudeKM:      math.Round(altKM*100.0) / 100.0,
		Mach:            math.Round(mach*100.0) / 100.0,
		AmbientTempC:    math.Round(bayTempC*10.0) / 10.0,
		BayAirflowMPS:   math.Round(airflowMPS*100.0) / 100.0,
		GLoad:           math.Round(gLoad*100.0) / 100.0,
		BusCurrentA:     math.Round(busCurrentA*10.0) / 10.0,
		TimestampUnixMS: time.Now().UnixMilli(),
	}
	if env.BayID == "" {
		env.BayID = "avionics_tray_fwd"
	}
	if c.BayEnvOverride != nil {
		ov := *c.BayEnvOverride
		if ov.BayLengthMM > 0 {
			env.BayLengthMM = ov.BayLengthMM
		}
		if ov.BayWidthMM > 0 {
			env.BayWidthMM = ov.BayWidthMM
		}
		if ov.BayRoofHeightMM > 0 {
			env.BayRoofHeightMM = ov.BayRoofHeightMM
		}
		env.AltitudeKM = ov.AltitudeKM
		env.Mach = ov.Mach
		env.AmbientTempC = ov.AmbientTempC
		env.BayAirflowMPS = ov.BayAirflowMPS
	}
	return env
}

// PublishAirframeEnvToTrace broadcasts Aperture's live bay envelope and flight
// condition to Trace asynchronously without blocking Gio's UI thread.
func (c *Controller) PublishAirframeEnvToTrace() {
	if c == nil {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
		defer cancel()
		_, _ = c.PublishAirframeEnvToTraceSync(ctx)
	}()
}

// PublishAirframeEnvToTraceSync broadcasts Aperture's live airframe-env/v1 payload
// to Trace synchronously.
func (c *Controller) PublishAirframeEnvToTraceSync(ctx context.Context) (busbridge.AirframeEnvPayload, error) {
	if c == nil {
		return busbridge.AirframeEnvPayload{}, fmt.Errorf("controller is nil")
	}
	c.mu.RLock()
	lm := c.liveMesh
	env := c.computeAirframeEnvLocked()
	c.mu.RUnlock()
	if lm == nil {
		err := fmt.Errorf("live cross-app mesh unavailable")
		c.setMeshActionStatus("Push Bay Env -> Trace failed: mesh unavailable", true)
		return env, err
	}
	if err := lm.PublishAirframeEnv(ctx, env); err != nil {
		c.setMeshActionStatus(fmt.Sprintf("Push Bay Env -> Trace failed: %v", err), true)
		return env, err
	}
	c.mu.Lock()
	c.LastPublishedBayEnv = env
	c.mu.Unlock()
	msg := fmt.Sprintf("Pushed Bay Env -> Trace (Roof %.1f mm · Alt %.1f km · %.1f °C)", env.BayRoofHeightMM, env.AltitudeKM, env.AmbientTempC)
	c.setMeshActionStatus(msg, false)
	c.LogConsole("MESH", "%s", msg)
	return env, nil
}

// ApplyLiveHILCommand ingests a Trace VirtualBench hil-telemetry/v1 packet,
// updates Aperture's live 28V bus sag & actuator authority under shoot-through
// or thermal-runaway faults, and publishes 6-DOF sensor feedback back to Trace.
func (c *Controller) ApplyLiveHILCommand(pkt busbridge.HILTelemetryPayload) busbridge.HILTelemetryPayload {
	if c == nil {
		return busbridge.HILTelemetryPayload{}
	}
	busV := 28.0 - math.Min(1.2, math.Max(0, pkt.PeakCurrentA)*0.02)
	authority := 1.0
	if pkt.FaultActive {
		kind := strings.ToUpper(strings.TrimSpace(pkt.FaultKind))
		switch {
		case strings.Contains(kind, "SHOOT") || strings.Contains(kind, "OVERCURRENT"):
			sag := math.Max(6.5, math.Min(11.5, pkt.PeakCurrentA*0.045))
			busV = math.Max(15.0, 28.0-sag)
			authority = 0.35
		case strings.Contains(kind, "THERMAL"):
			busV = 22.4
			authority = 0.50
		case strings.Contains(kind, "BROWNOUT"):
			busV = 19.5
			authority = 0.40
		default:
			busV = 21.8
			authority = 0.55
		}
	}

	c.mu.Lock()
	cp := pkt
	c.LiveHILCmd = &cp
	c.LiveHILSeq++
	c.LiveHILBusVoltV = math.Round(busV*100.0) / 100.0
	c.LiveHILActuatorAuthority = authority

	// Step the live VehiclePlant with incoming Trace HIL overrides so external
	// firmware flies the jet when AVIONICS_FC is energized, and freezes FBW if popped.
	plant := c.ensureVehiclePlantLocked()
	hilOv := c.buildPlantHILOverrideLocked()
	if snap, err := plant.Step(0.05, c.buildPlantAmbientEnvLocked(), hilOv); err == nil {
		c.vehiclePlantSnap = snap
		c.mirrorPlantRigTo3DLocked(snap)
		if !snap.ComputerOnline {
			authority = 0.0
			c.LiveHILActuatorAuthority = 0.0
		}
	} else {
		// Fallback direct actuator update if plant step fails.
		c.AileronDeg = pkt.Aileron * 22.0 * authority
		c.ElevatorDeg = pkt.Elevator * 18.0 * authority
		c.RudderDeg = pkt.Rudder * 20.0 * authority
	}
	// Preserve direct authority-scaled deflections when plant is cold-and-dark
	// unless AVIONICS_FC breaker was explicitly popped.
	if brk, ok := plant.Power.Breakers["AVIONICS_FC"]; !ok || !brk.Tripped {
		if c.vehiclePlantSnap != nil && !c.vehiclePlantSnap.ComputerOnline {
			c.AileronDeg = pkt.Aileron * 22.0 * authority
			c.ElevatorDeg = pkt.Elevator * 18.0 * authority
			c.RudderDeg = pkt.Rudder * 20.0 * authority
		}
	}

	env := c.computeAirframeEnvLocked()
	airspeed := math.Max(45.0, env.Mach*340.3*math.Sqrt(math.Max(0.75, 1.0-0.022*math.Min(env.AltitudeKM, 11.0))))
	feedback := busbridge.HILTelemetryPayload{
		SchemaVersion: busbridge.TopicHILTelemetryV1,
		Direction:     busbridge.HILDirectionApertureToTrace,
		SourceApp:     "aperture",
		BoardID:       pkt.BoardID,
		Arch:          pkt.Arch,
		Seq:           c.LiveHILSeq,
		Throttle:      pkt.Throttle * authority,
		Aileron:       pkt.Aileron * authority,
		Elevator:      pkt.Elevator * authority,
		Rudder:        pkt.Rudder * authority,
		FaultActive:   pkt.FaultActive,
		FaultKind:     pkt.FaultKind,
		PeakJunctionC: pkt.PeakJunctionC,
		PeakCurrentA:  pkt.PeakCurrentA,
		AltitudeM:     env.AltitudeKM * 1000.0,
		AirspeedMPS:   math.Round(airspeed*10.0) / 10.0,
		PitchDeg:      math.Round((pkt.Elevator*12.0*authority)*100.0) / 100.0,
		RollDeg:       math.Round((pkt.Aileron*25.0*authority)*100.0) / 100.0,
		YawRateDPS:    math.Round((pkt.Rudder*15.0*authority)*100.0) / 100.0,
		BusVoltageV:   c.LiveHILBusVoltV,
		BayTempC:      env.AmbientTempC,
	}
	c.LiveHILFeedback = feedback
	lm := c.liveMesh
	c.mu.Unlock()

	if lm != nil {
		go func(fb busbridge.HILTelemetryPayload) {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			_ = lm.PublishHILTelemetry(ctx, fb)
		}(feedback)
	}

	if pkt.FaultActive {
		c.LogConsole("HIL", "Virtual HIL FAULT [%s] -> 28V bus sag %.2f V, actuator authority %.0f%%",
			pkt.FaultKind, feedback.BusVoltageV, authority*100.0)
	}
	c.MarkDirty(DirtyLayout | DirtyCharts)
	return feedback
}

func upsertHarnessHardwareItem(hw *hardware.HardwareLayout, bayOrigin math3d.Vec3, payload busbridge.AirframeHarnessPayload, massKg float64) {
	if hw == nil {
		return
	}
	// Compute 3D centroid of harness bundles in CAD meters.
	var sum math3d.Vec3
	count := 0
	for _, bun := range payload.Bundles {
		for _, wp := range bun.Waypoints3D {
			sum.X += bayOrigin.X + wp.X/1000.0
			sum.Y += bayOrigin.Y + wp.Y/1000.0
			sum.Z += bayOrigin.Z + wp.Z/1000.0
			count++
		}
	}
	pos := bayOrigin
	if count > 0 {
		pos = math3d.Vec3{
			X: sum.X / float64(count),
			Y: sum.Y / float64(count),
			Z: sum.Z / float64(count),
		}
	}
	name := "Avionics 3D Wire Harness (" + payload.SystemID + ")"
	for i := range hw.Items {
		if hw.Items[i].ID == syncedHarnessHardwareID {
			hw.Items[i].Name = name
			hw.Items[i].PositionCAD = pos
			hw.Items[i].DryMassKg = massKg
			return
		}
	}
	hw.Items = append(hw.Items, hardware.HardwareItem{
		ID:          syncedHarnessHardwareID,
		CatalogID:   "avionics_wire_harness",
		Name:        name,
		Category:    hardware.CategoryAvionics,
		Mount:       hardware.MountInternal,
		Symmetric:   false,
		PositionCAD: pos,
		LengthM:     0.25,
		WidthM:      0.10,
		HeightM:     0.04,
		DryMassKg:   massKg,
	})
}
