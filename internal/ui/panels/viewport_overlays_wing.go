package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

type wingNodeHandle struct {
	wingIdx  int
	secIdx   int
	kind     string // "le", "te", "tip", "split", "ctrl_in", "ctrl_out"
	label    string
	pos3D    math3d.Vec3
	ctrlID   string
	ctrlEta  float64
	ctrlIsLE bool
}

func controlSurfaceAccentColor(surfType string) color.NRGBA {
	switch strings.ToLower(strings.TrimSpace(surfType)) {
	case "aileron":
		return color.NRGBA{R: 0x3E, G: 0x9B, B: 0xB0, A: 0xFF} // steel-teal
	case "elevon", "elevator", "rudder", "ruddervator", "canard":
		return color.NRGBA{R: 0xC8, G: 0x6D, B: 0x4A, A: 0xFF} // terracotta
	case "slat", "lef", "leading_edge_flap":
		return color.NRGBA{R: 0x8A, G: 0xA2, B: 0xB8, A: 0xFF} // pewter-slate
	default:
		return color.NRGBA{R: 0xD6, G: 0x98, B: 0x44, A: 0xFF} // amber-ochre (flap)
	}
}

func controlSurfaceIsLE(cs model.ControlSurfaceSpec) bool {
	switch strings.ToLower(strings.TrimSpace(cs.Type)) {
	case "slat", "lef", "leading_edge_flap":
		return true
	}
	return cs.Slot == model.SlotSlat
}

func controlMatchesWingUI(cs model.ControlSurfaceSpec, w model.WingSpec) bool {
	pid := strings.TrimSpace(cs.ParentID)
	if pid == "" {
		return false
	}
	if w.ID != "" && strings.EqualFold(pid, strings.TrimSpace(w.ID)) {
		return true
	}
	if w.Name != "" && strings.EqualFold(pid, strings.TrimSpace(w.Name)) {
		return true
	}
	if w.ID == "" && w.Role != "" && strings.EqualFold(pid, strings.TrimSpace(w.Role)) {
		return true
	}
	return false
}

func effectiveWingDihedralsUI(w model.WingSpec) []float64 {
	dih := make([]float64, len(w.Sections))
	allZero := true
	for i, sec := range w.Sections {
		dih[i] = sec.Dihedral
		if math.Abs(sec.Dihedral) >= 1e-9 {
			allZero = false
		}
	}
	if allZero {
		if w.Role == "vstab" || (w.Role == "vtail" && !w.Symmetric) {
			for i := range dih {
				dih[i] = math.Pi * 0.5
			}
			return dih
		}
		if w.Role == "vtail" && w.Symmetric {
			for i := range dih {
				dih[i] = math.Pi * 0.25
			}
			return dih
		}
	}
	if len(dih) >= 2 && math.Abs(dih[0]) < 1e-9 && math.Abs(dih[1]) >= 1e-9 {
		dih[0] = dih[1]
	}
	if len(dih) == 2 && math.Abs(dih[1]) < 1e-9 && math.Abs(dih[0]) >= 1e-9 {
		dih[1] = dih[0]
	}
	return dih
}

func wingAnchorsUI(w model.WingSpec) (lePts, tePts []math3d.Vec3, sFracs, dihedrals []float64, totalSpan float64) {
	nSec := len(w.Sections)
	if nSec < 2 {
		return nil, nil, nil, nil, 0
	}
	dihedrals = effectiveWingDihedralsUI(w)
	lePts = make([]math3d.Vec3, nSec)
	tePts = make([]math3d.Vec3, nSec)
	sFracs = make([]float64, nSec)

	spanStart := w.Sections[0].SpanY
	totalSpan = w.Sections[nSec-1].SpanY - spanStart
	sinD0, cosD0 := math.Sincos(dihedrals[0])
	xLE := w.OriginCAD.X
	yLE := w.OriginCAD.Y + w.Sections[0].SpanY*cosD0
	zLE := w.OriginCAD.Z + w.Sections[0].SpanY*sinD0
	hasRot := w.RotationDeg.X != 0 || w.RotationDeg.Y != 0 || w.RotationDeg.Z != 0
	const maxSweepRad = 88.0 * math.Pi / 180.0

	for i, sec := range w.Sections {
		if i > 0 {
			prev := w.Sections[i-1]
			ds := sec.SpanY - prev.SpanY
			sweep := sec.SweepRad
			if math.Abs(sweep) < 1e-12 && math.Abs(prev.SweepRad) >= 1e-12 {
				sweep = prev.SweepRad
			}
			sweep = clampF64(sweep, -maxSweepRad, maxSweepRad)
			dx := ds*math.Tan(sweep) + sec.SweepFrac*(prev.Chord-sec.Chord)
			sinD, cosD := math.Sincos(dihedrals[i])
			xLE += dx
			yLE += ds * cosD
			zLE += ds * sinD
		}
		if totalSpan > 1e-6 {
			sFracs[i] = (sec.SpanY - spanStart) / totalSpan
		}
		le := math3d.Vec3{
			X: xLE + sec.OffsetCAD.X,
			Y: yLE + sec.OffsetCAD.Y,
			Z: zLE + sec.OffsetCAD.Z,
		}
		te := math3d.Vec3{X: le.X + sec.Chord, Y: le.Y, Z: le.Z}
		if hasRot {
			le = model.RotatePointAboutEulerDeg(le, w.OriginCAD, w.RotationDeg)
			te = model.RotatePointAboutEulerDeg(te, w.OriginCAD, w.RotationDeg)
		}
		lePts[i] = le
		tePts[i] = te
	}
	return lePts, tePts, sFracs, dihedrals, totalSpan
}

func evalWingPlanformAtEta(lePts, tePts []math3d.Vec3, sFracs []float64, eta float64) (le, te math3d.Vec3) {
	if len(lePts) < 2 {
		return math3d.Vec3{}, math3d.Vec3{}
	}
	eta = clampF64(eta, 0.0, 1.0)
	bay := len(lePts) - 2
	for i := 0; i < len(lePts)-1; i++ {
		if eta <= sFracs[i+1]+1e-9 || i == len(lePts)-2 {
			bay = i
			break
		}
	}
	ds := sFracs[bay+1] - sFracs[bay]
	v := 0.0
	if ds > 1e-9 {
		v = clampF64((eta-sFracs[bay])/ds, 0.0, 1.0)
	}
	le = lePts[bay].Add(lePts[bay+1].Sub(lePts[bay]).Scale(v))
	te = tePts[bay].Add(tePts[bay+1].Sub(tePts[bay]).Scale(v))
	return le, te
}

func (p *ViewportPanel) selectedWingNodeHandles() []wingNodeHandle {
	if p == nil || p.ctrl == nil {
		return nil
	}
	m := p.ctrl.ActiveModelSnapshot()
	if m == nil {
		return nil
	}
	wIdx := p.ctrl.SelectedWingIndex()
	if wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
		return nil
	}
	w := m.Geometry.Wings[wIdx]
	if len(w.Sections) < 2 {
		return nil
	}
	lePts, tePts, sFracs, _, totalSpan := wingAnchorsUI(w)
	handles := make([]wingNodeHandle, 0, len(w.Sections)*3+len(m.Geometry.Controls)*2+1)
	for i := range w.Sections {
		tag := fmt.Sprintf("S%d", i+1)
		if i == 0 {
			tag = "ROOT"
		} else if i == len(w.Sections)-1 {
			tag = "TIP"
		}
		handles = append(handles,
			wingNodeHandle{wingIdx: wIdx, secIdx: i, kind: "le", label: tag + " LE", pos3D: lePts[i]},
			wingNodeHandle{wingIdx: wIdx, secIdx: i, kind: "te", label: tag + " TE", pos3D: tePts[i]},
		)
	}
	last := len(w.Sections) - 1
	tipMid := lePts[last].Add(tePts[last]).Scale(0.5)
	handles = append(handles, wingNodeHandle{
		wingIdx: wIdx,
		secIdx:  last,
		kind:    "tip",
		label:   "TIP SPAN",
		pos3D:   tipMid,
	})
	for i := 0; i < len(w.Sections)-1; i++ {
		mid := lePts[i].Add(tePts[i]).Add(lePts[i+1]).Add(tePts[i+1]).Scale(0.25)
		handles = append(handles, wingNodeHandle{
			wingIdx: wIdx,
			secIdx:  i,
			kind:    "split",
			label:   "+",
			pos3D:   mid,
		})
	}
	if totalSpan > 0.15 {
		for _, cs := range m.Geometry.Controls {
			if !controlMatchesWingUI(cs, w) {
				continue
			}
			isLE := controlSurfaceIsLE(cs)
			leIn, teIn := evalWingPlanformAtEta(lePts, tePts, sFracs, cs.EtaIn)
			leOut, teOut := evalWingPlanformAtEta(lePts, tePts, sFracs, cs.EtaOut)
			posIn, posOut := teIn, teOut
			if isLE {
				posIn, posOut = leIn, leOut
			}
			lblType := strings.ToUpper(strings.TrimSpace(cs.Type))
			if lblType == "" {
				lblType = "CTRL"
			}
			handles = append(handles,
				wingNodeHandle{
					wingIdx:  wIdx,
					secIdx:   0,
					kind:     "ctrl_in",
					label:    fmt.Sprintf("%s IN %.0f%%", lblType, cs.EtaIn*100.0),
					pos3D:    posIn,
					ctrlID:   cs.ID,
					ctrlEta:  cs.EtaIn,
					ctrlIsLE: isLE,
				},
				wingNodeHandle{
					wingIdx:  wIdx,
					secIdx:   0,
					kind:     "ctrl_out",
					label:    fmt.Sprintf("%s OUT %.0f%%", lblType, cs.EtaOut*100.0),
					pos3D:    posOut,
					ctrlID:   cs.ID,
					ctrlEta:  cs.EtaOut,
					ctrlIsLE: isLE,
				},
			)
		}
	}
	return handles
}

func (p *ViewportPanel) hitTestWingNodeHandle(pos f32.Point, physW, physH int) (int, wingNodeHandle, bool) {
	handles := p.selectedWingNodeHandles()
	bestIdx := -1
	bestDist := float32(16.0)
	for i, h := range handles {
		sp, ok := projectWorldToScreen(p.ctrl.Camera, h.pos3D, physW, physH)
		if !ok {
			continue
		}
		d := float32(math.Hypot(float64(sp.X-pos.X), float64(sp.Y-pos.Y)))
		hitR := float32(14.0)
		if h.kind == "split" {
			hitR = 12.0
		}
		if d <= hitR && d < bestDist {
			bestDist = d
			bestIdx = i
		}
	}
	if bestIdx < 0 {
		return -1, wingNodeHandle{}, false
	}
	return bestIdx, handles[bestIdx], true
}

func drawDiamondHandle(ops *op.Ops, center f32.Point, r float32, fill, border color.NRGBA) {
	var dia clip.Path
	dia.Begin(ops)
	dia.MoveTo(f32.Pt(center.X, center.Y-r))
	dia.LineTo(f32.Pt(center.X+r, center.Y))
	dia.LineTo(f32.Pt(center.X, center.Y+r))
	dia.LineTo(f32.Pt(center.X-r, center.Y))
	dia.Close()
	spec := dia.End()
	paint.FillShape(ops, fill, clip.Outline{Path: spec}.Op())
	paint.FillShape(ops, border, clip.Stroke{Path: spec, Width: 1.5}.Op())
}

func (p *ViewportPanel) drawWingNodeHandlesOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	m := p.ctrl.ActiveModelSnapshot()
	if m == nil {
		return
	}
	wIdx := p.ctrl.SelectedWingIndex()
	if wIdx < 0 || wIdx >= len(m.Geometry.Wings) {
		return
	}
	w := m.Geometry.Wings[wIdx]
	if len(w.Sections) < 2 {
		return
	}
	lePts, tePts, sFracs, _, totalSpan := wingAnchorsUI(w)
	handles := p.selectedWingNodeHandles()
	if len(handles) == 0 {
		return
	}
	haloCol := color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xC8}
	selCtrlID := p.ctrl.SelectedControlIDSnapshot()

	// Draw wing section chords and spanwise LE/TE guide lines.
	for i := range lePts {
		a, okA := projectWorldToScreen(cam, lePts[i], physW, physH)
		b, okB := projectWorldToScreen(cam, tePts[i], physW, physH)
		if okA && okB {
			drawDashedLine(gtx.Ops, a, b, pal.signalOrange, 1.3, 5, 3)
		}
		if i > 0 {
			pLE, okPL := projectWorldToScreen(cam, lePts[i-1], physW, physH)
			pTE, okPT := projectWorldToScreen(cam, tePts[i-1], physW, physH)
			guideCol := pal.inkSecondary
			guideCol.A = 0x88
			if okPL && okA {
				drawDashedLine(gtx.Ops, pLE, a, guideCol, 1.1, 4, 4)
			}
			if okPT && okB {
				drawDashedLine(gtx.Ops, pTE, b, guideCol, 1.1, 4, 4)
			}
		}
	}

	// Draw 3D hinge line + cutout borders for each configured control surface on this wing.
	if totalSpan > 0.15 {
		for _, cs := range m.Geometry.Controls {
			if !controlMatchesWingUI(cs, w) {
				continue
			}
			isLE := controlSurfaceIsLE(cs)
			uHinge := 0.5 * (cs.HingeFracIn + cs.HingeFracOut)
			if uHinge <= 0.01 || uHinge >= 0.99 {
				if isLE {
					uHinge = 0.16
				} else {
					uHinge = 0.72
				}
			}
			leIn, teIn := evalWingPlanformAtEta(lePts, tePts, sFracs, cs.EtaIn)
			leOut, teOut := evalWingPlanformAtEta(lePts, tePts, sFracs, cs.EtaOut)
			hIn := leIn.Add(teIn.Sub(leIn).Scale(uHinge))
			hOut := leOut.Add(teOut.Sub(leOut).Scale(uHinge))
			eIn, eOut := teIn, teOut
			if isLE {
				eIn, eOut = leIn, leOut
			}
			pHIn, ok0 := projectWorldToScreen(cam, hIn, physW, physH)
			pHOut, ok1 := projectWorldToScreen(cam, hOut, physW, physH)
			pEOut, ok2 := projectWorldToScreen(cam, eOut, physW, physH)
			pEIn, ok3 := projectWorldToScreen(cam, eIn, physW, physH)
			if !(ok0 && ok1 && ok2 && ok3) {
				continue
			}
			isSel := cs.ID != "" && cs.ID == selCtrlID
			col := controlSurfaceAccentColor(cs.Type)
			strokeW := float32(1.8)
			if isSel {
				col = pal.signalOrange
				strokeW = 2.6
			}
			var poly clip.Path
			poly.Begin(gtx.Ops)
			poly.MoveTo(pHIn)
			poly.LineTo(pHOut)
			poly.LineTo(pEOut)
			poly.LineTo(pEIn)
			poly.Close()
			spec := poly.End()
			if isSel {
				fillCol := col
				fillCol.A = 0x30
				paint.FillShape(gtx.Ops, fillCol, clip.Outline{Path: spec}.Op())
			}
			paint.FillShape(gtx.Ops, haloCol, clip.Stroke{Path: spec, Width: strokeW + 1.6}.Op())
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: spec, Width: strokeW}.Op())
			if isSel {
				midX := int(0.25 * (pHIn.X + pHOut.X + pEOut.X + pEIn.X))
				midY := int(0.25 * (pHIn.Y + pHOut.Y + pEOut.Y + pEIn.Y))
				lbl := fmt.Sprintf("%s %.0f-%.0f%%", strings.ToUpper(strings.TrimSpace(cs.Type)), cs.EtaIn*100.0, cs.EtaOut*100.0)
				drawCanvasTag(gtx, th, pal, lbl, midX+10, midY-12, col, physW, physH)
			}
		}
	}

	// Draw interactive 3D handles.
	for i, h := range handles {
		pt, ok := projectWorldToScreen(cam, h.pos3D, physW, physH)
		if !ok {
			continue
		}
		isDrag := p.wingNodeDragIdx == i
		isHover := p.wingNodeHoverIdx == i
		switch h.kind {
		case "split":
			r := float32(6.0)
			fillCol := pal.plateBg
			strokeCol := pal.steelBlue
			if isHover {
				r = 7.5
				fillCol = pal.steelBlue
				strokeCol = color.NRGBA{R: 0xFF, G: 0xFF, B: 0xFF, A: 0xFF}
			}
			drawFilledCircle(gtx.Ops, pt, r+1.4, haloCol)
			drawFilledCircle(gtx.Ops, pt, r, fillCol)
			drawCircleStroke(gtx.Ops, pt, r, strokeCol, 1.5)
			var plus clip.Path
			plus.Begin(gtx.Ops)
			plus.MoveTo(f32.Pt(pt.X-3, pt.Y))
			plus.LineTo(f32.Pt(pt.X+3, pt.Y))
			plus.MoveTo(f32.Pt(pt.X, pt.Y-3))
			plus.LineTo(f32.Pt(pt.X, pt.Y+3))
			paint.FillShape(gtx.Ops, strokeCol, clip.Stroke{Path: plus.End(), Width: 1.5}.Op())
		case "ctrl_in", "ctrl_out":
			r := float32(5.5)
			fill := pal.amber
			for _, cs := range m.Geometry.Controls {
				if cs.ID == h.ctrlID {
					fill = controlSurfaceAccentColor(cs.Type)
					break
				}
			}
			if h.ctrlID == selCtrlID || isHover || isDrag {
				fill = pal.signalOrange
				r = 7.0
			}
			drawDiamondHandle(gtx.Ops, pt, r, fill, haloCol)
			if isHover || isDrag {
				drawCanvasTag(gtx, th, pal, h.label, int(pt.X)+10, int(pt.Y)-10, fill, physW, physH)
			}
		case "tip":
			r := float32(6.0)
			fill := pal.steelBlue
			if isHover || isDrag {
				r = 7.5
				fill = pal.signalOrange
			}
			drawDiamondHandle(gtx.Ops, pt, r, fill, haloCol)
			if isHover || isDrag {
				drawCanvasTag(gtx, th, pal, h.label, int(pt.X)+10, int(pt.Y)-10, fill, physW, physH)
			}
		default: // "le", "te"
			r := 5
			fill := pal.signalOrange
			if h.kind == "te" {
				fill = pal.amber
			}
			if isDrag {
				r = 7
				fill = color.NRGBA{R: 0xFF, G: 0xB0, B: 0x67, A: 0xFF}
			} else if isHover {
				r = 6
			}
			box := image.Rect(int(pt.X)-r, int(pt.Y)-r, int(pt.X)+r, int(pt.Y)+r)
			paint.FillShape(gtx.Ops, fill, clip.Rect(box).Op())
			paint.FillShape(gtx.Ops, haloCol, clip.Stroke{Path: clip.Rect(box).Path(), Width: 1.5}.Op())
			if isDrag || isHover || h.secIdx == 0 || h.secIdx == len(w.Sections)-1 {
				drawCanvasTag(gtx, th, pal, h.label, int(pt.X)+8, int(pt.Y)-10, fill, physW, physH)
			}
		}
	}
}

