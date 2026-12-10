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

	"github.com/cinderflaer/aerosym/internal/ui/theme"
)

// MenuItem defines a single entry or divider inside a desktop IDE MenuDropdown.
type MenuItem struct {
	Label    string
	Shortcut string
	Checked  bool
	Divider  bool
	Click    *widget.Clickable
	OnClick  func()
}

// ToolButton renders a flat 22dp tall desktop toolbar button (2dp corner radius,
// subtle border/highlight only when active or hovered, zero web-pill bloat).
func ToolButton(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, onClick func()) layout.Dimensions {
	if clk != nil {
		for clk.Clicked(gtx) {
			if onClick != nil {
				onClick()
			}
		}
	}
	h := gtx.Dp(unit.Dp(22))
	r := gtx.Dp(unit.Dp(2))

	draw := func(gtx layout.Context) layout.Dimensions {
		hovered := clk != nil && clk.Hovered()
		fg := th.Pal.TextPrimary
		if !active && !hovered {
			fg = th.Pal.TextSecondary
		}

		macro := op.Record(gtx.Ops)
		innerGtx := gtx
		innerGtx.Constraints.Min = image.Pt(0, h)
		innerGtx.Constraints.Max.Y = h
		dims := layout.Inset{Left: unit.Dp(7), Right: unit.Dp(7)}.Layout(innerGtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(10.5)
				lbl.MaxLines = 1
				if active {
					lbl.Font.Weight = font.SemiBold
				}
				lbl.Color = fg
				return lbl.Layout(gtx)
			})
		})
		call := macro.Stop()

		w := max(dims.Size.X, gtx.Constraints.Min.X)
		rect := image.Rect(0, 0, w, h)
		if active {
			rr := clip.UniformRRect(rect, r)
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		} else if hovered {
			rr := clip.UniformRRect(rect, r)
			paint.FillShape(gtx.Ops, th.Pal.BgHover, rr.Op(gtx.Ops))
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		}
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	}

	if clk == nil {
		return draw(gtx)
	}
	return clk.Layout(gtx, draw)
}

// ToolSep renders a crisp 1px x 16dp vertical toolbar divider with 4dp horizontal margin.
func ToolSep(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	h := gtx.Dp(unit.Dp(16))
	return layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		sz := image.Pt(1, h)
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
		return layout.Dimensions{Size: sz}
	})
}

// MenuBarItem renders a crisp 24dp desktop menu bar trigger (File, Edit, View, ...).
func MenuBarItem(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, open bool, onClick func()) layout.Dimensions {
	if clk != nil {
		for clk.Clicked(gtx) {
			if onClick != nil {
				onClick()
			}
		}
	}
	h := gtx.Dp(unit.Dp(24))

	draw := func(gtx layout.Context) layout.Dimensions {
		hovered := clk != nil && clk.Hovered()
		macro := op.Record(gtx.Ops)
		innerGtx := gtx
		innerGtx.Constraints.Min = image.Pt(0, h)
		innerGtx.Constraints.Max.Y = h
		dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(innerGtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(11)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			})
		})
		call := macro.Stop()

		w := max(dims.Size.X, gtx.Constraints.Min.X)
		rect := image.Rect(0, 0, w, h)
		if open {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
		} else if hovered {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	}

	if clk == nil {
		return draw(gtx)
	}
	return clk.Layout(gtx, draw)
}

// MenuDropdown renders a flat 1px-bordered crisp desktop dropdown menu.
func MenuDropdown(gtx layout.Context, th *theme.Theme, widthDp int, items []MenuItem) layout.Dimensions {
	if widthDp <= 0 {
		widthDp = 180
	}
	w := gtx.Dp(unit.Dp(widthDp))
	if gtx.Constraints.Max.X > 0 && w > gtx.Constraints.Max.X {
		w = gtx.Constraints.Max.X
	}
	rowH := gtx.Dp(unit.Dp(22))
	checkW := gtx.Dp(unit.Dp(16))

	macro := op.Record(gtx.Ops)
	innerGtx := gtx
	innerGtx.Constraints.Min = image.Pt(w, 0)
	innerGtx.Constraints.Max.X = w

	dims := layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(2)}.Layout(innerGtx, func(gtx layout.Context) layout.Dimensions {
		children := make([]layout.FlexChild, 0, len(items))
		for i := range items {
			it := items[i]
			if it.Divider {
				children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Top: unit.Dp(3), Bottom: unit.Dp(3), Left: unit.Dp(4), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						sz := image.Pt(max(0, w-gtx.Dp(unit.Dp(8))), 1)
						paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: sz}.Op())
						return layout.Dimensions{Size: sz}
					})
				}))
				continue
			}
			children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if it.Click != nil {
					for it.Click.Clicked(gtx) {
						if it.OnClick != nil {
							it.OnClick()
						}
					}
				}
				drawRow := func(gtx layout.Context) layout.Dimensions {
					hovered := it.Click != nil && it.Click.Hovered()
					rect := image.Rect(0, 0, w, rowH)
					if hovered {
						paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
					}
					rowGtx := gtx
					rowGtx.Constraints = layout.Exact(rect.Max)
					layout.Inset{Left: unit.Dp(6), Right: unit.Dp(8)}.Layout(rowGtx, func(gtx layout.Context) layout.Dimensions {
						return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								cgtx := gtx
								cgtx.Constraints = layout.Exact(image.Pt(checkW, rowH))
								if !it.Checked {
									return layout.Dimensions{Size: image.Pt(checkW, rowH)}
								}
								return layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body2(th.Mat, "✓")
									lbl.TextSize = unit.Sp(10)
									lbl.Font.Weight = font.Bold
									lbl.MaxLines = 1
									lbl.Color = th.Pal.AccentPrimary
									return lbl.Layout(gtx)
								})
							}),
							layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, it.Label)
								lbl.TextSize = unit.Sp(10.5)
								lbl.MaxLines = 1
								lbl.Color = th.Pal.TextPrimary
								return lbl.Layout(gtx)
							}),
							layout.Rigid(func(gtx layout.Context) layout.Dimensions {
								if it.Shortcut == "" {
									return layout.Dimensions{}
								}
								return layout.Inset{Left: unit.Dp(12)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
									lbl := material.Body2(th.Mat, it.Shortcut)
									lbl.TextSize = unit.Sp(9.5)
									lbl.MaxLines = 1
									lbl.Color = th.Pal.TextMuted
									return lbl.Layout(gtx)
								})
							}),
						)
					})
					return layout.Dimensions{Size: rect.Max}
				}
				if it.Click == nil {
					return drawRow(gtx)
				}
				return it.Click.Layout(gtx, drawRow)
			}))
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, children...)
	})
	call := macro.Stop()

	box := image.Rect(0, 0, w, dims.Size.Y)
	paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(box).Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(box).Path(), Width: 1}.Op())
	call.Add(gtx.Ops)
	return layout.Dimensions{Size: box.Max}
}

// DocTabBar renders a classic 25dp desktop IDE document tab strip. The active
// tab has a 2px steel-blue top accent bar and 1px side borders seamlessly
// joining the canvas below; inactive tabs sit above a crisp 1px baseline.
func DocTabBar(gtx layout.Context, th *theme.Theme, tabs []string, activeIdx int, clicks []widget.Clickable, onSelect func(int)) layout.Dimensions {
	h := gtx.Dp(unit.Dp(25))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, h)}.Op())
	// Crisp 1px bottom baseline across the full strip
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, h-1),
		Max: image.Pt(totalW, h),
	}.Op())

	barGtx := gtx
	barGtx.Constraints.Min = image.Pt(totalW, h)
	barGtx.Constraints.Max = image.Pt(totalW, h)

	children := make([]layout.FlexChild, 0, len(tabs))
	for i, title := range tabs {
		idx := i
		txt := title
		var clk *widget.Clickable
		if idx < len(clicks) {
			clk = &clicks[idx]
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if clk != nil {
				for clk.Clicked(gtx) {
					if onSelect != nil {
						onSelect(idx)
					}
				}
			}
			isActive := idx == activeIdx
			drawTab := func(gtx layout.Context) layout.Dimensions {
				hovered := clk != nil && clk.Hovered()
				macro := op.Record(gtx.Ops)
				tgtx := gtx
				tgtx.Constraints.Min = image.Pt(0, h)
				tgtx.Constraints.Max.Y = h
				dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(tgtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, txt)
						lbl.TextSize = unit.Sp(10.5)
						lbl.MaxLines = 1
						if isActive {
							lbl.Font.Weight = font.SemiBold
							lbl.Color = th.Pal.TextPrimary
						} else {
							lbl.Color = th.Pal.TextSecondary
						}
						return lbl.Layout(gtx)
					})
				})
				call := macro.Stop()

				tw := dims.Size.X
				if isActive {
					// Fill down to y=h to seamlessly cover the bottom baseline
					paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: image.Pt(tw, h)}.Op())
					// 2px top steel-blue accent bar
					paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(tw, 2)}.Op())
					// 1px left and right borders
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, h)}.Op())
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(tw-1, 0), Max: image.Pt(tw, h)}.Op())
				} else {
					if hovered {
						paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect{Max: image.Pt(tw, h-1)}.Op())
					}
					// Subtle 1px right divider
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(tw-1, 3), Max: image.Pt(tw, h-4)}.Op())
				}
				call.Add(gtx.Ops)
				return layout.Dimensions{Size: image.Pt(tw, h)}
			}
			if clk == nil {
				return drawTab(gtx)
			}
			return clk.Layout(gtx, drawTab)
		}))
	}

	layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(barGtx, children...)
	return layout.Dimensions{Size: image.Pt(totalW, h)}
}

// DockHeader renders a flat 22dp IDE tool-window title bar with subtle header
// tint, 10.5sp SemiBold title, optional right widget, and a 1px bottom hairline.
func DockHeader(gtx layout.Context, th *theme.Theme, title string, rightExtra layout.Widget) layout.Dimensions {
	h := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X

	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, h-1),
		Max: image.Pt(w, h),
	}.Op())

	hgtx := gtx
	hgtx.Constraints = layout.Exact(image.Pt(w, h))
	layout.Inset{Left: unit.Dp(8), Right: unit.Dp(6)}.Layout(hgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, title)
				lbl.TextSize = unit.Sp(10.5)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextPrimary
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if rightExtra == nil {
					return layout.Dimensions{}
				}
				return rightExtra(gtx)
			}),
		)
	})
	return layout.Dimensions{Size: image.Pt(w, h)}
}

// BottomTabStrip renders classic SCADE-style 22dp bottom-attached pane tabs
// separated by crisp 1px hairlines.
func BottomTabStrip(gtx layout.Context, th *theme.Theme, tabs []string, activeIdx int, clicks []widget.Clickable, onSelect func(int)) layout.Dimensions {
	h := gtx.Dp(unit.Dp(22))
	totalW := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(totalW, h)}.Op())
	// 1px top hairline across the strip
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(totalW, 1)}.Op())

	barGtx := gtx
	barGtx.Constraints.Min = image.Pt(totalW, h)
	barGtx.Constraints.Max = image.Pt(totalW, h)

	children := make([]layout.FlexChild, 0, len(tabs))
	for i, title := range tabs {
		idx := i
		txt := title
		var clk *widget.Clickable
		if idx < len(clicks) {
			clk = &clicks[idx]
		}
		children = append(children, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if clk != nil {
				for clk.Clicked(gtx) {
					if onSelect != nil {
						onSelect(idx)
					}
				}
			}
			isActive := idx == activeIdx
			drawTab := func(gtx layout.Context) layout.Dimensions {
				hovered := clk != nil && clk.Hovered()
				macro := op.Record(gtx.Ops)
				tgtx := gtx
				tgtx.Constraints.Min = image.Pt(0, h)
				tgtx.Constraints.Max.Y = h
				dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(tgtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, txt)
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						if isActive {
							lbl.Font.Weight = font.SemiBold
							lbl.Color = th.Pal.TextPrimary
						} else {
							lbl.Color = th.Pal.TextSecondary
						}
						return lbl.Layout(gtx)
					})
				})
				call := macro.Stop()

				tw := dims.Size.X
				if isActive {
					// Seamlessly attach to pane above by covering top hairline
					paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(tw, h)}.Op())
					// 1px left/right hairlines and 2px bottom accent indicator
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(1, h)}.Op())
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(tw-1, 0), Max: image.Pt(tw, h)}.Op())
					paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Min: image.Pt(0, h-2), Max: image.Pt(tw, h)}.Op())
				} else {
					if hovered {
						paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect{Min: image.Pt(0, 1), Max: image.Pt(tw, h)}.Op())
					}
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(tw-1, 3), Max: image.Pt(tw, h-3)}.Op())
				}
				call.Add(gtx.Ops)
				return layout.Dimensions{Size: image.Pt(tw, h)}
			}
			if clk == nil {
				return drawTab(gtx)
			}
			return clk.Layout(gtx, drawTab)
		}))
	}

	layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(barGtx, children...)
	return layout.Dimensions{Size: image.Pt(totalW, h)}
}

// TreeRow renders a 22dp desktop hierarchy tree row with 12dp*depth indent and
// subtle vertical guide ticks, disclosure caret, monochrome tag, 11sp label,
// quiet right-aligned meta, and full-row selection fill.
func TreeRow(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, depth int, hasChildren, expanded, selected bool, tag, label, meta string, onClick func()) layout.Dimensions {
	if clk != nil {
		for clk.Clicked(gtx) {
			if onClick != nil {
				onClick()
			}
		}
	}
	if depth < 0 {
		depth = 0
	}
	h := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X
	stepPx := gtx.Dp(unit.Dp(12))
	basePad := gtx.Dp(unit.Dp(6))
	caretW := gtx.Dp(unit.Dp(12))

	draw := func(gtx layout.Context) layout.Dimensions {
		hovered := clk != nil && clk.Hovered()
		rect := image.Rect(0, 0, w, h)
		if selected {
			paint.FillShape(gtx.Ops, th.Pal.BgSelection, clip.Rect(rect).Op())
			// Crisp 2px left selection bar
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect{Max: image.Pt(2, h)}.Op())
		} else if hovered {
			paint.FillShape(gtx.Ops, th.Pal.BgHover, clip.Rect(rect).Op())
		}

		// Subtle vertical indent guide ticks
		guideCol := withAlpha(th.Pal.BorderSubtle, 140)
		for d := 0; d < depth; d++ {
			gx := basePad + d*stepPx + caretW/2
			if gx < w {
				paint.FillShape(gtx.Ops, guideCol, clip.Rect{
					Min: image.Pt(gx, 0),
					Max: image.Pt(gx+1, h),
				}.Op())
			}
		}

		leftIndentDp := unit.Dp(6 + depth*12)
		rgtx := gtx
		rgtx.Constraints = layout.Exact(rect.Max)
		clipStack := clip.Rect(rect).Push(gtx.Ops)
		layout.Inset{Left: leftIndentDp, Right: unit.Dp(6)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					cgtx := gtx
					cgtx.Constraints = layout.Exact(image.Pt(caretW, h))
					if !hasChildren {
						return layout.Dimensions{Size: image.Pt(caretW, h)}
					}
					glyph := "▸"
					if expanded {
						glyph = "▾"
					}
					return layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, glyph)
						lbl.TextSize = unit.Sp(9.5)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextSecondary
						return lbl.Layout(gtx)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if tag == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: unit.Dp(2), Right: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						macro := op.Record(gtx.Ops)
						tdims := layout.Inset{Left: unit.Dp(3), Right: unit.Dp(3), Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, tag)
							lbl.TextSize = unit.Sp(8.5)
							lbl.Font.Weight = font.SemiBold
							lbl.MaxLines = 1
							lbl.Color = th.Pal.TextSecondary
							return lbl.Layout(gtx)
						})
						tcall := macro.Stop()
						trect := image.Rect(0, 0, tdims.Size.X, tdims.Size.Y)
						rr := clip.UniformRRect(trect, gtx.Dp(unit.Dp(1)))
						paint.FillShape(gtx.Ops, th.Pal.BgElevated, rr.Op(gtx.Ops))
						paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
						tcall.Add(gtx.Ops)
						return tdims
					})
				}),
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, label)
					lbl.TextSize = unit.Sp(11)
					lbl.MaxLines = 1
					if selected {
						lbl.Font.Weight = font.SemiBold
					}
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					if meta == "" {
						return layout.Dimensions{}
					}
					return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, meta)
						lbl.TextSize = unit.Sp(9.5)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextMuted
						return lbl.Layout(gtx)
					})
				}),
			)
		})
		clipStack.Pop()
		return layout.Dimensions{Size: rect.Max}
	}

	if clk == nil {
		return draw(gtx)
	}
	return clk.Layout(gtx, draw)
}

// PropCategoryHeader renders a 22dp full-width shaded PropertyGrid category bar
// with 1px top/bottom hairlines and a disclosure caret (▾ / ▸).
func PropCategoryHeader(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, title string, expanded bool, onToggle func()) layout.Dimensions {
	if clk != nil {
		for clk.Clicked(gtx) {
			if onToggle != nil {
				onToggle()
			}
		}
	}
	h := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X

	draw := func(gtx layout.Context) layout.Dimensions {
		bg := th.Pal.BgCategory
		if clk != nil && clk.Hovered() {
			bg = th.Pal.BgHover
		}
		rect := image.Rect(0, 0, w, h)
		paint.FillShape(gtx.Ops, bg, clip.Rect(rect).Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

		glyph := "▸ "
		if expanded {
			glyph = "▾ "
		}
		rgtx := gtx
		rgtx.Constraints = layout.Exact(rect.Max)
		layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(rgtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, glyph+title)
					lbl.TextSize = unit.Sp(10.5)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
			)
		})
		return layout.Dimensions{Size: rect.Max}
	}

	if clk == nil {
		return draw(gtx)
	}
	return clk.Layout(gtx, draw)
}

// propRowFrame draws a standard 2-column (48% | 52%) hairline-split PropertyGrid row.
func propRowFrame(gtx layout.Context, th *theme.Theme, h int, label string, even bool, valueWidget func(gtx layout.Context) layout.Dimensions) layout.Dimensions {
	w := gtx.Constraints.Max.X
	bg := th.Pal.BgPanel
	if even {
		bg = th.Pal.BgRowAlt
	}
	paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(w, h)}.Op())

	labelW := int(float32(w) * 0.48)
	valW := max(0, w-labelW-1)

	// Vertical 1px center divider
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(labelW, 0),
		Max: image.Pt(labelW+1, h),
	}.Op())
	// Bottom 1px hairline
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
		Min: image.Pt(0, h-1),
		Max: image.Pt(w, h),
	}.Op())

	// Left cell (Property name)
	leftClip := clip.Rect{Max: image.Pt(labelW, h)}.Push(gtx.Ops)
	lgtx := gtx
	lgtx.Constraints = layout.Exact(image.Pt(labelW, h))
	layout.Inset{Left: unit.Dp(8), Right: unit.Dp(4)}.Layout(lgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(10.5)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}),
		)
	})
	leftClip.Pop()

	// Right cell (Value editor)
	if valW > 0 {
		off := op.Offset(image.Pt(labelW+1, 0)).Push(gtx.Ops)
		rightClip := clip.Rect{Max: image.Pt(valW, h)}.Push(gtx.Ops)
		vgtx := gtx
		vgtx.Constraints = layout.Exact(image.Pt(valW, h))
		valueWidget(vgtx)
		rightClip.Pop()
		off.Pop()
	}

	return layout.Dimensions{Size: image.Pt(w, h)}
}

// PropRowText renders a 22dp 2-column hairline-split Property | Value row.
func PropRowText(gtx layout.Context, th *theme.Theme, label, value string, even bool) layout.Dimensions {
	h := gtx.Dp(unit.Dp(22))
	return propRowFrame(gtx, th, h, label, even, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, value)
					lbl.TextSize = unit.Sp(10.5)
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
			)
		})
	})
}

func stepperBtn(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, glyph string, onClick func()) layout.Dimensions {
	if clk != nil {
		for clk.Clicked(gtx) {
			if onClick != nil {
				onClick()
			}
		}
	}
	sz := gtx.Dp(unit.Dp(18))
	draw := func(gtx layout.Context) layout.Dimensions {
		bg := th.Pal.BgElevated
		if clk != nil && clk.Hovered() {
			bg = th.Pal.BgHover
		}
		rect := image.Rect(0, 0, sz, sz)
		rr := clip.UniformRRect(rect, gtx.Dp(unit.Dp(1)))
		paint.FillShape(gtx.Ops, bg, rr.Op(gtx.Ops))
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
		bgtx := gtx
		bgtx.Constraints = layout.Exact(rect.Max)
		layout.Center.Layout(bgtx, func(gtx layout.Context) layout.Dimensions {
			lbl := material.Body2(th.Mat, glyph)
			lbl.TextSize = unit.Sp(10.5)
			lbl.Font.Weight = font.Bold
			lbl.MaxLines = 1
			lbl.Color = th.Pal.TextPrimary
			return lbl.Layout(gtx)
		})
		return layout.Dimensions{Size: rect.Max}
	}
	if clk == nil {
		return draw(gtx)
	}
	return clk.Layout(gtx, draw)
}

// PropRowStepper renders a 23dp 2-column hairline Property | Value [-] [+] row
// with crisp 18x18dp flat precision stepper buttons on the right of the value cell.
func PropRowStepper(gtx layout.Context, th *theme.Theme, label, value string, even bool, minusClk, plusClk *widget.Clickable, onMinus, onPlus func()) layout.Dimensions {
	h := gtx.Dp(unit.Dp(23))
	return propRowFrame(gtx, th, h, label, even, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, value)
					lbl.TextSize = unit.Sp(10.5)
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextPrimary
					return lbl.Layout(gtx)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(3)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return stepperBtn(gtx, th, minusClk, "−", onMinus)
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return stepperBtn(gtx, th, plusClk, "+", onPlus)
					})
				}),
			)
		})
	})
}

// PropRowSlider renders a 24dp 2-column hairline Property | [compact thin bar] Value
// inline scrubber row (high-density CAD control, never a tall Material slider).
// Returns dimensions and true when fl's value changed.
func PropRowSlider(gtx layout.Context, th *theme.Theme, label, value string, even bool, fl *widget.Float) (layout.Dimensions, bool) {
	changed := false
	if fl != nil {
		changed = fl.Update(gtx)
	}
	h := gtx.Dp(unit.Dp(24))
	dims := propRowFrame(gtx, th, h, label, even, func(gtx layout.Context) layout.Dimensions {
		return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					trackW := gtx.Constraints.Max.X
					if trackW < 8 {
						return layout.Dimensions{Size: image.Pt(trackW, h)}
					}
					// Draw compact thin engineering scrubber bar + interactive widget.Float hit area
					barH := max(3, gtx.Dp(unit.Dp(3)))
					thumbW := max(5, gtx.Dp(unit.Dp(6)))
					thumbH := max(10, gtx.Dp(unit.Dp(12)))
					midY := h / 2

					val := float32(0)
					if fl != nil {
						val = fl.Value
					}
					if val < 0 {
						val = 0
					} else if val > 1 {
						val = 1
					}

					// Background track
					trackRect := image.Rect(0, midY-barH/2, trackW, midY-barH/2+barH)
					paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect(trackRect).Op())

					// Active filled portion
					usableW := max(0, trackW-thumbW)
					thumbX := int(val * float32(usableW))
					fillEnd := min(trackW, thumbX+thumbW/2)
					if fillEnd > 0 {
						fillRect := image.Rect(0, trackRect.Min.Y, fillEnd, trackRect.Max.Y)
						paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect(fillRect).Op())
					}

					// Crisp flat rectangular thumb
					thumbRect := image.Rect(thumbX, midY-thumbH/2, thumbX+thumbW, midY-thumbH/2+thumbH)
					thumbCol := th.Pal.TextPrimary
					if fl != nil && fl.Dragging() {
						thumbCol = th.Pal.AccentPrimary
					}
					paint.FillShape(gtx.Ops, thumbCol, clip.Rect(thumbRect).Op())
					paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(thumbRect).Path(), Width: 1}.Op())

					if fl != nil {
						fgtx := gtx
						fgtx.Constraints = layout.Exact(image.Pt(trackW, h))
						fl.Layout(fgtx, layout.Horizontal, unit.Dp(4))
					}
					return layout.Dimensions{Size: image.Pt(trackW, h)}
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, value)
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					})
				}),
			)
		})
	})
	return dims, changed
}

// PropRowToggle renders a 22dp 2-column hairline Property | [x] On / [ ] Off checkbox row.
func PropRowToggle(gtx layout.Context, th *theme.Theme, label string, value bool, even bool, clk *widget.Clickable, onToggle func()) layout.Dimensions {
	if clk != nil {
		for clk.Clicked(gtx) {
			if onToggle != nil {
				onToggle()
			}
		}
	}
	h := gtx.Dp(unit.Dp(22))
	boxSz := gtx.Dp(unit.Dp(12))

	return propRowFrame(gtx, th, h, label, even, func(gtx layout.Context) layout.Dimensions {
		drawCell := func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						rect := image.Rect(0, 0, boxSz, boxSz)
						if value {
							paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Rect(rect).Op())
							paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
							cgtx := gtx
							cgtx.Constraints = layout.Exact(rect.Max)
							layout.Center.Layout(cgtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, "✓")
								lbl.TextSize = unit.Sp(9)
								lbl.Font.Weight = font.Bold
								lbl.MaxLines = 1
								lbl.Color = color.NRGBA{R: 255, G: 255, B: 255, A: 255}
								return lbl.Layout(gtx)
							})
						} else {
							paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(rect).Op())
							paint.FillShape(gtx.Ops, th.Pal.BorderStrong, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
						}
						return layout.Dimensions{Size: rect.Max}
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						stateText := "Off"
						stateCol := th.Pal.TextSecondary
						if value {
							stateText = "On"
							stateCol = th.Pal.TextPrimary
						}
						return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, stateText)
							lbl.TextSize = unit.Sp(10.5)
							lbl.MaxLines = 1
							lbl.Color = stateCol
							return lbl.Layout(gtx)
						})
					}),
				)
			})
		}
		if clk == nil {
			return drawCell(gtx)
		}
		return clk.Layout(gtx, drawCell)
	})
}

// DenseGridTable renders a crisp 1px-hairline engineering spreadsheet table
// (22dp header, 21dp rows, vertical column hairlines, compact 10sp single-line text).
func DenseGridTable(gtx layout.Context, th *theme.Theme, headers []string, weights []float32, rows [][]TableCell) layout.Dimensions {
	if len(headers) == 0 {
		return layout.Dimensions{}
	}
	if len(weights) != len(headers) {
		weights = make([]float32, len(headers))
		for i := range weights {
			weights[i] = 1
		}
	}

	totalW := gtx.Constraints.Max.X
	hdrH := gtx.Dp(unit.Dp(22))
	rowH := gtx.Dp(unit.Dp(21))

	// Compute integer column widths summing to totalW
	var weightSum float32
	for _, wt := range weights {
		if wt <= 0 {
			wt = 1
		}
		weightSum += wt
	}
	colWidths := make([]int, len(headers))
	usedW := 0
	for i, wt := range weights {
		if wt <= 0 {
			wt = 1
		}
		if i == len(headers)-1 {
			colWidths[i] = max(0, totalW-usedW)
		} else {
			cw := int(float32(totalW) * (wt / weightSum))
			colWidths[i] = cw
			usedW += cw
		}
	}

	drawGridRow := func(y int, h int, bg color.NRGBA, bottomCol color.NRGBA, drawCell func(cIdx int, gtx layout.Context)) {
		offRow := op.Offset(image.Pt(0, y)).Push(gtx.Ops)
		paint.FillShape(gtx.Ops, bg, clip.Rect{Max: image.Pt(totalW, h)}.Op())
		x := 0
		for cIdx, cw := range colWidths {
			if cIdx > 0 && x < totalW {
				paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
					Min: image.Pt(x, 0),
					Max: image.Pt(x+1, h),
				}.Op())
			}
			if cw > 0 {
				offCol := op.Offset(image.Pt(x, 0)).Push(gtx.Ops)
				cClip := clip.Rect{Max: image.Pt(cw, h)}.Push(gtx.Ops)
				cgtx := gtx
				cgtx.Constraints = layout.Exact(image.Pt(cw, h))
				drawCell(cIdx, cgtx)
				cClip.Pop()
				offCol.Pop()
			}
			x += cw
		}
		paint.FillShape(gtx.Ops, bottomCol, clip.Rect{
			Min: image.Pt(0, h-1),
			Max: image.Pt(totalW, h),
		}.Op())
		offRow.Pop()
	}

	// Header row
	drawGridRow(0, hdrH, th.Pal.BgHeader, th.Pal.BorderStrong, func(cIdx int, gtx layout.Context) {
		layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, headers[cIdx])
					lbl.TextSize = unit.Sp(10)
					lbl.Font.Weight = font.SemiBold
					lbl.MaxLines = 1
					lbl.Color = th.Pal.TextSecondary
					return lbl.Layout(gtx)
				}),
			)
		})
	})

	curY := hdrH
	for rIdx, row := range rows {
		bg := th.Pal.BgPanel
		if rIdx%2 == 1 {
			bg = th.Pal.BgRowAlt
		}
		r := row
		drawGridRow(curY, rowH, bg, th.Pal.BorderSubtle, func(cIdx int, gtx layout.Context) {
			var cell TableCell
			if cIdx < len(r) {
				cell = r[cIdx]
			}
			layout.Inset{Left: unit.Dp(6), Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						if cell.IsBadge {
							bgCol, fgCol := ToneColors(th, cell.Tone)
							macro := op.Record(gtx.Ops)
							bdims := layout.Inset{Left: unit.Dp(4), Right: unit.Dp(4), Top: unit.Dp(1), Bottom: unit.Dp(1)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
								lbl := material.Body2(th.Mat, cell.Text)
								lbl.TextSize = unit.Sp(8.5)
								lbl.Font.Weight = font.SemiBold
								lbl.MaxLines = 1
								lbl.Color = fgCol
								return lbl.Layout(gtx)
							})
							bcall := macro.Stop()
							brect := image.Rect(0, 0, bdims.Size.X, bdims.Size.Y)
							paint.FillShape(gtx.Ops, bgCol, clip.UniformRRect(brect, gtx.Dp(unit.Dp(1))).Op(gtx.Ops))
							bcall.Add(gtx.Ops)
							return bdims
						}
						lbl := material.Body2(th.Mat, cell.Text)
						lbl.TextSize = unit.Sp(10)
						lbl.MaxLines = 1
						lbl.Color = th.Pal.TextPrimary
						return lbl.Layout(gtx)
					}),
				)
			})
		})
		curY += rowH
	}

	// Crisp 1px outer frame
	outer := image.Rect(0, 0, totalW, curY)
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Stroke{Path: clip.Rect(outer).Path(), Width: 1}.Op())
	return layout.Dimensions{Size: outer.Max}
}

// StatusCell renders a flat 22dp hairline-separated status bar cell (10sp text,
// 8dp horizontal padding, subtle 1px right divider). If accent has non-zero alpha,
// a crisp 6x6dp status indicator square is drawn before the text.
func StatusCell(gtx layout.Context, th *theme.Theme, text string, accent color.NRGBA) layout.Dimensions {
	h := gtx.Dp(unit.Dp(22))
	dotSz := gtx.Dp(unit.Dp(6))

	macro := op.Record(gtx.Ops)
	sgtx := gtx
	sgtx.Constraints.Min = image.Pt(0, h)
	sgtx.Constraints.Max.Y = h
	dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if accent.A == 0 {
					return layout.Dimensions{}
				}
				return layout.Inset{Right: unit.Dp(5)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					rect := image.Rect(0, 0, dotSz, dotSz)
					paint.FillShape(gtx.Ops, accent, clip.Rect(rect).Op())
					return layout.Dimensions{Size: rect.Max}
				})
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, text)
				lbl.TextSize = unit.Sp(10)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return lbl.Layout(gtx)
			}),
		)
	})
	call := macro.Stop()

	w := dims.Size.X
	call.Add(gtx.Ops)
	// Subtle 1px right divider
	if w > 0 {
		paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{
			Min: image.Pt(w-1, 3),
			Max: image.Pt(w, h-3),
		}.Op())
	}
	return layout.Dimensions{Size: image.Pt(w, h)}
}
