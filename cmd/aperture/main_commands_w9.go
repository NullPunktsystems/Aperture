package main

import (
	"image"
	"sync"

	"github.com/NullPunktsystems/santokki/font"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"
	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/workbench"
)

type enterpriseModalState struct {
	activePanel dock.PanelID
	title       string
	backdropClk widget.Clickable
	cardClk     widget.Clickable
	closeClk    widget.Clickable
}

var enterpriseModals sync.Map // map[*ideShell]*enterpriseModalState

func (s *ideShell) enterpriseModal() *enterpriseModalState {
	if v, ok := enterpriseModals.Load(s); ok {
		return v.(*enterpriseModalState)
	}
	st := &enterpriseModalState{}
	actual, _ := enterpriseModals.LoadOrStore(s, st)
	return actual.(*enterpriseModalState)
}

func (s *ideShell) openEnterpriseModal(panelID dock.PanelID, title string) {
	st := s.enterpriseModal()
	st.activePanel = panelID
	st.title = title
	s.ctrl.MarkDirty(uiapp.DirtyLayout)
}

func (s *ideShell) closeEnterpriseModal() {
	st := s.enterpriseModal()
	if st.activePanel != "" {
		st.activePanel = ""
		st.title = ""
		s.ctrl.MarkDirty(uiapp.DirtyLayout)
	}
}

func (s *ideShell) isEnterpriseModalOpen() bool {
	if s == nil {
		return false
	}
	v, ok := enterpriseModals.Load(s)
	if !ok {
		return false
	}
	st, ok := v.(*enterpriseModalState)
	return ok && st != nil && st.activePanel != ""
}

func (s *ideShell) dispatchWave9Command(cmdID string) bool {
	switch cmdID {
	case "toggle_intent_bar":
		s.ToggleIntentBar()
		return true
	case "open_enterprise_reviews":
		s.openEnterpriseModal("enterprise_reviews", "ENTERPRISE COLLAB REVIEWS & AUDIT LOG")
		return true
	case "open_enterprise_signoff":
		s.openEnterpriseModal("enterprise_signoff", "CRYPTOGRAPHIC DESIGN SIGN-OFF")
		return true
	case "open_enterprise_library":
		s.openEnterpriseModal("enterprise_library", "ORG COMPONENT & AIRFOIL LIBRARY")
		return true
	default:
		return false
	}
}

func (s *ideShell) activeEnterpriseModalSlot() workbench.SlotFunc {
	if s == nil || s.ctrl == nil {
		return nil
	}
	st := s.enterpriseModal()
	if st.activePanel == "" {
		return nil
	}
	return func(gtx layout.Context, th *theme.Theme) layout.Dimensions {
		return s.layoutEnterpriseModal(gtx, th, st)
	}
}

func (s *ideShell) layoutEnterpriseModal(gtx layout.Context, th *theme.Theme, st *enterpriseModalState) layout.Dimensions {
	if st.activePanel == "" {
		return layout.Dimensions{}
	}
	for {
		ev, ok := gtx.Event(key.Filter{Name: key.NameEscape})
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			s.closeEnterpriseModal()
			return layout.Dimensions{}
		}
	}
	for st.cardClk.Clicked(gtx) {
	}
	for st.backdropClk.Clicked(gtx) {
		s.closeEnterpriseModal()
		return layout.Dimensions{}
	}
	for st.closeClk.Clicked(gtx) {
		s.closeEnterpriseModal()
		return layout.Dimensions{}
	}
	return layout.Stack{Alignment: layout.Center}.Layout(gtx,
		layout.Expanded(func(gtx layout.Context) layout.Dimensions {
			paint.FillShape(gtx.Ops, th.Pal.GlassShadow, clip.Rect{Max: gtx.Constraints.Max}.Op())
			return st.backdropClk.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: gtx.Constraints.Max}
			})
		}),
		layout.Stacked(func(gtx layout.Context) layout.Dimensions {
			modalW := min(gtx.Dp(unit.Dp(860)), max(gtx.Dp(unit.Dp(420)), gtx.Constraints.Max.X-gtx.Dp(unit.Dp(48))))
			modalH := min(gtx.Dp(unit.Dp(580)), max(gtx.Dp(unit.Dp(320)), gtx.Constraints.Max.Y-gtx.Dp(unit.Dp(64))))
			mgtx := gtx
			mgtx.Constraints = layout.Exact(image.Pt(modalW, modalH))
			return st.cardClk.Layout(mgtx, func(gtx layout.Context) layout.Dimensions {
				return components.GlassSurface(gtx, th, components.GlassOpts{
					Radius:   th.RadiusCard,
					Elevated: true,
				}, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							hdrH := gtx.Dp(unit.Dp(34))
							return components.HRow(gtx, hdrH, unit.Dp(12),
								layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
									lbl := components.Label(th, st.title)
									lbl.TextSize = unit.Sp(12)
									lbl.Font.Weight = font.SemiBold
									lbl.Color = th.Pal.TextPrimary
									return layout.W.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
										return lbl.Layout(gtx, th)
									})
								}),
								layout.Rigid(func(gtx layout.Context) layout.Dimensions {
									return components.Button(gtx, th, &st.closeClk, "Close [Esc]", components.ButtonGhost, components.ButtonCompact, false, func() {
										s.closeEnterpriseModal()
									})
								}),
							)
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							if p, ok := s.registry[st.activePanel]; ok && p != nil {
								return p.Layout(gtx, th)
							}
							return layout.Dimensions{Size: gtx.Constraints.Max}
						}),
					)
				})
			})
		}),
	)
}
