package main

import (
	"context"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
)

type intentBarSlotState struct {
	barState     components.IntentBarState
	requestFocus bool
}

var intentBarSlots sync.Map // map[*ideShell]*intentBarSlotState

var intentBarToggleFilter = key.Filter{Name: "I", Required: key.ModShortcut}

func (s *ideShell) intentBarSlot() *intentBarSlotState {
	if v, ok := intentBarSlots.Load(s); ok {
		return v.(*intentBarSlotState)
	}
	st := &intentBarSlotState{}
	st.barState.Hint = "Aero 0.2-b intent (e.g. increase L/D > 16, static margin >= 10%)..."
	actual, _ := intentBarSlots.LoadOrStore(s, st)
	return actual.(*intentBarSlotState)
}

// ToggleIntentBar toggles the floating Aero Intent Bar overlay (Stage 2 command seam).
func (s *ideShell) ToggleIntentBar() bool {
	if s == nil || s.ctrl == nil {
		return false
	}
	open := s.ctrl.ToggleIntentBar()
	if open {
		s.intentBarSlot().requestFocus = true
	}
	return open
}

// SetIntentBarOpen opens or closes the floating Aero Intent Bar overlay.
func (s *ideShell) SetIntentBarOpen(open bool) {
	if s == nil || s.ctrl == nil {
		return
	}
	s.ctrl.SetIntentBarOpen(open)
	if open {
		s.intentBarSlot().requestFocus = true
	}
}

// pollIntentBarHotkey checks the Ctrl+I toggle shortcut with zero heap allocations.
func (s *ideShell) pollIntentBarHotkey(gtx layout.Context) {
	if s == nil || s.ctrl == nil || s.ctrl.IsLockModalOpen() || s.ctrl.LiveFlyActive {
		return
	}
	for {
		ev, ok := gtx.Event(intentBarToggleFilter)
		if !ok {
			break
		}
		if ke, ok := ev.(key.Event); ok && ke.State == key.Press {
			s.ToggleIntentBar()
		}
	}
}

// layoutIntentBarOverlay renders the floating Liquid Glass V4 Aero Intent Bar and
// transactional EngineeringDiffCard when open, with 0 allocations when closed.
func (s *ideShell) layoutIntentBarOverlay(gtx layout.Context) layout.Dimensions {
	if s == nil || s.ctrl == nil || s.th == nil {
		return layout.Dimensions{}
	}
	s.pollIntentBarHotkey(gtx)
	if !s.ctrl.IsIntentBarOpen() {
		return layout.Dimensions{}
	}

	slot := s.intentBarSlot()
	bridge := s.ctrl.IntentBridge()
	snap := bridge.Snapshot()

	if slot.requestFocus {
		slot.requestFocus = false
		gtx.Execute(key.FocusCmd{Tag: &slot.barState.Editor})
	}
	// Wire TrackEditorFocus before LayoutIntentBar so typing in the Intent Bar
	// suppresses all single-key viewport shortcuts in handleGlobalKeys.
	components.TrackEditorFocus(gtx, &slot.barState.Editor)

	slot.barState.Busy = snap.Busy
	slot.barState.Card = snap.Card

	var action components.IntentBarAction
	dims := layout.Inset{
		Top:   unit.Dp(64),
		Left:  unit.Dp(16),
		Right: unit.Dp(16),
	}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
		return layout.N.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
			maxW := min(gtx.Dp(unit.Dp(680)), gtx.Constraints.Max.X)
			if maxW < gtx.Dp(unit.Dp(280)) {
				maxW = gtx.Constraints.Max.X
			}
			cgtx := gtx
			cgtx.Constraints.Min.X = maxW
			cgtx.Constraints.Max.X = maxW
			return components.GlassSurface(cgtx, s.th, components.GlassOpts{
				Radius:   s.th.RadiusCard,
				Elevated: true,
			}, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{
					Top:    unit.Dp(6),
					Bottom: unit.Dp(6),
					Left:   unit.Dp(6),
					Right:  unit.Dp(6),
				}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					var d layout.Dimensions
					d, action = components.LayoutIntentBar(gtx, s.th, &slot.barState)
					return d
				})
			})
		})
	})

	switch action {
	case components.IntentBarSubmit:
		if err := bridge.SubmitIntent(slot.barState.Prompt()); err != nil {
			s.ctrl.PushToast(appbase.ToastWarning, err.Error(), 4*time.Second)
		}
	case components.IntentBarApply:
		if err := bridge.ApplyCard(context.Background()); err != nil {
			s.ctrl.PushToast(appbase.ToastError, err.Error(), 4*time.Second)
		} else {
			s.ctrl.PushToast(appbase.ToastSuccess, "Aero intent changes applied (Ctrl+Z to undo)", 3*time.Second)
		}
	case components.IntentBarUndo:
		if err := bridge.UndoCard(context.Background()); err != nil {
			s.ctrl.PushToast(appbase.ToastError, err.Error(), 4*time.Second)
		} else {
			s.ctrl.PushToast(appbase.ToastInfo, "Aero intent changes reverted", 3*time.Second)
		}
	case components.IntentBarDismiss:
		if snap.Card != nil {
			bridge.Dismiss()
		} else {
			s.SetIntentBarOpen(false)
		}
	}

	return dims
}
