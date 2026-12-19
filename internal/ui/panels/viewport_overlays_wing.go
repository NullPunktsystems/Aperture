package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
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
	bestDist := float32(28.0)
	for i, h := range handles {
		sp, ok := projectWorldToScreen(p.ctrl.Camera, h.pos3D, physW, physH)
		if !ok {
			continue
		}
		d := float32(math.Hypot(float64(sp.X-pos.X), float64(sp.Y-pos.Y)))
		hitR := float32(18.0)
		if h.kind == "split" {
			hitR = 20.0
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
	paint.FillShape(ops, border, clip.Stroke{Path: spec, Width: 2.0}.Op())
}

func drawSolidLine(ops *op.Ops, p0, p1 f32.Point, col color.NRGBA, width float32) {
	var path clip.Path
	path.Begin(ops)
	path.MoveTo(p0)
	path.LineTo(p1)
	paint.FillShape(ops, col, clip.Stroke{Path: path.End(), Width: width}.Op())
}

func wingHandleTooltip(h wingNodeHandle, nSec int) string {
	switch h.kind {
	case "le":
		if h.secIdx == 0 {
			return "Root LE: Move X / Z"
		}
		if h.secIdx == nSec-1 {
			return "Tip LE: Sweep / Dihedral"
		}
		return fmt.Sprintf("S%d LE: Sweep / Span / Dihedral", h.secIdx+1)
	case "te":
		if h.secIdx > 0 && h.secIdx < nSec-1 {
			return fmt.Sprintf("S%d TE: Chord / Span", h.secIdx+1)
		}
		return "TE: Chord"
	case "tip":
		return "Tip: Span"
	case "split":
		return "+ Split"
	default:
		return h.label
	}
}

func drawCanvasTagAvoidOverlap(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	text string,
	x, y int,
	accent color.NRGBA,
	physW, physH int,
	occupied *[]image.Rectangle,
) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	macro := op.Record(gtx.Ops)
	tgtx := gtx
	tgtx.Constraints.Min = image.Point{}
	tgtx.Constraints.Max = image.Pt(max(80, physW-16), gtx.Dp(unit.Dp(24)))
	lbl := material.Body2(th.Mat, text)
	lbl.TextSize = unit.Sp(12)
	lbl.Font.Weight = font.SemiBold
	lbl.Color = pal.inkPrimary
	lbl.MaxLines = 1
	td := layout.Inset{Left: unit.Dp(7), Right: unit.Dp(6), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(tgtx, lbl.Layout)
	call := macro.Stop()

	w := td.Size.X
	h := max(td.Size.Y, gtx.Dp(unit.Dp(20)))
	px := clampInt(x, 6, max(6, physW-w-6))
	py := clampInt(y, 6, max(6, physH-h-6))
	placed := image.Rect(px-2, py-2, px+w+2, py+h+2)
	if occupied != nil {
		for _, r := range *occupied {
			if !placed.Intersect(r).Empty() {
				return false
			}
		}
		*occupied = append(*occupied, placed)
	}
	off := op.Offset(image.Pt(px, py)).Push(gtx.Ops)
	tagGtx := gtx
	tagGtx.Constraints = layout.Exact(image.Pt(w, h))
	components.GlassSurface(tagGtx, th, components.GlassOpts{
		Radius:   th.RadiusRow,
		NoShadow: true,
	}, func(gtx layout.Context) layout.Dimensions {
		paint.FillShape(gtx.Ops, accent, clip.Rect{Max: image.Pt(2, h)}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
	off.Pop()
	return true
}

func (p *ViewportPanel) layoutWingShapeModeBarPlate(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	maxW int,
	offset image.Point,
) layout.Dimensions {
	if p == nil || p.ctrl == nil {
		return layout.Dimensions{}
	}
	wIdx := p.ctrl.SelectedWingIndex()
	if wIdx < 0 || p.ctrl.HasMultiSelection() {
		return layout.Dimensions{}
	}
	m := p.ctrl.ActiveModelSnapshot()
	if m == nil || wIdx >= len(m.Geometry.Wings) {
		return layout.Dimensions{}
	}
	nSec := len(m.Geometry.Wings[wIdx].Sections)
	if nSec < 2 {
		return layout.Dimensions{}
	}
	activeIdx := clampInt(p.ctrl.ActiveWingStation, 0, nSec-1)
	shapeOn := p.ctrl.WingHandlesVisible()
	showHints := maxW >= gtx.Dp(unit.Dp(520))

	return p.layoutGlassHUDPlate(gtx, th, offset, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6), Top: unit.Dp(3), Bottom: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			if !shapeOn {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						w := max(2, gtx.Dp(unit.Dp(2)))
						h := gtx.Dp(unit.Dp(14))
						paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(w, h)}.Op())
						return layout.Dimensions{Size: image.Pt(w, h)}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Left: unit.Dp(7), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "WING")
							lbl.TextSize = unit.Sp(12)
							lbl.Font.Weight = font.SemiBold
							lbl.Color = th.Pal.TextPrimary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.Button(gtx, th, &p.ov.wingShapeToggle, "Edit Shape", components.ButtonSecondary, components.ButtonCompact, false, func() {
							p.ctrl.SetWingShapeMode(true)
						})
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if maxW < gtx.Dp(unit.Dp(340)) {
							return layout.Dimensions{}
						}
						return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, "Double-click wing")
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.TextSecondary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						})
					}),
				)
			}
			title := fmt.Sprintf("WING SHAPE · S%d/%d", activeIdx+1, nSec)
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					w := max(2, gtx.Dp(unit.Dp(2)))
					h := gtx.Dp(unit.Dp(14))
					paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{Max: image.Pt(w, h)}.Op())
					return layout.Dimensions{Size: image.Pt(w, h)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(7), Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, title)
						lbl.TextSize = unit.Sp(12)
						lbl.Font.Weight = font.SemiBold
						lbl.Color = th.Pal.TextPrimary
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if !showHints {
						return layout.Dimensions{}
					}
					return layout.Inset{Right: unit.Dp(10)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, "Drag handles · + Split · Del removes section")
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.TextSecondary
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.Button(gtx, th, &p.ov.wingShapeToggle, "Done (Esc)", components.ButtonPrimary, components.ButtonCompact, false, func() {
						p.ctrl.SetWingShapeMode(false)
					})
				}),
			)
		})
	})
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
	haloCol := color.NRGBA{R: 0x0C, G: 0x0E, B: 0x10, A: 0xD8}
	brightRim := color.NRGBA{R: 0xF8, G: 0xFA, B: 0xFC, A: 0xFF}
	selCtrlID := p.ctrl.SelectedControlIDSnapshot()
	activeSec := clampInt(p.ctrl.ActiveWingStation, 0, len(w.Sections)-1)

	// Draw wing section chords and spanwise LE/TE guide lines.
	for i := range lePts {
		a, okA := projectWorldToScreen(cam, lePts[i], physW, physH)
		b, okB := projectWorldToScreen(cam, tePts[i], physW, physH)
		if okA && okB {
			if i == activeSec {
				drawSolidLine(gtx.Ops, a, b, haloCol, 4.6)
				drawSolidLine(gtx.Ops, a, b, pal.signalOrange, 2.6)
			} else {
				drawDashedLine(gtx.Ops, a, b, pal.signalOrange, 1.3, 5, 3)
			}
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

	// Pre-project handles so static section labels can avoid overlapping any handle.
	projPts := make([]f32.Point, len(handles))
	projOK := make([]bool, len(handles))
	occupied := make([]image.Rectangle, 0, len(handles)*2)
	for i, h := range handles {
		pt, ok := projectWorldToScreen(cam, h.pos3D, physW, physH)
		projPts[i] = pt
		projOK[i] = ok
		if ok {
			pad := 12
			if h.kind == "split" {
				pad = 14
			}
			occupied = append(occupied, image.Rect(int(pt.X)-pad, int(pt.Y)-pad, int(pt.X)+pad, int(pt.Y)+pad))
		}
	}

	type pendingTooltip struct {
		text   string
		x, y   int
		accent color.NRGBA
	}
	var tooltip *pendingTooltip

	// Draw interactive 3D handles.
	for i, h := range handles {
		if !projOK[i] {
			continue
		}
		pt := projPts[i]
		isDrag := p.wingNodeDragIdx == i
		isHover := p.wingNodeHoverIdx == i
		isActiveSec := (h.kind == "le" || h.kind == "te") && h.secIdx == activeSec

		switch h.kind {
		case "split":
			half := 11
			fillCol := pal.plateBg
			borderCol := pal.steelBlue
			plusCol := pal.inkPrimary
			if isHover {
				half = 12
				fillCol = pal.steelBlue
				borderCol = pal.signalOrange
				plusCol = brightRim
			}
			haloBox := image.Rect(int(pt.X)-half-2, int(pt.Y)-half-2, int(pt.X)+half+2, int(pt.Y)+half+2)
			paint.FillShape(gtx.Ops, haloCol, clip.UniformRRect(haloBox, 2).Op(gtx.Ops))
			box := image.Rect(int(pt.X)-half, int(pt.Y)-half, int(pt.X)+half, int(pt.Y)+half)
			paint.FillShape(gtx.Ops, fillCol, clip.UniformRRect(box, 1).Op(gtx.Ops))
			paint.FillShape(gtx.Ops, borderCol, clip.Stroke{Path: clip.UniformRRect(box, 1).Path(gtx.Ops), Width: 1.8}.Op())
			var plus clip.Path
			plus.Begin(gtx.Ops)
			plus.MoveTo(f32.Pt(pt.X-5, pt.Y))
			plus.LineTo(f32.Pt(pt.X+5, pt.Y))
			plus.MoveTo(f32.Pt(pt.X, pt.Y-5))
			plus.LineTo(f32.Pt(pt.X, pt.Y+5))
			paint.FillShape(gtx.Ops, plusCol, clip.Stroke{Path: plus.End(), Width: 2.2}.Op())
			if isHover {
				tooltip = &pendingTooltip{
					text:   wingHandleTooltip(h, len(w.Sections)),
					x:      int(pt.X) + half + 6,
					y:      int(pt.Y) - 10,
					accent: pal.steelBlue,
				}
			}
		case "ctrl_in", "ctrl_out":
			r := float32(7.0)
			fill := pal.amber
			for _, cs := range m.Geometry.Controls {
				if cs.ID == h.ctrlID {
					fill = controlSurfaceAccentColor(cs.Type)
					break
				}
			}
			if h.ctrlID == selCtrlID || isHover || isDrag {
				fill = pal.signalOrange
				r = 8.5
			}
			drawDiamondHandle(gtx.Ops, pt, r, fill, haloCol)
			if isHover || isDrag {
				tooltip = &pendingTooltip{
					text:   wingHandleTooltip(h, len(w.Sections)),
					x:      int(pt.X) + 12,
					y:      int(pt.Y) - 10,
					accent: fill,
				}
			}
		case "tip":
			r := float32(8.5)
			fill := pal.steelBlue
			if isHover || isDrag {
				r = 10.5
				fill = pal.signalOrange
			}
			drawDiamondHandle(gtx.Ops, pt, r, fill, haloCol)
			if isHover || isDrag {
				drawDiamondHandle(gtx.Ops, pt, r+2.2, color.NRGBA{}, brightRim)
				tooltip = &pendingTooltip{
					text:   wingHandleTooltip(h, len(w.Sections)),
					x:      int(pt.X) + 14,
					y:      int(pt.Y) - 10,
					accent: fill,
				}
			}
		case "le":
			r := float32(7.5)
			if isActiveSec {
				r = 8.5
			}
			if isHover || isDrag {
				r = 9.5
			}
			fill := pal.signalOrange
			if isActiveSec {
				drawCircleStroke(gtx.Ops, pt, r+3.0, brightRim, 1.8)
			}
			drawFilledCircle(gtx.Ops, pt, r+2.0, haloCol)
			drawFilledCircle(gtx.Ops, pt, r, fill)
			if isHover || isDrag {
				drawCircleStroke(gtx.Ops, pt, r+0.5, brightRim, 1.6)
				tooltip = &pendingTooltip{
					text:   wingHandleTooltip(h, len(w.Sections)),
					x:      int(pt.X) + int(r) + 8,
					y:      int(pt.Y) - 10,
					accent: fill,
				}
			} else {
				secTag := fmt.Sprintf("S%d", h.secIdx+1)
				if h.secIdx == 0 {
					secTag = "ROOT"
				} else if h.secIdx == len(w.Sections)-1 {
					secTag = "TIP"
				}
				drawCanvasTagAvoidOverlap(gtx, th, pal, secTag, int(pt.X)+int(r)+6, int(pt.Y)-10, fill, physW, physH, &occupied)
			}
		default: // "te"
			half := 7
			if isActiveSec {
				half = 8
			}
			if isHover || isDrag {
				half = 9
			}
			fill := pal.amber
			if isActiveSec {
				ring := image.Rect(int(pt.X)-half-3, int(pt.Y)-half-3, int(pt.X)+half+3, int(pt.Y)+half+3)
				paint.FillShape(gtx.Ops, brightRim, clip.Stroke{Path: clip.Rect(ring).Path(), Width: 1.8}.Op())
			}
			box := image.Rect(int(pt.X)-half, int(pt.Y)-half, int(pt.X)+half, int(pt.Y)+half)
			paint.FillShape(gtx.Ops, fill, clip.Rect(box).Op())
			paint.FillShape(gtx.Ops, haloCol, clip.Stroke{Path: clip.Rect(box).Path(), Width: 2.0}.Op())
			if isHover || isDrag {
				rimBox := image.Rect(int(pt.X)-half-1, int(pt.Y)-half-1, int(pt.X)+half+1, int(pt.Y)+half+1)
				paint.FillShape(gtx.Ops, brightRim, clip.Stroke{Path: clip.Rect(rimBox).Path(), Width: 1.5}.Op())
				tooltip = &pendingTooltip{
					text:   wingHandleTooltip(h, len(w.Sections)),
					x:      int(pt.X) + half + 8,
					y:      int(pt.Y) - 10,
					accent: fill,
				}
			}
		}
	}

	if tooltip != nil {
		txt := tooltip.text
		if p.wingNodeDragIdx >= 0 && (p.wingNodeFineDrag || p.gizmoShiftKeyHeld) {
			txt += " · " + fineModeTag(true)
		}
		drawCanvasTag(gtx, th, pal, txt, tooltip.x, tooltip.y, tooltip.accent, physW, physH)
	}
}

func wingLocalAxes(rotDeg math3d.Vec3) (localX, localY, localZ math3d.Vec3) {
	if rotDeg.X == 0 && rotDeg.Y == 0 && rotDeg.Z == 0 {
		return math3d.Vec3{X: 1}, math3d.Vec3{Y: 1}, math3d.Vec3{Z: 1}
	}
	zero := math3d.Vec3{}
	return model.RotatePointAboutEulerDeg(math3d.Vec3{X: 1}, zero, rotDeg),
		model.RotatePointAboutEulerDeg(math3d.Vec3{Y: 1}, zero, rotDeg),
		model.RotatePointAboutEulerDeg(math3d.Vec3{Z: 1}, zero, rotDeg)
}

func (p *ViewportPanel) tryBeginWingNodeDrag(pos f32.Point, physW, physH int) bool {
	bestIdx, h, ok := p.hitTestWingNodeHandle(pos, physW, physH)
	if !ok {
		return false
	}
	if h.kind == "split" {
		p.dragging = false
		p.ctrl.InsertWingSectionAtBayMidpoint(h.wingIdx, h.secIdx)
		return true
	}
	m := p.ctrl.Store.Snapshot()
	if m == nil || h.wingIdx < 0 || h.wingIdx >= len(m.Geometry.Wings) {
		return false
	}
	p.wingNodeDragIdx = bestIdx
	p.wingNodeFineDrag = false
	p.wingNodeWingIdx = h.wingIdx
	p.wingNodeCur = h
	p.wingNodeOrigWing = cloneWingSpec(m.Geometry.Wings[p.wingNodeWingIdx])
	p.wingNodeOrigCtrls = append([]model.ControlSurfaceSpec(nil), m.Geometry.Controls...)
	p.wingNodeStartPos = pos
	if h.kind == "ctrl_in" || h.kind == "ctrl_out" {
		p.ctrl.SetSelectedControlID(h.ctrlID)
	} else if h.kind == "le" || h.kind == "te" || h.kind == "tip" {
		p.ctrl.ActiveWingStation = h.secIdx
		p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCamera)
	}
	return true
}

func clampIntermediateWingSpan(prevSpan, origSpan, nextSpan, dY float64) float64 {
	gap := nextSpan - prevSpan
	if gap <= 0 {
		return origSpan
	}
	margin := math.Min(0.10, gap*0.25)
	if margin <= 0 && gap > 2e-3 {
		margin = 1e-3
	}
	lo := prevSpan + margin
	hi := nextSpan - margin
	if hi < lo {
		return 0.5 * (prevSpan + nextSpan)
	}
	return clampF64(origSpan+dY, lo, hi)
}

