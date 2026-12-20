package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/internal/ui/manifest"
	"github.com/NullPunktsystems/Aperture/pkg/airframevcs"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BottomDrawerTab identifies one of the 4 docked bottom engineering console tabs.
type BottomDrawerTab int

const (
	DrawerTabProblems BottomDrawerTab = iota
	DrawerTabCopilot
	DrawerTabEvents
	DrawerTabGitComments
)

// WorkspaceMode controls chrome density: Standard (calm first-run default) vs Expert (full dock).
type WorkspaceMode uint8

const (
	WorkspaceStandard WorkspaceMode = iota
	WorkspaceExpert
)

// WorkstationState holds thread-safe UI chrome state for the interactive
// parametric feature tree, docked left CAD tool rail, command palette,
// and collapsible bottom engineering console drawer.
type WorkstationState struct {
	HiddenFeatures          map[string]bool
	SuppressedFeatures      map[string]bool
	ActiveRailTool          string // "select"|"move"|"scale"|"rotate"|"measure"|"section"|"comment"|"bugs"|"fly"|"cmd"
	MeasureMode             bool
	CmdPaletteOpen          bool
	BottomExpanded          bool
	BottomTab               BottomDrawerTab
	IsolatedFeatureKey      string
	Comments                *airframevcs.CommentStore
	WorkspaceMode           WorkspaceMode
	FirstRunBannerDismissed bool
}

func (c *Controller) workstationStateLocked() *WorkstationState {
	if c.workstation == nil {
		c.workstation = &WorkstationState{
			HiddenFeatures:     make(map[string]bool),
			SuppressedFeatures: make(map[string]bool),
			ActiveRailTool:     "select",
			Comments:           airframevcs.NewCommentStore(),
		}
	}
	return c.workstation
}

// CommentStore returns the shared spatial 3D part comment store for this controller.
func (c *Controller) CommentStore() *airframevcs.CommentStore {
	if c == nil {
		return airframevcs.NewCommentStore()
	}
	c.workstationMu.Lock()
	defer c.workstationMu.Unlock()
	return c.workstationStateLocked().Comments
}

// IsFeatureHidden reports whether a feature key (e.g. "fus:0", "wing:1", "hw:<id>", "pcb:<id>") is hidden.
func (c *Controller) IsFeatureHidden(key string) bool {
	if c == nil || key == "" {
		return false
	}
	c.workstationMu.RLock()
	defer c.workstationMu.RUnlock()
	if c.workstation == nil {
		return false
	}
	return c.workstation.HiddenFeatures[key]
}

// ToggleFeatureHidden flips visibility for a feature key and rebuilds the 3D scene.
func (c *Controller) ToggleFeatureHidden(key, label string) bool {
	if c == nil || key == "" {
		return false
	}
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	next := !ws.HiddenFeatures[key]
	if next {
		ws.HiddenFeatures[key] = true
	} else {
		delete(ws.HiddenFeatures, key)
	}
	c.workstationMu.Unlock()

	if label == "" {
		label = key
	}
	if next {
		c.LogConsole("TREE", "Hidden feature %s", label)
	} else {
		c.LogConsole("TREE", "Shown feature %s", label)
	}
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom)
	return next
}

// IsFeatureSuppressed reports whether a feature key is parametrically suppressed.
func (c *Controller) IsFeatureSuppressed(key string) bool {
	if c == nil || key == "" {
		return false
	}
	c.workstationMu.RLock()
	defer c.workstationMu.RUnlock()
	if c.workstation == nil {
		return false
	}
	return c.workstation.SuppressedFeatures[key]
}

// ToggleFeatureSuppressed flips parametric suppression for a feature key and rebuilds the 3D scene.
func (c *Controller) ToggleFeatureSuppressed(key, label string) bool {
	if c == nil || key == "" {
		return false
	}
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	next := !ws.SuppressedFeatures[key]
	if next {
		ws.SuppressedFeatures[key] = true
	} else {
		delete(ws.SuppressedFeatures, key)
	}
	c.workstationMu.Unlock()

	if label == "" {
		label = key
	}
	if next {
		c.LogConsole("TREE", "Suppressed feature %s (excluded from physics & DFM)", label)
	} else {
		c.LogConsole("TREE", "Unsuppressed feature %s (restored to physics & DFM)", label)
	}
	c.physicsGen.Add(1)
	c.RebuildScene()
	c.ScheduleBackgroundRefresh(120 * time.Millisecond)
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCharts)
	return next
}

// ResetFeatureVisibility clears all hidden and suppressed overrides.
func (c *Controller) ResetFeatureVisibility() {
	if c == nil {
		return
	}
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	hadSuppressed := len(ws.SuppressedFeatures) > 0
	clear(ws.HiddenFeatures)
	clear(ws.SuppressedFeatures)
	ws.IsolatedFeatureKey = ""
	c.workstationMu.Unlock()
	if hadSuppressed {
		c.physicsGen.Add(1)
		c.ScheduleBackgroundRefresh(120 * time.Millisecond)
	}
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtySceneGeom | DirtySceneAero | DirtyCharts)
}

// HiddenCompAndHardwareSets returns skip sets of 1-based airframe ComponentIDs
// and hardware item IDs that are currently hidden or suppressed. Passing these
// skip sets to the mesher instead of compacting model/hardware slices preserves
// canonical ComponentIDs for all remaining visible parts.
func (c *Controller) HiddenCompAndHardwareSets(m *model.AircraftModel, hw *hardware.HardwareLayout) (map[uint32]bool, map[string]bool) {
	if c == nil {
		return nil, nil
	}
	c.workstationMu.RLock()
	if c.workstation == nil || (len(c.workstation.HiddenFeatures) == 0 && len(c.workstation.SuppressedFeatures) == 0) {
		c.workstationMu.RUnlock()
		return nil, nil
	}
	hidden := make(map[string]bool, len(c.workstation.HiddenFeatures)+len(c.workstation.SuppressedFeatures))
	for k, v := range c.workstation.HiddenFeatures {
		if v {
			hidden[k] = true
		}
	}
	for k, v := range c.workstation.SuppressedFeatures {
		if v {
			hidden[k] = true
		}
	}
	c.workstationMu.RUnlock()

	var skipComps map[uint32]bool
	if m != nil {
		nFus := len(m.Geometry.Fuselages)
		for i := range m.Geometry.Fuselages {
			if hidden[fmt.Sprintf("fus:%d", i)] {
				if skipComps == nil {
					skipComps = make(map[uint32]bool)
				}
				skipComps[uint32(i+1)] = true
			}
		}
		nWing := len(m.Geometry.Wings)
		for i := range m.Geometry.Wings {
			if hidden[fmt.Sprintf("wing:%d", i)] {
				if skipComps == nil {
					skipComps = make(map[uint32]bool)
				}
				skipComps[uint32(nFus+i+1)] = true
			}
		}
		for i, n := range m.Geometry.Nacelles {
			if hidden[fmt.Sprintf("nac:%d", i)] ||
				hidden[fmt.Sprintf("nacelle:%d", i)] ||
				(n.ID != "" && (hidden["nac:"+n.ID] || hidden["nacelle:"+n.ID])) {
				if skipComps == nil {
					skipComps = make(map[uint32]bool)
				}
				skipComps[uint32(nFus+nWing+i+1)] = true
			}
		}
	}

	var skipHW map[string]bool
	if hw != nil {
		for _, it := range hw.Items {
			if hidden["hw:"+it.ID] {
				if skipHW == nil {
					skipHW = make(map[string]bool)
				}
				skipHW[it.ID] = true
			}
		}
	}
	return skipComps, skipHW
}

// ActiveRailTool returns the currently highlighted left CAD tool rail ID.
func (c *Controller) ActiveRailTool() string {
	if c == nil {
		return "select"
	}
	c.workstationMu.RLock()
	defer c.workstationMu.RUnlock()
	if c.workstation == nil || c.workstation.ActiveRailTool == "" {
		return "select"
	}
	return c.workstation.ActiveRailTool
}

// SetRailTool activates a left CAD tool rail action and updates linked controller state.
func (c *Controller) SetRailTool(tool string) {
	if c == nil {
		return
	}
	tool = strings.ToLower(strings.TrimSpace(tool))
	if tool == "" {
		tool = "select"
	}

	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	ws.ActiveRailTool = tool
	ws.MeasureMode = tool == "measure"
	c.workstationMu.Unlock()

	switch tool {
	case "select":
		c.SetGizmoTool("select")
	case "move":
		c.SetGizmoTool("move")
	case "scale":
		c.SetGizmoTool("scale")
	case "rotate":
		c.SetGizmoTool("rotate")
	case "measure":
		c.LogConsole("TOOL", "3D Measure caliper active — pick two airframe points")
	case "section":
		c.SliceActive = !c.SliceActive
		if sc := c.Scene(); sc != nil && sc.Primary != nil {
			c.SliceX = float32((sc.Primary.BBox.Min.X + sc.Primary.BBox.Max.X) * 0.5)
		}
		c.LogConsole("TOOL", "Section cut plane: %v (X=%.2fm)", c.SliceActive, c.SliceX)
		c.MarkDirty(DirtyCamera | DirtyLayout)
	case "comment":
		c.OpenBottomDrawerTab(DrawerTabGitComments)
		c.LogConsole("TOOL", "3D Comment mode — select any part or click + Pin Comment")
	case "bugs", "checks":
		c.OpenBottomDrawerTab(DrawerTabProblems)
		c.LogConsole("TOOL", "Opened Problems & Airframe Bug Scanner")
	case "fly":
		if c.LiveFlyActive {
			c.StopLiveFlight()
		} else {
			c.StartLiveFlight()
		}
	case "cmd", "search":
		c.ToggleCmdPalette()
	}
	c.MarkDirty(DirtyLayout)
}

// IsCmdPaletteOpen reports whether the Ctrl+K Command Palette overlay is visible.
func (c *Controller) IsCmdPaletteOpen() bool {
	if c == nil {
		return false
	}
	c.workstationMu.RLock()
	defer c.workstationMu.RUnlock()
	return c.workstation != nil && c.workstation.CmdPaletteOpen
}

// SetCmdPaletteOpen opens or closes the Ctrl+K Command Palette overlay.
func (c *Controller) SetCmdPaletteOpen(open bool) {
	if c == nil {
		return
	}
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	ws.CmdPaletteOpen = open
	c.workstationMu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// ToggleCmdPalette flips the Ctrl+K Command Palette overlay.
func (c *Controller) ToggleCmdPalette() {
	c.SetCmdPaletteOpen(!c.IsCmdPaletteOpen())
}

// BottomDrawerState returns whether the bottom engineering console drawer is expanded and its active tab.
func (c *Controller) BottomDrawerState() (expanded bool, tab BottomDrawerTab) {
	if c == nil {
		return false, DrawerTabProblems
	}
	c.workstationMu.RLock()
	defer c.workstationMu.RUnlock()
	if c.workstation == nil {
		return false, DrawerTabProblems
	}
	return c.workstation.BottomExpanded, c.workstation.BottomTab
}

// SetBottomDrawerExpanded expands or collapses the bottom engineering console drawer.
func (c *Controller) SetBottomDrawerExpanded(expanded bool) {
	if c == nil {
		return
	}
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	ws.BottomExpanded = expanded
	c.workstationMu.Unlock()
	c.ShowBottomDock = expanded
	c.MarkDirty(DirtyLayout)
}

// OpenBottomDrawerTab expands the bottom engineering console drawer to the requested tab.
func (c *Controller) OpenBottomDrawerTab(tab BottomDrawerTab) {
	if c == nil {
		return
	}
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	ws.BottomTab = tab
	ws.BottomExpanded = true
	c.workstationMu.Unlock()
	c.ShowBottomDock = true
	c.MarkDirty(DirtyLayout)
}

// SelectOrToggleBottomDrawerTab switches tabs when closed or inactive, or collapses if clicking the active expanded tab.
func (c *Controller) SelectOrToggleBottomDrawerTab(tab BottomDrawerTab) {
	if c == nil {
		return
	}
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	if ws.BottomExpanded && ws.BottomTab == tab {
		ws.BottomExpanded = false
		c.ShowBottomDock = false
	} else {
		ws.BottomTab = tab
		ws.BottomExpanded = true
		c.ShowBottomDock = true
	}
	c.workstationMu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// FocusFeature selects an airframe component or hardware item and glides the 3D camera onto it.
func (c *Controller) FocusFeature(compID uint32, hwID, label string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	if hwID != "" {
		c.SelectedHardwareID = hwID
		c.SelectedComp = 0
	} else if compID > 0 {
		c.SelectedComp = compID
		c.SelectedHardwareID = ""
	}
	c.mu.Unlock()
	c.RebuildScene()
	if !c.FocusSelectedPart() {
		if sc := c.Scene(); sc != nil && sc.Primary != nil {
			c.Camera.FitBBox(sc.Primary.BBox)
		}
	}
	if label != "" {
		c.LogConsole("FOCUS", "Focused %s", label)
	}
	c.MarkDirty(DirtyCamera | DirtyLayout)
}

// IsolateFeature toggles Part Focus Isolation on the specified airframe component or hardware item.
func (c *Controller) IsolateFeature(compID uint32, hwID, label string) {
	if c == nil {
		return
	}
	snap := c.FocusSnapshot()
	if snap.Active && ((hwID != "" && snap.HardwareID == hwID) || (compID > 0 && snap.CompID == compID)) {
		c.UnfocusPart()
		c.LogConsole("FOCUS", "Exited isolation for %s", label)
		return
	}
	c.FocusFeature(compID, hwID, label)
}

// PinFeatureComment anchors a 3D spatial comment to a part and opens the Hardware Git / Comments drawer tab.
func (c *Controller) PinFeatureComment(partID string, anchor math3d.Vec3, title string) {
	if c == nil {
		return
	}
	partID = strings.TrimSpace(partID)
	if partID == "" {
		partID = "airframe_root"
	}
	if strings.TrimSpace(title) == "" {
		title = "Engineering review note on " + partID
	}
	store := c.CommentStore()
	_, err := store.AddComment(airframevcs.SpatialComment{
		PartID:    partID,
		AnchorCAD: anchor,
		Author:    "lead-eng",
		Title:     title,
		Body:      "Pinned from Parametric Feature Tree",
		Severity:  airframevcs.SeverityWarn,
	})
	if err == nil {
		c.LogConsole("GIT", "Pinned 3D comment on %s (%.1f, %.1f, %.1f m)", partID, anchor.X, anchor.Y, anchor.Z)
		c.OpenBottomDrawerTab(DrawerTabGitComments)
	}
}

// EstimateFuselageMassKg returns a realistic structural mass estimate (kg) for a fuselage/canopy/duct feature.
func EstimateFuselageMassKg(f model.FuselageSpec) float64 {
	if len(f.Sections) < 2 {
		return 45.0
	}
	length := math.Abs(f.Sections[len(f.Sections)-1].StationX - f.Sections[0].StationX)
	if length < 0.2 {
		length = 1.0
	}
	var avgPerim float64
	for _, s := range f.Sections {
		a := math.Max(0.05, s.Width*0.5)
		b := math.Max(0.05, s.Height*0.5)
		avgPerim += math.Pi * (3*(a+b) - math.Sqrt((3*a+b)*(a+3*b)))
	}
	avgPerim /= float64(len(f.Sections))
	wettedM2 := length * avgPerim
	arealKgM2 := 16.5 // semi-monocoque composite/alloy skin + frames
	switch strings.ToLower(strings.TrimSpace(f.Role)) {
	case "canopy":
		arealKgM2 = 11.2
	case "intake":
		arealKgM2 = 13.8
	case "pod":
		arealKgM2 = 12.0
	}
	return math.Max(4.0, wettedM2*arealKgM2)
}

// EstimateWingMassKg returns a realistic structural mass estimate (kg) for a lifting surface.
func EstimateWingMassKg(w model.WingSpec) float64 {
	if len(w.Sections) < 2 {
		return 35.0
	}
	var area float64
	for i := 1; i < len(w.Sections); i++ {
		dy := math.Abs(w.Sections[i].SpanY - w.Sections[i-1].SpanY)
		avgC := 0.5 * (w.Sections[i].Chord + w.Sections[i-1].Chord)
		area += dy * avgC
	}
	if w.Symmetric {
		area *= 2.0
	}
	arealKgM2 := 24.0
	switch strings.ToLower(strings.TrimSpace(w.Role)) {
	case "canard":
		arealKgM2 = 18.5
	case "vstab", "vtail":
		arealKgM2 = 20.5
	case "hstab":
		arealKgM2 = 19.0
	}
	return math.Max(6.0, area*arealKgM2)
}

// RequestFocusPanel queues a dock panel tab focus for the next UI frame.
func (c *Controller) RequestFocusPanel(panelID string) {
	if c == nil || strings.TrimSpace(panelID) == "" {
		return
	}
	c.mu.Lock()
	c.pendingFocusPanel = strings.TrimSpace(panelID)
	c.mu.Unlock()
	c.MarkDirty(DirtyLayout)
}

// LoadWorkstationPreset loads named flagship workstation aircraft presets including
// Arrow-X1 ("The Arrow"), Nara-X1, and Daphne-02, falling back cleanly if an example
// bundle is not in the current working directory.
func (c *Controller) LoadWorkstationPreset(id string) error {
	if c == nil {
		return fmt.Errorf("nil controller")
	}
	if preset, ok := manifest.FindPreset(id); ok {
		return c.LoadReferenceAircraft(preset.ID)
	}
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "nara-x1", "nara_x1", "nara":
		candidates := []string{
			filepath.Join("examples", "nara-x1", "nara_x1.aperture"),
			filepath.Join("..", "..", "examples", "nara-x1", "nara_x1.aperture"),
		}
		for _, p := range candidates {
			if _, err := os.Stat(p); err == nil {
				if err := c.OpenLocalProject(p, ""); err == nil {
					c.LogConsole("PRESET", "Loaded Nara-X1 from %s", p)
					return nil
				}
			}
		}
		if err := c.LoadReferenceAircraft(defaultWorkstationFallbackRefID()); err != nil {
			return err
		}
		c.LogConsole("PRESET", "Loaded Nara-X1 reference configuration")
		return nil
	case "daphne-02", "daphne_02", "daphne":
		if err := c.LoadReferenceAircraft(defaultWorkstationFallbackRefID()); err != nil {
			return err
		}
		c.LogConsole("PRESET", "Loaded Daphne-02 reference configuration")
		return nil
	default:
		return c.LoadReferenceAircraft(id)
	}
}

// WorkspaceMode returns the active chrome density mode (WorkspaceStandard by default).
func (c *Controller) WorkspaceMode() WorkspaceMode {
	if c == nil {
		return WorkspaceStandard
	}
	c.workstationMu.RLock()
	defer c.workstationMu.RUnlock()
	if c.workstation == nil {
		return WorkspaceStandard
	}
	return c.workstation.WorkspaceMode
}

// IsExpertWorkspace reports whether Expert (Full Dock) workspace mode is active.
func (c *Controller) IsExpertWorkspace() bool {
	return c.WorkspaceMode() == WorkspaceExpert
}

// SetWorkspaceMode switches between Standard (calm first-run default) and Expert (full dock).
func (c *Controller) SetWorkspaceMode(mode WorkspaceMode) {
	if c == nil {
		return
	}
	c.workstationMu.Lock()
	ws := c.workstationStateLocked()
	ws.WorkspaceMode = mode
	if mode == WorkspaceExpert {
		ws.FirstRunBannerDismissed = true
		ws.BottomExpanded = true
	} else {
		ws.BottomExpanded = false
	}
	c.workstationMu.Unlock()

	if mode == WorkspaceStandard {
		if c.Runtime != nil {
			c.Runtime.SetWorkspaceMode("standard")
		}
		c.ShowLeftDock = false
		c.ShowRightDock = true
		c.Viewport.ShowCGNP = false
		c.Viewport.ShowVectors = false
		c.Viewport.ShowPipesHarness = false
		c.Viewport.ShowFlightHUD = false
		c.Viewport.ShowSectionBar = false
		c.LogConsole("VIEW", "Workspace mode: Standard (Clean)")
	} else {
		if c.Runtime != nil {
			c.Runtime.SetWorkspaceMode("expert")
		}
		c.ShowLeftDock = true
		c.ShowRightDock = true
		c.LogConsole("VIEW", "Workspace mode: Expert (Full Dock)")
	}
	c.MarkDirty(DirtyLayout | DirtyCamera)
}

// ShowFirstRunGuide reports whether the subtle 1-line First-Run Guide Bar
// should render at the top of the 3D viewport.
func (c *Controller) ShowFirstRunGuide() bool {
	if c == nil {
		return false
	}
	c.workstationMu.RLock()
	defer c.workstationMu.RUnlock()
	if c.workstation == nil {
		return true
	}
	return c.workstation.WorkspaceMode == WorkspaceStandard && !c.workstation.FirstRunBannerDismissed
}

// DismissFirstRunGuide hides the 1-line First-Run Guide Bar.
func (c *Controller) DismissFirstRunGuide() {
	if c == nil {
		return
	}
	c.workstationMu.Lock()
	c.workstationStateLocked().FirstRunBannerDismissed = true
	c.workstationMu.Unlock()
	c.MarkDirty(DirtyLayout)
}
