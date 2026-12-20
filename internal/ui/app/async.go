package app

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
	"github.com/NullPunktsystems/Gongjang-core/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/cycles"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

// WorkspaceKind represents one of Aperture's 5 clean, plain-English top-level workspaces.
type WorkspaceKind uint8

const (
	WorkspaceModel WorkspaceKind = iota
	WorkspaceAnalyze
	WorkspaceFly
	WorkspaceOptimize
	WorkspaceExport
)

// Label returns the plain-English workspace name for the top header bar.
func (w WorkspaceKind) Label() string {
	switch w {
	case WorkspaceAnalyze:
		return "Analyze"
	case WorkspaceFly:
		return "Fly"
	case WorkspaceOptimize:
		return "Optimize"
	case WorkspaceExport:
		return "Export"
	default:
		return "Model"
	}
}

func workspaceForMode(mode EngineeringMode) WorkspaceKind {
	switch mode {
	case ModeAero, ModeStructProp, ModeStealthRadar:
		return WorkspaceAnalyze
	case ModeFlightFBW:
		return WorkspaceFly
	case ModeEvolution:
		return WorkspaceOptimize
	case ModeBlueprint, ModeAIMCP:
		return WorkspaceExport
	default:
		return WorkspaceModel
	}
}

// ActiveWorkspace maps the current EngineeringMode to its top-level workspace.
func (c *Controller) ActiveWorkspace() WorkspaceKind {
	if c == nil {
		return WorkspaceModel
	}
	c.mu.RLock()
	mode := c.Mode
	c.mu.RUnlock()
	return workspaceForMode(mode)
}

// SetWorkspace switches to one of the 5 top-level workspaces while preserving
// the active sub-tab in Analyze or Export.
func (c *Controller) SetWorkspace(ws WorkspaceKind) {
	switch ws {
	case WorkspaceModel:
		c.mu.Lock()
		c.Mode = ModeCAD
		c.mu.Unlock()
	case WorkspaceAnalyze:
		c.mu.RLock()
		tab := c.AnalyzeSubTab
		c.mu.RUnlock()
		c.SetAnalyzeSubTab(tab)
		return
	case WorkspaceFly:
		c.mu.Lock()
		c.Mode = ModeFlightFBW
		c.mu.Unlock()
	case WorkspaceOptimize:
		c.mu.Lock()
		c.Mode = ModeEvolution
		c.mu.Unlock()
	case WorkspaceExport:
		c.mu.RLock()
		tab := c.ExportSubTab
		c.mu.RUnlock()
		c.SetExportSubTab(tab)
		return
	}
	c.MarkDirty(DirtyLayout)
}

// SetAnalyzeSubTab selects 0=Aerodynamics, 1=Propulsion, 2=Structures & FSI, 3=Stealth & Radar.
func (c *Controller) SetAnalyzeSubTab(tab int) {
	if tab < 0 || tab > 3 {
		tab = 0
	}
	c.mu.Lock()
	c.AnalyzeSubTab = tab
	switch tab {
	case 0:
		c.Mode = ModeAero
	case 1, 2:
		c.Mode = ModeStructProp
	case 3:
		c.Mode = ModeStealthRadar
	}
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// SetExportSubTab selects 0=Blueprints, 1=DFM & TDP, 2=Requirements & PLM, 3=AI / MCP.
func (c *Controller) SetExportSubTab(tab int) {
	if tab < 0 || tab > 3 {
		tab = 0
	}
	c.mu.Lock()
	c.ExportSubTab = tab
	switch tab {
	case 0, 1, 2:
		c.Mode = ModeBlueprint
	case 3:
		c.Mode = ModeAIMCP
	}
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// ActiveLayoutKey returns the dock layout key for the active workspace and sub-tab.
func (c *Controller) ActiveLayoutKey() string {
	switch c.ActiveWorkspace() {
	case WorkspaceAnalyze:
		switch c.AnalyzeSubTab {
		case 1:
			return "prop"
		case 2:
			return "struct_only"
		case 3:
			return "stealth_radar"
		default:
			return "aero"
		}
	case WorkspaceFly:
		return "flight_fbw"
	case WorkspaceOptimize:
		return "evo"
	case WorkspaceExport:
		switch c.ExportSubTab {
		case 1:
			return "export_dfm"
		case 2:
			return "export_plm"
		case 3:
			return "ai_mcp"
		default:
			return "blueprint"
		}
	default:
		return "cad"
	}
}

const (
	asyncTaskPhysics = "bg-physics"
	asyncTaskCycles  = "cycles-render"
)

func (c *Controller) asyncRunner() *async.Runner {
	c.runnerOnce.Do(func() {
		c.runner = async.NewRunner(func() {
			c.MarkDirty(DirtyLayout)
		})
	})
	return c.runner
}

// IsComputing reports whether a background physics solver refresh is currently running.
func (c *Controller) IsComputing() bool {
	return c.bgComputing.Load()
}

// CommitEditInteractive applies a reversible model.Command immediately on the UI thread,
// rebuilds the 3D scene mesh in <2ms, and schedules heavy physics solvers asynchronously
// (debounced 150ms) so dragging sliders or 3D gizmos NEVER blocks the UI.
func (c *Controller) CommitEditInteractive(cmd model.Command) error {
	cur, _, err := c.Store.Commit(cmd)
	if err != nil {
		return err
	}
	c.mu.Lock()
	c.LiveRig = kinematics.DefaultRigForModel(cur)
	beforeRev, afterRev := c.advanceRevLocked()
	c.undoStack = append(c.undoStack, editRecord{
		kind:      editKindModel,
		desc:      cmd.Description(),
		beforeRev: beforeRev,
		afterRev:  afterRev,
	})
	c.trimUndoStackLocked()
	c.redoStack = c.redoStack[:0]
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "CAD",
		Message: cmd.Description(),
	})
	c.physicsGen.Add(1)
	c.mu.Unlock()
	c.updateFastHardwareCoupling(cur)
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	c.ScheduleBackgroundRefresh(150 * time.Millisecond)
	return nil
}

// CommitCombinedEditInteractive atomically commits a model.Command together with a
// LiveHardware mutation in a single Undo/Redo entry.
func (c *Controller) CommitCombinedEditInteractive(cmd model.Command, desc string, hwMut func(*hardware.HardwareLayout) bool) error {
	if cmd == nil && hwMut == nil {
		return nil
	}
	if hwMut == nil {
		return c.CommitEditInteractive(cmd)
	}
	if cmd == nil {
		c.commitHardwareEdit(desc, hwMut, nil)
		return nil
	}
	cur, _, err := c.Store.Commit(cmd)
	if err != nil {
		return err
	}
	c.mu.Lock()
	var hwBefore, hwAfter *hardware.HardwareLayout
	selBefore := c.SelectedHardwareID
	if c.LiveHardware != nil {
		hwBefore = c.LiveHardware.Clone()
		hwMut(c.LiveHardware)
		c.setHardwareAutoDefault(false)
		hwAfter = c.LiveHardware.Clone()
	}
	c.LiveRig = kinematics.DefaultRigForModel(cur)
	if desc == "" {
		desc = cmd.Description()
	}
	beforeRev, afterRev := c.advanceRevLocked()
	c.undoStack = append(c.undoStack, editRecord{
		kind:      editKindCombined,
		desc:      desc,
		hwBefore:  hwBefore,
		hwAfter:   hwAfter,
		selBefore: selBefore,
		selAfter:  c.SelectedHardwareID,
		beforeRev: beforeRev,
		afterRev:  afterRev,
	})
	c.trimUndoStackLocked()
	c.redoStack = c.redoStack[:0]
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "CAD",
		Message: desc,
	})
	c.mu.Unlock()
	c.refreshHardwareCoupling(cur)
	return nil
}

// UpdateHardwareItems mutates multiple hardware items in a single Undo/Redo entry.
func (c *Controller) UpdateHardwareItems(desc string, mut func(*hardware.HardwareLayout) bool) bool {
	return c.commitHardwareEdit(desc, mut, nil)
}

// ScheduleBackgroundRefresh debounces and executes heavy physics solvers
// (Aero VLM, Structures, Radar RCS, Blueprint TDP, PLM) via a 1-slot latest-only
// coalescer that reuses its debounce timer and immediately cancels stale runs.
func (c *Controller) ScheduleBackgroundRefresh(debounce time.Duration) {
	c.scheduleBackgroundPhysicsCoalesced(debounce)
}

// CancelBackgroundRefresh cancels any pending or in-flight background physics refresh.
func (c *Controller) CancelBackgroundRefresh() {
	c.cancelBackgroundPhysicsCoalesced()
	c.CancelBlueprintAsync()
}

func conciseAircraftDisplayName(name string) string {
	s := strings.TrimSpace(name)
	for _, sep := range []string{" — ", " – ", " - "} {
		if idx := strings.Index(s, sep); idx > 0 {
			s = strings.TrimSpace(s[:idx])
			break
		}
	}
	if runes := []rune(s); len(runes) > 32 {
		s = strings.TrimSpace(string(runes[:31])) + "…"
	}
	return s
}

// ActiveAircraftShortName returns a crisp human-friendly name for the top-bar dropdown pill,
// Inspector header, and bottom status bar.
func (c *Controller) ActiveAircraftShortName() string {
	c.mu.RLock()
	refID := c.ActiveRefID
	projName := strings.TrimSpace(c.ProjectName)
	st := c.Store
	c.mu.RUnlock()

	if preset, ok := manifest.FindPreset(refID); ok && preset.ShortName != "" {
		return preset.ShortName
	}
	if projName != "" {
		return conciseAircraftDisplayName(projName)
	}
	if st != nil {
		if snap := st.Snapshot(); snap != nil && strings.TrimSpace(snap.Meta.Name) != "" {
			return conciseAircraftDisplayName(snap.Meta.Name)
		}
	}
	return "Aircraft"
}

func isScratchOrOpenTubeCanvas(activeRef string, cur *model.AircraftModel) bool {
	if activeRef == "" || activeRef == "blank" || !isBuiltInRefID(activeRef) {
		return true
	}
	if cur == nil {
		return false
	}
	for _, tag := range cur.Meta.Tags {
		t := strings.ToLower(strings.TrimSpace(tag))
		if t == "blank-scratch" || t == "custom" {
			return true
		}
	}
	nonCanopyCount := 0
	for _, f := range cur.Geometry.Fuselages {
		if f.IsCanopy() {
			continue
		}
		nonCanopyCount++
		if !(f.OpenNose && f.OpenAft) {
			return false
		}
	}
	return nonCanopyCount > 0
}

// buildMovingPartSceneMeshes syncs the live kinematics rig from UI sliders (or animation),
// computes aerodynamic/RCS deltas, and converts articulated PanelMeshes into scene.MovingPartMesh.
func (c *Controller) buildMovingPartSceneMeshes(cur *model.AircraftModel) []scene.MovingPartMesh {
	c.mu.Lock()
	if c.LiveRig == nil {
		c.LiveRig = kinematics.DefaultRigForModel(cur)
	}
	rig := c.LiveRig
	animating := c.Animating
	if animating {
		rig.StepAnimation(0.03, true)
	} else {
		for _, p := range rig.Parts {
			switch p.Kind {
			case kinematics.KindLandingGear:
				// GearDeploy01: 1=deployed (0 deg), 0=retracted (90 deg)
				rig.SetAngleDeg(p.ID, (1.0-c.GearDeploy01)*p.MaxAngleDeg)
			case kinematics.KindFlap:
				rig.SetAngleDeg(p.ID, c.FlapDeg)
			case kinematics.KindAileron, kinematics.KindFlaperon, kinematics.KindElevon:
				rig.SetAngleDeg(p.ID, c.AileronDeg)
			case kinematics.KindElevator:
				rig.SetAngleDeg(p.ID, c.ElevatorDeg)
			case kinematics.KindRudder:
				rig.SetAngleDeg(p.ID, c.RudderDeg)
			case kinematics.KindWeaponsBayDoor:
				rig.SetAngleDeg(p.ID, c.BayDoorDeg)
			case kinematics.KindCanopy:
				rig.SetAngleDeg(p.ID, c.CanopyDeg)
			case kinematics.KindTVCNozzle:
				rig.SetAngleDeg(p.ID, c.TVCPitchDeg)
			case kinematics.KindPropRotor:
				rig.SetAngleDeg(p.ID, c.RotorSpinDeg)
			}
		}
	}
	var wingAlbedo color.RGBA
	if c.ActiveLivery != nil {
		matID := c.ActiveLivery.ComponentMaterials["main_wing"]
		if matID == "" {
			matID = c.ActiveLivery.ComponentMaterials["fuselage"]
		}
		if mat, ok := materials.Lookup(matID); ok {
			// Darken by 10% so control surface panel seams read cleanly against the wing skin
			wingAlbedo = color.RGBA{
				R: uint8(float64(mat.Albedo.R) * 0.90),
				G: uint8(float64(mat.Albedo.G) * 0.90),
				B: uint8(float64(mat.Albedo.B) * 0.90),
				A: 255,
			}
		}
	}
	activeRef := strings.ToLower(strings.TrimSpace(c.ActiveRefID))
	movingKey := movingPartsCacheKey(cur, rig, wingAlbedo, activeRef)
	if !animating && c.cachedMovingValid && cur != nil && cur.Revision != "" && movingKey == c.cachedMovingKey {
		c.LiveKinDeltas = c.cachedKinDeltas
		cached := c.cachedMovingParts
		c.mu.Unlock()
		return cached
	}
	rigSnap := rig.Clone()
	deltas := kinematics.ComputePhysicsDeltas(cur, rigSnap)
	c.LiveKinDeltas = deltas
	c.mu.Unlock()

	isBlankCustom := isScratchOrOpenTubeCanvas(activeRef, cur)
	hasExplicitCanopy := false
	if cur != nil {
		for _, f := range cur.Geometry.Fuselages {
			if f.IsCanopy() {
				hasExplicitCanopy = true
				break
			}
		}
	}

	artMeshes := kinematics.BuildArticulatedMeshes(cur, rigSnap)
	partByID := make(map[string]kinematics.MovingPart, len(rigSnap.Parts))
	for _, p := range rigSnap.Parts {
		partByID[p.ID] = p
	}
	out := make([]scene.MovingPartMesh, 0, len(artMeshes))
	for _, am := range artMeshes {
		if am.Mesh == nil {
			continue
		}
		part, hasPart := partByID[am.PartID]
		deflected := false
		if hasPart {
			deflected = math.Abs(rigSnap.EffectiveAngleDeg(part)-part.DefaultDeg) > 0.25
		}
		// Wing/tail control surfaces are physically cut and deflected directly in Primary
		// via scene.BuildAircraftPreviewMeshWithControls, so skip duplicate kinematics wedges
		// here to guarantee zero ghost static flaps or Z-fighting during live FLY mode.
		switch am.Kind {
		case kinematics.KindAileron, kinematics.KindFlaperon, kinematics.KindElevon,
			kinematics.KindElevator, kinematics.KindRudder, kinematics.KindFlap, kinematics.KindSlat:
			continue
		case kinematics.KindCanopy:
			if isBlankCustom && !hasExplicitCanopy {
				continue
			}
		case kinematics.KindTVCNozzle, kinematics.KindPropRotor:
			if isBlankCustom {
				continue
			}
		case kinematics.KindLandingGear:
			if hasPart && rigSnap.DeployFraction(part) < 0.02 && !animating {
				continue
			}
		default:
			if !deflected && !animating {
				continue
			}
		}

		rb := am.Mesh.ToRenderBuffers()
		if rb == nil || len(rb.Positions) == 0 || len(rb.Indices) == 0 {
			continue
		}
		mb := &scene.MeshBuffer{
			Positions:   rb.Positions,
			Normals:     rb.Normals,
			Indices:     rb.Indices,
			ComponentID: rb.ComponentID,
			PanelID:     rb.PanelID,
			BBox:        math3d.EmptyBBox3(),
		}
		mb.ComputeBBox()
		var col color.RGBA
		if am.Kind != kinematics.KindCanopy && am.Kind != kinematics.KindLandingGear &&
			am.Kind != kinematics.KindTVCNozzle && am.Kind != kinematics.KindPropRotor && wingAlbedo.A > 0 {
			col = wingAlbedo
		}
		out = append(out, scene.MovingPartMesh{
			Mesh:      mb,
			Role:      am.Role,
			Deflected: deflected,
			Color:     col,
		})
	}
	if !animating && cur != nil && cur.Revision != "" {
		c.mu.Lock()
		c.cachedMovingParts = out
		c.cachedKinDeltas = deltas
		c.cachedMovingKey = movingKey
		c.cachedMovingValid = true
		c.mu.Unlock()
	}
	return out
}

// buildHardwareSceneMeshes converts a HardwareLayout into 3D scene.MovingPartMesh entries
// for swrast/Vulkan X-Ray cutaway & external store rendering using procedural hardware/engine meshes.
func buildHardwareSceneMeshes(layout *hardware.HardwareLayout, clashSet map[string]bool) []scene.MovingPartMesh {
	return buildHardwareSceneMeshesWithSkip(layout, clashSet, nil)
}

func buildHardwareSceneMeshesWithSkip(layout *hardware.HardwareLayout, clashSet, skipHW map[string]bool) []scene.MovingPartMesh {
	return buildHardwareSceneMeshesWithSkipWorkers(layout, clashSet, skipHW, 0)
}

func buildHardwareSceneMeshesWithSkipWorkers(layout *hardware.HardwareLayout, clashSet, skipHW map[string]bool, workers int) []scene.MovingPartMesh {
	if layout == nil || len(layout.Items) == 0 {
		return nil
	}
	return scene.BuildHardwarePartsWithOptions(layout, clashSet, scene.HardwarePartsOptions{
		SkipHardwareIDs: skipHW,
		Workers:         workers,
	})
}

// defaultPlacementForCatalog picks a sensible initial CAD position and symmetry flag
// for adding a hardware catalog entry onto the active aircraft.
func defaultPlacementForCatalog(m *model.AircraftModel, entry hardware.CatalogEntry) (math3d.Vec3, bool) {
	xMid := 6.0
	zMid := 0.0
	fLen := 12.0
	x0 := 0.0
	if m != nil && len(m.Geometry.Fuselages) > 0 && len(m.Geometry.Fuselages[0].Sections) >= 2 {
		f := m.Geometry.Fuselages[0]
		sFirst := f.Sections[0]
		sLast := f.Sections[len(f.Sections)-1]
		x0 = f.OriginCAD.X + sFirst.StationX
		fLen = math.Max(sLast.StationX-sFirst.StationX, 2.0)
		xMid = x0 + 0.50*fLen
		zMid = f.OriginCAD.Z + 0.5*(sFirst.CenterZ+sLast.CenterZ)
	}

	if entry.Mount == hardware.MountExternal {
		yWing := 2.4
		zWing := zMid - 0.5*entry.HeightM - 0.35
		if m != nil && m.Ref.BRef > 2.0 {
			yWing = math.Max(1.4, math.Min(0.28*m.Ref.BRef, 6.0))
		}
		if m != nil && len(m.Geometry.Wings) > 0 {
			w0 := m.Geometry.Wings[0]
			xMid = w0.OriginCAD.X + 0.45*math.Max(m.Ref.CRef, 1.5)
			zWing = w0.OriginCAD.Z - 0.5*entry.HeightM - 0.28
		}
		return math3d.Vec3{X: xMid, Y: yWing, Z: zWing}, true
	}

	// Internal subsystem placement along fuselage station
	fracX := 0.55
	switch entry.Category {
	case hardware.CategoryAvionics:
		fracX = 0.14
	case hardware.CategoryCockpit:
		fracX = 0.25
	case hardware.CategoryInletNozzle:
		fracX = 0.52
	case hardware.CategoryFuel:
		fracX = 0.56
	case hardware.CategoryWeapons:
		fracX = 0.62
	case hardware.CategoryGear:
		fracX = 0.40
	case hardware.CategoryEngine:
		fracX = 0.80
	}
	return math3d.Vec3{X: x0 + fracX*fLen, Y: 0, Z: zMid}, false
}

// AddHardwareFromCatalog instantiates a catalog entry onto the live aircraft layout,
// selects it, recomputes packaging/mass/aero/RCS coupling, and rebuilds the 3D scene.
func (c *Controller) AddHardwareFromCatalog(catalogID string) (*hardware.HardwareItem, error) {
	entry, ok := hardware.Lookup(catalogID)
	if !ok {
		return nil, fmt.Errorf("hardware: unknown catalog id %q", catalogID)
	}
	cur := c.Store.Snapshot()
	pos, sym := defaultPlacementForCatalog(cur, entry)

	c.mu.Lock()
	if c.LiveHardware == nil {
		c.LiveHardware = hardware.DefaultLayoutForModel(cur)
	}
	before := c.LiveHardware.Clone()
	selBefore := c.SelectedHardwareID
	it, err := c.LiveHardware.AddFromCatalog(catalogID, "", pos, sym)
	if err != nil {
		c.mu.Unlock()
		return nil, err
	}
	c.setHardwareAutoDefault(false)
	added := *it
	c.SelectedHardwareID = added.ID
	c.SelectedComp = 0
	if len(cur.Geometry.Fuselages) > 0 && added.Mount == hardware.MountInternal {
		c.ShowRCSOverlay = false
		c.Shading = swrast.ShadingXRay
	}
	beforeRev, afterRev := c.advanceRevLocked()
	c.undoStack = append(c.undoStack, editRecord{
		kind:      editKindHardware,
		desc:      fmt.Sprintf("Add %s", added.Name),
		hwBefore:  before,
		hwAfter:   c.LiveHardware.Clone(),
		selBefore: selBefore,
		selAfter:  added.ID,
		beforeRev: beforeRev,
		afterRev:  afterRev,
	})
	c.trimUndoStackLocked()
	c.redoStack = c.redoStack[:0]
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "HW",
		Message: fmt.Sprintf("Added %s (%s)", added.Name, added.ID),
	})
	c.mu.Unlock()

	c.refreshHardwareCoupling(cur)
	return &added, nil
}

// commitHardwareEdit applies a layout mutation with Undo/Redo history and refreshes physics/scene.
func (c *Controller) commitHardwareEdit(desc string, mut func(*hardware.HardwareLayout) bool, nextSel *string) bool {
	if mut == nil {
		return false
	}
	cur := c.Store.Snapshot()
	c.mu.Lock()
	if c.LiveHardware == nil {
		c.mu.Unlock()
		return false
	}
	before := c.LiveHardware.Clone()
	selBefore := c.SelectedHardwareID
	if !mut(c.LiveHardware) {
		c.mu.Unlock()
		return false
	}
	c.setHardwareAutoDefault(false)
	selAfter := c.SelectedHardwareID
	if nextSel != nil && *nextSel != "" {
		c.setSingleSelectionLocked(0, *nextSel)
		selAfter = *nextSel
	}
	beforeRev, afterRev := c.advanceRevLocked()
	c.undoStack = append(c.undoStack, editRecord{
		kind:      editKindHardware,
		desc:      desc,
		hwBefore:  before,
		hwAfter:   c.LiveHardware.Clone(),
		selBefore: selBefore,
		selAfter:  selAfter,
		beforeRev: beforeRev,
		afterRev:  afterRev,
	})
	c.trimUndoStackLocked()
	c.redoStack = c.redoStack[:0]
	c.Activity = append(c.Activity, ActivityEntry{
		Time:    time.Now(),
		Source:  "HW",
		Message: desc,
	})
	c.mu.Unlock()

	c.refreshHardwareCoupling(cur)
	return true
}

// UpdateHardwareItem mutates a single hardware item by ID with Undo/Redo support
// and triggers live hardware packaging, mass/CG, aero/RCS, and 3D scene refresh.
func (c *Controller) UpdateHardwareItem(id string, mut func(*hardware.HardwareItem)) bool {
	if id == "" || mut == nil {
		return false
	}
	return c.commitHardwareEdit(fmt.Sprintf("Update hardware %s", id), func(layout *hardware.HardwareLayout) bool {
		it := layout.Find(id)
		if it == nil {
			return false
		}
		mut(it)
		return true
	}, nil)
}

// RemoveHardware removes a hardware item by ID with Undo/Redo support,
// updates fast hardware coupling, rebuilds the 3D scene, and schedules background physics refresh.
func (c *Controller) RemoveHardware(id string) bool {
	if id == "" {
		return false
	}
	return c.commitHardwareEdit(fmt.Sprintf("Removed hardware %s", id), func(layout *hardware.HardwareLayout) bool {
		if !layout.Remove(id) {
			return false
		}
		if c.SelectedHardwareID == id {
			c.SelectedHardwareID = ""
		}
		return true
	}, nil)
}

// MoveHardware translates a hardware item by delta in CAD meters with Undo/Redo support,
// updates fast hardware coupling, rebuilds the 3D scene, and schedules background physics refresh.
func (c *Controller) MoveHardware(id string, delta math3d.Vec3) bool {
	if id == "" {
		return false
	}
	return c.commitHardwareEdit(fmt.Sprintf("Move hardware %s", id), func(layout *hardware.HardwareLayout) bool {
		return layout.Move(id, delta)
	}, nil)
}

// SetHardwareFuelFraction updates the global mission fuel fraction [0..1] across all fuel tanks
// with coalesced Undo/Redo support (rapid consecutive drags merge into one undo step)
// and schedules background physics refresh.
func (c *Controller) SetHardwareFuelFraction(frac float64) {
	if frac < 0 {
		frac = 0
	} else if frac > 1 {
		frac = 1
	}
	c.setFuelFractionCoalesced(frac, time.Now())
}

// SetHardwareSymmetric toggles Y-mirroring for a hardware item with Undo/Redo support
// and schedules background physics refresh.
func (c *Controller) SetHardwareSymmetric(id string, sym bool) bool {
	if id == "" {
		return false
	}
	return c.commitHardwareEdit(fmt.Sprintf("Toggle symmetry %s", id), func(layout *hardware.HardwareLayout) bool {
		it := layout.Find(id)
		if it == nil {
			return false
		}
		it.Symmetric = sym
		return true
	}, nil)
}

// updateFastHardwareCoupling recomputes lightweight packaging audit, built-up mass/CG,
// and coupled hardware deltas without running synchronous UI-thread VLM/RCS or RebuildScene.
func (c *Controller) updateFastHardwareCoupling(cur *model.AircraftModel) {
	c.updateFastHardwareCouplingWith(cur, nil, true, true)
}

// updateFastMassDeltas recomputes built-up mass/CG and coupled T/W deltas synchronously
// during live drag previews without mutating LiveHWPack or bumping physicsGen
// (so transient previews/cancels never discard in-flight RefreshLivePhysics).
func (c *Controller) updateFastMassDeltas(cur *model.AircraftModel, hwOverride *hardware.HardwareLayout) {
	c.updateFastHardwareCouplingWith(cur, hwOverride, false, false)
}

func (c *Controller) updateFastHardwareCouplingWith(cur *model.AircraftModel, hwOverride *hardware.HardwareLayout, includePackaging bool, bumpPhysicsGen bool) {
	if c == nil || cur == nil {
		return
	}
	suppressed := c.SuppressedFeaturesSnapshot()
	c.mu.RLock()
	var hwSnap *hardware.HardwareLayout
	if hwOverride != nil {
		hwSnap = hwOverride.Clone()
	} else if c.previewHardware != nil {
		hwSnap = c.previewHardware.Clone()
	} else if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	mach := c.AeroMach
	matID := ""
	if c.ActiveLivery != nil {
		matID = c.ActiveLivery.ComponentMaterials["fuselage"]
	}
	c.mu.RUnlock()
	if mach <= 0 {
		mach = 0.65
	}

	effM, effHW := FilterSuppressedAircraft(cur, hwSnap, suppressed)

	var packRep hardware.PackagingReport
	if includePackaging {
		packRep = hardware.AuditPackaging(effM, effHW)
	}
	massRep := hardware.ComputeBuiltUpMass(effM, effHW, matID)
	deltas := hardware.ComputeCoupledDeltas(effM, effHW, mach)
	rollup, _ := c.buildLiveMassRollup(effM, effHW, matID)
	if len(effM.MassItems) == 0 && rollup.HasMass {
		syncBuiltUpReportWithRollup(&massRep, rollup)
	}

	c.mu.Lock()
	if includePackaging {
		c.LiveHWPack = packRep
	}
	c.LiveHWMass = massRep
	c.LiveHWDeltas = deltas
	c.LiveMass = rollup.Inertia
	c.storeLiveMassRollup(rollup)
	if bumpPhysicsGen {
		c.physicsGen.Add(1)
	}
	c.mu.Unlock()
}

// refreshHardwareCoupling updates fast hardware packaging/mass/deltas, rebuilds the 3D scene
// once, and schedules heavy VLM/RCS/flight refresh off the UI thread.
func (c *Controller) refreshHardwareCoupling(cur *model.AircraftModel) {
	c.updateFastHardwareCoupling(cur)
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtyCharts)
	c.ScheduleBackgroundRefresh(150 * time.Millisecond)
}

// CyclesStateSnapshot is a race-free snapshot of async Cycles Studio render state for the UI thread.
type CyclesStateSnapshot struct {
	Running     bool
	OverlayOpen bool
	Preset      cycles.Preset
	Status      string
	ResultPath  string
	Preview     *image.RGBA
	Err         string
}

// CyclesSnapshot returns a thread-safe snapshot of the current Cycles Studio render state.
func (c *Controller) CyclesSnapshot() CyclesStateSnapshot {
	c.mu.RLock()
	snap := CyclesStateSnapshot{
		Running:     c.CyclesRunning,
		OverlayOpen: c.CyclesOverlayOpen,
		Preset:      c.CyclesPreset,
		Status:      c.CyclesStatus,
		ResultPath:  c.CyclesResultPath,
		Preview:     c.CyclesPreview,
		Err:         c.CyclesErr,
	}
	c.mu.RUnlock()
	if snap.Preset == "" {
		snap.Preset = cycles.PresetStudioDark
	}
	return snap
}

// IsCyclesOverlayOpen reports whether the floating Cycles Studio preview overlay is visible.
func (c *Controller) IsCyclesOverlayOpen() bool {
	c.mu.RLock()
	open := c.CyclesOverlayOpen
	c.mu.RUnlock()
	return open
}

// OpenCyclesOverlay shows the floating Cycles Studio preview overlay.
func (c *Controller) OpenCyclesOverlay() {
	c.mu.Lock()
	c.CyclesOverlayOpen = true
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// CloseCyclesOverlay hides the floating Cycles Studio preview overlay.
func (c *Controller) CloseCyclesOverlay() {
	c.mu.Lock()
	c.CyclesOverlayOpen = false
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// StartCyclesRender launches a non-blocking headless Blender Cycles render for
// the active 3D scene and camera via Gongjang-core/pkg/app/async, cancelling any prior job.
func (c *Controller) StartCyclesRender(preset cycles.Preset) {
	if err := evalgate.CheckFeature(evalgate.FeatureStudioRender); err != nil {
		c.NotifyLicenseRequired("STUDIO", "Studio Cycles rendering & video export require an offline .nplic license.")
		return
	}
	if preset == "" {
		preset = cycles.PresetStudioDark
	}
	sc := c.Scene()

	c.mu.Lock()
	cam := c.Camera
	c.cyclesSeq++
	seq := c.cyclesSeq
	c.CyclesRunning = true
	c.CyclesOverlayOpen = true
	c.CyclesPreset = preset
	c.CyclesErr = ""
	c.CyclesStatus = fmt.Sprintf("Rendering %s...", preset)
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)

	var renderRes *cycles.Result
	c.asyncRunner().Submit(async.TaskSpec{
		ID:    asyncTaskCycles,
		Label: "Cycles Studio Render",
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			opts := cycles.DefaultOptions()
			opts.Preset = preset
			opts.Camera = cam
			opts.Width = 1280
			opts.Height = 720
			opts.Samples = 48
			res, err := cycles.RenderScene(ctx, sc, opts)
			if err != nil {
				return err
			}
			renderRes = res
			return nil
		},
		OnDone: func(_ async.TaskProgress, err error) {
			c.mu.Lock()
			if c.cyclesSeq != seq {
				c.mu.Unlock()
				return
			}
			c.CyclesRunning = false
			if err != nil {
				if errors.Is(err, context.Canceled) {
					c.CyclesStatus = "Render cancelled"
					c.CyclesErr = ""
				} else {
					c.CyclesErr = err.Error()
					c.CyclesStatus = "Cycles render failed"
				}
				c.mu.Unlock()
				c.MarkDirty(DirtyLayout)
				return
			}
			c.CyclesPreview = renderRes.Image
			c.CyclesResultPath = renderRes.PNGPath
			c.CyclesErr = ""
			c.CyclesStatus = fmt.Sprintf(
				"%s | %s | %.1fs | %d tris",
				preset,
				renderRes.DeviceUsed,
				renderRes.Duration.Seconds(),
				renderRes.TriangleCount,
			)
			c.mu.Unlock()
			c.LogConsole("CYCLES", "Rendered %s (%s, %.1fs) -> %s", preset, renderRes.DeviceUsed, renderRes.Duration.Seconds(), renderRes.PNGPath)
			c.MarkDirty(DirtyLayout)
		},
	})
}

// CancelCyclesRender cancels any in-flight asynchronous Cycles Studio render.
func (c *Controller) CancelCyclesRender() {
	c.asyncRunner().Cancel(asyncTaskCycles)
	c.mu.Lock()
	c.cyclesSeq++
	c.CyclesRunning = false
	c.CyclesStatus = "Render cancelled"
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}
