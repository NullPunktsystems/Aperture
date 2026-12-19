package panels

import (
	"image/color"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

const minPanelTextSize = unit.Sp(12)

// panelLabelStyle wraps components.LabelStyle with a bound theme so panel
// callers keep a concise lbl.Layout(gtx) API without importing material.
type panelLabelStyle struct {
	th *theme.Theme
	components.LabelStyle
}

func panelLabel(th *theme.Theme, txt string) panelLabelStyle {
	return panelLabelStyle{
		th:         th,
		LabelStyle: components.Label(th, txt),
	}
}

func (l panelLabelStyle) Layout(gtx layout.Context) layout.Dimensions {
	return l.LabelStyle.Layout(gtx, l.th)
}

// panelEditorStyle delegates themed text editing to components.TextInput while
// preserving the panelEditor(th, ed, hint) builder shape.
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
	var textCol, hintCol, selCol color.NRGBA
	if th != nil {
		textCol = th.Pal.TextPrimary
		hintCol = th.Pal.TextMuted
		selCol = th.Pal.BgSelection
	}
	return panelEditorStyle{
		th:             th,
		ed:             ed,
		Hint:           hint,
		TextSize:       minPanelTextSize,
		Color:          textCol,
		HintColor:      hintCol,
		SelectionColor: selCol,
	}
}

func (e panelEditorStyle) Layout(gtx layout.Context) layout.Dimensions {
	return components.TextInput(gtx, e.th, e.ed, e.Hint, components.TextInputOpts{
		TextSize: e.TextSize,
		Font:     e.Font,
	})
}

// panelScrollList delegates virtualized scrolling to components.ScrollList.
func panelScrollList(gtx layout.Context, th *theme.Theme, list *widget.List, length int, element layout.ListElement) layout.Dimensions {
	return components.ScrollList(gtx, th, list, length, element)
}

// panelCenteredLabel delegates cap-height optical centering to components.CenteredText.
func panelCenteredLabel(gtx layout.Context, h int, alignX layout.Direction, lbl panelLabelStyle) layout.Dimensions {
	return components.CenteredText(gtx, lbl.th, h, alignX, lbl.LabelStyle)
}
