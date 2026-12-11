package app

import (
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Ingeniumware/gongjang-core/pkg/math3d"
	"github.com/Ingeniumware/gongjang-core/pkg/render/camera"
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

// GizmoOverlayVisible reports whether the on-canvas 3D transform gizmo overlay is enabled.
func (c *Controller) GizmoOverlayVisible() bool {
	if c == nil {
		return false
	}
	return !c.Viewport.HideGizmo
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
	totalMass := c.LiveMass.MassKg
	if totalMass <= 0 {
		totalMass = c.LiveHWMass.TotalMassKg
	}
	if totalMass <= 0 {
		totalMass = 12000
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
			MassKg:   totalMass * 0.28,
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
			massShare := 0.14
			if strings.Contains(strings.ToLower(w.ID), "stab") || strings.Contains(strings.ToLower(w.ID), "tail") {
				massShare = 0.045
			}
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
				MassKg:   totalMass * massShare,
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
