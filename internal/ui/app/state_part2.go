package app

import (
	"context"
	"encoding/binary"
	"fmt"
	"github.com/NullPunktsystems/Aperture/pkg/busbridge"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Gongjang-core/pkg/userplugin"
	"hash/fnv"
	"math"
	"strings"
	"time"
)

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
	_, _ = c.DispatchPluginHook(context.Background(), userplugin.EventOnSolve, nil)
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
		c.setSingleSelectionLocked(0, rec.selBefore)
		c.mu.Unlock()
		c.refreshHardwareCoupling(c.Store.Snapshot())
		return nil
	}
	isCombined := len(c.undoStack) > 0 && c.undoStack[len(c.undoStack)-1].kind == editKindCombined
	hasModelRec := len(c.undoStack) > 0 && (c.undoStack[len(c.undoStack)-1].kind == editKindModel || isCombined)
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
	if isCombined && popped.hwBefore != nil {
		c.LiveHardware = popped.hwBefore.Clone()
	}
	c.LiveRig = kinematics.DefaultRigForModel(cur)
	c.mu.Unlock()
	if isCombined {
		c.refreshHardwareCoupling(cur)
	}
	c.InitEvoDefaults()
	c.RefreshLivePhysics(context.Background())
	_, _ = c.DispatchPluginHook(context.Background(), userplugin.EventOnSolve, nil)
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
		c.setSingleSelectionLocked(0, rec.selAfter)
		c.mu.Unlock()
		c.refreshHardwareCoupling(c.Store.Snapshot())
		return nil
	}
	isCombined := len(c.redoStack) > 0 && c.redoStack[len(c.redoStack)-1].kind == editKindCombined
	hasModelRec := len(c.redoStack) > 0 && (c.redoStack[len(c.redoStack)-1].kind == editKindModel || isCombined)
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
	if isCombined && popped.hwAfter != nil {
		c.LiveHardware = popped.hwAfter.Clone()
	}
	c.LiveRig = kinematics.DefaultRigForModel(cur)
	c.mu.Unlock()
	if isCombined {
		c.refreshHardwareCoupling(cur)
	}
	c.InitEvoDefaults()
	c.RefreshLivePhysics(context.Background())
	_, _ = c.DispatchPluginHook(context.Background(), userplugin.EventOnSolve, nil)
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

// TranslatePreviewMultiInPlace performs a sub-millisecond, race-free translation
// of multiple selected airframe components and/or hardware parts directly on a
// shallow-cloned Scene snapshot during multi-part GizmoMove drags.
func (c *Controller) TranslatePreviewMultiInPlace(compIDs []uint32, hwIDs []string, delta math3d.Vec3) bool {
	if c == nil || (len(compIDs) == 0 && len(hwIDs) == 0) {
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
	hwTargetCompIDs := make(map[uint32]bool, len(hwIDs)*2)
	if len(hwIDs) > 0 && c.LiveHardware != nil {
		for _, id := range hwIDs {
			for _, cid := range resolveAllCompIDsInHardwareLayout(c.LiveHardware, id) {
				hwTargetCompIDs[cid] = true
			}
		}
	}
	c.mu.Unlock()

	sc := *base
	dx, dy, dz := float32(delta.X), float32(delta.Y), float32(delta.Z)
	movedAny := false

	if len(compIDs) > 0 && base.Primary != nil {
		compSet := make(map[uint32]bool, len(compIDs))
		for _, cid := range compIDs {
			if cid > 0 {
				compSet[cid] = true
			}
		}
		if len(compSet) > 0 {
			sc.Primary = translateMeshByCompIDSet(base.Primary, compSet, dx, dy, dz)
			movedAny = true
		}
	}

	if len(hwIDs) > 0 && len(base.HardwareParts) > 0 {
		parts := make([]scene.MovingPartMesh, len(base.HardwareParts))
		copy(parts, base.HardwareParts)
		for i := range parts {
			mp := parts[i]
			if mp.Mesh == nil {
				continue
			}
			isMatch := false
			for cid := range hwTargetCompIDs {
				if hasMeshCompID(mp.Mesh, cid) {
					isMatch = true
					break
				}
			}
			if !isMatch {
				for _, id := range hwIDs {
					if id != "" && strings.Contains(mp.Role, id) {
						isMatch = true
						break
					}
				}
			}
			if !isMatch {
				continue
			}
			parts[i].Mesh = translateMeshAllVerts(mp.Mesh, dx, dy, dz)
			movedAny = true
		}
		sc.HardwareParts = parts
	}

	if !movedAny {
		return false
	}
	if base.Gizmo != nil {
		g := *base.Gizmo
		g.Origin = g.Origin.Add(delta)
		sc.Gizmo = &g
	}
	c.sceneSnap.Store(&sc)
	c.sceneVersion.Add(1)
	c.MarkDirty(DirtySceneGeom | DirtyCamera)
	return true
}

func translateMeshByCompIDSet(src *scene.MeshBuffer, compSet map[uint32]bool, dx, dy, dz float32) *scene.MeshBuffer {
	cp := *src
	pos := make([]float32, len(src.Positions))
	copy(pos, src.Positions)
	nVerts := len(pos) / 3
	moved := make([]bool, nVerts)
	nTris := min(len(src.ComponentID), len(src.Indices)/3)
	for t := 0; t < nTris; t++ {
		if !compSet[src.ComponentID[t]] {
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

// SetActiveGizmoAxis updates the active 3D gizmo axis under c.mu.
func (c *Controller) SetActiveGizmoAxis(axis int) {
	c.mu.Lock()
	c.activeGizmoAxis = axis
	c.mu.Unlock()
}

// GetActiveGizmoAxis returns the active 3D gizmo axis under c.mu.
func (c *Controller) GetActiveGizmoAxis() int {
	c.mu.RLock()
	axis := c.activeGizmoAxis
	c.mu.RUnlock()
	return axis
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
	selComps, selHWIDs := c.selectedSnapshotsLocked()
	gizmoMode := c.GizmoMode
	mode := c.Mode
	showLoopEditor := c.ShowLoopEditor
	activeStation := c.ActiveStation
	activeGizmoAxis := c.activeGizmoAxis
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
		if showRCS {
			overlay = c.buildSceneRCSOverlay(meshBuf)
		}
		if overlay == nil {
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
	if workspaceForMode(mode) == WorkspaceModel && cur != nil {
		nFus := len(cur.Geometry.Fuselages)
		if len(selComps)+len(selHWIDs) > 1 {
			if centroid, ok := computeSelectionCentroid(selComps, selHWIDs, cur, hwLayout, meshBuf); ok {
				gizmo = &scene.GizmoState{
					Visible:    true,
					Origin:     centroid,
					ActiveAxis: activeGizmoAxis,
					Mode:       gizmoMode,
				}
			}
		} else if sel == 0 && selHWID != "" && hwLayout != nil {
			if it := hwLayout.Find(selHWID); it != nil {
				gizmo = &scene.GizmoState{
					Visible:    true,
					Origin:     it.PositionCAD,
					ActiveAxis: activeGizmoAxis,
					Mode:       gizmoMode,
				}
			}
		} else if showLoopEditor && nFus > 0 {
			fIdx := activeFuselageIndexFor(cur, sel)
			f := cur.Geometry.Fuselages[fIdx]
			if len(f.Sections) > 0 {
				sIdx := activeStation
				if sIdx < 0 || sIdx >= len(f.Sections) {
					sIdx = len(f.Sections) / 2
				}
				sec := f.Sections[sIdx]
				gizmo = &scene.GizmoState{
					Visible:    true,
					Origin:     math3d.Vec3{X: f.OriginCAD.X + sec.StationX, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z + sec.CenterZ},
					ActiveAxis: activeGizmoAxis,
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
					ActiveAxis: activeGizmoAxis,
					Mode:       gizmoMode,
				}
				if len(f.Sections) > 0 {
					sIdx := activeStation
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
					ActiveAxis: activeGizmoAxis,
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

	var sceneSelComps map[uint32]bool
	if len(selComps)+len(selHWIDs) > 0 {
		sceneSelComps = make(map[uint32]bool, len(selComps)+len(selHWIDs)*2)
		for _, cid := range selComps {
			if cid > 0 {
				sceneSelComps[cid] = true
			}
		}
		if hwLayout != nil {
			for _, id := range selHWIDs {
				for _, cid := range resolveAllCompIDsInHardwareLayout(hwLayout, id) {
					sceneSelComps[cid] = true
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
		SelectedComps:       sceneSelComps,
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
