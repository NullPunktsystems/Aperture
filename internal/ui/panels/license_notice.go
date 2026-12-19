package panels

import (
	"image"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// layoutLicenseNoticeStrip renders a quiet, non-blocking inline notice bar
// with an "Activate .nplic..." trigger for locked commercial capabilities.
func layoutLicenseNoticeStrip(
	gtx layout.Context,
	th *theme.Theme,
	msg string,
	btn *widget.Clickable,
	onActivate func(),
) layout.Dimensions {
	if th == nil || msg == "" {
		return layout.Dimensions{}
	}
	h := gtx.Dp(unit.Dp(30))
	w := max(1, gtx.Constraints.Max.X)
	paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(w, h))
	sgtx.Constraints.Min.Y = 0
	return layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8)}.Layout(sgtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				lbl := components.Label(th, msg)
				lbl.TextSize = unit.Sp(12)
				lbl.MaxLines = 1
				lbl.Color = th.Pal.TextSecondary
				return components.CenteredText(gtx, th, h, layout.W, lbl)
			}),
			layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				if btn == nil || onActivate == nil {
					return layout.Dimensions{}
				}
				return components.ToolButton(gtx, th, btn, "Activate .nplic...", false, onActivate)
			}),
		)
	})
}
