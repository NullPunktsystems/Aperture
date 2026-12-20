package app

import (
	"fmt"
	"image"
	"image/draw"
	_ "image/png"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
)

// ViewportLayoutMode selects between Single 3D, 3D + Cockpit Live split, and Quad CAD views.
type ViewportLayoutMode uint8

const (
	ViewModeSingle ViewportLayoutMode = iota
	ViewModeSplitCockpit
	ViewModeQuadCAD
)

// Label returns the short industrial CAD switcher label for the layout mode.
func (m ViewportLayoutMode) Label() string {
	switch m {
	case ViewModeSplitCockpit:
		return "3D + Cockpit Live"
	case ViewModeQuadCAD:
		return "Quad CAD"
	default:
		return "Single 3D"
	}
}

// BlueprintPlaneState configures an optional 3D PNG Reference Blueprint Plane
// aligned to the 1m CAD ground grid for tracing real aircraft.
type BlueprintPlaneState struct {
	Active      bool
	Path        string
	Image       *image.NRGBA
	Opacity     float32
	Origin      math3d.Vec3
	RotationDeg math3d.Vec3
	ScaleM      float64
}

// WorkstationViewportState holds viewport layout mode, overlay toggles, hover inspection,
// and smooth ViewCube camera preset glide state. Its zero value is immediately usable
// (Single 3D mode with Gizmo visible).
type WorkstationViewportState struct {
	LayoutMode       ViewportLayoutMode
	ShowCGNP         bool
	ShowVectors      bool
	ShowPipesHarness bool
	HideGizmo        bool
	ShowSectionBar   bool
	ShowFlightHUD    bool

	// Flyout 3D editing & precision controls
	EditWingNodes     bool
	HideWingNodes     bool
	EditFuselageNodes bool
	LocalFrame        bool
	AngleSnapDeg    float64 // 1, 5, 15, 45 (0 -> default 15)
	AttachSnapNodes bool

	// Interactive 2-Point 3D Ruler / Caliper (MSR rail tool)
	RulerActive bool
	RulerP0     math3d.Vec3
	RulerP1     math3d.Vec3
	RulerLabelA string
	RulerLabelB string
	RulerHasP0  bool
	RulerHasP1  bool

	// 3D PNG Reference Blueprint Plane
	BlueprintPlane BlueprintPlaneState

	HoverCompID     uint32
	HoverHardwareID string

	glideActive bool
	glideStart  time.Time
	glideDur    time.Duration
	glideFrom   camera.State
	glideTo     camera.State
}

// PartInspectInfo summarizes a hovered or selected airframe component or hardware item
// for the on-canvas Hover/Selected Part HUD badge.
type PartInspectInfo struct {
	Valid    bool
	IsHover  bool
	Name     string
	Material string
	MassKg   float64
	StationX float64
	Pivot    math3d.Vec3
}

// SelectedWingIndex returns the 0-based index of the currently selected wing,
// or -1 if no wing is selected.
func (c *Controller) SelectedWingIndex() int {
	if c == nil {
		return -1
	}
	c.mu.RLock()
	sel := c.SelectedComp
	hwID := c.SelectedHardwareID
	c.mu.RUnlock()
	if sel == 0 || hwID != "" {
		return -1
	}
	m := c.ActiveModelSnapshot()
	if m == nil {
		return -1
	}
	wIdx := int(sel) - len(m.Geometry.Fuselages) - 1
	if wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
		return -1
	}
	return wIdx
}

// WingHandlesVisible reports whether direct 3D wing shaping handles and control
// surface boundary markers should be rendered and hit-tested in the viewport.
func (c *Controller) WingHandlesVisible() bool {
	return c != nil && c.Viewport.EditWingNodes && c.SelectedWingIndex() >= 0 && !c.HasMultiSelection()
}

// SetWingShapeMode explicitly enters or exits Wing Shape Mode, keeping the
// transform gizmo mutually exclusive with direct wing-node editing.
func (c *Controller) SetWingShapeMode(active bool) {
	if c == nil {
		return
	}
	if active && (c.SelectedWingIndex() < 0 || c.HasMultiSelection()) {
		active = false
	}
	c.Viewport.EditWingNodes = active
	c.Viewport.HideWingNodes = !active
	if active {
		c.Viewport.EditFuselageNodes = false
		c.SetActiveGizmoAxis(-1)
	}
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtyCamera)
}

// ToggleWingShapeMode toggles Wing Shape Mode for the selected single wing
// and returns whether Wing Shape Mode is now active.
func (c *Controller) ToggleWingShapeMode() bool {
	if c == nil {
		return false
	}
	c.SetWingShapeMode(!c.WingHandlesVisible())
	return c.WingHandlesVisible()
}

// SelectedFuselageIndex returns the 0-based index of the currently selected fuselage,
// or -1 if no single fuselage is selected.
func (c *Controller) SelectedFuselageIndex() int {
	if c == nil {
		return -1
	}
	c.mu.RLock()
	sel := c.SelectedComp
	hwID := c.SelectedHardwareID
	c.mu.RUnlock()
	if sel == 0 || hwID != "" {
		return -1
	}
	m := c.ActiveModelSnapshot()
	if m == nil {
		return -1
	}
	fIdx := int(sel) - 1
	if fIdx < 0 || fIdx >= len(m.Geometry.Fuselages) {
		return -1
	}
	return fIdx
}

// FuselageHandlesVisible reports whether direct 3D fuselage sculpting controls
// (station rings, centerline/cap handles, and +Y/+Z perimeter handles) should
// be rendered and hit-tested in Fuselage Shape Mode.
func (c *Controller) FuselageHandlesVisible() bool {
	return c != nil && c.Viewport.EditFuselageNodes && c.SelectedFuselageIndex() >= 0 && !c.HasMultiSelection()
}

// SetFuselageShapeMode explicitly enters or exits Fuselage Shape Mode, keeping
// the transform gizmo and CG/NP badges mutually exclusive with direct fuselage sculpting.
func (c *Controller) SetFuselageShapeMode(active bool) {
	if c == nil {
		return
	}
	if active && (c.SelectedFuselageIndex() < 0 || c.HasMultiSelection()) {
		active = false
	}
	c.Viewport.EditFuselageNodes = active
	if active {
		c.Viewport.EditWingNodes = false
		c.Viewport.HideWingNodes = true
		c.SetActiveGizmoAxis(-1)
	}
	c.RebuildScene()
	c.MarkDirty(DirtyLayout | DirtyCamera)
}

// ToggleFuselageShapeMode toggles Fuselage Shape Mode for the selected single
// fuselage and returns whether Fuselage Shape Mode is now active.
func (c *Controller) ToggleFuselageShapeMode() bool {
	if c == nil {
		return false
	}
	c.SetFuselageShapeMode(!c.FuselageHandlesVisible())
	return c.FuselageHandlesVisible()
}

// GizmoOverlayVisible reports whether the on-canvas 3D transform gizmo overlay is enabled.
func (c *Controller) GizmoOverlayVisible() bool {
	return c != nil && !c.Viewport.HideGizmo && !c.ShowLoopEditor && !c.WingHandlesVisible() && !c.FuselageHandlesVisible()
}

// CGNPOverlayVisible reports whether CG/NP badges and 3D markers should render.
// Suppressed while Fuselage Shape Mode is active so sculpting controls stay unobstructed.
func (c *Controller) CGNPOverlayVisible() bool {
	return c != nil && c.Viewport.ShowCGNP && !c.FuselageHandlesVisible()
}

// SetGizmoOverlayVisible enables or disables the on-canvas 3D transform gizmo overlay.
func (c *Controller) SetGizmoOverlayVisible(visible bool) {
	if c == nil {
		return
	}
	c.Viewport.HideGizmo = !visible
	c.MarkDirty(DirtyLayout | DirtyCamera)
}

// SetViewportLayoutMode switches the 3D viewport between Single 3D, 3D + Cockpit Live,
// and Quad CAD modes.
func (c *Controller) SetViewportLayoutMode(mode ViewportLayoutMode) {
	if c == nil {
		return
	}
	c.Viewport.LayoutMode = mode
	c.QuadView = mode == ViewModeQuadCAD
	c.MarkDirty(DirtyLayout | DirtyCamera)
}

// ToggleCameraProjection switches the primary 3D viewport camera between Perspective
// and Orthographic projection without a visual zoom jump.
func (c *Controller) ToggleCameraProjection() {
	if c == nil {
		return
	}
	c.StopViewportCameraGlide()
	if c.Camera.Proj == camera.Orthographic {
		c.Camera.Proj = camera.Perspective
	} else {
		fovRad := c.Camera.FOVDeg * math.Pi / 180.0
		if fovRad <= 0.05 {
			fovRad = 40.0 * math.Pi / 180.0
		}
		halfH := c.Camera.Distance * math.Tan(fovRad*0.5)
		if halfH < 0.25 {
			halfH = 6.0
		}
		c.Camera.OrthoHalfH = halfH
		c.Camera.Proj = camera.Orthographic
	}
	c.MarkDirty(DirtyCamera | DirtyLayout)
}

// SnapCameraPreset smoothly glides the 3D viewport camera to a canonical CAD preset
// (ISO, TOP, PORT/LEFT, FRONT, AFT/REAR).
func (c *Controller) SnapCameraPreset(preset camera.Preset, aspect float64) {
	if c == nil {
		return
	}
	c.StopCameraGlide()
	from := c.Camera
	to := c.Camera
	to.Snap(preset)
	if sc := c.Scene(); sc != nil && sc.Primary != nil {
		if sc.Primary.BBox.IsEmpty() {
			to.Target = math3d.Vec3{}
			if to.Distance < 1.0 {
				to.FitBBoxAspect(sc.Primary.BBox, aspect)
				to.Snap(preset)
			}
		} else {
			to.Target = sc.Primary.BBox.Center()
			if to.Distance < 1.0 {
				to.FitBBoxAspect(sc.Primary.BBox, aspect)
				to.Snap(preset)
			}
		}
	}
	c.Viewport.glideFrom = from
	c.Viewport.glideTo = to
	c.Viewport.glideStart = time.Now()
	c.Viewport.glideDur = 240 * time.Millisecond
	c.Viewport.glideActive = true
	c.MarkDirty(DirtyCamera)
}

// SnapCameraPresetImmediate snaps immediately without animation (useful for tests/screenshots).
func (c *Controller) SnapCameraPresetImmediate(preset camera.Preset) {
	if c == nil {
		return
	}
	c.Viewport.glideActive = false
	c.Camera.Snap(preset)
	c.MarkDirty(DirtyCamera)
}

// StopViewportCameraGlide cancels any active ViewCube camera preset glide.
func (c *Controller) StopViewportCameraGlide() {
	if c == nil {
		return
	}
	c.Viewport.glideActive = false
}

// StepViewportCameraGlide advances any in-progress ViewCube preset glide and returns true
// while animation is still active.
func (c *Controller) StepViewportCameraGlide(now time.Time) bool {
	if c == nil || !c.Viewport.glideActive {
		return false
	}
	if now.IsZero() {
		now = time.Now()
	}
	elapsed := now.Sub(c.Viewport.glideStart)
	dur := c.Viewport.glideDur
	if dur <= 0 {
		dur = 240 * time.Millisecond
	}
	t := float64(elapsed) / float64(dur)
	if t >= 1.0 {
		c.Camera = c.Viewport.glideTo
		c.Viewport.glideActive = false
		c.MarkDirty(DirtyCamera)
		return false
	}
	if t < 0 {
		t = 0
	}
	// Smooth easeOutCubic
	inv := 1.0 - t
	ease := 1.0 - inv*inv*inv

	from := c.Viewport.glideFrom
	to := c.Viewport.glideTo
	dYaw := normalizeAngleDiff(to.YawRad - from.YawRad)
	c.Camera.YawRad = from.YawRad + dYaw*ease
	c.Camera.PitchRad = from.PitchRad + (to.PitchRad-from.PitchRad)*ease
	c.Camera.Distance = from.Distance + (to.Distance-from.Distance)*ease
	c.Camera.OrthoHalfH = from.OrthoHalfH + (to.OrthoHalfH-from.OrthoHalfH)*ease
	c.Camera.Target = math3d.Vec3{
		X: from.Target.X + (to.Target.X-from.Target.X)*ease,
		Y: from.Target.Y + (to.Target.Y-from.Target.Y)*ease,
		Z: from.Target.Z + (to.Target.Z-from.Target.Z)*ease,
	}
	c.Camera.Proj = to.Proj
	c.MarkDirty(DirtyCamera)
	return true
}

func normalizeAngleDiff(d float64) float64 {
	for d > math.Pi {
		d -= 2 * math.Pi
	}
	for d < -math.Pi {
		d += 2 * math.Pi
	}
	return d
}

// AirframeXBounds returns the axial station range [minX, maxX] in meters for the active aircraft.
func (c *Controller) AirframeXBounds() (float64, float64) {
	if c == nil {
		return 0, 16.0
	}
	if sc := c.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
		minX := sc.Primary.BBox.Min.X
		maxX := sc.Primary.BBox.Max.X
		if maxX-minX > 0.5 {
			return minX, maxX
		}
	}
	if m := c.Store.Snapshot(); m != nil {
		minX, maxX := math.Inf(1), math.Inf(-1)
		for _, f := range m.Geometry.Fuselages {
			for _, s := range f.Sections {
				x := f.OriginCAD.X + s.StationX
				if x < minX {
					minX = x
				}
				if x > maxX {
					maxX = x
				}
			}
		}
		if !math.IsInf(minX, 1) && maxX-minX > 0.5 {
			return minX, maxX
		}
	}
	return 0, 16.0
}

// ResolvePartInspectInfo resolves engineering inspection details for the currently hovered
// or selected part (preferring hover when valid, falling back to selection).
func (c *Controller) ResolvePartInspectInfo() PartInspectInfo {
	if c == nil {
		return PartInspectInfo{}
	}
	if c.Viewport.HoverHardwareID != "" {
		if info := c.inspectHardwareItem(c.Viewport.HoverHardwareID, true); info.Valid {
			return info
		}
	}
	if c.Viewport.HoverCompID > 0 {
		if info := c.inspectComponent(c.Viewport.HoverCompID, true); info.Valid {
			return info
		}
	}
	if c.SelectedHardwareID != "" {
		if info := c.inspectHardwareItem(c.SelectedHardwareID, false); info.Valid {
			return info
		}
	}
	if c.SelectedComp > 0 {
		if info := c.inspectComponent(c.SelectedComp, false); info.Valid {
			return info
		}
	}
	return PartInspectInfo{}
}

// InspectPartByID resolves engineering inspection details (name and 3D pivot)
// for a specific component or hardware ID without mutating selection state.
func (c *Controller) InspectPartByID(compID uint32, hwID string) PartInspectInfo {
	if c == nil {
		return PartInspectInfo{}
	}
	if hwID != "" {
		if info := c.inspectHardwareItem(hwID, false); info.Valid {
			return info
		}
	}
	if compID > 0 {
		if info := c.inspectComponent(compID, false); info.Valid {
			return info
		}
	}
	return PartInspectInfo{}
}

// ToggleMeasureTool toggles the interactive 3D Measure / Caliper mode on or off.
func (c *Controller) ToggleMeasureTool() bool {
	if c == nil {
		return false
	}
	active := !(c.Viewport.RulerActive || c.ActiveTool == "measure")
	c.Viewport.RulerActive = active
	if active {
		c.ActiveTool = "measure"
		c.SetRailTool("measure")
		c.LogConsole("CALIPER", "3D Measure mode active: select two parts or 3D points")
	} else {
		c.ClearMeasureTool()
		if c.ActiveTool == "measure" {
			c.ActiveTool = "select"
		}
		c.SetRailTool("select")
	}
	c.MarkDirty(DirtyLayout | DirtyCamera)
	return active
}

// ClearMeasureTool resets the active 3D caliper measurement endpoints.
func (c *Controller) ClearMeasureTool() {
	if c == nil {
		return
	}
	c.Viewport.RulerHasP0 = false
	c.Viewport.RulerHasP1 = false
	c.Viewport.RulerP0 = math3d.Vec3{}
	c.Viewport.RulerP1 = math3d.Vec3{}
	c.Viewport.RulerLabelA = ""
	c.Viewport.RulerLabelB = ""
	c.MarkDirty(DirtyLayout | DirtyCamera)
}

func (c *Controller) inspectHardwareItem(hwID string, isHover bool) PartInspectInfo {
	c.mu.RLock()
	hw := c.LiveHardware
	c.mu.RUnlock()
	if hw == nil {
		return PartInspectInfo{}
	}
	for _, it := range hw.Items {
		if it.ID != hwID {
			continue
		}
		name := strings.TrimSpace(it.Name)
		if name == "" {
			name = it.ID
		}
		mat := strings.ToUpper(strings.ReplaceAll(string(it.Category), "_", " "))
		if mat == "" {
			mat = "Ti-6Al-4V"
		}
		massKg := it.DryMassKg + it.FuelCapacityKg*it.FuelFraction
		if it.Symmetric {
			massKg *= 2
		}
		return PartInspectInfo{
			Valid:    true,
			IsHover:  isHover,
			Name:     name,
			Material: mat,
			MassKg:   massKg,
			StationX: it.PositionCAD.X,
			Pivot:    it.PositionCAD,
		}
	}
	return PartInspectInfo{}
}

func (c *Controller) inspectComponent(compID uint32, isHover bool) PartInspectInfo {
	m := c.Store.Snapshot()
	if m == nil {
		return PartInspectInfo{}
	}

	// Fuselages use component IDs 1..len(Fuselages)
	if int(compID) >= 1 && int(compID) <= len(m.Geometry.Fuselages) {
		f := m.Geometry.Fuselages[compID-1]
		name := strings.TrimSpace(f.Name)
		if name == "" {
			name = fmt.Sprintf("Fuselage %d", compID)
		}
		mat := "IM7/8552 CFRP"
		if f.IsCanopy() {
			mat = "Gold-ITO Polycarbonate"
		}
		stX := f.OriginCAD.X
		if len(f.Sections) > 0 {
			stX = f.OriginCAD.X + 0.5*(f.Sections[0].StationX+f.Sections[len(f.Sections)-1].StationX)
		}
		return PartInspectInfo{
			Valid:    true,
			IsHover:  isHover,
			Name:     name,
			Material: mat,
			MassKg:   EstimateFuselageMassKg(f),
			StationX: stX,
			Pivot:    math3d.Vec3{X: stX, Y: f.OriginCAD.Y, Z: f.OriginCAD.Z},
		}
	}

	// Wings follow fuselages (1-based)
	wingBase := uint32(len(m.Geometry.Fuselages) + 1)
	if compID >= wingBase {
		wIdx := int(compID - wingBase)
		if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
			w := m.Geometry.Wings[wIdx]
			name := strings.TrimSpace(w.Name)
			if name == "" {
				name = fmt.Sprintf("Wing %d", wIdx+1)
			}
			mat := "Ti-6Al-4V / CFRP"
			rootChord := 2.4
			if len(w.Sections) > 0 && w.Sections[0].Chord > 0.1 {
				rootChord = w.Sections[0].Chord
			}
			stX := w.OriginCAD.X + 0.35*rootChord
			return PartInspectInfo{
				Valid:    true,
				IsHover:  isHover,
				Name:     name,
				Material: mat,
				MassKg:   EstimateWingMassKg(w),
				StationX: stX,
				Pivot:    math3d.Vec3{X: stX, Y: w.OriginCAD.Y, Z: w.OriginCAD.Z},
			}
		}
	}

	// Fallback: check hardware ID mapping
	if hwID := c.ResolveHardwareIDByCompID(compID); hwID != "" {
		return c.inspectHardwareItem(hwID, isHover)
	}
	return PartInspectInfo{}
}

// EffectiveAngleSnapDeg returns the active angle snap increment in degrees (default 15°).
func (c *Controller) EffectiveAngleSnapDeg() float64 {
	if c == nil || c.Viewport.AngleSnapDeg <= 0 {
		return 15.0
	}
	return c.Viewport.AngleSnapDeg
}

// CycleAngleSnapDeg cycles the Flyout angle snap through 1° -> 5° -> 15° -> 45°.
func (c *Controller) CycleAngleSnapDeg() float64 {
	if c == nil {
		return 15.0
	}
	cur := c.EffectiveAngleSnapDeg()
	switch {
	case cur < 3:
		c.Viewport.AngleSnapDeg = 5.0
	case cur < 10:
		c.Viewport.AngleSnapDeg = 15.0
	case cur < 30:
		c.Viewport.AngleSnapDeg = 45.0
	default:
		c.Viewport.AngleSnapDeg = 1.0
	}
	c.MarkDirty(DirtyLayout)
	c.LogConsole("CAD", "Angle snap set to %.0f°", c.Viewport.AngleSnapDeg)
	return c.Viewport.AngleSnapDeg
}

// CenterSelectedOnAxis zeros the selected fuselage, wing, or hardware coordinate on
// axis (0=X, 1=Y, 2=Z) with single Undo.
func (c *Controller) CenterSelectedOnAxis(axis int) bool {
	if c == nil || axis < 0 || axis > 2 {
		return false
	}
	axisNames := [3]string{"X", "Y", "Z"}
	if c.SelectedHardwareID != "" {
		hwID := c.SelectedHardwareID
		if c.LiveHardware == nil || c.LiveHardware.Find(hwID) == nil {
			return false
		}
		c.UpdateHardwareItem(hwID, func(it *hardware.HardwareItem) {
			switch axis {
			case 0:
				it.PositionCAD.X = 0
			case 1:
				it.PositionCAD.Y = 0
			case 2:
				it.PositionCAD.Z = 0
			}
		})
		c.LogConsole("CAD", "Centered %s on %s=0", hwID, axisNames[axis])
		return true
	}
	m := c.Store.Snapshot()
	if m == nil || c.SelectedComp == 0 {
		return false
	}
	nFus := len(m.Geometry.Fuselages)
	sel := int(c.SelectedComp)
	if sel >= 1 && sel <= nFus {
		fIdx := sel - 1
		orig := cloneFuselageSpec(m.Geometry.Fuselages[fIdx])
		next := cloneFuselageSpec(orig)
		switch axis {
		case 0:
			if len(next.Sections) > 0 {
				midX := 0.5 * (next.Sections[0].StationX + next.Sections[len(next.Sections)-1].StationX)
				for i := range next.Sections {
					next.Sections[i].StationX -= midX
				}
			}
			next.OriginCAD.X = 0
		case 1:
			if len(next.Sections) > 0 {
				var sumY float64
				for _, s := range next.Sections {
					secY := s.OffsetY
					if len(s.ContourYZ) >= 3 {
						minY, maxY := s.ContourYZ[0][0], s.ContourYZ[0][0]
						for _, pt := range s.ContourYZ[1:] {
							if pt[0] < minY {
								minY = pt[0]
							}
							if pt[0] > maxY {
								maxY = pt[0]
							}
						}
						secY += 0.5 * (minY + maxY)
					}
					sumY += secY
				}
				midY := sumY / float64(len(next.Sections))
				for i := range next.Sections {
					if len(next.Sections[i].ContourYZ) >= 3 && next.Sections[i].OffsetY == 0 {
						for k := range next.Sections[i].ContourYZ {
							next.Sections[i].ContourYZ[k][0] -= midY
						}
					} else {
						next.Sections[i].OffsetY -= midY
					}
				}
			}
			next.OriginCAD.Y = 0
		case 2:
			if len(next.Sections) > 0 {
				midZ := 0.5 * (next.Sections[0].CenterZ + next.Sections[len(next.Sections)-1].CenterZ)
				for i := range next.Sections {
					next.Sections[i].CenterZ -= midZ
				}
			}
			next.OriginCAD.Z = 0
		}
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("center-fus-%d-%d", fIdx, axis),
			Desc:  fmt.Sprintf("Center %s on %s", orig.Name, axisNames[axis]),
			Paths: []string{"geometry.fuselages"},
			DoFn: func(am *model.AircraftModel) error {
				if fIdx < len(am.Geometry.Fuselages) {
					am.Geometry.Fuselages[fIdx] = cloneFuselageSpec(next)
				}
				return nil
			},
			UndoFn: func(am *model.AircraftModel) error {
				if fIdx < len(am.Geometry.Fuselages) {
					am.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
				}
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err == nil {
			c.LogConsole("CAD", "Centered %s on %s=0", orig.Name, axisNames[axis])
			return true
		}
		return false
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		orig := cloneWingSpec(m.Geometry.Wings[wIdx])
		next := cloneWingSpec(orig)
		switch axis {
		case 0:
			next.OriginCAD.X = 0
		case 1:
			next.OriginCAD.Y = 0
		case 2:
			next.OriginCAD.Z = 0
		}
		cmd := &model.FuncCommand{
			CmdID: fmt.Sprintf("center-wing-%d-%d", wIdx, axis),
			Desc:  fmt.Sprintf("Center %s on %s", orig.Name, axisNames[axis]),
			Paths: []string{"geometry.wings"},
			DoFn: func(am *model.AircraftModel) error {
				if wIdx < len(am.Geometry.Wings) {
					am.Geometry.Wings[wIdx] = cloneWingSpec(next)
				}
				return nil
			},
			UndoFn: func(am *model.AircraftModel) error {
				if wIdx < len(am.Geometry.Wings) {
					am.Geometry.Wings[wIdx] = cloneWingSpec(orig)
				}
				return nil
			},
		}
		if err := c.CommitEditInteractive(cmd); err == nil {
			c.LogConsole("CAD", "Centered %s on %s=0", orig.Name, axisNames[axis])
			return true
		}
	}
	return false
}

// StepSelectedRotation rotates the selected fuselage or wing around axis (0=Roll X,
// 1=Pitch Y, 2=Yaw Z) by dir * EffectiveAngleSnapDeg() with single Undo.
func (c *Controller) StepSelectedRotation(axis int, dir float64) bool {
	if c == nil || axis < 0 || axis > 2 || dir == 0 {
		return false
	}
	delta := dir * c.EffectiveAngleSnapDeg()
	m := c.Store.Snapshot()
	if m == nil || c.SelectedComp == 0 {
		return false
	}
	nFus := len(m.Geometry.Fuselages)
	sel := int(c.SelectedComp)
	if sel >= 1 && sel <= nFus {
		fIdx := sel - 1
		rot := m.Geometry.Fuselages[fIdx].RotationDeg
		switch axis {
		case 0:
			rot.X = wrapAngle180(rot.X + delta)
		case 1:
			rot.Y = wrapAngle180(rot.Y + delta)
		case 2:
			rot.Z = wrapAngle180(rot.Z + delta)
		}
		c.SetFuselageRotation(fIdx, rot)
		return true
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
		rot := m.Geometry.Wings[wIdx].RotationDeg
		switch axis {
		case 0:
			rot.X = wrapAngle180(rot.X + delta)
		case 1:
			rot.Y = wrapAngle180(rot.Y + delta)
		case 2:
			rot.Z = wrapAngle180(rot.Z + delta)
		}
		c.SetWingRotation(wIdx, rot)
		return true
	}
	return false
}

func wrapAngle180(deg float64) float64 {
	for deg > 180 {
		deg -= 360
	}
	for deg < -180 {
		deg += 360
	}
	return deg
}

// SplitWingSpan inserts a new interpolated mid-span station into wing wIdx with single Undo.
func (c *Controller) SplitWingSpan(wIdx int) bool {
	if c == nil || c.Store == nil {
		return false
	}
	m := c.Store.Snapshot()
	if m == nil || wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
		return false
	}
	orig := m.Geometry.Wings[wIdx]
	if len(orig.Sections) < 2 {
		return false
	}
	bestBay := len(orig.Sections) - 2
	bestSpan := -1.0
	for i := 0; i < len(orig.Sections)-1; i++ {
		d := math.Abs(orig.Sections[i+1].SpanY - orig.Sections[i].SpanY)
		if d > bestSpan {
			bestSpan = d
			bestBay = i
		}
	}
	return c.InsertWingSectionAtBayMidpoint(wIdx, bestBay)
}

// SetWingFuelTank toggles the wet-wing internal fuel tank flag with single Undo.
func (c *Controller) SetWingFuelTank(wIdx int, enabled bool) {
	if c == nil {
		return
	}
	m := c.Store.Snapshot()
	if m == nil || wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
		return
	}
	orig := cloneWingSpec(m.Geometry.Wings[wIdx])
	next := cloneWingSpec(orig)
	next.FuelTank = enabled
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-fuel-%d", wIdx),
		Desc:  fmt.Sprintf("Toggle %s Fuel Tank", orig.Name),
		Paths: []string{"geometry.wings"},
		DoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(next)
			}
			return nil
		},
		UndoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(orig)
			}
			return nil
		},
	}
	_ = c.CommitEditInteractive(cmd)
}

// SetWingControlResponses updates a wing's LE/TE control surface response gains with single Undo.
func (c *Controller) SetWingControlResponses(wIdx int, resp model.WingControlResponses) {
	if c == nil {
		return
	}
	m := c.Store.Snapshot()
	if m == nil || wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
		return
	}
	orig := cloneWingSpec(m.Geometry.Wings[wIdx])
	next := cloneWingSpec(orig)
	next.ControlResponses = resp
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("wing-ctrl-resp-%d", wIdx),
		Desc:  fmt.Sprintf("Edit %s Control Responses", orig.Name),
		Paths: []string{"geometry.wings"},
		DoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(next)
			}
			return nil
		},
		UndoFn: func(am *model.AircraftModel) error {
			if wIdx < len(am.Geometry.Wings) {
				am.Geometry.Wings[wIdx] = cloneWingSpec(orig)
			}
			return nil
		},
	}
	_ = c.CommitEditInteractive(cmd)
}

// LoadBlueprintPlanePNG loads a local PNG file onto the translucent 3D Reference
// Blueprint Plane aligned to the 1m CAD grid (bounded to 16 MiB and 4096x4096).
func (c *Controller) LoadBlueprintPlanePNG(path string) error {
	if c == nil {
		return fmt.Errorf("nil controller")
	}
	clean := filepath.Clean(strings.TrimSpace(path))
	if clean == "" || clean == "." {
		return fmt.Errorf("empty blueprint path")
	}
	info, err := os.Stat(clean)
	if err != nil {
		return err
	}
	if info.Size() > 16<<20 {
		return fmt.Errorf("blueprint PNG exceeds 16 MiB limit")
	}
	f, err := os.Open(clean)
	if err != nil {
		return err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	if err != nil {
		return fmt.Errorf("decode PNG: %w", err)
	}
	b := img.Bounds()
	if b.Dx() > 4096 || b.Dy() > 4096 || b.Dx() <= 0 || b.Dy() <= 0 {
		return fmt.Errorf("blueprint PNG dimensions %dx%d out of range", b.Dx(), b.Dy())
	}
	nrgba := image.NewNRGBA(image.Rect(0, 0, b.Dx(), b.Dy()))
	draw.Draw(nrgba, nrgba.Bounds(), img, b.Min, draw.Src)
	bp := &c.Viewport.BlueprintPlane
	bp.Active = true
	bp.Path = clean
	bp.Image = nrgba
	if bp.Opacity <= 0 {
		bp.Opacity = 0.55
	}
	if bp.ScaleM <= 0 {
		bp.ScaleM = 16.0
	}
	c.MarkDirty(DirtyLayout | DirtyCamera)
	c.LogConsole("CAD", "Loaded 3D Blueprint Plane: %s (%dx%d)", filepath.Base(clean), b.Dx(), b.Dy())
	return nil
}
