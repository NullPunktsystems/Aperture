// Package components provides Aperture's modern industrial CAD/CAE UI component kit:
// elevated rounded cards, KPI metric tile grids, cohesive segmented controls,
// smooth draggable sliders, aligned multi-column data tables, and semantic badges.
package components

import (
	"image"
	"image/color"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/cinderflaer/aperture/internal/ui/theme"
)

// Tone identifies semantic badge / KPI pill colors.
type Tone uint8

const (
	ToneNeutral Tone = iota
	ToneAccent
	ToneNominal
	ToneCaution
	ToneCritical
	TonePurple
)

// ToneColors returns (background, foreground) colors for a semantic tone.
func ToneColors(th *theme.Theme, tone Tone) (color.NRGBA, color.NRGBA) {
	switch tone {
	case ToneAccent:
		return withAlpha(th.Pal.AccentPrimary, 48), th.Pal.AccentPrimary
	case ToneNominal:
		return withAlpha(th.Pal.StatusNominal, 44), th.Pal.StatusNominal
	case ToneCaution:
		return withAlpha(th.Pal.StatusCaution, 48), th.Pal.StatusCaution
	case ToneCritical:
		return withAlpha(th.Pal.StatusCritical, 48), th.Pal.StatusCritical
	case TonePurple:
		return withAlpha(th.Pal.AIGhostAccent, 48), th.Pal.AIGhostAccent
	default:
		return th.Pal.BgElevated, th.Pal.TextSecondary
	}
}

func withAlpha(c color.NRGBA, a uint8) color.NRGBA {
	c.A = a
	return c
}

// Card renders an elevated rounded container with a subtle 1px border, generous
// internal padding, and an optional crisp bold section title.
func Card(gtx layout.Context, th *theme.Theme, title string, body layout.Widget) layout.Dimensions {
	bg := color.NRGBA{R: 0x2A, G: 0x2F, B: 0x37, A: 0xFF}
	border := th.Pal.BorderSubtle
	if !th.Dark {
		bg = th.Pal.BgElevated
	}
	r := gtx.Dp(unit.Dp(8))

	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(12)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		if title == "" {
			return body(gtx)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, title)
				lbl.TextSize = unit.Sp(13.5)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return layout.Inset{Bottom: unit.Dp(10)}.Layout(gtx, lbl.Layout)
			}),
			layout.Rigid(body),
		)
	})
	call := macro.Stop()

	rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Min.X), dims.Size.Y)
	rr := clip.UniformRRect(rect, r)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: rect.Max}
}

// Badge renders a compact semantic pill tag (e.g. PASS, STEALTH, 1ST-SHOT, BLOCK).
func Badge(gtx layout.Context, th *theme.Theme, text string, tone Tone) layout.Dimensions {
	bg, fg := ToneColors(th, tone)
	r := gtx.Dp(unit.Dp(4))

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(7), Right: unit.Dp(7), Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		lbl := material.Body2(th.Mat, text)
		lbl.TextSize = unit.Sp(12)
		lbl.Font.Weight = font.SemiBold
		lbl.Color = fg
		return lbl.Layout(gtx)
	})
	call := macro.Stop()

	rect := image.Rect(0, 0, dims.Size.X, dims.Size.Y)
	paint.FillShape(gtx.Ops, bg, clip.UniformRRect(rect, r).Op(gtx.Ops))
	call.Add(gtx.Ops)
	return dims
}

// KPI describes a single high-contrast metric tile.
type KPI struct {
	Label string
	Value string
	Badge string
	Tone  Tone
}

// KPIGrid renders a responsive multi-column grid of crisp KPI metric tiles.
func KPIGrid(gtx layout.Context, th *theme.Theme, cols int, metrics []KPI) layout.Dimensions {
	if cols < 1 {
		cols = 2
	}
	if len(metrics) == 0 {
		return layout.Dimensions{}
	}
	gap := unit.Dp(6)
	var rows []layout.FlexChild
	for i := 0; i < len(metrics); i += cols {
		start := i
		end := min(i+cols, len(metrics))
		rows = append(rows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			var rowItems []layout.FlexChild
			for j := start; j < end; j++ {
				m := metrics[j]
				isLast := j == end-1
				rowItems = append(rowItems, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					rightPad := gap
					if isLast {
						rightPad = 0
					}
					return layout.Inset{Right: rightPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return kpiTile(gtx, th, m)
					})
				}))
			}
			// Pad incomplete final row so tiles keep uniform width
			for pad := end - start; pad < cols; pad++ {
				rowItems = append(rowItems, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return layout.Dimensions{}
				}))
			}
			bottomPad := gap
			if end >= len(metrics) {
				bottomPad = 0
			}
			return layout.Inset{Bottom: bottomPad}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal}.Layout(gtx, rowItems...)
			})
		}))
	}
	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
}

func kpiTile(gtx layout.Context, th *theme.Theme, m KPI) layout.Dimensions {
	bg := color.NRGBA{R: 0x20, G: 0x24, B: 0x2B, A: 0xFF}
	border := th.Pal.BorderSubtle
	if !th.Dark {
		bg = th.Pal.BgPanel
	}
	r := gtx.Dp(unit.Dp(6))

	macro := op.Record(gtx.Ops)
	dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, m.Label)
						lbl.TextSize = unit.Sp(12)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						if m.Badge == "" {
							return layout.Dimensions{}
						}
						return Badge(gtx, th, m.Badge, m.Tone)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				val := material.Body1(th.Mat, m.Value)
				val.TextSize = unit.Sp(14)
				val.Font.Weight = font.Bold
				val.MaxLines = 1
				val.Color = th.Pal.TextPrimary
				return layout.Inset{Top: unit.Dp(4)}.Layout(gtx, val.Layout)
			}),
		)
	})
	call := macro.Stop()

	rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
	rr := clip.UniformRRect(rect, r)
	paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: rect.Max}
}

// SegmentedControl renders a single cohesive rounded pill track containing
// mutually-exclusive options with an elevated active thumb.
func SegmentedControl(gtx layout.Context, th *theme.Theme, labels []string, activeIdx int, clicks []widget.Clickable, onSelect func(int)) layout.Dimensions {
	trackBg := color.NRGBA{R: 0x1B, G: 0x1F, B: 0x25, A: 0xFF}
	thumbBg := color.NRGBA{R: 0x3A, G: 0x41, B: 0x4E, A: 0xFF}
	border := th.Pal.BorderSubtle
	if !th.Dark {
		trackBg = th.Pal.BgHeader
		thumbBg = th.Pal.AccentPrimary
	}
	r := gtx.Dp(unit.Dp(6))

	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(labels))
		for i, text := range labels {
			idx := i
			lblText := text
			if idx >= len(clicks) {
				break
			}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				for clicks[idx].Clicked(gtx) {
					if onSelect != nil {
						onSelect(idx)
					}
				}
				return clicks[idx].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					isActive := idx == activeIdx
					innerMacro := op.Record(gtx.Ops)
					innerDims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, lblText)
						lbl.TextSize = unit.Sp(12.5)
						lbl.MaxLines = 1
						if isActive {
							lbl.Font.Weight = font.SemiBold
							lbl.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
						} else {
							lbl.Color = th.Pal.TextSecondary
						}
						return lbl.Layout(gtx)
					})
					innerCall := innerMacro.Stop()
					if isActive {
						thumbRect := image.Rect(0, 0, innerDims.Size.X, innerDims.Size.Y)
						paint.FillShape(gtx.Ops, thumbBg, clip.UniformRRect(thumbRect, gtx.Dp(unit.Dp(4))).Op(gtx.Ops))
					}
					innerCall.Add(gtx.Ops)
					return innerDims
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	})
	call := macro.Stop()

	rect := image.Rect(0, 0, dims.Size.X, dims.Size.Y)
	rr := clip.UniformRRect(rect, r)
	paint.FillShape(gtx.Ops, trackBg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return dims
}

// SegmentedControlFull renders a full-width cohesive rounded pill track with
// equal-width Flexed(1) segments so panel tab switchers align edge-to-edge.
func SegmentedControlFull(gtx layout.Context, th *theme.Theme, labels []string, activeIdx int, clicks []widget.Clickable, onSelect func(int)) layout.Dimensions {
	trackBg := color.NRGBA{R: 0x1B, G: 0x1F, B: 0x25, A: 0xFF}
	thumbBg := color.NRGBA{R: 0x3A, G: 0x41, B: 0x4E, A: 0xFF}
	border := th.Pal.BorderSubtle
	if !th.Dark {
		trackBg = th.Pal.BgHeader
		thumbBg = th.Pal.AccentPrimary
	}
	r := gtx.Dp(unit.Dp(6))

	macro := op.Record(gtx.Ops)
	dims := layout.UniformInset(unit.Dp(2)).Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.X = gtx.Constraints.Max.X
		children := make([]layout.FlexChild, 0, len(labels))
		for i, text := range labels {
			idx := i
			lblText := text
			if idx >= len(clicks) {
				break
			}
			children = append(children, layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				for clicks[idx].Clicked(gtx) {
					if onSelect != nil {
						onSelect(idx)
					}
				}
				return clicks[idx].Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					isActive := idx == activeIdx
					innerMacro := op.Record(gtx.Ops)
					innerDims := layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, lblText)
							lbl.TextSize = unit.Sp(12.5)
							lbl.MaxLines = 1
							if isActive {
								lbl.Font.Weight = font.SemiBold
								lbl.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
							} else {
								lbl.Color = th.Pal.TextSecondary
							}
							return lbl.Layout(gtx)
						})
					})
					innerCall := innerMacro.Stop()
					segW := max(innerDims.Size.X, gtx.Constraints.Max.X)
					if isActive {
						thumbRect := image.Rect(0, 0, segW, innerDims.Size.Y)
						paint.FillShape(gtx.Ops, thumbBg, clip.UniformRRect(thumbRect, gtx.Dp(unit.Dp(4))).Op(gtx.Ops))
					}
					innerCall.Add(gtx.Ops)
					return layout.Dimensions{Size: image.Pt(segW, innerDims.Size.Y)}
				})
			}))
		}
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, children...)
	})
	call := macro.Stop()

	rect := image.Rect(0, 0, max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)
	rr := clip.UniformRRect(rect, r)
	paint.FillShape(gtx.Ops, trackBg, rr.Op(gtx.Ops))
	paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: rect.Max}
}

// SliderRow renders a smooth draggable material.Slider with a crisp label on the
// left and a formatted numeric value on the right. Returns true when value changed.
func SliderRow(gtx layout.Context, th *theme.Theme, label, valueText string, fl *widget.Float, minVal, maxVal float32) (layout.Dimensions, bool) {
	changed := fl.Update(gtx)
	dims := layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, label)
						lbl.TextSize = unit.Sp(12.5)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						val := material.Body2(th.Mat, valueText)
						val.TextSize = unit.Sp(12.5)
						val.Font.Weight = font.SemiBold
						val.MaxLines = 1
						val.Color = th.Pal.TextPrimary
						return val.Layout(gtx)
					}),
				)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				sl := material.Slider(th.Mat, fl)
				if th.Dark {
					sl.Color = color.NRGBA{R: 0xD8, G: 0xDF, B: 0xE9, A: 0xFF}
				} else {
					sl.Color = th.Pal.AccentPrimary
				}
				return sl.Layout(gtx)
			}),
		)
	})
	// Normalize helper: caller maps fl.Value in [0..1] to [minVal..maxVal] via LerpSlider/UnlerpSlider
	_ = minVal
	_ = maxVal
	return dims, changed
}

// SetSliderNorm sets widget.Float to normalized [0..1] from value in [minVal..maxVal]
// only when the user is not actively dragging it.
func SetSliderNorm(fl *widget.Float, val, minVal, maxVal float64) {
	if fl.Dragging() {
		return
	}
	if maxVal <= minVal {
		fl.Value = 0
		return
	}
	t := (val - minVal) / (maxVal - minVal)
	if t < 0 {
		t = 0
	} else if t > 1 {
		t = 1
	}
	fl.Value = float32(t)
}

// SliderValue maps widget.Float.Value [0..1] back to [minVal..maxVal].
func SliderValue(fl *widget.Float, minVal, maxVal float64) float64 {
	return minVal + float64(fl.Value)*(maxVal-minVal)
}

// TableCell represents one cell in a DataTable. If BadgeTone is non-zero or IsBadge
// is true, it renders as a colored semantic pill.
type TableCell struct {
	Text    string
	IsBadge bool
	Tone    Tone
}

// DataTable renders an aligned multi-column table with subtle alternating row tints.
func DataTable(gtx layout.Context, th *theme.Theme, headers []string, weights []float32, rows [][]TableCell) layout.Dimensions {
	if len(headers) == 0 {
		return layout.Dimensions{}
	}
	if len(weights) != len(headers) {
		weights = make([]float32, len(headers))
		for i := range weights {
			weights[i] = 1
		}
	}
	headerBg := color.NRGBA{R: 0x21, G: 0x25, B: 0x2C, A: 0xFF}
	altBg := color.NRGBA{R: 0x27, G: 0x2C, B: 0x34, A: 0xFF}
	if !th.Dark {
		headerBg = th.Pal.BgHeader
		altBg = th.Pal.BgPanel
	}

	var flexRows []layout.FlexChild
	// Header row
	flexRows = append(flexRows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			cols := make([]layout.FlexChild, len(headers))
			for i, h := range headers {
				txt := h
				cols[i] = layout.Flexed(weights[i], func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, txt)
					lbl.TextSize = unit.Sp(12)
					lbl.Font.Weight = font.SemiBold
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				})
			}
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, cols...)
		})
		call := macro.Stop()
		paint.FillShape(gtx.Ops, headerBg, clip.Rect{Max: image.Pt(max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)}.Op())
		call.Add(gtx.Ops)
		return dims
	}))

	// Data rows
	for rIdx, row := range rows {
		r := row
		even := rIdx%2 == 1
		flexRows = append(flexRows, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			macro := op.Record(gtx.Ops)
			dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8), Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				cols := make([]layout.FlexChild, len(headers))
				for cIdx := range headers {
					var cell TableCell
					if cIdx < len(r) {
						cell = r[cIdx]
					}
					cols[cIdx] = layout.Flexed(weights[cIdx], func(gtx layout.Context) layout.Dimensions {
						if cell.IsBadge {
							return Badge(gtx, th, cell.Text, cell.Tone)
						}
						lbl := material.Body2(th.Mat, cell.Text)
						lbl.TextSize = unit.Sp(12.5)
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					})
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, cols...)
			})
			call := macro.Stop()
			if even {
				paint.FillShape(gtx.Ops, altBg, clip.Rect{Max: image.Pt(max(dims.Size.X, gtx.Constraints.Max.X), dims.Size.Y)}.Op())
			}
			call.Add(gtx.Ops)
			return dims
		}))
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx, flexRows...)
}

// ActionButton renders a crisp single-line rounded modern button pill that NEVER wraps.
func ActionButton(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, primary bool, bgOverride color.NRGBA, onClick func()) layout.Dimensions {
	for clk.Clicked(gtx) {
		if onClick != nil {
			onClick()
		}
	}
	bg := th.Pal.BgElevated
	fg := th.Pal.TextPrimary
	border := th.Pal.BorderSubtle
	if bgOverride.A > 0 {
		bg = bgOverride
		fg = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
		border = bgOverride
	} else if primary {
		bg = th.Pal.AccentPrimary
		fg = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
		border = th.Pal.AccentPrimary
	}
	return clk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		macro := op.Record(gtx.Ops)
		dims := layout.Inset{Left: unit.Dp(12), Right: unit.Dp(12), Top: unit.Dp(7), Bottom: unit.Dp(7)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(12.5)
				lbl.Font.Weight = font.Medium
				lbl.MaxLines = 1
				lbl.Color = fg
				return lbl.Layout(gtx)
			})
		})
		call := macro.Stop()
		w := max(dims.Size.X, gtx.Constraints.Min.X)
		r := image.Rect(0, 0, w, dims.Size.Y)
		rr := clip.UniformRRect(r, gtx.Dp(unit.Dp(6)))
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: r.Max}
	})
}

// Divider renders a subtle 1px horizontal separator line with vertical breathing room.
func Divider(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	return layout.Inset{Top: unit.Dp(6), Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		sz := image.Pt(gtx.Constraints.Max.X, 1)
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
		return layout.Dimensions{Size: sz}
	})
}
