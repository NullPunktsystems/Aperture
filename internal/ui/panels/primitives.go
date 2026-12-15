package panels

import (
	"image"
	"image/color"
	"math"

	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/paint"
	"gioui.org/text"
	"gioui.org/unit"
	"gioui.org/widget"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

const minPanelTextSize = unit.Sp(12)

// panelLabelStyle renders themed text via widget.Label + th.Mat.Shaper without
// importing gioui.org/widget/material, enforcing the >=12sp readability floor.
type panelLabelStyle struct {
	th        *theme.Theme
	Text      string
	Color     color.NRGBA
	TextSize  unit.Sp
	Font      font.Font
	MaxLines  int
	Alignment text.Alignment
}

func panelLabel(th *theme.Theme, txt string) panelLabelStyle {
	return panelLabelStyle{
		th:       th,
		Text:     txt,
		Color:    th.Pal.TextPrimary,
		TextSize: minPanelTextSize,
	}
}

func (l panelLabelStyle) Layout(gtx layout.Context) layout.Dimensions {
	sz := l.TextSize
	if sz < minPanelTextSize {
		sz = minPanelTextSize
	}
	col := l.Color
	if col.A == 0 {
		col = l.th.Pal.TextPrimary
	}
	m := op.Record(gtx.Ops)
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	textMat := m.Stop()

	return widget.Label{
		Alignment: l.Alignment,
		MaxLines:  l.MaxLines,
	}.Layout(gtx, l.th.Mat.Shaper, l.Font, sz, l.Text, textMat)
}

// panelEditorStyle renders a themed single- or multi-line widget.Editor with
// optional placeholder hint text and >=12sp readability floor.
type panelEditorStyle struct {
	th             *theme.Theme
	ed             *widget.Editor
	Hint           string
	TextSize       unit.Sp
	Color          color.NRGBA
	HintColor      color.NRGBA
	SelectionColor color.NRGBA
	Font           font.Font
}

func panelEditor(th *theme.Theme, ed *widget.Editor, hint string) panelEditorStyle {
	return panelEditorStyle{
		th:             th,
		ed:             ed,
		Hint:           hint,
		TextSize:       minPanelTextSize,
		Color:          th.Pal.TextPrimary,
		HintColor:      th.Pal.TextMuted,
		SelectionColor: th.Pal.BgSelection,
	}
}

func (e panelEditorStyle) Layout(gtx layout.Context) layout.Dimensions {
	sz := e.TextSize
	if sz < minPanelTextSize {
		sz = minPanelTextSize
	}
	col := e.Color
	if col.A == 0 {
		col = e.th.Pal.TextPrimary
	}
	hintCol := e.HintColor
	if hintCol.A == 0 {
		hintCol = e.th.Pal.TextMuted
	}
	selCol := e.SelectionColor
	if selCol.A == 0 {
		selCol = e.th.Pal.BgSelection
	}

	mText := op.Record(gtx.Ops)
	paint.ColorOp{Color: col}.Add(gtx.Ops)
	textMat := mText.Stop()

	mSel := op.Record(gtx.Ops)
	paint.ColorOp{Color: selCol}.Add(gtx.Ops)
	selMat := mSel.Stop()

	mHint := op.Record(gtx.Ops)
	paint.ColorOp{Color: hintCol}.Add(gtx.Ops)
	hintMat := mHint.Stop()

	return layout.Stack{Alignment: layout.W}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			if e.ed.Len() > 0 || e.Hint == "" {
				return layout.Dimensions{}
			}
			return widget.Label{MaxLines: 1}.Layout(gtx, e.th.Mat.Shaper, e.Font, sz, e.Hint, hintMat)
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			return e.ed.Layout(gtx, e.th.Mat.Shaper, e.Font, sz, textMat, selMat)
		}),
	)
}

// panelScrollList lays out a scrollable widget.List without importing
// gioui.org/widget/material.
func panelScrollList(gtx layout.Context, list *widget.List, length int, element layout.ListElement) layout.Dimensions {
	return list.List.Layout(gtx, length, element)
}

// panelCenteredLabel optically centers lbl inside height h without importing
// gioui.org/widget/material (matches components.CenteredLabel cap-height math).
func panelCenteredLabel(gtx layout.Context, h int, alignX layout.Direction, lbl panelLabelStyle) layout.Dimensions {
	if h <= 0 {
		h = gtx.Constraints.Max.Y
	}
	macro := op.Record(gtx.Ops)
	mgtx := gtx
	mgtx.Constraints.Min = image.Point{}
	if h > 0 && (mgtx.Constraints.Max.Y == 0 || mgtx.Constraints.Max.Y > h) {
		mgtx.Constraints.Max.Y = h
	}
	dims := lbl.Layout(mgtx)
	call := macro.Stop()

	if h < dims.Size.Y {
		h = dims.Size.Y
	}
	w := max(dims.Size.X, gtx.Constraints.Min.X)

	var offX int
	switch alignX {
	case layout.Center, layout.N, layout.S:
		if w > dims.Size.X {
			offX = (w - dims.Size.X) / 2
		}
	case layout.E, layout.NE, layout.SE:
		if w > dims.Size.X {
			offX = w - dims.Size.X
		}
	}

	ascent := dims.Size.Y - dims.Baseline
	var offY int
	if ascent > 0 {
		visualCenter := float64(ascent) * 0.61
		offY = int(math.Round(float64(h)/2.0 - visualCenter))
	} else {
		offY = (h - dims.Size.Y) / 2
	}
	if offY < 0 {
		offY = 0
	}

	stack := op.Offset(image.Pt(offX, offY)).Push(gtx.Ops)
	call.Add(gtx.Ops)
	stack.Pop()

	return layout.Dimensions{
		Size:     image.Pt(w, h),
		Baseline: max(0, h-(offY+ascent)),
	}
}
