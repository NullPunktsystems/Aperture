// Package charts renders pkg/plot.PlotSpec interactively on the GPU using
// Gio's native vector clip.Path / clip.Stroke primitives.
package charts

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"gioui.org/f32"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/plot"
)

// Layout renders spec into the available Gio constraints without interactive state.
// Use LayoutInteractive with a retained *State for hover crosshairs, tooltips, and click-to-pin.
func Layout(gtx layout.Context, th *theme.Theme, spec plot.PlotSpec) layout.Dimensions {
	return LayoutInteractive(gtx, th, nil, spec)
}

// LayoutInteractive renders spec into the available Gio constraints using GPU vector paths,
// with numeric X/Y tick labels, axis titles with units, subtle plot border, series legend,
// strict clip.Rect around curves/points, and hover/click-to-pin inspection when state != nil.
func LayoutInteractive(gtx layout.Context, th *theme.Theme, state *State, spec plot.PlotSpec) layout.Dimensions {
	sz := gtx.Constraints.Max
	if sz.X < 60 || sz.Y < 70 {
		return layout.Dimensions{Size: sz}
	}
	headerH := gtx.Dp(unit.Dp(34))
	footerPad := gtx.Dp(unit.Dp(26))
	// Auto-pad Y-axis max (+12% headroom) when not explicitly fixed so peaks never clip at top border
	if spec.YAxis.Min == nil && spec.YAxis.Max == nil && len(spec.Series) > 0 {
		yMin, yMax := math.Inf(1), math.Inf(-1)
		for _, s := range spec.Series {
			for _, y := range s.Y {
				if !math.IsNaN(y) && !math.IsInf(y, 0) {
					if y < yMin {
						yMin = y
					}
					if y > yMax {
						yMax = y
					}
				}
			}
		}
		if !math.IsInf(yMin, 1) && !math.IsInf(yMax, -1) {
			span := yMax - yMin
			if span < 1e-6 {
				span = 1.0
			}
			lo := yMin - 0.05*span
			hi := yMax + 0.12*span
			spec.YAxis.Min = &lo
			spec.YAxis.Max = &hi
		}
	}
	spec.Width = sz.X
	spec.Height = max(40, sz.Y-headerH-footerPad)
	lay := plot.ComputeLayout(spec)
	r := lay.PlotRect

	// Background & plot canvas (offset down by headerH so title & Y-axis label never collide)
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: sz}.Op())
	plotBox := image.Rect(int(r.X0), int(r.Y0)+headerH, int(r.X1), int(r.Y1)+headerH)
	if plotBox.Dx() < 10 || plotBox.Dy() < 10 {
		return layout.Dimensions{Size: sz}
	}
	paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect(plotBox).Op())

	mapY := func(v float64) float64 {
		return lay.MapY(v, spec.YAxis) + float64(headerH)
	}

	// Gridlines (1px physical hairlines) inside plotBox
	for _, xt := range lay.XTicks {
		px := int(lay.MapX(xt, spec.XAxis))
		if px >= plotBox.Min.X && px <= plotBox.Max.X {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
				Min: image.Pt(px, plotBox.Min.Y), Max: image.Pt(px+1, plotBox.Max.Y),
			}.Op())
		}
	}
	for _, yt := range lay.YTicks {
		py := int(mapY(yt))
		if py >= plotBox.Min.Y && py <= plotBox.Max.Y {
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
				Min: image.Pt(plotBox.Min.X, py), Max: image.Pt(plotBox.Max.X, py+1),
			}.Op())
		}
	}

	// Highlight zero axes when 0 falls strictly within the plot range (crucial for s-plane & V-n)
	if lay.XMin < 0 && lay.XMax > 0 {
		px0 := int(lay.MapX(0, spec.XAxis))
		if px0 > plotBox.Min.X && px0 < plotBox.Max.X {
			col := th.Pal.BorderStrong
			if spec.Kind == plot.KindSPlane {
				col = th.Pal.StatusCritical
			}
			paint.FillShape(gtx.Ops, col, clip.Rect{
				Min: image.Pt(px0, plotBox.Min.Y), Max: image.Pt(px0+1, plotBox.Max.Y),
			}.Op())
		}
	}
	if lay.YMin < 0 && lay.YMax > 0 {
		py0 := int(mapY(0))
		if py0 > plotBox.Min.Y && py0 < plotBox.Max.Y {
			paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{
				Min: image.Pt(plotBox.Min.X, py0), Max: image.Pt(plotBox.Max.X, py0+1),
			}.Op())
		}
	}

	// Strict clipping around all contours, series curves, and data points
	// High-contrast 6-color engineering palette so multi-series charts never reuse identical hues
	palette := []color.NRGBA{
		th.Pal.AccentPrimary,
		{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF}, // Amber
		th.Pal.StatusNominal,
		{R: 0xC0, G: 0x84, B: 0xFC, A: 0xFF}, // Violet
		th.Pal.StatusCritical,
		{R: 0x14, G: 0xB8, B: 0xA6, A: 0xFF}, // Teal
	}
	plotClip := clip.Rect(plotBox).Push(gtx.Ops)

	// Marching-squares contours
	for _, cl := range lay.Contours {
		var p clip.Path
		p.Begin(gtx.Ops)
		for _, seg := range cl.Segments {
			x0, y0 := float32(lay.MapX(seg[0].X, spec.XAxis)), float32(mapY(seg[0].Y))
			x1, y1 := float32(lay.MapX(seg[1].X, spec.XAxis)), float32(mapY(seg[1].Y))
			p.MoveTo(f32.Pt(x0, y0))
			p.LineTo(f32.Pt(x1, y1))
		}
		paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: p.End(), Width: 1.3}.Op())
	}

	// Series curves & points
	for si, s := range spec.Series {
		n := min(len(s.X), len(s.Y))
		if n == 0 {
			continue
		}
		col := seriesColor(s, si, palette)
		if !s.Points && n >= 2 {
			var p clip.Path
			p.Begin(gtx.Ops)
			started := false
			hasSeg := false
			for i := 0; i < n; i++ {
				if !isFinite(s.X[i]) || !isFinite(s.Y[i]) {
					started = false
					continue
				}
				pt := f32.Pt(float32(lay.MapX(s.X[i], spec.XAxis)), float32(mapY(s.Y[i])))
				if !started {
					p.MoveTo(pt)
					started = true
				} else {
					p.LineTo(pt)
					hasSeg = true
				}
			}
			if hasSeg {
				paint.FillShape(gtx.Ops, col, clip.Stroke{Path: p.End(), Width: 1.8}.Op())
			} else {
				_ = p.End()
			}
		} else {
			for i := 0; i < n; i++ {
				if !isFinite(s.X[i]) || !isFinite(s.Y[i]) {
					continue
				}
				cx := int(lay.MapX(s.X[i], spec.XAxis))
				cy := int(mapY(s.Y[i]))
				if spec.Kind == plot.KindSPlane {
					// Draw crisp 'X' pole marker for s-plane
					var xp clip.Path
					xp.Begin(gtx.Ops)
					xp.MoveTo(f32.Pt(float32(cx-4), float32(cy-4)))
					xp.LineTo(f32.Pt(float32(cx+4), float32(cy+4)))
					xp.MoveTo(f32.Pt(float32(cx+4), float32(cy-4)))
					xp.LineTo(f32.Pt(float32(cx-4), float32(cy+4)))
					paint.FillShape(gtx.Ops, col, clip.Stroke{Path: xp.End(), Width: 1.8}.Op())
				} else {
					paint.FillShape(gtx.Ops, col, clip.Rect{
						Min: image.Pt(cx-3, cy-3), Max: image.Pt(cx+3, cy+3),
					}.Op())
				}
			}
		}
	}
	plotClip.Pop()

	// Subtle 1px plot border around plotBox
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Min: image.Pt(plotBox.Min.X, plotBox.Min.Y), Max: image.Pt(plotBox.Max.X, plotBox.Min.Y+1)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Min: image.Pt(plotBox.Min.X, plotBox.Max.Y-1), Max: image.Pt(plotBox.Max.X, plotBox.Max.Y)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Min: image.Pt(plotBox.Min.X, plotBox.Min.Y), Max: image.Pt(plotBox.Min.X+1, plotBox.Max.Y)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{Min: image.Pt(plotBox.Max.X-1, plotBox.Min.Y), Max: image.Pt(plotBox.Max.X, plotBox.Max.Y)}.Op())

	// Numeric or custom-labeled X-axis tick marks & labels
	lastTickX := -1000
	minTickGapX := 38
	if len(spec.XAxis.TickLabels) > 0 {
		minTickGapX = 20
	}
	for _, xt := range lay.XTicks {
		px := int(lay.MapX(xt, spec.XAxis))
		if px < plotBox.Min.X || px > plotBox.Max.X {
			continue
		}
		paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{
			Min: image.Pt(px, plotBox.Max.Y), Max: image.Pt(px+1, plotBox.Max.Y+4),
		}.Op())
		if px-lastTickX < minTickGapX {
			continue
		}
		lastTickX = px
		txt := fmt.Sprintf("%.3g", xt)
		if len(spec.XAxis.TickLabels) > 0 {
			idx := int(math.Round(xt))
			if idx >= 0 && idx < len(spec.XAxis.TickLabels) {
				txt = spec.XAxis.TickLabels[idx]
			}
		}
		tx := px - len(txt)*3
		if tx > sz.X-len(txt)*6-4 {
			tx = sz.X - len(txt)*6 - 4
		}
		drawTextAt(gtx, th, txt, tx, plotBox.Max.Y+4, unit.Sp(9), th.Pal.TextSecondary)
	}

	// Numeric or custom-labeled Y-axis tick marks & labels
	lastTickY := -1000
	for _, yt := range lay.YTicks {
		py := int(mapY(yt))
		if py < plotBox.Min.Y || py > plotBox.Max.Y {
			continue
		}
		paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Rect{
			Min: image.Pt(plotBox.Min.X-4, py), Max: image.Pt(plotBox.Min.X, py+1),
		}.Op())
		if lastTickY != -1000 && absInt(py-lastTickY) < 12 {
			continue
		}
		lastTickY = py
		txt := fmt.Sprintf("%.3g", yt)
		if len(spec.YAxis.TickLabels) > 0 {
			idx := int(math.Round(yt))
			if idx >= 0 && idx < len(spec.YAxis.TickLabels) {
				txt = spec.YAxis.TickLabels[idx]
			}
		}
		drawTextAt(gtx, th, txt, max(4, plotBox.Min.X-46), py-6, unit.Sp(9), th.Pal.TextSecondary)
	}

	// X-axis title with units (centered cleanly below X ticks with generous separation)
	if xTitle := formatAxisTitle(spec.XAxis); xTitle != "" {
		tx := plotBox.Min.X + plotBox.Dx()/2 - len(xTitle)*3
		ty := min(sz.Y-14, plotBox.Max.Y+20)
		drawTextAt(gtx, th, xTitle, max(4, tx), ty, unit.Sp(10), th.Pal.TextSecondary)
	}

	// Y-axis title with units cleanly in row 2 of the top header band (left side)
	if yTitle := formatAxisTitle(spec.YAxis); yTitle != "" {
		drawTextAt(gtx, th, yTitle, 6, max(18, headerH-13), unit.Sp(9), th.Pal.TextSecondary)
	}

	// Chart Title cleanly in row 1 of the top header band (aligned with plotBox left)
	if spec.Title != "" {
		drawTextAt(gtx, th, spec.Title, max(8, plotBox.Min.X), 3, unit.Sp(11), th.Pal.TextPrimary)
	}

	// Series color legend rendered horizontally in the dedicated top-right header band
	// (never collides with curves, never overlaps vertically, dynamically measured to avoid truncation)
	if len(spec.Series) > 0 && plotBox.Dx() > 120 {
		type legItem struct {
			name string
			col  color.NRGBA
			w    int
		}
		var items []legItem
		for si, s := range spec.Series {
			if s.Name == "" {
				continue
			}
			// Measure exact text width via op.Record
			mGtx := gtx
			mGtx.Constraints.Min = image.Point{}
			mGtx.Constraints.Max = image.Pt(400, 20)
			rec := op.Record(mGtx.Ops)
			lbl := material.Body2(th.Mat, s.Name)
			lbl.TextSize = unit.Sp(9)
			lbl.MaxLines = 1
			dims := lbl.Layout(mGtx)
			_ = rec.Stop()
			items = append(items, legItem{
				name: s.Name,
				col:  seriesColor(s, si, palette),
				w:    dims.Size.X + 18,
			})
		}
		// Place right-to-left on row 2 of header (y = headerH - 14) so it never collides with title or plot curves
		curX := plotBox.Max.X
		legY := max(18, headerH-14)
		minX := plotBox.Min.X + 72
		for i := len(items) - 1; i >= 0; i-- {
			it := items[i]
			xStart := curX - it.w
			if xStart < minX && i < len(items)-1 {
				break
			}
			if xStart < plotBox.Min.X {
				xStart = plotBox.Min.X
			}
			paint.FillShape(gtx.Ops, it.col, clip.Rect{
				Min: image.Pt(xStart, legY+4), Max: image.Pt(xStart+10, legY+7),
			}.Op())
			drawTextAt(gtx, th, it.name, xStart+13, legY, unit.Sp(9), th.Pal.TextPrimary)
			curX = xStart - 10
		}
	}

	// Interactive hover crosshair, snapped markers, click-to-pin reticle, and tooltip card
	if state != nil {
		hoverSnap, pinSnap, hovering, pinned := processChartPointerEvents(
			gtx, state, spec, lay, headerH, plotBox, palette,
		)
		drawInteractiveOverlay(gtx, th, spec, plotBox, hoverSnap, pinSnap, hovering, pinned)
	}

	return layout.Dimensions{Size: sz}
}

func seriesColor(s plot.SeriesData, si int, palette []color.NRGBA) color.NRGBA {
	if s.Color.A != 0 {
		return color.NRGBA{R: s.Color.R, G: s.Color.G, B: s.Color.B, A: s.Color.A}
	}
	return palette[si%len(palette)]
}

func formatAxisTitle(a plot.AxisSpec) string {
	if a.Label == "" {
		return ""
	}
	if a.Unit != "" {
		return fmt.Sprintf("%s (%s)", a.Label, a.Unit)
	}
	return a.Label
}

func drawTextAt(gtx layout.Context, th *theme.Theme, s string, x, y int, size unit.Sp, col color.NRGBA) {
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	stack := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	cgtx.Constraints.Max = image.Pt(max(1, gtx.Constraints.Max.X-x), max(1, gtx.Constraints.Max.Y-y))
	lbl := material.Body2(th.Mat, s)
	lbl.TextSize = size
	lbl.Color = col
	lbl.MaxLines = 1
	lbl.Layout(cgtx)
	stack.Pop()
}

func absInt(v int) int {
	if v < 0 {
		return -v
	}
	return v
}
