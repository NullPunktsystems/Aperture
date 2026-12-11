package panels

import (
	"image"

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
// crisp Signal Orange active indicators and floating plain-English hover tooltips.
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
		if active {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
			barW := gtx.Dp(unit.Dp(2))
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(barW, h)}.Op())
		} else if clk.Hovered() {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}

		macro := op.Record(gtx.Ops)
		lbl := material.Body2(th.Mat, spec.label)
		lbl.TextSize = unit.Sp(12)
		lbl.Font.Typeface = font.Typeface("monospace")
		lbl.MaxLines = 1
		if active {
			lbl.Color = th.Pal.AccentPrimary
			lbl.Font.Weight = font.Bold
		} else {
			lbl.Color = th.Pal.TextSecondary
			lbl.Font.Weight = font.SemiBold
		}
		cgtx := gtx
		cgtx.Constraints.Min = image.Point{}
		cgtx.Constraints.Max = image.Pt(w, h)
		dims := lbl.Layout(cgtx)
		call := macro.Stop()

		xOff := max(0, (w-dims.Size.X)/2)
		yOff := max(0, (h-dims.Size.Y)/2)
		st := op.Offset(image.Pt(xOff, yOff)).Push(gtx.Ops)
		call.Add(gtx.Ops)
		st.Pop()
		return layout.Dimensions{Size: image.Pt(w, h)}
	})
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
