package app

import (
	"fmt"
	"math"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/viewport"
)

const (
	// FocusDimTargetAlpha is the subtle studio ghost opacity applied to non-focused
	// aircraft parts while Part Focus Isolation is active.
	FocusDimTargetAlpha = viewport.FocusDimTargetAlpha

	// FocusGlideDuration is the smooth easeOutCubic camera & opacity glide duration.
	FocusGlideDuration = viewport.FocusGlideDuration
)

// FocusSnapshot is an immutable snapshot of a Controller's Part Focus Isolation state.
type FocusSnapshot struct {
	Active       bool
	Exiting      bool
	CompID       uint32
	SymCompID    uint32
	HardwareID   string
	Label        string
	DimAlpha     float32
	Animating    bool
	ReturnCamera camera.State
}

// FocusSnapshot returns a race-free snapshot of the current Part Focus Isolation state.
func (c *Controller) FocusSnapshot() FocusSnapshot {
	if c == nil {
		return FocusSnapshot{DimAlpha: 1.0}
	}
	s := c.focus.Snapshot()
	return FocusSnapshot{
		Active:       s.Active,
		Exiting:      s.Exiting,
		CompID:       s.CompID,
		SymCompID:    s.SymCompID,
		HardwareID:   s.ItemID,
		Label:        s.Label,
		DimAlpha:     s.DimAlpha,
		Animating:    s.Animating,
		ReturnCamera: s.ReturnCamera,
	}
}

// IsFocusActive reports whether Part Focus Isolation is currently active (not gliding out).
func (c *Controller) IsFocusActive() bool {
	return c != nil && c.focus.Active()
}

// IsFocusAnimating reports whether a smooth focus or unfocus camera glide is in progress.
func (c *Controller) IsFocusAnimating() bool {
	return c != nil && c.focus.Animating()
}

// StopCameraGlide cancels any in-progress camera glide while preserving the current
// camera pose and focus isolation state.
func (c *Controller) StopCameraGlide() {
	if c != nil {
		c.focus.StopGlide()
	}
}

// FocusSelectedPart smoothly glides the camera onto the currently selected
// airframe component or hardware item while fading non-focused parts to a ghost.
func (c *Controller) FocusSelectedPart() bool {
	return c.focusSelectedPartAt(time.Now())
}

func (c *Controller) focusSelectedPartAt(now time.Time) bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	selComp := c.SelectedComp
	selHWID := c.SelectedHardwareID
	var hwSnap *hardware.HardwareLayout
	if c.LiveHardware != nil {
		hwSnap = c.LiveHardware.Clone()
	}
	stStore := c.Store
	c.mu.RUnlock()

	if selComp == 0 && selHWID == "" {
		return false
	}

	var curModel *model.AircraftModel
	if stStore != nil {
		curModel = stStore.Snapshot()
	}
	sc := c.Scene()

	bbox, focusCompID, symCompID, label, ok := computeSelectedPartFocusTarget(curModel, hwSnap, sc, selComp, selHWID)
	if !ok || bbox.IsEmpty() {
		return false
	}

	c.mu.RLock()
	curCam := c.Camera
	c.mu.RUnlock()

	if !c.focus.Focus(curCam, viewport.FocusTarget{
		BBox:      bbox,
		CompID:    focusCompID,
		SymCompID: symCompID,
		ItemID:    selHWID,
		Label:     label,
	}, now) {
		return false
	}
	c.MarkDirty(DirtyCamera | DirtyLayout)
	return true
}

// UnfocusPart smoothly glides the camera back to the saved pre-focus pose while
// restoring full opacity.
func (c *Controller) UnfocusPart() bool {
	return c.unfocusPartAt(time.Now())
}

func (c *Controller) unfocusPartAt(now time.Time) bool {
	if c == nil {
		return false
	}
	c.mu.RLock()
	curCam := c.Camera
	c.mu.RUnlock()

	if !c.focus.Unfocus(curCam, now) {
		return false
	}
	c.MarkDirty(DirtyCamera | DirtyLayout)
	return true
}

// StepCameraGlide advances any active focus/unfocus camera and opacity glide to now.
func (c *Controller) StepCameraGlide(now time.Time) bool {
	if c == nil {
		return false
	}
	nextCam, updated, stillAnimating := c.focus.Step(now)
	if !updated {
		return false
	}
	c.mu.Lock()
	c.Camera = nextCam
	c.mu.Unlock()
	c.MarkDirty(DirtyCamera)
	return stillAnimating
}

// SceneWithFocus returns sc unchanged when Part Focus Isolation is inactive, or
// a shallow copy populated with focus dimming fields when active.
func (c *Controller) SceneWithFocus(sc *scene.Scene) *scene.Scene {
	if sc == nil || c == nil {
		return sc
	}
	snap := c.FocusSnapshot()
	if !snap.Active || snap.DimAlpha >= 0.99 || (snap.CompID == 0 && snap.HardwareID == "") {
		return sc
	}
	cp := *sc
	cp.FocusCompID = snap.CompID
	cp.FocusSymCompID = snap.SymCompID
	cp.FocusHardwareID = snap.HardwareID
	cp.FocusDimAlpha = snap.DimAlpha
	return &cp
}

func computeSelectedPartFocusTarget(
	m *model.AircraftModel,
	hw *hardware.HardwareLayout,
	sc *scene.Scene,
	selComp uint32,
	selHWID string,
) (bbox math3d.BBox3, focusCompID, symCompID uint32, label string, ok bool) {
	bbox = math3d.EmptyBBox3()

	if selHWID != "" && hw != nil {
		compID := uint32(1000)
		for _, it := range hw.Items {
			centers := it.InstanceCenters()
			if it.ID == selHWID {
				focusCompID = compID
				if len(centers) > 1 {
					symCompID = compID + 1
				}
				label = it.Name
				if label == "" {
					label = it.ID
				}
				if sc != nil {
					for _, hp := range sc.HardwareParts {
						if hp.Mesh == nil || len(hp.Mesh.ComponentID) == 0 {
							continue
						}
						cid := hp.Mesh.ComponentID[0]
						if cid == focusCompID || (symCompID != 0 && cid == symCompID) {
							expandMeshBBox(&bbox, hp.Mesh, cid)
						}
					}
				}
				if bbox.IsEmpty() {
					hx := math.Max(it.LengthM*0.5, 0.15)
					hy := math.Max(it.WidthM*0.5, 0.15)
					hz := math.Max(it.HeightM*0.5, 0.15)
					for _, ctr := range centers {
						bbox.Expand(math3d.Vec3{X: ctr.X - hx, Y: ctr.Y - hy, Z: ctr.Z - hz})
						bbox.Expand(math3d.Vec3{X: ctr.X + hx, Y: ctr.Y + hy, Z: ctr.Z + hz})
					}
				}
				return bbox, focusCompID, symCompID, label, !bbox.IsEmpty()
			}
			compID += uint32(len(centers))
		}
		return bbox, 0, 0, "", false
	}

	if selComp == 0 {
		return bbox, 0, 0, "", false
	}

	focusCompID = selComp
	label = componentDisplayName(m, selComp)

	if sc != nil {
		if sc.Primary != nil {
			expandMeshBBox(&bbox, sc.Primary, selComp)
		}
		for _, mp := range sc.MovingParts {
			if mp.Mesh != nil {
				expandMeshBBox(&bbox, mp.Mesh, selComp)
			}
		}
		for _, hp := range sc.HardwareParts {
			if hp.Mesh != nil {
				expandMeshBBox(&bbox, hp.Mesh, selComp)
			}
		}
	}

	if bbox.IsEmpty() && m != nil {
		nFus := len(m.Geometry.Fuselages)
		if int(selComp) <= nFus {
			f := m.Geometry.Fuselages[selComp-1]
			for _, sec := range f.Sections {
				rx := math.Max(sec.Width*0.5, 0.1)
				rz := math.Max(sec.Height*0.5, 0.1)
				x := f.OriginCAD.X + sec.StationX
				y := f.OriginCAD.Y
				z := f.OriginCAD.Z + sec.CenterZ
				bbox.Expand(math3d.Vec3{X: x, Y: y - rx, Z: z - rz})
				bbox.Expand(math3d.Vec3{X: x, Y: y + rx, Z: z + rz})
			}
		} else if wIdx := int(selComp) - nFus - 1; wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
			w := m.Geometry.Wings[wIdx]
			for _, sec := range w.Sections {
				p := w.OriginCAD.Add(math3d.Vec3{X: sec.OffsetCAD.X, Y: sec.SpanY + sec.OffsetCAD.Y, Z: sec.OffsetCAD.Z})
				bbox.Expand(p)
				bbox.Expand(p.Add(math3d.Vec3{X: math.Max(sec.Chord, 0.2), Y: 0, Z: 0.1}))
				if w.Symmetric {
					bbox.Expand(math3d.Vec3{X: p.X, Y: -p.Y, Z: p.Z})
					bbox.Expand(math3d.Vec3{X: p.X + math.Max(sec.Chord, 0.2), Y: -p.Y, Z: p.Z + 0.1})
				}
			}
		}
	}

	return bbox, focusCompID, 0, label, !bbox.IsEmpty()
}

func expandMeshBBox(dst *math3d.BBox3, mb *scene.MeshBuffer, targetComp uint32) {
	if mb == nil {
		return
	}
	nTris := mb.TriangleCount()
	nVerts := len(mb.Positions) / 3
	for t := 0; t < nTris; t++ {
		if t >= len(mb.ComponentID) || mb.ComponentID[t] != targetComp {
			continue
		}
		for k := 0; k < 3; k++ {
			vi := int(mb.Indices[t*3+k])
			if vi < 0 || vi >= nVerts {
				continue
			}
			dst.Expand(math3d.Vec3{
				X: float64(mb.Positions[vi*3]),
				Y: float64(mb.Positions[vi*3+1]),
				Z: float64(mb.Positions[vi*3+2]),
			})
		}
	}
}

func componentDisplayName(m *model.AircraftModel, compID uint32) string {
	if m != nil && compID > 0 {
		nFus := len(m.Geometry.Fuselages)
		if int(compID) <= nFus {
			f := m.Geometry.Fuselages[compID-1]
			if f.Name != "" {
				return f.Name
			}
			if f.ID != "" {
				return f.ID
			}
			return "Fuselage"
		}
		wIdx := int(compID) - nFus - 1
		if wIdx >= 0 && wIdx < len(m.Geometry.Wings) {
			w := m.Geometry.Wings[wIdx]
			if w.Name != "" {
				return w.Name
			}
			if w.ID != "" {
				return w.ID
			}
			return "Wing"
		}
	}
	return fmt.Sprintf("Part #%d", compID)
}
