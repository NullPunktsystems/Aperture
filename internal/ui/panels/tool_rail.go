package panels

import (
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/Ingeniumware/aperture/internal/ui/app"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
)

type railToolSpec struct {
	id      string
	label   string
	tooltip string
}

var cadRailTools = []railToolSpec{
	{id: "select", label: "SEL", tooltip: "Select Part (V) — Click or drag-select"},
	{id: "move", label: "MOV", tooltip: "Move Part (G) — Drag along X/Y/Z axes"},
	{id: "scale", label: "SCL", tooltip: "Scale Part (S) — Resize selected part"},
	{id: "rotate", label: "ROT", tooltip: "Rotate Part (R) — Pitch, roll, yaw"},
	{id: "measure", label: "MSR", tooltip: "Measure Distance — Click two points"},
	{id: "section", label: "SEC", tooltip: "Section Cut — Slice inside the airframe"},
	{id: "comment", label: "CMT", tooltip: "Notes — Pin 3D spatial review comments"},
	{id: "bugs", label: "CHK", tooltip: "Design Checks — Aero, clearance & DFM"},
	{id: "fly", label: "FLY", tooltip: "Test Flight — 6-DOF flight & cockpit"},
}

var cmdRailTool = railToolSpec{
	id:      "cmd",
	label:   "CMD",
	tooltip: "Search Everything (Ctrl+K) — Find any tool or preset",
}

// ToolRail renders the flush edge-to-edge 36dp Left CAD Tool Rail with
// crisp Nullpunkt Signal Orange geometric vector icons, active indicators,
// and floating plain-English hover tooltips.
type ToolRail struct {
	ctrl       *app.Controller
	toolClicks [9]widget.Clickable
	cmdClick   widget.Clickable
}

// NewToolRail creates a retained-state Left CAD Tool Rail bound to ctrl.
func NewToolRail(ctrl *app.Controller) *ToolRail {
	return &ToolRail{ctrl: ctrl}
}

// Layout draws the 36dp vertical CAD tool rail with a 1px right hairline and
// a floating hover tooltip when the pointer rests on any tool button.
func (r *ToolRail) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	railW := gtx.Dp(unit.Dp(36))
	totalH := gtx.Constraints.Max.Y
	if totalH < gtx.Dp(unit.Dp(320)) {
		totalH = gtx.Dp(unit.Dp(320))
	}

	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(railW, totalH)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(railW-1, 0),
		Max: image.Pt(railW, totalH),
	}.Op())

	activeTool := r.ctrl.ActiveRailTool()
	btnH := gtx.Dp(unit.Dp(34))
	divH := gtx.Dp(unit.Dp(5))
	innerW := railW - 1

	var hoveredTip string
	hoveredY := 0
	yCursor := 0

	rgtx := gtx
	rgtx.Constraints = layout.Exact(image.Pt(innerW, totalH))

	layout.Flex{Axis: layout.Vertical}.Layout(rgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.toolClicks[0], cadRailTools[0], r.isToolActive(cadRailTools[0].id, activeTool), innerW, btnH)
			if r.toolClicks[0].Hovered() {
				hoveredTip, hoveredY = cadRailTools[0].tooltip, yCursor
			}
			yCursor += btnH
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.toolClicks[1], cadRailTools[1], r.isToolActive(cadRailTools[1].id, activeTool), innerW, btnH)
			if r.toolClicks[1].Hovered() {
				hoveredTip, hoveredY = cadRailTools[1].tooltip, yCursor
			}
			yCursor += btnH
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.toolClicks[2], cadRailTools[2], r.isToolActive(cadRailTools[2].id, activeTool), innerW, btnH)
			if r.toolClicks[2].Hovered() {
				hoveredTip, hoveredY = cadRailTools[2].tooltip, yCursor
			}
			yCursor += btnH
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.toolClicks[3], cadRailTools[3], r.isToolActive(cadRailTools[3].id, activeTool), innerW, btnH)
			if r.toolClicks[3].Hovered() {
				hoveredTip, hoveredY = cadRailTools[3].tooltip, yCursor
			}
			yCursor += btnH
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			yCursor += divH
			return railDivider(gtx, th, innerW)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.toolClicks[4], cadRailTools[4], r.isToolActive(cadRailTools[4].id, activeTool), innerW, btnH)
			if r.toolClicks[4].Hovered() {
				hoveredTip, hoveredY = cadRailTools[4].tooltip, yCursor
			}
			yCursor += btnH
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.toolClicks[5], cadRailTools[5], r.isToolActive(cadRailTools[5].id, activeTool), innerW, btnH)
			if r.toolClicks[5].Hovered() {
				hoveredTip, hoveredY = cadRailTools[5].tooltip, yCursor
			}
			yCursor += btnH
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			yCursor += divH
			return railDivider(gtx, th, innerW)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.toolClicks[6], cadRailTools[6], r.isToolActive(cadRailTools[6].id, activeTool), innerW, btnH)
			if r.toolClicks[6].Hovered() {
				hoveredTip, hoveredY = cadRailTools[6].tooltip, yCursor
			}
			yCursor += btnH
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.toolClicks[7], cadRailTools[7], r.isToolActive(cadRailTools[7].id, activeTool), innerW, btnH)
			if r.toolClicks[7].Hovered() {
				hoveredTip, hoveredY = cadRailTools[7].tooltip, yCursor
			}
			yCursor += btnH
			return d
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.toolClicks[8], cadRailTools[8], r.isToolActive(cadRailTools[8].id, activeTool), innerW, btnH)
			if r.toolClicks[8].Hovered() {
				hoveredTip, hoveredY = cadRailTools[8].tooltip, yCursor
			}
			yCursor += btnH
			return d
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return layout.Dimensions{Size: image.Pt(innerW, gtx.Constraints.Max.Y)}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return railDivider(gtx, th, innerW)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			d := r.layoutToolButton(gtx, th, &r.cmdClick, cmdRailTool, r.ctrl.IsCmdPaletteOpen(), innerW, btnH)
			if r.cmdClick.Hovered() {
				hoveredTip, hoveredY = cmdRailTool.tooltip, max(0, totalH-btnH)
			}
			return d
		}),
	)

	if hoveredTip != "" {
		r.drawHoverTooltip(gtx, th, hoveredTip, railW+gtx.Dp(unit.Dp(4)), hoveredY, btnH, totalH)
	}

	return layout.Dimensions{Size: image.Pt(railW, totalH)}
}

func (r *ToolRail) drawHoverTooltip(gtx layout.Context, th *theme.Theme, text string, x, y, btnH, totalH int) {
	macro := op.Record(gtx.Ops)
	tgtx := gtx
	tgtx.Constraints.Min = image.Point{}
	tgtx.Constraints.Max = image.Pt(gtx.Dp(unit.Dp(360)), gtx.Dp(unit.Dp(28)))
	dims := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(tgtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, text)
		lbl.TextSize = unit.Sp(12)
		lbl.Font.Weight = font.Medium
		lbl.Color = th.Pal.TextPrimary
		lbl.MaxLines = 1
		return lbl.Layout(gtx)
	})
	call := macro.Stop()

	tipY := y + (btnH-dims.Size.Y)/2
	if tipY < 4 {
		tipY = 4
	}
	if tipY+dims.Size.Y > totalH-4 {
		tipY = max(4, totalH-dims.Size.Y-4)
	}

	deferMacro := op.Record(gtx.Ops)
	st := op.Offset(image.Pt(x, tipY)).Push(gtx.Ops)
	rect := image.Rect(0, 0, dims.Size.X, dims.Size.Y)
	rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
	paint.FillShape(gtx.Ops, th.Pal.BgElevated, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	st.Pop()
	op.Defer(gtx.Ops, deferMacro.Stop())
}

func (r *ToolRail) isToolActive(id, activeTool string) bool {
	if r.ctrl == nil {
		return false
	}
	switch id {
	case "section":
		return r.ctrl.SliceActive
	case "fly":
		return r.ctrl.LiveFlyActive
	case "bugs":
		exp, tab := r.ctrl.BottomDrawerState()
		return exp && tab == app.DrawerTabProblems
	case "comment":
		exp, tab := r.ctrl.BottomDrawerState()
		return exp && tab == app.DrawerTabGitComments
	default:
		return activeTool == id
	}
}

func (r *ToolRail) layoutToolButton(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, spec railToolSpec, active bool, w, h int) layout.Dimensions {
	if clk.Clicked(gtx) && r.ctrl != nil {
		r.ctrl.SetRailTool(spec.id)
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		rect := image.Rect(0, 0, w, h)
		hovered := clk.Hovered()
		if active {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
			barW := gtx.Dp(unit.Dp(2))
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(barW, h)}.Op())
		} else if hovered {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}

		// Nullpunkt Signal Orange: ~75% alpha at rest, 100% vivid on active or hover.
		iconCol := th.Pal.AccentPrimary
		if !active && !hovered {
			iconCol.A = 191
		}

		iconPx := float32(gtx.Dp(unit.Dp(18)))
		xOff := (float32(w) - iconPx) * 0.5
		yOff := (float32(h) - iconPx) * 0.5
		strokeW := max(float32(1.35), iconPx*(1.75/24.0))

		st := op.Affine(f32.Affine2D{}.Offset(f32.Pt(xOff, yOff))).Push(gtx.Ops)
		drawRailToolIcon(gtx.Ops, spec.id, iconPx, strokeW, iconCol)
		st.Pop()

		return layout.Dimensions{Size: image.Pt(w, h)}
	})
}

// drawRailToolIcon renders crisp native Gio vector paths matching assets/icons/tools/*.svg
// in a 24x24 viewBox scaled to sizePx.
func drawRailToolIcon(ops *op.Ops, id string, sizePx, strokeW float32, col color.NRGBA) {
	s := sizePx / 24.0
	pt := func(x, y float32) f32.Point {
		return f32.Pt(x*s, y*s)
	}
	strokePath := func(build func(p *clip.Path)) {
		var p clip.Path
		p.Begin(ops)
		build(&p)
		paint.FillShape(ops, col, clip.Stroke{
			Path:  p.End(),
			Width: strokeW,
		}.Op())
	}

	switch id {
	case "select":
		strokePath(func(p *clip.Path) {
			p.MoveTo(pt(5, 3))
			p.LineTo(pt(5, 19))
			p.LineTo(pt(9.5, 14.5))
			p.LineTo(pt(13.5, 21))
			p.LineTo(pt(16, 19.5))
			p.LineTo(pt(12, 13))
			p.LineTo(pt(18.5, 13))
			p.Close()
		})
	case "move":
		strokePath(func(p *clip.Path) {
			p.MoveTo(pt(12, 3))
			p.LineTo(pt(12, 21))
			p.MoveTo(pt(3, 12))
			p.LineTo(pt(21, 12))
			p.MoveTo(pt(9, 6))
			p.LineTo(pt(12, 3))
			p.LineTo(pt(15, 6))
			p.MoveTo(pt(9, 18))
			p.LineTo(pt(12, 21))
			p.LineTo(pt(15, 18))
			p.MoveTo(pt(6, 9))
			p.LineTo(pt(3, 12))
			p.LineTo(pt(6, 15))
			p.MoveTo(pt(18, 9))
			p.LineTo(pt(21, 12))
			p.LineTo(pt(18, 15))
		})
	case "scale":
		strokePath(func(p *clip.Path) {
			p.MoveTo(pt(4, 12))
			p.LineTo(pt(12, 12))
			p.LineTo(pt(12, 20))
			p.LineTo(pt(4, 20))
			p.Close()
			p.MoveTo(pt(14, 4))
			p.LineTo(pt(20, 4))
			p.LineTo(pt(20, 10))
			p.MoveTo(pt(20, 4))
			p.LineTo(pt(12, 12))
			p.MoveTo(pt(4, 9))
			p.LineTo(pt(4, 4))
			p.LineTo(pt(9, 4))
			p.MoveTo(pt(15, 20))
			p.LineTo(pt(20, 20))
			p.LineTo(pt(20, 15))
		})
	case "rotate":
		strokePath(func(p *clip.Path) {
			const steps = 20
			cx, cy, r := float32(12), float32(12), float32(7.5)
			startDeg := 0.0
			endDeg := 270.0
			for i := 0; i <= steps; i++ {
				ang := (startDeg + (endDeg-startDeg)*float64(i)/float64(steps)) * math.Pi / 180.0
				px := cx + r*float32(math.Cos(ang))
				py := cy + r*float32(math.Sin(ang))
				if i == 0 {
					p.MoveTo(pt(px, py))
				} else {
					p.LineTo(pt(px, py))
				}
			}
			p.MoveTo(pt(12, 2))
			p.LineTo(pt(16, 4.5))
			p.LineTo(pt(12, 7))
		})
		// Center pivot square
		dotMin := image.Pt(int(math.Round(float64(10.8*s))), int(math.Round(float64(10.8*s))))
		dotMax := image.Pt(int(math.Round(float64(13.2*s))), int(math.Round(float64(13.2*s))))
		if dotMax.X <= dotMin.X {
			dotMax.X = dotMin.X + 2
		}
		if dotMax.Y <= dotMin.Y {
			dotMax.Y = dotMin.Y + 2
		}
		paint.FillShape(ops, col, clip.Rect{Min: dotMin, Max: dotMax}.Op())
	case "measure":
		strokePath(func(p *clip.Path) {
			p.MoveTo(pt(4, 16))
			p.LineTo(pt(16, 4))
			p.LineTo(pt(20, 8))
			p.LineTo(pt(8, 20))
			p.Close()
			p.MoveTo(pt(13, 7))
			p.LineTo(pt(15, 9))
			p.MoveTo(pt(10, 10))
			p.LineTo(pt(12, 12))
			p.MoveTo(pt(7, 13))
			p.LineTo(pt(9, 15))
		})
	case "section":
		strokePath(func(p *clip.Path) {
			p.MoveTo(pt(2, 12))
			p.LineTo(pt(22, 12))
			p.MoveTo(pt(6, 8))
			p.LineTo(pt(6, 4))
			p.LineTo(pt(18, 4))
			p.LineTo(pt(18, 8))
			p.MoveTo(pt(6, 16))
			p.LineTo(pt(6, 20))
			p.LineTo(pt(18, 20))
			p.LineTo(pt(18, 16))
			p.MoveTo(pt(9, 16))
			p.LineTo(pt(12, 20))
			p.MoveTo(pt(13, 16))
			p.LineTo(pt(16, 20))
		})
	case "comment":
		strokePath(func(p *clip.Path) {
			p.MoveTo(pt(4, 4))
			p.LineTo(pt(20, 4))
			p.LineTo(pt(20, 16))
			p.LineTo(pt(10, 16))
			p.LineTo(pt(6, 20))
			p.LineTo(pt(6, 16))
			p.LineTo(pt(4, 16))
			p.Close()
			p.MoveTo(pt(8, 8.5))
			p.LineTo(pt(16, 8.5))
			p.MoveTo(pt(8, 12))
			p.LineTo(pt(13, 12))
		})
	case "bugs":
		strokePath(func(p *clip.Path) {
			p.MoveTo(pt(4, 4))
			p.LineTo(pt(20, 4))
			p.LineTo(pt(20, 20))
			p.LineTo(pt(4, 20))
			p.Close()
			p.MoveTo(pt(8, 12.5))
			p.LineTo(pt(11, 15.5))
			p.LineTo(pt(16.5, 9))
		})
	case "fly":
		strokePath(func(p *clip.Path) {
			p.MoveTo(pt(20, 4))
			p.LineTo(pt(4, 11))
			p.LineTo(pt(10.5, 13.5))
			p.LineTo(pt(13, 20))
			p.Close()
			p.MoveTo(pt(10.5, 13.5))
			p.LineTo(pt(15, 9))
		})
	case "cmd":
		strokePath(func(p *clip.Path) {
			const steps = 24
			cx, cy, r := float32(10.5), float32(10.5), float32(6.5)
			for i := 0; i <= steps; i++ {
				ang := float64(i) * 2.0 * math.Pi / float64(steps)
				px := cx + r*float32(math.Cos(ang))
				py := cy + r*float32(math.Sin(ang))
				if i == 0 {
					p.MoveTo(pt(px, py))
				} else {
					p.LineTo(pt(px, py))
				}
			}
			p.Close()
			p.MoveTo(pt(15.5, 15.5))
			p.LineTo(pt(20.5, 20.5))
		})
	}
}

func railDivider(gtx layout.Context, th *theme.Theme, w int) layout.Dimensions {
	h := gtx.Dp(unit.Dp(5))
	y := h / 2
	pad := gtx.Dp(unit.Dp(6))
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(pad, y),
		Max: image.Pt(max(pad+1, w-pad), y+1),
	}.Op())
	return layout.Dimensions{Size: image.Pt(w, h)}
}
