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

	"github.com/Ingeniumware/aperture/pkg/busbridge"
	"github.com/Ingeniumware/aperture/pkg/hardware"
	"github.com/Ingeniumware/gongjang-core/pkg/appmesh"
	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
	"github.com/Ingeniumware/gongjang-core/pkg/mechatronics"
)

const (
	syncedBoardHardwareID = "np_board_fc"
	maxBoardFileBytes     = 4 << 20 // 4 MiB safety cap for .np-board JSON import
)

// SyncedBoardState is a race-free immutable snapshot of Aperture's mounted
// .np-board PCB, generated 3D M3 standoffs, and cross-app Trace link status.
type SyncedBoardState struct {
	Mounted          mechatronics.MountedBoard
	Standoffs        []mechatronics.FastenerInstance
	Seq              uint64
	Source           string
	SyncedAt         time.Time
	Summary          string
	TotalMassG       float64
	PowerBudgetW     float64
	LastActionStatus string
	LastActionErr    bool
	MeshActive       bool
	TraceConnected   bool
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
	mb := c.SyncedBoard
	mb.Board = cloneBoardPackage(mb.Board)
	standoffs := append([]mechatronics.FastenerInstance(nil), c.SyncedStandoffs...)
	lm := c.liveMesh
	snap := SyncedBoardState{
		Mounted:          mb,
		Standoffs:        standoffs,
		Seq:              c.BoardSyncSeq,
		Source:           c.BoardSyncSource,
		SyncedAt:         c.BoardSyncAt,
		Summary:          c.LastBoardSyncSummary,
		TotalMassG:       c.SyncedBoardMassG,
		PowerBudgetW:     c.SyncedBoardPowerW,
		LastActionStatus: c.LastMeshActionStatus,
		LastActionErr:    c.LastMeshActionErr,
		MeshActive:       lm != nil,
	}
	c.mu.RUnlock()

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
