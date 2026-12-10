// Package charts renders pkg/plot.PlotSpec interactively on the GPU using
// Gio's native vector clip.Path / clip.Stroke primitives.
package charts

import (
	"image"
	"image/color"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/plot"
)

// Layout renders spec into the available Gio constraints using GPU vector paths.
func Layout(gtx layout.Context, th *theme.Theme, spec plot.PlotSpec) layout.Dimensions {
	sz := gtx.Constraints.Max
	if sz.X < 40 || sz.Y < 40 {
		return layout.Dimensions{Size: sz}
	}
	spec.Width = sz.X
	spec.Height = sz.Y
	lay := plot.ComputeLayout(spec)
	r := lay.PlotRect

	// Background & plot canvas
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: sz}.Op())
	plotBox := image.Rect(int(r.X0), int(r.Y0), int(r.X1), int(r.Y1))
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect(plotBox).Op())

	// Gridlines (1px physical hairlines)
	for _, xt := range lay.XTicks {
		px := int(lay.MapX(xt, spec.XAxis))
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
			Min: image.Pt(px, int(r.Y0)), Max: image.Pt(px+1, int(r.Y1)),
		}.Op())
	}
	for _, yt := range lay.YTicks {
		py := int(lay.MapY(yt, spec.YAxis))
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
			Min: image.Pt(int(r.X0), py), Max: image.Pt(int(r.X1), py+1),
		}.Op())
	}

	// Marching-squares contours
	for _, cl := range lay.Contours {
		var p clip.Path
		p.Begin(gtx.Ops)
		for _, seg := range cl.Segments {
			x0, y0 := float32(lay.MapX(seg[0].X, spec.XAxis)), float32(lay.MapY(seg[0].Y, spec.YAxis))
			x1, y1 := float32(lay.MapX(seg[1].X, spec.XAxis)), float32(lay.MapY(seg[1].Y, spec.YAxis))
			p.MoveTo(f32.Pt(x0, y0))
			p.LineTo(f32.Pt(x1, y1))
		}
		paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: p.End(), Width: 1.3}.Op())
	}

	// Series curves
	palette := []color.NRGBA{th.Pal.AccentPrimary, th.Pal.SelectionCAD, th.Pal.StatusNominal, th.Pal.AIGhostAccent}
	for si, s := range spec.Series {
		n := min(len(s.X), len(s.Y))
		if n == 0 {
			continue
		}
		col := palette[si%len(palette)]
		if s.Color.A != 0 {
			col = color.NRGBA{R: s.Color.R, G: s.Color.G, B: s.Color.B, A: s.Color.A}
		}
		if !s.Points && n >= 2 {
			var p clip.Path
			p.Begin(gtx.Ops)
			for i := 0; i < n; i++ {
				pt := f32.Pt(float32(lay.MapX(s.X[i], spec.XAxis)), float32(lay.MapY(s.Y[i], spec.YAxis)))
				if i == 0 {
					p.MoveTo(pt)
				} else {
					p.LineTo(pt)
				}
			}
			paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: 1.8}.Op())
		} else {
			for i := 0; i < n; i++ {
				cx := int(lay.MapX(s.X[i], spec.XAxis))
				cy := int(lay.MapY(s.Y[i], spec.YAxis))
				paint.FillShape(gtx.Ops, col, clip.Rect{
					Min: image.Pt(cx-3, cy-3), Max: image.Pt(cx+3, cy+3),
				}.Op())
			}
		}
	}

	// Title overlay
	if spec.Title != "" {
		layout.Inset{Left: unit.Dp(8), Top: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, spec.Title)
			lbl.TextSize = unit.Sp(11)
			lbl.Color = th.Pal.TextPrimary
			return lbl.Layout(gtx)
		})
	}
	return layout.Dimensions{Size: sz}
}
