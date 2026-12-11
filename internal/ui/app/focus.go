package app

import (
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/cinderflaer/aperture/pkg/hardware"
	"github.com/cinderflaer/gongjang-core/pkg/math3d"
	"github.com/cinderflaer/aperture/pkg/model"
	"github.com/cinderflaer/gongjang-core/pkg/render/camera"
	"github.com/cinderflaer/aperture/pkg/render/scene"
)

const (
	// FocusDimTargetAlpha is the subtle studio ghost opacity applied to non-focused
	// aircraft parts while Part Focus Isolation is active.
	FocusDimTargetAlpha float32 = 0.08

	// FocusGlideDuration is the smooth easeOutCubic camera & opacity glide duration.
	FocusGlideDuration = 350 * time.Millisecond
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

type focusState struct {
	active       bool
	exiting      bool
	compID       uint32
	symCompID    uint32
	hardwareID   string
	label        string
	dimAlpha     float32
	returnCam    camera.State
	camStart     camera.State
	camTarget    camera.State
	alphaStart   float32
	alphaTarget  float32
	animStart    time.Time
	animDur      time.Duration
	animating    bool
}

var (
	focusRegistryMu sync.Mutex
	focusRegistry   = make(map[*Controller]*focusState)
)

func (c *Controller) getFocusStateLocked() *focusState {
	st, ok := focusRegistry[c]
	if !ok {
		st = &focusState{dimAlpha: 1.0}
		focusRegistry[c] = st
	}
	return st
}

// FocusSnapshot returns a race-free snapshot of the current Part Focus Isolation state.
func (c *Controller) FocusSnapshot() FocusSnapshot {
	if c == nil {
		return FocusSnapshot{DimAlpha: 1.0}
	}
	focusRegistryMu.Lock()
	defer focusRegistryMu.Unlock()
	st, ok := focusRegistry[c]
	if !ok {
		return FocusSnapshot{DimAlpha: 1.0}
	}
	return FocusSnapshot{
		Active:       st.active,
		Exiting:      st.exiting,
		CompID:       st.compID,
		SymCompID:    st.symCompID,
		HardwareID:   st.hardwareID,
		Label:        st.label,
		DimAlpha:     st.dimAlpha,
		Animating:    st.animating,
		ReturnCamera: st.returnCam,
	}
}

// IsFocusActive reports whether Part Focus Isolation is currently active (including while gliding out).
func (c *Controller) IsFocusActive() bool {
	if c == nil {
		return false
	}
	focusRegistryMu.Lock()
	defer focusRegistryMu.Unlock()
	st, ok := focusRegistry[c]
	return ok && st.active && !st.exiting
}

// IsFocusAnimating reports whether a smooth focus or unfocus camera glide is in progress.
func (c *Controller) IsFocusAnimating() bool {
	if c == nil {
		return false
	}
	focusRegistryMu.Lock()
	defer focusRegistryMu.Unlock()
	st, ok := focusRegistry[c]
	return ok && st.animating
}

// StopCameraGlide cancels any in-progress camera glide while preserving the current
// camera pose and focus isolation state (for example when the user orbits manually).
func (c *Controller) StopCameraGlide() {
	if c == nil {
		return
	}
	focusRegistryMu.Lock()
	st, ok := focusRegistry[c]
	if !ok || !st.animating {
		focusRegistryMu.Unlock()
		return
	}
	st.animating = false
	if st.exiting {
		st.active = false
		st.exiting = false
		st.compID = 0
		st.symCompID = 0
		st.hardwareID = ""
		st.label = ""
		st.dimAlpha = 1.0
	} else if st.active {
		st.dimAlpha = FocusDimTargetAlpha
	}
	focusRegistryMu.Unlock()
}

// FocusSelectedPart smoothly glides the camera onto the currently selected
// airframe component or hardware item while fading the rest of the build out
// to a subtle studio ghost (1.0 -> 0.08). Returns false if nothing is selected.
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

	curCam := c.Camera
	diag := bbox.Max.Sub(bbox.Min).Norm()
	dist := math.Max(1.1, diag*1.45)
	targetCam := curCam
	targetCam.Target = bbox.Center()
	targetCam.Distance = dist
	targetCam.OrthoHalfH = math.Max(0.6, diag*0.65)

	focusRegistryMu.Lock()
	fs := c.getFocusStateLocked()
	if !fs.active {
		fs.returnCam = curCam
		fs.dimAlpha = 1.0
	}
	fs.active = true
	fs.exiting = false
	fs.compID = focusCompID
	fs.symCompID = symCompID
	fs.hardwareID = selHWID
	fs.label = label
	fs.camStart = curCam
	fs.camTarget = targetCam
	fs.alphaStart = fs.dimAlpha
	fs.alphaTarget = FocusDimTargetAlpha
	fs.animStart = now
	fs.animDur = FocusGlideDuration
	fs.animating = true
	focusRegistryMu.Unlock()

	c.MarkDirty(DirtyCamera | DirtyLayout)
	return true
}

// UnfocusPart smoothly glides the camera back to the saved pre-focus pose while
// fading the rest of the aircraft back in (0.08 -> 1.0). Returns false if focus
// is not currently active.
func (c *Controller) UnfocusPart() bool {
	return c.unfocusPartAt(time.Now())
}

func (c *Controller) unfocusPartAt(now time.Time) bool {
	if c == nil {
		return false
	}
	curCam := c.Camera

	focusRegistryMu.Lock()
	fs, ok := focusRegistry[c]
	if !ok || !fs.active || fs.exiting {
		focusRegistryMu.Unlock()
		return false
	}
	fs.exiting = true
	fs.camStart = curCam
	fs.camTarget = fs.returnCam
	fs.alphaStart = fs.dimAlpha
	fs.alphaTarget = 1.0
	fs.animStart = now
	fs.animDur = FocusGlideDuration
	fs.animating = true
	focusRegistryMu.Unlock()

	c.MarkDirty(DirtyCamera | DirtyLayout)
	return true
}

// StepCameraGlide advances any active focus/unfocus camera and opacity glide to now.
// It returns true while the animation is still running so the viewport schedules
// another frame at display refresh rate.
func (c *Controller) StepCameraGlide(now time.Time) bool {
	if c == nil {
		return false
	}
	focusRegistryMu.Lock()
	fs, ok := focusRegistry[c]
	if !ok || !fs.animating {
		focusRegistryMu.Unlock()
		return false
	}

	durSec := fs.animDur.Seconds()
	if durSec <= 1e-6 {
		durSec = FocusGlideDuration.Seconds()
	}
	u := now.Sub(fs.animStart).Seconds() / durSec
	if u < 0 {
		u = 0
	}
	done := u >= 1.0
	if done {
		u = 1.0
	}
	// Smooth easeOutCubic curve
	inv := 1.0 - u
	ease := 1.0 - inv*inv*inv

	nextCam := lerpCameraState(fs.camStart, fs.camTarget, ease)
	nextAlpha := fs.alphaStart + float32(ease)*(fs.alphaTarget-fs.alphaStart)
	fs.dimAlpha = nextAlpha

	if done {
		nextCam = fs.camTarget
		fs.dimAlpha = fs.alphaTarget
		fs.animating = false
		if fs.exiting {
			fs.active = false
			fs.exiting = false
			fs.compID = 0
			fs.symCompID = 0
			fs.hardwareID = ""
			fs.label = ""
			fs.dimAlpha = 1.0
		}
	}
	stillAnimating := fs.animating
	focusRegistryMu.Unlock()

	c.Camera = nextCam
	c.MarkDirty(DirtyCamera)
	return stillAnimating
}

// SceneWithFocus returns sc unchanged when Part Focus Isolation is inactive, or
// a shallow copy of sc populated with FocusCompID, FocusSymCompID, FocusHardwareID,
// and FocusDimAlpha when focus dimming is active.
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

func lerpCameraState(a, b camera.State, t float64) camera.State {
	out := b
	out.Target = math3d.Vec3{
		X: a.Target.X + (b.Target.X-a.Target.X)*t,
		Y: a.Target.Y + (b.Target.Y-a.Target.Y)*t,
		Z: a.Target.Z + (b.Target.Z-a.Target.Z)*t,
	}
	// Shortest-arc angular interpolation for yaw
	dYaw := math.Mod(b.YawRad-a.YawRad+math.Pi, 2*math.Pi)
	if dYaw < 0 {
		dYaw += 2 * math.Pi
	}
	dYaw -= math.Pi
	out.YawRad = a.YawRad + dYaw*t
	out.PitchRad = a.PitchRad + (b.PitchRad-a.PitchRad)*t
	out.Distance = a.Distance + (b.Distance-a.Distance)*t
	out.OrthoHalfH = a.OrthoHalfH + (b.OrthoHalfH-a.OrthoHalfH)*t
	out.FOVDeg = a.FOVDeg + (b.FOVDeg-a.FOVDeg)*t
	return out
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
				// Prefer exact mesh bbox from HardwareParts when available.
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
