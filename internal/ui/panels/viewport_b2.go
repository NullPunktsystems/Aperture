package panels

import (
	"fmt"
	"math"
	"runtime"
	"sync"
	"weak"

	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/gpuvk"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
)

// UnifiedShadingMode is the single source of truth for viewport shading across
// keyboard shortcuts (W, X), bottom tool strip toggles, and IPC/menu commands (#22).
type UnifiedShadingMode int

const (
	UnifiedShadingEdges UnifiedShadingMode = iota
	UnifiedShadingShaded
	UnifiedShadingWire
	UnifiedShadingXRay
	UnifiedShadingStudioPBR
	UnifiedShadingColormap
)

// SectionCutAxis selects the active clipping axis for the viewport section cut (#55).
type SectionCutAxis int

const (
	SectionAxisX SectionCutAxis = iota
	SectionAxisY
	SectionAxisZ
)

func (a SectionCutAxis) Label() string {
	switch a {
	case SectionAxisY:
		return "Y"
	case SectionAxisZ:
		return "Z"
	default:
		return "X"
	}
}

type ctrlB2State struct {
	lastSolidShading UnifiedShadingMode
	lastPreXRay      UnifiedShadingMode

	sectionAxis SectionCutAxis
	sliceY      float32
	sliceZ      float32

	aeroFieldMesh *aero.AeroFieldMesh
	threeView     ThreeViewState
}

type panelB2State struct {
	alignMenuOpen bool
	alignBtn      widget.Clickable
	alignClicks   [3]widget.Clickable

	secAxisClicks [3]widget.Clickable
	lastSliceAxis SectionCutAxis
	lastSlicePos  float32

	pointHandleProviders []func(*app.Controller) []ViewportPointHandle
	selectedHandleID     string
	hoverHandleID        string
	dragHandleActive     bool
	dragHandle           ViewportPointHandle
	dragHandleOrigPos    math3d.Vec3
	dragHandleCurPos     math3d.Vec3
	dragHandleStartPlane math3d.Vec3
	dragHandleHasPlane   bool

	threeViewOps [3]threeViewCachedOp
}

var (
	ctrlB2Mu  sync.Mutex
	ctrlB2Map = make(map[weak.Pointer[app.Controller]]*ctrlB2State)

	panelB2Mu  sync.Mutex
	panelB2Map = make(map[weak.Pointer[ViewportPanel]]*panelB2State)
)

func getCtrlB2(c *app.Controller) *ctrlB2State {
	if c == nil {
		return &ctrlB2State{lastSolidShading: UnifiedShadingEdges, lastPreXRay: UnifiedShadingEdges}
	}
	wp := weak.Make(c)
	ctrlB2Mu.Lock()
	defer ctrlB2Mu.Unlock()
	if st, ok := ctrlB2Map[wp]; ok {
		return st
	}
	st := &ctrlB2State{
		lastSolidShading: UnifiedShadingEdges,
		lastPreXRay:      UnifiedShadingEdges,
		threeView:        defaultThreeViewState(),
	}
	ctrlB2Map[wp] = st
	runtime.AddCleanup(c, func(key weak.Pointer[app.Controller]) {
		ctrlB2Mu.Lock()
		delete(ctrlB2Map, key)
		ctrlB2Mu.Unlock()
	}, wp)
	return st
}

func getPanelB2(p *ViewportPanel) *panelB2State {
	if p == nil {
		return &panelB2State{}
	}
	wp := weak.Make(p)
	panelB2Mu.Lock()
	defer panelB2Mu.Unlock()
	if st, ok := panelB2Map[wp]; ok {
		return st
	}
	st := &panelB2State{}
	panelB2Map[wp] = st
	runtime.AddCleanup(p, func(key weak.Pointer[ViewportPanel]) {
		panelB2Mu.Lock()
		delete(panelB2Map, key)
		panelB2Mu.Unlock()
	}, wp)
	return st
}

// ResolveUnifiedShading returns the normalized shading mode, segmented button
// index (0=EDGES, 1=SHADED, 2=WIRE, -1=other), and X-Ray active flag (#22).
func ResolveUnifiedShading(c *app.Controller) (mode UnifiedShadingMode, segIdx int, isXRay bool) {
	if c == nil {
		return UnifiedShadingEdges, 0, false
	}
	switch {
	case c.Shading == swrast.ShadingXRay:
		return UnifiedShadingXRay, -1, true
	case c.Shading == swrast.ShadingColormap:
		return UnifiedShadingColormap, -1, false
	case c.Shading == swrast.ShadingWireframeHLR || c.ViewportShading == gpuvk.ShadingWireframe:
		return UnifiedShadingWire, 2, false
	case c.ViewportShading == gpuvk.ShadingStudioPBR:
		return UnifiedShadingStudioPBR, -1, false
	case c.ViewportShading == gpuvk.ShadingCAD:
		return UnifiedShadingShaded, 1, false
	default:
		return UnifiedShadingEdges, 0, false
	}
}

// SetViewportShading updates both Controller.ViewportShading and Controller.Shading
// atomically as a single source of truth so W, X, Solid Matte, CAD+Edges, and
// bottom bar toggles stay 100% synchronized (#22).
func SetViewportShading(c *app.Controller, mode UnifiedShadingMode) {
	if c == nil {
		return
	}
	st := getCtrlB2(c)
	curMode, _, _ := ResolveUnifiedShading(c)

	ctrlB2Mu.Lock()
	if mode == UnifiedShadingXRay && curMode != UnifiedShadingXRay {
		st.lastPreXRay = curMode
	}
	if mode == UnifiedShadingEdges || mode == UnifiedShadingShaded || mode == UnifiedShadingStudioPBR {
		st.lastSolidShading = mode
	}
	ctrlB2Mu.Unlock()

	c.ShowRCSOverlay = false
	switch mode {
	case UnifiedShadingEdges:
		c.ViewportShading = gpuvk.ShadingCADWithEdges
		c.Shading = swrast.ShadingMatte
	case UnifiedShadingShaded:
		c.ViewportShading = gpuvk.ShadingCAD
		c.Shading = swrast.ShadingMatte
	case UnifiedShadingWire:
		c.ViewportShading = gpuvk.ShadingWireframe
		c.Shading = swrast.ShadingWireframeHLR
	case UnifiedShadingXRay:
		c.Shading = swrast.ShadingXRay
	case UnifiedShadingStudioPBR:
		c.ViewportShading = gpuvk.ShadingStudioPBR
		c.Shading = swrast.ShadingMatte
	case UnifiedShadingColormap:
		c.Shading = swrast.ShadingColormap
	}
	c.RebuildScene()
	c.MarkDirty(app.DirtyCamera | app.DirtyLayout)
}

// ToggleWireframeShading toggles between Wireframe and the previous solid mode (W shortcut) (#22).
func ToggleWireframeShading(c *app.Controller) bool {
	if c == nil {
		return false
	}
	curMode, _, _ := ResolveUnifiedShading(c)
	if curMode == UnifiedShadingWire {
		st := getCtrlB2(c)
		ctrlB2Mu.Lock()
		restore := st.lastSolidShading
		ctrlB2Mu.Unlock()
		if restore != UnifiedShadingShaded && restore != UnifiedShadingStudioPBR {
			restore = UnifiedShadingEdges
		}
		SetViewportShading(c, restore)
		return false
	}
	SetViewportShading(c, UnifiedShadingWire)
	return true
}

// ToggleXRayShading toggles between X-Ray and the previous shading mode (X shortcut & button) (#22).
func ToggleXRayShading(c *app.Controller) bool {
	if c == nil {
		return false
	}
	curMode, _, isXRay := ResolveUnifiedShading(c)
	if isXRay {
		st := getCtrlB2(c)
		ctrlB2Mu.Lock()
		restore := st.lastPreXRay
		ctrlB2Mu.Unlock()
		if restore == UnifiedShadingXRay {
			restore = UnifiedShadingEdges
		}
		SetViewportShading(c, restore)
		return false
	}
	if curMode != UnifiedShadingXRay {
		st := getCtrlB2(c)
		ctrlB2Mu.Lock()
		st.lastPreXRay = curMode
		ctrlB2Mu.Unlock()
	}
	SetViewportShading(c, UnifiedShadingXRay)
	return true
}

// CancelActiveGizmoDrag aborts any in-progress 3D gizmo, point-handle, wing-node,
// or fuselage-node drag and restores the exact pre-drag transform without mutating
// Undo/Redo history (#19). Returns true if an active drag was cancelled.
func (p *ViewportPanel) CancelActiveGizmoDrag() bool {
	if p == nil {
		return false
	}
	cancelled := false
	if p.gizmoAxis >= 0 {
		p.finishGizmoDrag(false)
		cancelled = true
	}
	if p.isPointHandleDragActive() {
		p.finishPointHandleDrag(false)
		cancelled = true
	}
	if p.wingNodeDragIdx >= 0 {
		p.finishWingNodeDrag(p.lastPos, p.lastW, p.lastH, false)
		cancelled = true
	}
	if p.fusNodeDragKind != "" {
		p.finishFuselageNodeDrag(p.lastPos, p.lastW, p.lastH, false)
		cancelled = true
	}
	if p.HasActiveFuselageModal() {
		p.finishFuselageModalOp(false)
		cancelled = true
	}
	if cancelled {
		p.dragging = false
		p.panMode = false
		p.rightButtonDown = false
		p.rightPanStarted = false
		p.pressOnEmpty = false
		if p.ctrl != nil {
			p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
		}
	}
	return cancelled
}

// SetSectionCutAxis sets the active section cut axis (X, Y, or Z) (#55).
func SetSectionCutAxis(c *app.Controller, axis SectionCutAxis) {
	if c == nil {
		return
	}
	if axis < SectionAxisX || axis > SectionAxisZ {
		axis = SectionAxisX
	}
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	st.sectionAxis = axis
	ctrlB2Mu.Unlock()
	c.MarkDirty(app.DirtyCamera | app.DirtyLayout)
}

// GetSectionCutAxis returns the active section cut axis (default X) (#55).
func GetSectionCutAxis(c *app.Controller) SectionCutAxis {
	if c == nil {
		return SectionAxisX
	}
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	defer ctrlB2Mu.Unlock()
	return st.sectionAxis
}

// SetSectionCutPosition updates the section cut offset along the active axis (#55).
func SetSectionCutPosition(c *app.Controller, axis SectionCutAxis, pos float32) {
	if c == nil || math.IsNaN(float64(pos)) || math.IsInf(float64(pos), 0) {
		return
	}
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	st.sectionAxis = axis
	switch axis {
	case SectionAxisY:
		st.sliceY = pos
	case SectionAxisZ:
		st.sliceZ = pos
	default:
		c.SliceX = pos
	}
	ctrlB2Mu.Unlock()
	c.SliceActive = true
	c.MarkDirty(app.DirtyCamera | app.DirtyLayout)
}

// GetSectionCutBounds returns [min, max] bounds and current position for the given axis (#55).
func GetSectionCutBounds(c *app.Controller, axis SectionCutAxis) (minV, maxV, curV float64) {
	if c == nil {
		return 0, 16, 6
	}
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	sy, sz := float64(st.sliceY), float64(st.sliceZ)
	ctrlB2Mu.Unlock()

	switch axis {
	case SectionAxisY:
		minV, maxV = -6.0, 6.0
		if sc := c.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
			minV = sc.Primary.BBox.Min.Y
			maxV = sc.Primary.BBox.Max.Y
			if maxV-minV < 0.5 {
				minV, maxV = -2.0, 2.0
			}
		}
		curV = clampF64(sy, minV, maxV)
		return minV, maxV, curV
	case SectionAxisZ:
		minV, maxV = -2.0, 3.0
		if sc := c.Scene(); sc != nil && sc.Primary != nil && !sc.Primary.BBox.IsEmpty() {
			minV = sc.Primary.BBox.Min.Z
			maxV = sc.Primary.BBox.Max.Z
			if maxV-minV < 0.5 {
				minV, maxV = -1.5, 1.5
			}
		}
		curV = clampF64(sz, minV, maxV)
		return minV, maxV, curV
	default:
		minV, maxV = c.AirframeXBounds()
		if maxV-minV < 0.5 {
			maxV = minV + 16.0
		}
		curV = clampF64(float64(c.SliceX), minV, maxV)
		return minV, maxV, curV
	}
}

// ComputeSectionSlicePlane returns the active clipping plane equation [nx, ny, nz, d]
// for swrast/gpuvk (nx*x + ny*y + nz*z + d <= 0), or nil if SliceActive is false (#55).
func ComputeSectionSlicePlane(c *app.Controller) (plane *[4]float32, axis SectionCutAxis, pos float32) {
	if c == nil {
		return nil, SectionAxisX, 0
	}
	axis = GetSectionCutAxis(c)
	_, _, cur := GetSectionCutBounds(c, axis)
	pos = float32(cur)
	if !c.SliceActive {
		return nil, axis, pos
	}
	var sp [4]float32
	switch axis {
	case SectionAxisY:
		sp = [4]float32{0, 1, 0, -pos}
	case SectionAxisZ:
		sp = [4]float32{0, 0, 1, -pos}
	default:
		sp = [4]float32{1, 0, 0, -pos}
	}
	return &sp, axis, pos
}

// AlignSelectedCenterY0 centers the selected airframe component or hardware item
// on the Y=0 symmetry plane with a single Undo commit (#46).
func AlignSelectedCenterY0(c *app.Controller) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.SelectedHardwareID != "" {
		return alignHardwareItem(c, c.SelectedHardwareID, "Center Y=0", func(it *hardware.HardwareItem) {
			it.PositionCAD.Y = 0
		})
	}
	cur := c.Store.Snapshot()
	if cur == nil || c.SelectedComp == 0 {
		return false
	}
	sel := int(c.SelectedComp)
	nFus := len(cur.Geometry.Fuselages)
	if sel <= nFus {
		fIdx := sel - 1
		orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
		updated := cloneFuselageSpec(orig)
		updated.OriginCAD.Y = 0
		for i := range updated.Sections {
			updated.Sections[i].OffsetY = 0
		}
		return commitFuselageTransform(c, fIdx, orig, updated, "align-center-y0", fmt.Sprintf("Center %s on Y=0", orig.Name))
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
		orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
		updated := cloneWingSpec(orig)
		updated.OriginCAD.Y = 0
		return commitWingTransform(c, wIdx, orig, updated, "align-center-y0", fmt.Sprintf("Center %s on Y=0", orig.Name))
	}
	return false
}

// AlignSelectedNoseX0 aligns the selected airframe component or hardware item so
// its forward-most X coordinate sits at X=0.0 with a single Undo commit (#46).
func AlignSelectedNoseX0(c *app.Controller) bool {
	if c == nil || c.Store == nil {
		return false
	}
	if c.SelectedHardwareID != "" {
		return alignHardwareItem(c, c.SelectedHardwareID, "Align Nose X=0", func(it *hardware.HardwareItem) {
			it.PositionCAD.X = math.Max(0, it.LengthM*0.5)
		})
	}
	cur := c.Store.Snapshot()
	if cur == nil || c.SelectedComp == 0 {
		return false
	}
	sel := int(c.SelectedComp)
	nFus := len(cur.Geometry.Fuselages)
	if sel <= nFus {
		fIdx := sel - 1
		orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
		updated := cloneFuselageSpec(orig)
		minX, _ := fuselageBoundsX(updated)
		noseWorldX := updated.OriginCAD.X + minX
		updated.OriginCAD.X -= noseWorldX
		return commitFuselageTransform(c, fIdx, orig, updated, "align-nose-x0", fmt.Sprintf("Align %s Nose to X=0", orig.Name))
	}
	wIdx := sel - nFus - 1
	if wIdx >= 0 && wIdx < len(cur.Geometry.Wings) {
		orig := cloneWingSpec(cur.Geometry.Wings[wIdx])
		updated := cloneWingSpec(orig)
		updated.OriginCAD.X = 0
		return commitWingTransform(c, wIdx, orig, updated, "align-nose-x0", fmt.Sprintf("Align %s Leading Edge to X=0", orig.Name))
	}
	return false
}

// MatchSelectedParentDiameter matches the selected fuselage's mating diameter (or
// selected hardware item's width/height) to its parent fuselage's interpolated
// cross-section diameter at the attachment X station with a single Undo commit (#46).
func MatchSelectedParentDiameter(c *app.Controller) bool {
	if c == nil || c.Store == nil {
		return false
	}
	cur := c.Store.Snapshot()
	if cur == nil || len(cur.Geometry.Fuselages) == 0 {
		return false
	}
	if c.SelectedHardwareID != "" {
		hw := c.ActiveHardwareSnapshot()
		if hw == nil {
			return false
		}
		it := hw.Find(c.SelectedHardwareID)
		if it == nil {
			return false
		}
		parentW, parentH, ok := interpolateFuselageDimsAtX(cur.Geometry.Fuselages[0], it.PositionCAD.X)
		if !ok {
			return false
		}
		return alignHardwareItem(c, c.SelectedHardwareID, "Match Parent Diameter", func(dst *hardware.HardwareItem) {
			dst.WidthM = parentW
			dst.HeightM = parentH
		})
	}

	sel := int(c.SelectedComp)
	nFus := len(cur.Geometry.Fuselages)
	if sel < 1 || sel > nFus || nFus < 2 {
		return false
	}
	fIdx := sel - 1
	parentIdx := 0
	if fIdx == 0 {
		parentIdx = 1
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if len(orig.Sections) == 0 {
		return false
	}
	parent := cur.Geometry.Fuselages[parentIdx]
	refX := orig.OriginCAD.X + orig.Sections[0].StationX
	parentW, parentH, ok := interpolateFuselageDimsAtX(parent, refX)
	if !ok || parentW <= 1e-4 || parentH <= 1e-4 {
		return false
	}
	curW, curH := app.FuselageSectionEffectiveDims(orig.Sections[0])
	if curW <= 1e-4 || curH <= 1e-4 {
		return false
	}
	scaleW := parentW / curW
	scaleH := parentH / curH

	updated := cloneFuselageSpec(orig)
	for i := range updated.Sections {
		s := &updated.Sections[i]
		s.Width = math.Max(0.02, s.Width*scaleW)
		s.Height = math.Max(0.02, s.Height*scaleH)
		for k := range s.ContourYZ {
			s.ContourYZ[k][0] *= scaleW
			s.ContourYZ[k][1] *= scaleH
		}
	}
	return commitFuselageTransform(c, fIdx, orig, updated, "match-parent-dia", fmt.Sprintf("Match %s Diameter to %s", orig.Name, parent.Name))
}

func interpolateFuselageDimsAtX(f model.FuselageSpec, worldX float64) (w, h float64, ok bool) {
	if len(f.Sections) == 0 {
		return 0, 0, false
	}
	localX := worldX - f.OriginCAD.X
	if len(f.Sections) == 1 || localX <= f.Sections[0].StationX {
		w, h = app.FuselageSectionEffectiveDims(f.Sections[0])
		return w, h, w > 0 && h > 0
	}
	last := f.Sections[len(f.Sections)-1]
	if localX >= last.StationX {
		w, h = app.FuselageSectionEffectiveDims(last)
		return w, h, w > 0 && h > 0
	}
	for i := 0; i < len(f.Sections)-1; i++ {
		a, b := f.Sections[i], f.Sections[i+1]
		if localX >= a.StationX && localX <= b.StationX {
			span := b.StationX - a.StationX
			t := 0.0
			if span > 1e-6 {
				t = (localX - a.StationX) / span
			}
			wa, ha := app.FuselageSectionEffectiveDims(a)
			wb, hb := app.FuselageSectionEffectiveDims(b)
			return wa + t*(wb-wa), ha + t*(hb-ha), true
		}
	}
	w, h = app.FuselageSectionEffectiveDims(last)
	return w, h, w > 0 && h > 0
}

func commitFuselageTransform(c *app.Controller, fIdx int, orig, updated model.FuselageSpec, id, desc string) bool {
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("%s-fus-%d", id, fIdx),
		Desc:  desc,
		Paths: []string{"geometry.fuselages"},
		DoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if fIdx < len(m.Geometry.Fuselages) {
				m.Geometry.Fuselages[fIdx] = cloneFuselageSpec(orig)
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

func commitWingTransform(c *app.Controller, wIdx int, orig, updated model.WingSpec, id, desc string) bool {
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("%s-wing-%d", id, wIdx),
		Desc:  desc,
		Paths: []string{"geometry.wings"},
		DoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(updated)
			}
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			if wIdx < len(m.Geometry.Wings) {
				m.Geometry.Wings[wIdx] = cloneWingSpec(orig)
			}
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

func alignHardwareItem(c *app.Controller, hwID, desc string, mut func(*hardware.HardwareItem)) bool {
	hw := c.ActiveHardwareSnapshot()
	if hw == nil {
		return false
	}
	it := hw.Find(hwID)
	if it == nil {
		return false
	}
	orig := *it
	updated := *it
	mut(&updated)
	cmd := &model.FuncCommand{
		CmdID: fmt.Sprintf("align-hw-%s", hwID),
		Desc:  fmt.Sprintf("%s (%s)", desc, orig.Name),
		Paths: []string{"hardware.items"},
		DoFn: func(_ *model.AircraftModel) error {
			c.UpdateHardwareItem(hwID, func(dst *hardware.HardwareItem) {
				*dst = updated
			})
			return nil
		},
		UndoFn: func(_ *model.AircraftModel) error {
			c.UpdateHardwareItem(hwID, func(dst *hardware.HardwareItem) {
				*dst = orig
			})
			return nil
		},
	}
	return c.CommitEditInteractive(cmd) == nil
}

// SetActiveAeroFieldMesh stores the latest VLM/L3 AeroFieldMesh for real Cp
// pressure contour rendering on the 3D viewport (#85).
func SetActiveAeroFieldMesh(c *app.Controller, fm *aero.AeroFieldMesh) {
	if c == nil {
		return
	}
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	st.aeroFieldMesh = fm
	ctrlB2Mu.Unlock()
	c.MarkDirty(app.DirtySceneAero | app.DirtyCamera)
}

// GetActiveAeroFieldMesh returns the stored AeroFieldMesh if present (#85).
func GetActiveAeroFieldMesh(c *app.Controller) *aero.AeroFieldMesh {
	if c == nil {
		return nil
	}
	st := getCtrlB2(c)
	ctrlB2Mu.Lock()
	defer ctrlB2Mu.Unlock()
	return st.aeroFieldMesh
}

// BuildAeroFieldMeshCpOverlay maps real VLM/Panel AeroFieldMesh Cp values onto
// a scene MeshBuffer by nearest-centroid spatial lookup (zero fabricated gradients) (#85).
func BuildAeroFieldMeshCpOverlay(meshBuf *scene.MeshBuffer, fm *aero.AeroFieldMesh) *scene.AeroOverlay {
	if meshBuf == nil || fm == nil || len(fm.Cp) == 0 || len(fm.Positions) < 3 {
		return nil
	}
	nTris := meshBuf.TriangleCount()
	if nTris == 0 {
		return nil
	}

	// Build sample centers from AeroFieldMesh (either per-vertex or per-triangle).
	type cpSample struct {
		x, y, z float64
		cp      float32
	}
	nVerts := len(fm.Positions) / 3
	var samples []cpSample
	if len(fm.Cp) == nVerts {
		samples = make([]cpSample, 0, nVerts)
		for i := 0; i < nVerts; i++ {
			v := fm.Cp[i]
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				continue
			}
			samples = append(samples, cpSample{
				x:  float64(fm.Positions[3*i]),
				y:  float64(fm.Positions[3*i+1]),
				z:  float64(fm.Positions[3*i+2]),
				cp: v,
			})
		}
	} else if len(fm.Indices) >= 3*len(fm.Cp) {
		samples = make([]cpSample, 0, len(fm.Cp))
		for i, v := range fm.Cp {
			if math.IsNaN(float64(v)) || math.IsInf(float64(v), 0) {
				continue
			}
			i0 := int(fm.Indices[3*i]) * 3
			i1 := int(fm.Indices[3*i+1]) * 3
			i2 := int(fm.Indices[3*i+2]) * 3
			if i0+2 >= len(fm.Positions) || i1+2 >= len(fm.Positions) || i2+2 >= len(fm.Positions) {
				continue
			}
			samples = append(samples, cpSample{
				x:  float64(fm.Positions[i0]+fm.Positions[i1]+fm.Positions[i2]) / 3.0,
				y:  float64(fm.Positions[i0+1]+fm.Positions[i1+1]+fm.Positions[i2+1]) / 3.0,
				z:  float64(fm.Positions[i0+2]+fm.Positions[i1+2]+fm.Positions[i2+2]) / 3.0,
				cp: v,
			})
		}
	}
	if len(samples) == 0 {
		return nil
	}

	vals := make([]float32, nTris)
	minV, maxV := float32(math.MaxFloat32), float32(-math.MaxFloat32)
	posLen := len(meshBuf.Positions)
	for i := 0; i < nTris; i++ {
		i0 := int(meshBuf.Indices[3*i]) * 3
		i1 := int(meshBuf.Indices[3*i+1]) * 3
		i2 := int(meshBuf.Indices[3*i+2]) * 3
		if i0 < 0 || i1 < 0 || i2 < 0 || i0+2 >= posLen || i1+2 >= posLen || i2+2 >= posLen {
			continue
		}
		cx := float64(meshBuf.Positions[i0]+meshBuf.Positions[i1]+meshBuf.Positions[i2]) / 3.0
		cy := float64(meshBuf.Positions[i0+1]+meshBuf.Positions[i1+1]+meshBuf.Positions[i2+1]) / 3.0
		cz := float64(meshBuf.Positions[i0+2]+meshBuf.Positions[i1+2]+meshBuf.Positions[i2+2]) / 3.0

		bestDist := math.MaxFloat64
		var bestCp float32
		for _, s := range samples {
			dx := cx - s.x
			dy := cy - s.y
			dz := cz - s.z
			d2 := dx*dx + dy*dy + dz*dz
			if d2 < bestDist {
				bestDist = d2
				bestCp = s.cp
			}
		}
		vals[i] = bestCp
		if bestCp < minV {
			minV = bestCp
		}
		if bestCp > maxV {
			maxV = bestCp
		}
	}
	if minV > maxV {
		return nil
	}
	if math.Abs(float64(maxV-minV)) < 1e-5 {
		minV -= 0.05
		maxV += 0.05
	}
	return &scene.AeroOverlay{
		Channel:  scene.ChannelCp,
		Values:   vals,
		PerPanel: true,
		MinVal:   minV,
		MaxVal:   maxV,
	}
}
