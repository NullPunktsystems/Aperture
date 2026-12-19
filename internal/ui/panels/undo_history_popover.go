package panels

import (
	"fmt"
	"image/color"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// UndoHistoryPopover renders an inspectable Undo/Redo history list with click-to-jump
// and 128-step capacity indicator (#73). Stage-2 B3 hooks a single button trigger to Toggle().
type UndoHistoryPopover struct {
	ctrl      *app.Controller
	open      bool
	list      widget.List
	rowClicks []widget.Clickable
	btnUndo   widget.Clickable
	btnRedo   widget.Clickable
	btnClose  widget.Clickable
}

// NewUndoHistoryPopover creates a new UndoHistoryPopover bound to ctrl.
func NewUndoHistoryPopover(ctrl *app.Controller) *UndoHistoryPopover {
	return &UndoHistoryPopover{
		ctrl: ctrl,
		list: widget.List{List: layout.List{Axis: layout.Vertical}},
	}
}

// Open shows the Undo History popover.
func (p *UndoHistoryPopover) Open() {
	if p != nil {
		p.open = true
	}
}

// Close hides the Undo History popover.
func (p *UndoHistoryPopover) Close() {
	if p != nil {
		p.open = false
	}
}

// Toggle flips the visibility of the Undo History popover.
func (p *UndoHistoryPopover) Toggle() {
	if p != nil {
		p.open = !p.open
	}
}

// IsOpen reports whether the Undo History popover is currently visible.
func (p *UndoHistoryPopover) IsOpen() bool {
	return p != nil && p.open
}

// Layout draws the Undo History popover card when open.
func (p *UndoHistoryPopover) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p == nil || !p.open || p.ctrl == nil || th == nil {
		return layout.Dimensions{}
	}
	entries := p.ctrl.UndoHistoryEntries()
	if len(p.rowClicks) < len(entries) {
		p.rowClicks = make([]widget.Clickable, len(entries))
	}

	popW := gtx.Dp(unit.Dp(320))
	if gtx.Constraints.Max.X > 0 && popW > gtx.Constraints.Max.X {
		popW = gtx.Constraints.Max.X
	}
	popMaxH := gtx.Dp(unit.Dp(360))
	if gtx.Constraints.Max.Y > 0 && popMaxH > gtx.Constraints.Max.Y {
		popMaxH = gtx.Constraints.Max.Y
	}
	pgtx := gtx
	pgtx.Constraints.Min.X = popW
	pgtx.Constraints.Max.X = popW
	pgtx.Constraints.Max.Y = popMaxH

	title := fmt.Sprintf("Undo History (%d/%d)", p.ctrl.UndoDepth(), app.MaxUndoSteps)
	return components.Card(pgtx, th, title, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Bottom: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ActionButton(gtx, th, &p.btnUndo, "Undo", false, color.NRGBA{}, func() {
										_ = p.ctrl.UndoAny()
									})
								}),
								layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.ActionButton(gtx, th, &p.btnRedo, "Redo", false, color.NRGBA{}, func() {
										_ = p.ctrl.RedoAny()
									})
								}),
							)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ActionButton(gtx, th, &p.btnClose, "Close", false, color.NRGBA{}, func() {
								p.Close()
							})
						}),
					)
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return p.list.Layout(gtx, len(entries), func(gtx layout.Context, idx int) layout.Dimensions {
					// Render newest steps at the top for fast inspection.
					revIdx := len(entries) - 1 - idx
					ent := entries[revIdx]
					clk := &p.rowClicks[revIdx]
					for clk.Clicked(gtx) {
						_ = p.ctrl.JumpToUndoStep(ent.Index)
						p.ctrl.MarkDirty(app.DirtyLayout | app.DirtySceneGeom)
					}
					return layout.Inset{Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
						return components.SelectableListRow(gtx, th, clk, components.SelectableListRowOpts{
							Selected: ent.IsCurrent,
							HeightDp: unit.Dp(34),
							PadH:     unit.Dp(8),
						}, func(gtx layout.Context) layout.Dimensions {
							return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle, Spacing: layout.SpaceBetween}.Layout(gtx,
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									lbl := panelLabel(th, fmt.Sprintf("%d. %s", ent.Index, ent.Description))
									lbl.TextSize = unit.Sp(12)
									lbl.MaxLines = 1
									if ent.IsCurrent {
										lbl.Font.Weight = font.SemiBold
										lbl.Color = th.Pal.TextPrimary
									} else if ent.IsRedo {
										lbl.Color = th.Pal.TextSecondary
									} else {
										lbl.Color = th.Pal.TextPrimary
									}
									return lbl.Layout(gtx)
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									tone := components.ToneNeutral
									if ent.IsCurrent {
										tone = components.ToneAccent
									}
									return layout.Inset{Left: unit.Dp(6)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return components.Badge(gtx, th, ent.Kind, tone)
									})
								}),
							)
						})
					})
				})
			}),
		)
	})
}
