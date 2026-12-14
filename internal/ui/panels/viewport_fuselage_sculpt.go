package panels

import (
	"fmt"
	"image/color"
	"math"
	"sync"

	"gioui.org/f32"
	"gioui.org/io/event"
	"gioui.org/io/key"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// Shared Shift Fine-Precision constants (matching Shared Contract #1).
const (
	fuselageFineDragScale     = 0.2
	fuselageFinePrecisionStep = 0.001 // 1 mm in meters
	fuselageLinearSnapStepM   = 0.05
	fuselageLoopRotSnapDeg    = 5.0
)

func fuselageIsShiftFineDrag(mods key.Modifiers) bool {
	return mods.Contain(key.ModShift)
}

func fuselageApplyFineDelta(delta float64, fine bool) float64 {
	if fine {
		return delta * fuselageFineDragScale
	}
	return delta
}

func fuselageApplySnapOrFine(val, step float64, snapEnabled, fine bool) float64 {
	if fine {
		return math.Round(val/fuselageFinePrecisionStep) * fuselageFinePrecisionStep
	}
	if snapEnabled && step > 0 {
		return math.Round(val/step) * step
	}
	return val
}

func fuselageFineModeTag(fine bool) string {
	if fine {
		return "FINE"
	}
	return ""
}

type fuselageSculptState struct {
	loopGizmoMode   string // "move" | "scale" | "rotate"
	dragFine        bool
	dragReadout     string
	dragDeltaX      float64
	dragDeltaY      float64
	dragDeltaZ      float64
	dragScaleY      float64
	dragScaleZ      float64
	dragRotDeg      float64
	lastCursorPos   f32.Point
	hasCursorPos    bool
	wasShapeMode    bool
	modalKind       string // "", "extrude", "scale", "rotate"
	modalAxis       string // "", "y", "z"
	modalFusIdx     int
	modalStaIdx     int
	modalStartPos   f32.Point
	modalAnchor     math3d.Vec3
	modalOrigFus    model.FuselageSpec
	modalMoved      bool
	modalFine       bool
	modalReadout    string
	gizmoModeClicks [3]widget.Clickable
	btnSplit        widget.Clickable
	btnExtrude      widget.Clickable
	btnMerge        widget.Clickable
}

var (
	fuselageSculptMu     sync.Mutex
	fuselageSculptStates = make(map[*ViewportPanel]*fuselageSculptState)
)

func (p *ViewportPanel) sculptState() *fuselageSculptState {
	if p == nil {
		return &fuselageSculptState{loopGizmoMode: "move"}
	}
	fuselageSculptMu.Lock()
	defer fuselageSculptMu.Unlock()
	st, ok := fuselageSculptStates[p]
	if !ok {
		st = &fuselageSculptState{
			loopGizmoMode: "move",
			modalFusIdx:   -1,
			modalStaIdx:   -1,
		}
		fuselageSculptStates[p] = st
	}
	return st
}

// LoopGizmoMode returns the active 3D loop gizmo mode ("move", "scale", or "rotate").
func (p *ViewportPanel) LoopGizmoMode() string {
	st := p.sculptState()
	if st.loopGizmoMode == "" {
		return "move"
	}
	return st.loopGizmoMode
}

// SetLoopGizmoMode sets the active 3D loop gizmo mode ("move", "scale", or "rotate").
func (p *ViewportPanel) SetLoopGizmoMode(mode string) {
	switch mode {
	case "move", "scale", "rotate":
		p.sculptState().loopGizmoMode = mode
	}
}

// HasActiveFuselageModal reports whether an E/S/R modal loop sculpt is active.
func (p *ViewportPanel) HasActiveFuselageModal() bool {
	return p != nil && p.sculptState().modalKind != ""
}

func loopGizmoAxisLenWorld(cam camera.State, origin math3d.Vec3, physH int) float64 {
	eye := cam.Eye()
	dist := eye.Dist(origin)
	if dist < 0.25 {
		dist = 0.25
	}
	wpp := cam.WorldPerPixel(physH, dist)
	return clampF64(wpp*64.0, 0.20, 3.5)
}

func (p *ViewportPanel) hitTestActiveLoopGizmo(cam camera.State, pos f32.Point, physW, physH int) (kind string, staIdx, fIdx int, ok bool) {
	if p == nil || p.ctrl == nil || !p.ctrl.FuselageHandlesVisible() {
		return "", -1, -1, false
	}
	f, fi, moveDelta, valid := p.activeFuselageForStationOverlay()
	if !valid || len(f.Sections) == 0 {
		return "", -1, -1, false
	}
	activeSta := clampInt(p.ctrl.ActiveStation, 0, len(f.Sections)-1)
	origin := app.FuselageStationCenterWorld(f, activeSta).Add(moveDelta)
	opScr, okO := projectWorldToScreen(cam, origin, physW, physH)
	if !okO {
		return "", -1, -1, false
	}
	axisX, axisY, axisZ := fuselageLocalAxes(f.RotationDeg)
	axisLen := loopGizmoAxisLenWorld(cam, origin, physH)
	mode := p.LoopGizmoMode()

	if mode == "rotate" {
		const segs = 36
		ringR := axisLen * 0.78
		bestDist := 13.0
		hit := false
		for i := 0; i < segs; i++ {
			a0 := 2.0 * math.Pi * float64(i) / segs
			a1 := 2.0 * math.Pi * float64(i+1) / segs
			w0 := origin.Add(axisY.Scale(ringR * math.Cos(a0))).Add(axisZ.Scale(ringR * math.Sin(a0)))
			w1 := origin.Add(axisY.Scale(ringR * math.Cos(a1))).Add(axisZ.Scale(ringR * math.Sin(a1)))
			s0, ok0 := projectWorldToScreen(cam, w0, physW, physH)
			s1, ok1 := projectWorldToScreen(cam, w1, physW, physH)
			if !ok0 || !ok1 {
				continue
			}
			if d := distPointToSegment2D(pos, s0, s1); d <= bestDist {
				bestDist = d
				hit = true
			}
		}
		if hit {
			return "loop_rotate", activeSta, fi, true
		}
		return "", -1, -1, false
	}

	type axisSpec struct {
		kind string
		dir  math3d.Vec3
	}
	var axes []axisSpec
	if mode == "scale" {
		axes = []axisSpec{
			{kind: "loop_scale_y", dir: axisY},
			{kind: "loop_scale_z", dir: axisZ},
		}
	} else {
		axes = []axisSpec{
			{kind: "loop_move_x", dir: axisX},
			{kind: "loop_move_y", dir: axisY},
			{kind: "loop_move_z", dir: axisZ},
		}
	}

	bestKind := ""
	bestDist := 13.0
	for _, ax := range axes {
		tipW := origin.Add(ax.dir.Scale(axisLen))
		tipScr, okT := projectWorldToScreen(cam, tipW, physW, physH)
		if !okT {
			continue
		}
		d := distPointToSegment2D(pos, opScr, tipScr)
		// Avoid stealing clicks right on the center station node (radius <= 11px).
		dCenter := math.Hypot(float64(pos.X-opScr.X), float64(pos.Y-opScr.Y))
		if dCenter < 11.0 {
			continue
		}
		if d <= bestDist {
			bestDist = d
			bestKind = ax.kind
		}
	}
	if bestKind != "" {
		return bestKind, activeSta, fi, true
	}
	return "", -1, -1, false
}

func distPointToSegment2D(p, a, b f32.Point) float64 {
	vx := float64(b.X - a.X)
	vy := float64(b.Y - a.Y)
	wx := float64(p.X - a.X)
	wy := float64(p.Y - a.Y)
	lenSq := vx*vx + vy*vy
	if lenSq < 1e-6 {
		return math.Hypot(wx, wy)
	}
	t := clampF64((wx*vx+wy*vy)/lenSq, 0, 1)
	cx := float64(a.X) + t*vx
	cy := float64(a.Y) + t*vy
	return math.Hypot(float64(p.X)-cx, float64(p.Y)-cy)
}

func (p *ViewportPanel) drawActiveLoopGizmoOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	if p == nil || p.ctrl == nil || !p.ctrl.FuselageHandlesVisible() {
		return
	}
	f, _, moveDelta, valid := p.activeFuselageForStationOverlay()
	if !valid || len(f.Sections) == 0 {
		return
	}
	activeSta := clampInt(p.ctrl.ActiveStation, 0, len(f.Sections)-1)
	origin := app.FuselageStationCenterWorld(f, activeSta).Add(moveDelta)
	opScr, okO := projectWorldToScreen(cam, origin, physW, physH)
	if !okO {
		return
	}
	axisX, axisY, axisZ := fuselageLocalAxes(f.RotationDeg)
	axisLen := loopGizmoAxisLenWorld(cam, origin, physH)
	mode := p.LoopGizmoMode()
	haloCol := color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xD8}

	colX := color.NRGBA{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF}
	colY := color.NRGBA{R: 0x22, G: 0xC5, B: 0x5E, A: 0xFF}
	colZ := color.NRGBA{R: 0x3B, G: 0x82, B: 0xF6, A: 0xFF}
	colRot := color.NRGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF}

	if mode == "rotate" {
		const segs = 36
		ringR := axisLen * 0.78
		isHot := p.fusNodeDragKind == "loop_rotate" || p.stationNodeHoverKind == "loop_rotate"
		ringW := float32(2.6)
		if isHot {
			ringW = 3.8
		}
		var haloPath clip.Path
		haloPath.Begin(gtx.Ops)
		hasHalo := false
		for i := 0; i < segs; i++ {
			a0 := 2.0 * math.Pi * float64(i) / segs
			a1 := 2.0 * math.Pi * float64(i+1) / segs
			w0 := origin.Add(axisY.Scale(ringR * math.Cos(a0))).Add(axisZ.Scale(ringR * math.Sin(a0)))
			w1 := origin.Add(axisY.Scale(ringR * math.Cos(a1))).Add(axisZ.Scale(ringR * math.Sin(a1)))
			s0, ok0 := projectWorldToScreen(cam, w0, physW, physH)
			s1, ok1 := projectWorldToScreen(cam, w1, physW, physH)
			if !ok0 || !ok1 {
				continue
			}
			haloPath.MoveTo(s0)
			haloPath.LineTo(s1)
			hasHalo = true
		}
		haloSpec := haloPath.End()
		if hasHalo {
			paint.FillShape(gtx.Ops, haloCol, clip.Stroke{Path: haloSpec, Width: ringW + 2.4}.Op())
			paint.FillShape(gtx.Ops, colRot, clip.Stroke{Path: haloSpec, Width: ringW}.Op())
		}
	} else {
		type drawAxis struct {
			kind    string
			label   string
			dir     math3d.Vec3
			col     color.NRGBA
			cubeCap bool
		}
		var axes []drawAxis
		if mode == "scale" {
			axes = []drawAxis{
				{kind: "loop_scale_y", label: "SY", dir: axisY, col: colY, cubeCap: true},
				{kind: "loop_scale_z", label: "SZ", dir: axisZ, col: colZ, cubeCap: true},
			}
		} else {
			axes = []drawAxis{
				{kind: "loop_move_x", label: "X", dir: axisX, col: colX},
				{kind: "loop_move_y", label: "Y", dir: axisY, col: colY},
				{kind: "loop_move_z", label: "Z", dir: axisZ, col: colZ},
			}
		}
		for _, ax := range axes {
			tipW := origin.Add(ax.dir.Scale(axisLen))
			tipScr, okT := projectWorldToScreen(cam, tipW, physW, physH)
			if !okT {
				continue
			}
			hot := p.fusNodeDragKind == ax.kind || p.stationNodeHoverKind == ax.kind
			strokeW := float32(2.8)
			haloW := float32(5.0)
			if hot {
				strokeW = 3.8
				haloW = 6.2
			}
			drawBoldGizmoArrow(gtx.Ops, opScr, tipScr, ax.col, haloCol, strokeW, haloW, ax.cubeCap, hot)
			// Offset tip label slightly past arrowhead/cube cap.
			dx := tipScr.X - opScr.X
			dy := tipScr.Y - opScr.Y
			dist := float32(math.Hypot(float64(dx), float64(dy)))
			if dist >= 10 {
				lblPt := f32.Pt(tipScr.X+(dx/dist)*12, tipScr.Y+(dy/dist)*12)
				drawCenteredGizmoBadgeText(gtx, th, ax.label, lblPt, ax.col)
			}
		}
	}

	st := p.sculptState()
	if st.modalKind != "" && st.modalReadout != "" {
		drawCanvasTag(gtx, th, pal, st.modalReadout, int(opScr.X)+14, int(opScr.Y)-34, pal.signalOrange, physW, physH)
	} else if p.fusNodeDragKind != "" && st.dragReadout != "" {
		drawCanvasTag(gtx, th, pal, st.dragReadout, int(opScr.X)+14, int(opScr.Y)-34, pal.signalOrange, physW, physH)
	}
}

func (p *ViewportPanel) beginFuselageModalOp(kind string, fIdx, staIdx int, startPos f32.Point) bool {
	if p == nil || p.ctrl == nil || p.ctrl.Store == nil {
		return false
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	orig := cloneFuselageSpec(cur.Geometry.Fuselages[fIdx])
	if staIdx < 0 || staIdx >= len(orig.Sections) {
		return false
	}
	st := p.sculptState()
	st.modalKind = kind
	st.modalAxis = ""
	st.modalFusIdx = fIdx
	st.modalStaIdx = staIdx
	st.modalStartPos = startPos
	st.modalAnchor = app.FuselageStationCenterWorld(orig, staIdx)
	st.modalOrigFus = orig
	st.modalMoved = false
	st.modalFine = false
	switch kind {
	case "extrude":
		st.modalReadout = fmt.Sprintf("EXTRUDE STA %d · Move X/Z · Click/Enter", staIdx)
	case "scale":
		st.modalReadout = fmt.Sprintf("SCALE STA %d · Y/Z Axis · Click/Enter", staIdx)
	case "rotate":
		st.modalReadout = fmt.Sprintf("ROTATE STA %d · Drag · Click/Enter", staIdx)
	}
	p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
	return true
}

func (p *ViewportPanel) previewFuselageModalOp(pos f32.Point, physW, physH int, mods key.Modifiers) {
	st := p.sculptState()
	if p == nil || p.ctrl == nil || st.modalKind == "" {
		return
	}
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || st.modalFusIdx < 0 || st.modalFusIdx >= len(cur.Geometry.Fuselages) {
		return
	}
	fine := fuselageIsShiftFineDrag(mods)
	st.modalFine = fine
	fineTag := ""
	if tag := fuselageFineModeTag(fine); tag != "" {
		fineTag = " [" + tag + "]"
	}
	dxPx := float64(pos.X - st.modalStartPos.X)
	dyPx := float64(pos.Y - st.modalStartPos.Y)
	if math.Hypot(dxPx, dyPx) >= 2.0 {
		st.modalMoved = true
	}

	switch st.modalKind {
	case "extrude":
		axisX, _, axisZ := fuselageLocalAxes(st.modalOrigFus.RotationDeg)
		dX := fuselageApplyFineDelta(projectGizmoDirDelta(p.ctrl.Camera, st.modalAnchor, axisX, dxPx, dyPx, physW, physH, false), fine)
		dZ := fuselageApplyFineDelta(projectGizmoDirDelta(p.ctrl.Camera, st.modalAnchor, axisZ, dxPx, dyPx, physW, physH, false), fine)
		dX = fuselageApplySnapOrFine(dX, fuselageLinearSnapStepM, p.ctrl.SnapMode, fine)
		dZ = fuselageApplySnapOrFine(dZ, fuselageLinearSnapStepM, p.ctrl.SnapMode, fine)
		st.dragDeltaX, st.dragDeltaY, st.dragDeltaZ = dX, 0, dZ
		next, ok := app.MoveFuselageStationXYZSpec(st.modalOrigFus, st.modalStaIdx, dX, 0, dZ)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		sec := next.Sections[st.modalStaIdx]
		st.modalReadout = fmt.Sprintf("EXTRUDE STA %d X=%.3fm Z=%+.3fm%s", st.modalStaIdx, sec.StationX, sec.CenterZ, fineTag)
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[st.modalFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "scale":
		factor := math.Exp(fuselageApplyFineDelta(dxPx*0.008-dyPx*0.006, fine))
		factor = clampF64(factor, 0.05, 10.0)
		sY, sZ := factor, factor
		axisLbl := "YZ"
		if st.modalAxis == "y" {
			sZ = 1.0
			axisLbl = "Y"
		} else if st.modalAxis == "z" {
			sY = 1.0
			axisLbl = "Z"
		}
		st.dragScaleY, st.dragScaleZ = sY, sZ
		next, ok := app.ScaleFuselageStationSpec(st.modalOrigFus, st.modalStaIdx, sY, sZ)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		sec := next.Sections[st.modalStaIdx]
		st.modalReadout = fmt.Sprintf("SCALE %s STA %d W=%.3fm H=%.3fm%s", axisLbl, st.modalStaIdx, sec.Width, sec.Height, fineTag)
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[st.modalFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	case "rotate":
		dDeg := fuselageApplyFineDelta(dxPx*0.45, fine)
		if !fine && p.ctrl.SnapMode {
			dDeg = math.Round(dDeg/fuselageLoopRotSnapDeg) * fuselageLoopRotSnapDeg
		} else if fine {
			dDeg = math.Round(dDeg*10.0) / 10.0
		}
		st.dragRotDeg = dDeg
		next, ok := app.RotateFuselageStationSpec(st.modalOrigFus, st.modalStaIdx, dDeg)
		if !ok {
			p.ctrl.ClearPreview()
			return
		}
		sec := next.Sections[st.modalStaIdx]
		st.modalReadout = fmt.Sprintf("ROTATE STA %d %.1f deg%s", st.modalStaIdx, sec.RotateDeg, fineTag)
		if clone, err := cur.Clone(); err == nil {
			clone.Geometry.Fuselages[st.modalFusIdx] = next
			p.ctrl.SetPreviewModel(clone)
		}
	}
}

func (p *ViewportPanel) finishFuselageModalOp(commit bool) {
	st := p.sculptState()
	if p == nil || p.ctrl == nil || st.modalKind == "" {
		return
	}
	kind := st.modalKind
	fIdx := st.modalFusIdx
	staIdx := st.modalStaIdx
	moved := st.modalMoved
	dX, dY, dZ := st.dragDeltaX, st.dragDeltaY, st.dragDeltaZ
	sY, sZ := st.dragScaleY, st.dragScaleZ
	rotDeg := st.dragRotDeg

	p.ctrl.ClearPreview()
	st.modalKind = ""
	st.modalAxis = ""
	st.modalFusIdx = -1
	st.modalStaIdx = -1
	st.modalMoved = false
	st.modalFine = false
	st.modalReadout = ""
	p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)

	if !commit || !moved {
		return
	}
	switch kind {
	case "extrude":
		p.ctrl.MoveFuselageStationXYZ(fIdx, staIdx, dX, dY, dZ)
	case "scale":
		p.ctrl.ScaleFuselageStation(fIdx, staIdx, sY, sZ)
	case "rotate":
		p.ctrl.RotateFuselageStation(fIdx, staIdx, rotDeg)
	}
}

// handleFuselageShapeHotkeys handles Flyout/Blender-style fuselage sculpting hotkeys
// (E = Extrude, S/S+Y/S+Z = Scale, R = Rotate, M = Merge, G = Move gizmo, Enter/Esc = confirm/cancel).
// Active ONLY while Fuselage Shape Mode is open so global keys (including M = Measure) never collide.
func (p *ViewportPanel) handleFuselageShapeHotkeys(gtx layout.Context, physW, physH int) {
	if p == nil || p.ctrl == nil {
		return
	}
	st := p.sculptState()
	active := p.ctrl.FuselageHandlesVisible() && !p.ctrl.IsTextInputFocused()
	if active && !st.wasShapeMode {
		gtx.Execute(key.FocusCmd{Tag: &p.focusTag})
	}
	st.wasShapeMode = active
	if !active {
		if st.modalKind != "" {
			p.finishFuselageModalOp(false)
		}
		return
	}

	filters := []event.Filter{
		key.Filter{Focus: &p.focusTag, Name: "E"},
		key.Filter{Focus: &p.focusTag, Name: "S"},
		key.Filter{Focus: &p.focusTag, Name: "R"},
		key.Filter{Focus: &p.focusTag, Name: "M"},
		key.Filter{Focus: &p.focusTag, Name: "G"},
		key.Filter{Focus: &p.focusTag, Name: "Y"},
		key.Filter{Focus: &p.focusTag, Name: "Z"},
		key.Filter{Focus: &p.focusTag, Name: key.NameReturn},
		key.Filter{Focus: &p.focusTag, Name: key.NameEnter},
	}
	if st.modalKind != "" {
		filters = append(filters, key.Filter{Focus: &p.focusTag, Name: key.NameEscape})
	}
	for {
		ev, ok := gtx.Event(filters...)
		if !ok {
			break
		}
		ke, ok := ev.(key.Event)
		if !ok || ke.State != key.Press || ke.Modifiers != 0 {
			continue
		}
		p.dispatchFuselageShapeKey(ke.Name, physW, physH)
	}
}

func (p *ViewportPanel) dispatchFuselageShapeKey(name key.Name, physW, physH int) bool {
	if p == nil || p.ctrl == nil || !p.ctrl.FuselageHandlesVisible() || p.ctrl.IsTextInputFocused() {
		return false
	}
	fIdx := p.ctrl.SelectedFuselageIndex()
	cur := p.ctrl.Store.Snapshot()
	if cur == nil || fIdx < 0 || fIdx >= len(cur.Geometry.Fuselages) {
		return false
	}
	nSta := len(cur.Geometry.Fuselages[fIdx].Sections)
	if nSta == 0 {
		return false
	}
	activeSta := clampInt(p.ctrl.ActiveStation, 0, nSta-1)
	st := p.sculptState()
	startPos := st.lastCursorPos
	if !st.hasCursorPos {
		startPos = f32.Pt(float32(physW)*0.5, float32(physH)*0.5)
	}

	switch name {
	case key.NameEscape:
		if st.modalKind != "" {
			p.finishFuselageModalOp(false)
			return true
		}
		return false
	case key.NameReturn, key.NameEnter:
		if st.modalKind != "" {
			p.finishFuselageModalOp(true)
			return true
		}
		return false
	case "Y":
		if st.modalKind == "scale" {
			if st.modalAxis == "y" {
				st.modalAxis = ""
			} else {
				st.modalAxis = "y"
			}
			p.previewFuselageModalOp(startPos, physW, physH, 0)
			return true
		}
		return false
	case "Z":
		if st.modalKind == "scale" {
			if st.modalAxis == "z" {
				st.modalAxis = ""
			} else {
				st.modalAxis = "z"
			}
			p.previewFuselageModalOp(startPos, physW, physH, 0)
			return true
		}
		return false
	case "G":
		if st.modalKind != "" {
			p.finishFuselageModalOp(false)
		}
		p.SetLoopGizmoMode("move")
		p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
		return true
	case "E":
		if st.modalKind != "" {
			p.finishFuselageModalOp(true)
		}
		if newIdx, ok := p.ctrl.ExtrudeFuselageStation(fIdx, activeSta); ok {
			p.beginFuselageModalOp("extrude", fIdx, newIdx, startPos)
			return true
		}
		return false
	case "S":
		if st.modalKind == "scale" {
			p.finishFuselageModalOp(false)
			return true
		}
		if st.modalKind != "" {
			p.finishFuselageModalOp(false)
		}
		p.SetLoopGizmoMode("scale")
		return p.beginFuselageModalOp("scale", fIdx, activeSta, startPos)
	case "R":
		if st.modalKind == "rotate" {
			p.finishFuselageModalOp(false)
			return true
		}
		if st.modalKind != "" {
			p.finishFuselageModalOp(false)
		}
		p.SetLoopGizmoMode("rotate")
		return p.beginFuselageModalOp("rotate", fIdx, activeSta, startPos)
	case "M":
		if st.modalKind != "" {
			p.finishFuselageModalOp(false)
		}
		_, ok := p.ctrl.MergeFuselageStation(fIdx, activeSta)
		return ok
	}
	return false
}
