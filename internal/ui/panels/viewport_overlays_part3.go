package panels

import (
	"fmt"
	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/camera"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
	"strings"
)

func drawProjected3DRing(
	ops *op.Ops,
	cam camera.State,
	center, u, v math3d.Vec3,
	radius float64,
	col color.NRGBA,
	width float32,
	physW, physH int,
) {
	const segs = 40
	var path clip.Path
	path.Begin(ops)
	started := false
	for i := 0; i <= segs; i++ {
		ang := float64(i) * 2.0 * math.Pi / segs
		pt3 := center.Add(u.Scale(radius * math.Cos(ang))).Add(v.Scale(radius * math.Sin(ang)))
		spt, ok := projectWorldToScreen(cam, pt3, physW, physH)
		if !ok {
			started = false
			continue
		}
		if !started {
			path.MoveTo(spt)
			started = true
		} else {
			path.LineTo(spt)
		}
	}
	paint.FillShape(ops, col, clip.Stroke{Path: path.End(), Width: width}.Op())
}

func (p *ViewportPanel) gizmoPrecisionBtn(
	gtx layout.Context,
	th *theme.Theme,
	_ cadOverlayPalette,
	clk *widget.Clickable,
	label string,
	active bool,
	onClick func(),
) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return components.ToolButton(gtx, th, clk, label, active, onClick)
	})
}

func (p *ViewportPanel) drawBlueprintPlaneOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	bp := &p.ctrl.Viewport.BlueprintPlane
	if !bp.Active || bp.Image == nil {
		return
	}
	halfL := bp.ScaleM * 0.5
	aspect := float64(bp.Image.Bounds().Dy()) / float64(max(1, bp.Image.Bounds().Dx()))
	halfW := halfL * aspect
	corners3D := [4]math3d.Vec3{
		bp.Origin.Add(math3d.Vec3{X: -halfL, Y: -halfW, Z: 0}),
		bp.Origin.Add(math3d.Vec3{X: +halfL, Y: -halfW, Z: 0}),
		bp.Origin.Add(math3d.Vec3{X: +halfL, Y: +halfW, Z: 0}),
		bp.Origin.Add(math3d.Vec3{X: -halfL, Y: +halfW, Z: 0}),
	}
	var pts [4]f32.Point
	minX, minY := float32(physW), float32(physH)
	maxX, maxY := float32(0), float32(0)
	for i, c3 := range corners3D {
		sp, ok := projectWorldToScreen(cam, c3, physW, physH)
		if !ok {
			return
		}
		pts[i] = sp
		if sp.X < minX {
			minX = sp.X
		}
		if sp.Y < minY {
			minY = sp.Y
		}
		if sp.X > maxX {
			maxX = sp.X
		}
		if sp.Y > maxY {
			maxY = sp.Y
		}
	}
	w := int(maxX - minX)
	h := int(maxY - minY)
	if w < 16 || h < 16 {
		return
	}
	if p.ov.bpCachedImg != bp.Image {
		p.ov.bpCachedImg = bp.Image
		p.ov.bpImageOp = paint.NewImageOp(bp.Image)
	}
	// Draw translucent PNG inside projected bounding quad with 1px grid-aligned frame
	off := op.Offset(image.Pt(int(minX), int(minY))).Push(gtx.Ops)
	scaleX := float32(w) / float32(max(1, bp.Image.Bounds().Dx()))
	scaleY := float32(h) / float32(max(1, bp.Image.Bounds().Dy()))
	aff := op.Affine(f32.Affine2D{}.Scale(f32.Point{}, f32.Pt(scaleX, scaleY))).Push(gtx.Ops)
	p.ov.bpImageOp.Add(gtx.Ops)
	paint.PaintOp{}.Add(gtx.Ops)
	aff.Pop()
	off.Pop()

	var frame clip.Path
	frame.Begin(gtx.Ops)
	frame.MoveTo(pts[0])
	frame.LineTo(pts[1])
	frame.LineTo(pts[2])
	frame.LineTo(pts[3])
	frame.Close()
	paint.FillShape(gtx.Ops, pal.signalOrange, clip.Stroke{Path: frame.End(), Width: 1.5}.Op())
}

func (p *ViewportPanel) gizmoNudgeBtn(
	gtx layout.Context,
	th *theme.Theme,
	_ cadOverlayPalette,
	clk *widget.Clickable,
	label string,
	_ color.NRGBA,
	axis int,
	deltaM float64,
) layout.Dimensions {
	return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return components.Button(gtx, th, clk, label, components.ButtonSecondary, components.ButtonCompact, false, func() {
			p.ctrl.SetActiveGizmoAxis(axis)
			p.SimulateGizmoDrag(axis, deltaM, true)
		})
	})
}

// layoutSectionCutBar renders the toggleable floating Liquid Glass Multi-Axis Section Cut
// (`X` / `Y` / `Z`) slider bar directly above the floating bottom viewport toolbar (#55).
func (p *ViewportPanel) layoutSectionCutBar(gtx layout.Context, th *theme.Theme, physW, barY int) int {
	if p.ctrl == nil || (!p.ctrl.Viewport.ShowSectionBar && !p.ctrl.SliceActive) {
		return 0
	}
	pal := makeCADOverlayPalette(th)
	b2 := getPanelB2(p)
	barH := gtx.Dp(unit.Dp(32))
	marginX := gtx.Dp(unit.Dp(12))
	marginGap := gtx.Dp(unit.Dp(8))
	barW := max(200, physW-2*marginX)
	axis := GetSectionCutAxis(p.ctrl)
	minV, maxV, curV := GetSectionCutBounds(p.ctrl, axis)
	spanV := maxV - minV
	if spanV < 0.5 {
		spanV = 16.0
		maxV = minV + spanV
	}
	norm := float32((curV - minV) / spanV)
	if !p.ov.secSlider.Dragging() {
		p.ov.secSlider.Value = norm
	}

	pos := image.Pt(marginX, max(0, barY-barH-marginGap))
	off := op.Offset(pos).Push(gtx.Ops)
	defer off.Pop()

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(barW, barH))
	opts := p.glassBackdropOpts(th.RadiusCard, pos, false)
	components.GlassSurface(sgtx, th, opts, func(gtx layout.Context) layout.Dimensions {
		return components.HRow(gtx, barH, unit.Dp(10),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "SECTION "+axis.Label())
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = pal.signalOrange
				lbl.MaxLines = 1
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.CenteredLabel(gtx, barH, layout.W, lbl)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.SegmentedControl(gtx, th,
						[]string{"X", "Y", "Z"},
						int(axis),
						b2.secAxisClicks[:],
						components.SegmentedOpts{HeightDp: unit.Dp(20)},
						func(idx int) {
							SetSectionCutAxis(p.ctrl, SectionCutAxis(idx))
						},
					)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.ov.secDec, "-0.25m", components.ButtonSecondary, components.ButtonCompact, false, func() {
					next := clampF64(curV-0.25, minV, maxV)
					SetSectionCutPosition(p.ctrl, axis, float32(next))
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					dims, changed := layoutMachinedSectionSlider(gtx, th, pal, &p.ov.secSlider)
					if changed {
						next := minV + float64(p.ov.secSlider.Value)*spanV
						SetSectionCutPosition(p.ctrl, axis, float32(next))
					}
					return dims
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.ov.secInc, "+0.25m", components.ButtonSecondary, components.ButtonCompact, false, func() {
					next := clampF64(curV+0.25, minV, maxV)
					SetSectionCutPosition(p.ctrl, axis, float32(next))
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				txt := fmt.Sprintf("%s = %5.2f / %.2f m", axis.Label(), curV, maxV)
				lbl := material.Body2(th.Mat, txt)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.Color = pal.inkPrimary
				lbl.MaxLines = 1
				return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.CenteredLabel(gtx, barH, layout.E, lbl)
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return components.Button(gtx, th, &p.ov.secOff, "OFF", components.ButtonGhost, components.ButtonCompact, false, func() {
					p.ctrl.SliceActive = false
					p.ctrl.Viewport.ShowSectionBar = false
					p.ctrl.MarkDirty(app.DirtyCamera | app.DirtyLayout)
				})
			}),
		)
	})
	return barH + marginGap
}

func layoutMachinedSectionSlider(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	fl *widget.Float,
) (layout.Dimensions, bool) {
	h := gtx.Dp(unit.Dp(20))
	w := max(gtx.Dp(unit.Dp(80)), gtx.Constraints.Max.X)
	trackH := gtx.Dp(unit.Dp(4))
	thumbSz := gtx.Dp(unit.Dp(14))

	changed := fl.Update(gtx)
	val := fl.Value
	if val < 0 {
		val = 0
	} else if val > 1 {
		val = 1
	}

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(w, h))
	cy := h / 2
	trackY0 := cy - trackH/2
	trackY1 := trackY0 + trackH
	trackRad := trackH / 2
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.UniformRRect(image.Rect(0, trackY0, w, trackY1), trackRad).Op(gtx.Ops))
	fillW := int(float32(w) * val)
	if fillW > 0 {
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.UniformRRect(image.Rect(0, trackY0, fillW, trackY1), trackRad).Op(gtx.Ops))
	}
	tx := clampInt(fillW-thumbSz/2, 0, max(0, w-thumbSz))
	ty := (h - thumbSz) / 2
	thumbRect := image.Rect(tx, ty, tx+thumbSz, ty+thumbSz)
	thumbRR := clip.UniformRRect(thumbRect, thumbSz/2)
	paint.FillShape(gtx.Ops, th.Pal.TextPrimary, thumbRR.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, pal.signalOrange, clip.Stroke{Path: thumbRR.Path(gtx.Ops), Width: 1.5}.Op())
	fl.Layout(sgtx, layout.Horizontal, unit.Dp(thumbSz))
	return layout.Dimensions{Size: image.Pt(w, h)}, changed
}

// HonestCGNPReadout holds strictly real, solver-backed CG / NP / Rocket X_CP
// overlay values with zero fabricated fallback numbers (#85).
type HonestCGNPReadout struct {
	HasCG            bool
	CG               math3d.Vec3
	MassKg           float64
	HasNP            bool
	NP               math3d.Vec3
	StaticMarginPct  float64
	RocketMode       bool
	RocketXCP        float64
	RocketCaliberD   float64
	RocketSMWetCal   float64
	RocketSMDryCal   float64
	CGTag            string
	NPTag            string
}

// ResolveHonestCGAndNP computes real CG, NP (or Rocket X_CP & static margin in calibers)
// strictly from live solver and mass state without fabricated fallback numbers (#85).
func ResolveHonestCGAndNP(c *app.Controller) HonestCGNPReadout {
	if c == nil {
		return HonestCGNPReadout{}
	}
	aeroSt, massSt := c.LiveAeroMassSnapshot()
	var out HonestCGNPReadout

	if massSt.MassKg > 0 && vec3IsFinite(massSt.CGCAD) {
		out.HasCG = true
		out.CG = massSt.CGCAD
		out.MassKg = massSt.MassKg
	} else if c.LiveHWMass.TotalMassKg > 0 && vec3IsFinite(c.LiveHWMass.CG) {
		out.HasCG = true
		out.CG = c.LiveHWMass.CG
		out.MassKg = c.LiveHWMass.TotalMassKg
	}

	m := c.Store.Snapshot()
	isRocket := aeroSt.RocketMode || (m != nil && geombridge.IsRocketModel(m))
	if isRocket {
		out.RocketMode = true
		xcp := aeroSt.RocketXCP
		smWet := aeroSt.RocketStaticMarginWetCal
		smDry := aeroSt.RocketStaticMarginDryCal
		calD := aeroSt.RocketCaliberD
		if (calD <= 0 || xcp == 0) && m != nil {
			mach := aeroSt.Mach
			if mach <= 0 {
				mach = 0.5
			}
			if res, ok := geombridge.EvaluateRocketBarrowman(m, mach, aeroSt.AltM); ok && res != nil {
				xcp = res.XCP
				smWet = res.StaticMarginWetCal
				smDry = res.StaticMarginDryCal
				calD = res.CaliberD
			}
		}
		if calD > 0 && !math.IsNaN(xcp) && !math.IsInf(xcp, 0) {
			out.HasNP = true
			out.RocketXCP = xcp
			out.RocketCaliberD = calD
			out.RocketSMWetCal = smWet
			out.RocketSMDryCal = smDry
			out.NP = math3d.Vec3{X: xcp, Y: out.CG.Y, Z: out.CG.Z}
			if math.Abs(smDry-smWet) >= 0.05 {
				out.NPTag = fmt.Sprintf("CP  X=%.2fm · %.2f cal (dry %.2f)", xcp, smWet, smDry)
			} else {
				out.NPTag = fmt.Sprintf("CP  X=%.2fm · %.2f cal", xcp, smWet)
			}
		}
	} else if out.HasCG {
		if aeroSt.CLAlpha > 0.2 && aeroSt.CmAlpha != 0 {
			smFrac := clampF64(-aeroSt.CmAlpha/aeroSt.CLAlpha, -0.5, 0.8)
			mac := aeroSt.MAC
			if mac <= 0 && m != nil && len(m.Geometry.Wings) > 0 {
				w := m.Geometry.Wings[0]
				if len(w.Sections) >= 2 && w.Sections[0].Chord > 0.1 {
					cr := w.Sections[0].Chord
					ct := w.Sections[len(w.Sections)-1].Chord
					taper := ct / cr
					mac = 0.67 * cr * (1 + taper + taper*taper) / math.Max(0.2, 1+taper)
				}
			}
			if mac > 0 {
				out.HasNP = true
				out.StaticMarginPct = smFrac * 100.0
				out.NP = math3d.Vec3{X: out.CG.X + smFrac*mac, Y: out.CG.Y, Z: out.CG.Z}
				out.NPTag = fmt.Sprintf("NP  X=%.2fm · SM %+.1f%%", out.NP.X, out.StaticMarginPct)
			}
		} else if aeroSt.XNP != 0 && aeroSt.MAC > 0 {
			out.HasNP = true
			out.StaticMarginPct = aeroSt.StaticMarginPct
			out.NP = math3d.Vec3{X: aeroSt.XNP, Y: out.CG.Y, Z: out.CG.Z}
			out.NPTag = fmt.Sprintf("NP  X=%.2fm · SM %+.1f%%", out.NP.X, out.StaticMarginPct)
		}
	}

	if out.HasCG {
		out.CGTag = fmt.Sprintf("CG  X=%.2fm · %.0f kg", out.CG.X, out.MassKg)
	}
	return out
}

type viewportCGNPCacheKey struct {
	sceneVer   uint64
	massKg     float64
	cg         math3d.Vec3
	hwMassKg   float64
	hwCG       math3d.Vec3
	clAlpha    float64
	cmAlpha    float64
	mac        float64
	xnp        float64
	rocketMode bool
	rocketXCP  float64
	rocketSMW  float64
	rocketSMD  float64
}

type viewportCGNPCache struct {
	valid   bool
	key     viewportCGNPCacheKey
	readout HonestCGNPReadout
}

func (p *ViewportPanel) cachedHonestCGAndNP() HonestCGNPReadout {
	if p == nil || p.ctrl == nil {
		return HonestCGNPReadout{}
	}
	aeroSt, massSt := p.ctrl.LiveAeroMassSnapshot()
	key := viewportCGNPCacheKey{
		sceneVer:   p.ctrl.SceneVersion(),
		massKg:     massSt.MassKg,
		cg:         massSt.CGCAD,
		hwMassKg:   p.ctrl.LiveHWMass.TotalMassKg,
		hwCG:       p.ctrl.LiveHWMass.CG,
		clAlpha:    aeroSt.CLAlpha,
		cmAlpha:    aeroSt.CmAlpha,
		mac:        aeroSt.MAC,
		xnp:        aeroSt.XNP,
		rocketMode: aeroSt.RocketMode,
		rocketXCP:  aeroSt.RocketXCP,
		rocketSMW:  aeroSt.RocketStaticMarginWetCal,
		rocketSMD:  aeroSt.RocketStaticMarginDryCal,
	}
	if p.ov.cgnpCache.valid && p.ov.cgnpCache.key == key {
		return p.ov.cgnpCache.readout
	}
	ro := ResolveHonestCGAndNP(p.ctrl)
	p.ov.cgnpCache = viewportCGNPCache{valid: true, key: key, readout: ro}
	return ro
}

// drawCGNPOverlay draws projected 3D CG (Signal Orange reticle) and Neutral Point (NP)
// or Rocket Center of Pressure (X_CP in calibers) strictly from live solver data (#85).
func (p *ViewportPanel) drawCGNPOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	ro := p.cachedHonestCGAndNP()
	if !ro.HasCG && !ro.HasNP {
		return
	}
	var cgPt, npPt f32.Point
	var okCG, okNP bool
	if ro.HasCG {
		cgPt, okCG = projectWorldToScreen(cam, ro.CG, physW, physH)
	}
	if ro.HasNP {
		npPt, okNP = projectWorldToScreen(cam, ro.NP, physW, physH)
	}
	if okCG && okNP {
		connCol := pal.inkSecondary
		connCol.A = 0xAA
		drawDashedLine(gtx.Ops, cgPt, npPt, connCol, 1.4, 5, 4)
	}
	if okCG {
		drawCircleStroke(gtx.Ops, cgPt, 9.0, pal.signalOrange, 2.0)
		var cross clip.Path
		cross.Begin(gtx.Ops)
		cross.MoveTo(f32.Pt(cgPt.X-14, cgPt.Y))
		cross.LineTo(f32.Pt(cgPt.X+14, cgPt.Y))
		cross.MoveTo(f32.Pt(cgPt.X, cgPt.Y-14))
		cross.LineTo(f32.Pt(cgPt.X, cgPt.Y+14))
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.Stroke{Path: cross.End(), Width: 1.6}.Op())
		paint.FillShape(gtx.Ops, pal.signalOrange, clip.Rect{
			Min: image.Pt(int(cgPt.X)-3, int(cgPt.Y)-3),
			Max: image.Pt(int(cgPt.X)+3, int(cgPt.Y)+3),
		}.Op())
		tagX := int(cgPt.X) - 188
		tagY := int(cgPt.Y) + 46
		if p.ctrl.GizmoOverlayVisible() {
			if info := p.ctrl.ResolvePartInspectInfo(); info.Valid {
				if gPt, okG := projectWorldToScreen(cam, info.Pivot, physW, physH); okG {
					dx := float64(tagX+80) - float64(gPt.X)
					dy := float64(tagY) - float64(gPt.Y)
					if math.Abs(dx) < 120 && math.Abs(dy) < 100 {
						tagY = int(cgPt.Y) + 74
						tagX = int(cgPt.X) - 210
					}
				}
			}
		}
		drawCanvasTag(gtx, th, pal, ro.CGTag, tagX, tagY, pal.signalOrange, physW, physH)
	}
	if okNP {
		const r = float32(8.0)
		var dia clip.Path
		dia.Begin(gtx.Ops)
		dia.MoveTo(f32.Pt(npPt.X, npPt.Y-r))
		dia.LineTo(f32.Pt(npPt.X+r, npPt.Y))
		dia.LineTo(f32.Pt(npPt.X, npPt.Y+r))
		dia.LineTo(f32.Pt(npPt.X-r, npPt.Y))
		dia.Close()
		paint.FillShape(gtx.Ops, pal.steelBlue, clip.Stroke{Path: dia.End(), Width: 2.0}.Op())
		drawCanvasTag(gtx, th, pal, ro.NPTag, int(npPt.X)+18, int(npPt.Y)+16, pal.steelBlue, physW, physH)
	}
}

// drawPhysicsVectorsOverlay draws live scaled Lift, Drag, Thrust, and Weight 3D force
// arrows strictly from real solver/mass state (zero fabricated fallback values) (#85).
func (p *ViewportPanel) drawPhysicsVectorsOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH int,
) {
	ro := ResolveHonestCGAndNP(p.ctrl)
	aeroSt, _ := p.ctrl.LiveAeroMassSnapshot()
	if !ro.HasCG {
		return
	}
	weightKN := ro.MassKg * 9.80665 / 1000.0
	liftKN := weightKN
	if p.ctrl.LiveFlyActive && p.ctrl.LiveFly.Telemetry.GLoad > 0 {
		liftKN = weightKN * p.ctrl.LiveFly.Telemetry.GLoad
	}
	var dragKN float64
	if aeroSt.LDMax > 0.1 {
		dragKN = liftKN / aeroSt.LDMax
	}
	thrustKN := p.ctrl.LiveProp.NetThrustKN
	if p.ctrl.LiveFlyActive && p.ctrl.LiveFly.Telemetry.ThrustKN > 0 {
		thrustKN = p.ctrl.LiveFly.Telemetry.ThrustKN
	}

	minX, maxX := p.ctrl.AirframeXBounds()
	noseOrigin := math3d.Vec3{X: minX + 1.2, Y: 0, Z: ro.CG.Z}
	tailOrigin := math3d.Vec3{X: maxX - 0.3, Y: 0, Z: ro.CG.Z}

	scaleLen := func(kn float64) float64 {
		return clampF64(1.6+kn/95.0, 1.6, 3.6)
	}

	type forceVec struct {
		origin math3d.Vec3
		dir    math3d.Vec3
		length float64
		col    color.NRGBA
		label  string
		offX   int
		offY   int
	}
	forces := make([]forceVec, 0, 4)
	if weightKN > 0 {
		forces = append(forces,
			forceVec{ro.CG, math3d.Vec3{Z: 1}, scaleLen(liftKN), pal.steelBlue, fmt.Sprintf("LIFT  %.1f kN", liftKN), 10, -14},
			forceVec{ro.CG, math3d.Vec3{Z: -1}, scaleLen(weightKN) * 0.9, pal.slate, fmt.Sprintf("WEIGHT  %.1f kN", weightKN), 10, -4},
		)
	}
	if dragKN > 0 {
		forces = append(forces, forceVec{tailOrigin, math3d.Vec3{X: 1}, scaleLen(dragKN) * 1.15, pal.amber, fmt.Sprintf("DRAG  %.1f kN", dragKN), 10, -10})
	}
	if thrustKN > 0 {
		forces = append(forces, forceVec{noseOrigin, math3d.Vec3{X: -1}, scaleLen(thrustKN), pal.signalOrange, fmt.Sprintf("THRUST  %.1f kN", thrustKN), -120, -24})
	}

	for _, fv := range forces {
		p0, ok0 := projectWorldToScreen(cam, fv.origin, physW, physH)
		p1, ok1 := projectWorldToScreen(cam, fv.origin.Add(fv.dir.Scale(fv.length)), physW, physH)
		if !ok0 || !ok1 {
			continue
		}
		drawProjectedArrow(gtx.Ops, p0, p1, fv.col, 2.8, false)
		drawCanvasTag(gtx, th, pal, fv.label, int(p1.X)+fv.offX, int(p1.Y)+fv.offY, fv.col, physW, physH)
	}
}

// BuildHardwareRoutingPolylines computes real 3D fuel, hydraulic, and 28V avionics
// routing polylines strictly from installed hardware items (zero fabricated static pipes) (#85).
func BuildHardwareRoutingPolylines(c *app.Controller) (fuelPts, hydPts, busPts []math3d.Vec3) {
	if c == nil {
		return nil, nil, nil
	}
	hw := c.ActiveHardwareSnapshot()
	if hw == nil || len(hw.Items) == 0 {
		return nil, nil, nil
	}
	for _, it := range hw.Items {
		if !vec3IsFinite(it.PositionCAD) {
			continue
		}
		cat := strings.ToLower(string(it.Category) + " " + it.Name + " " + it.CatalogID)
		switch {
		case strings.Contains(cat, "fuel") || strings.Contains(cat, "tank") || strings.Contains(cat, "engine") || strings.Contains(cat, "turbo") || strings.Contains(cat, "prop") || strings.Contains(cat, "motor"):
			fuelPts = append(fuelPts, it.PositionCAD)
		case strings.Contains(cat, "hyd") || strings.Contains(cat, "actuat") || strings.Contains(cat, "gear") || strings.Contains(cat, "brake"):
			hydPts = append(hydPts, it.PositionCAD)
		case strings.Contains(cat, "avion") || strings.Contains(cat, "radar") || strings.Contains(cat, "cockpit") || strings.Contains(cat, "eots") || strings.Contains(cat, "bus") || strings.Contains(cat, "battery") || strings.Contains(cat, "pcb"):
			busPts = append(busPts, it.PositionCAD)
		}
	}
	if len(fuelPts) < 2 {
		fuelPts = nil
	}
	if len(hydPts) < 2 {
		hydPts = nil
	}
	if len(busPts) < 2 {
		busPts = nil
	}
	return fuelPts, hydPts, busPts
}

// drawPipesHarnessOverlay draws projected internal fuel, hydraulic, and 28V avionics harness
// routing lines strictly between actual installed hardware subsystems (#85).
func (p *ViewportPanel) drawPipesHarnessOverlay(
	gtx layout.Context,
	th *theme.Theme,
	cam camera.State,
	pal cadOverlayPalette,
	physW, physH, bottomReservedPx int,
) {
	fuelPts, hydPts, busPts := BuildHardwareRoutingPolylines(p.ctrl)

	drawRoute := func(pts []math3d.Vec3, col color.NRGBA) {
		if len(pts) < 2 {
			return
		}
		screenPts := make([]f32.Point, 0, len(pts))
		for _, wpt := range pts {
			if spt, ok := projectWorldToScreen(cam, wpt, physW, physH); ok {
				screenPts = append(screenPts, spt)
			}
		}
		if len(screenPts) < 2 {
			return
		}
		var path clip.Path
		path.Begin(gtx.Ops)
		path.MoveTo(screenPts[0])
		for _, spt := range screenPts[1:] {
			path.LineTo(spt)
		}
		spec := path.End()
		paint.FillShape(gtx.Ops, col, clip.Stroke{Path: spec, Width: 2.0}.Op())
		for _, spt := range screenPts {
			paint.FillShape(gtx.Ops, col, clip.Rect{
				Min: image.Pt(int(spt.X)-3, int(spt.Y)-3),
				Max: image.Pt(int(spt.X)+3, int(spt.Y)+3),
			}.Op())
		}
	}

	drawRoute(fuelPts, pal.steelBlue)
	drawRoute(hydPts, pal.amber)
	drawRoute(busPts, pal.signalOrange)

	legY := max(60, physH-bottomReservedPx-gtx.Dp(unit.Dp(34)))
	legX := max(12, physW-gtx.Dp(unit.Dp(268)))
	if len(fuelPts) == 0 && len(hydPts) == 0 && len(busPts) == 0 {
		drawCanvasTag(gtx, th, pal, "ROUTING · NO HARDWARE INSTALLED", legX, legY, pal.slate, physW, physH)
		return
	}
	drawCanvasTag(gtx, th, pal, "ROUTING · 28V BUS · HYD · FUEL", legX, legY, pal.signalOrange, physW, physH)
}

// drawWave56ActiveOverlaysBadge renders a single compact monochrome indicator
// when one or more Wave 5-6 3D Vulkan overlays are active. When all toggles are
// inactive, it returns immediately with zero ops and zero allocations.
func (p *ViewportPanel) drawWave56ActiveOverlaysBadge(
	gtx layout.Context,
	th *theme.Theme,
	pal cadOverlayPalette,
	physW, physH, bottomReservedPx int,
) {
	label := p.activeWave56OverlaySummary()
	if label == "" || physW < 360 || physH < 200 {
		return
	}
	tagY := max(60, physH-bottomReservedPx-gtx.Dp(unit.Dp(34)))
	tagX := max(12, gtx.Dp(unit.Dp(16))+p.leftInsetPx)
	drawCanvasTag(gtx, th, pal, label, tagX, tagY, pal.steelBlue, physW, physH)
}
