package panels

import (
	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
)

func compactCheckbox(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, checked bool, onToggle func()) layout.Dimensions {
	if clk != nil {
		for clk.Clicked(gtx) {
			if onToggle != nil {
				onToggle()
			}
		}
	}
	boxSz := gtx.Dp(unit.Dp(15))
	h := gtx.Dp(unit.Dp(26))
	draw := func(gtx layout.Context) layout.Dimensions {
		cgtx := gtx
		cgtx.Constraints.Min.Y = h
		return layout.W.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
			gtx.Constraints.Min = image.Point{}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					rect := image.Rect(0, 0, boxSz, boxSz)
					if checked {
						paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect(rect).Op())
						paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
						var ck clip.Path
						ck.Begin(gtx.Ops)
						s := float32(boxSz)
						ck.MoveTo(f32.Pt(s*0.18, s*0.52))
						ck.LineTo(f32.Pt(s*0.42, s*0.76))
						ck.LineTo(f32.Pt(s*0.84, s*0.26))
						paint.FillShape(gtx.Ops, color.NRGBA{R: 255, G: 255, B: 255, A: 255}, clip.Stroke{Path: ck.End(), Width: 1.8}.Op())
					} else {
						paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(rect).Op())
						paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
					}
					return layout.Dimensions{Size: rect.Max}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, label)
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						if checked {
							lbl.Color = th.Pal.TextPrimary
						}
						return lbl.Layout(gtx)
					})
				}),
			)
		})
	}
	if clk == nil {
		return draw(gtx)
	}
	return clk.Layout(gtx, draw)
}

func clampInt(v, lo, hi int) int {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
