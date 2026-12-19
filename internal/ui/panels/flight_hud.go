package panels

import (
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/widget"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"strings"
	"sync"
)

// MixerDeckState holds retained Gio widget states for the Custom Switches & Sliders
// deck and Movable Part Linker UI.
type MixerDeckState struct {
	btnAddSwitch widget.Clickable
	btnAddSlider widget.Clickable
	clicks       map[string]*widget.Clickable
	sliders      map[string]*widget.Float
	nextChanIdx  map[string]int
}

func (s *MixerDeckState) click(key string) *widget.Clickable {
	if s.clicks == nil {
		s.clicks = make(map[string]*widget.Clickable)
	}
	c, ok := s.clicks[key]
	if !ok {
		c = &widget.Clickable{}
		s.clicks[key] = c
	}
	return c
}

func (s *MixerDeckState) slider(key string) *widget.Float {
	if s.sliders == nil {
		s.sliders = make(map[string]*widget.Float)
	}
	fl, ok := s.sliders[key]
	if !ok {
		fl = &widget.Float{}
		s.sliders[key] = fl
	}
	return fl
}

type flyOverlayWidgets struct {
	btnFlyTop      widget.Clickable
	btnResetAir    widget.Clickable
	btnResetRunway widget.Clickable
	btnExitFly     widget.Clickable
	swClicks       map[kinematics.InputChannel]*widget.Clickable
	slFloats       map[kinematics.InputChannel]*widget.Float
}

var (
	flyWidgetsMu sync.Mutex
	flyWidgets   = make(map[*app.Controller]*flyOverlayWidgets)
)

func getFlyWidgets(ctrl *app.Controller) *flyOverlayWidgets {
	flyWidgetsMu.Lock()
	defer flyWidgetsMu.Unlock()
	w, ok := flyWidgets[ctrl]
	if !ok {
		w = &flyOverlayWidgets{
			swClicks: make(map[kinematics.InputChannel]*widget.Clickable),
			slFloats: make(map[kinematics.InputChannel]*widget.Float),
		}
		flyWidgets[ctrl] = w
	}
	return w
}

func (w *flyOverlayWidgets) switchClick(id kinematics.InputChannel) *widget.Clickable {
	clk, ok := w.swClicks[id]
	if !ok {
		clk = &widget.Clickable{}
		w.swClicks[id] = clk
	}
	return clk
}

// LayoutFlyTopBarButton renders the canonical industrial "FLY" (or "EXIT FLY" Danger
// when active) toggle button for the flight workspace.
func LayoutFlyTopBarButton(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	if ctrl == nil {
		return layout.Dimensions{}
	}
	w := getFlyWidgets(ctrl)
	active := ctrl.LiveFlyActive
	lbl := "FLY"
	variant := components.ButtonSecondary
	if active {
		lbl = "EXIT FLY"
		variant = components.ButtonDanger
	}
	return components.Button(gtx, th, &w.btnFlyTop, lbl, variant, components.ButtonCompact, active, func() {
		ctrl.ToggleLiveFlight()
	})
}

// HandleFlyKeyInput routes keyboard flight controls (W/S/A/D/Q/E/Shift/Control/F/B/G/C/1..4/R/Escape)
// into the live 6-DOF flight controller and Custom Switches when Live Fly Mode is active.
func HandleFlyKeyInput(ctrl *app.Controller, keyName string, pressed bool) bool {
	if ctrl == nil || !ctrl.LiveFlyActive {
		return false
	}
	k := strings.ToUpper(strings.TrimSpace(keyName))
	switch k {
	case "W", "ARROWUP", "UP":
		ctrl.LiveFly.Input.KeyPitchDown = pressed
		return true
	case "S", "ARROWDOWN", "DOWN":
		ctrl.LiveFly.Input.KeyPitchUp = pressed
		return true
	case "A", "ARROWLEFT", "LEFT":
		ctrl.LiveFly.Input.KeyRollLeft = pressed
		return true
	case "D", "ARROWRIGHT", "RIGHT":
		ctrl.LiveFly.Input.KeyRollRight = pressed
		return true
	case "Q":
		ctrl.LiveFly.Input.KeyYawLeft = pressed
		return true
	case "E":
		ctrl.LiveFly.Input.KeyYawRight = pressed
		return true
	case "SHIFT", "SHIFTLEFT", "SHIFTRIGHT", "LSHIFT", "RSHIFT":
		ctrl.LiveFly.Input.KeyThrUp = pressed
		return true
	case "CONTROL", "CTRL", "CONTROLLEFT", "CONTROLRIGHT", "LCTRL", "RCTRL":
		ctrl.LiveFly.Input.KeyThrDown = pressed
		return true
	}

	if !pressed {
		return false
	}

	mx := ctrl.EnsureControlMixer()
	switch k {
	case "F":
		flaps := ctrl.LiveFly.Input.Flaps
		switch {
		case flaps < 0.25:
			ctrl.LiveFly.Input.Flaps = 0.5
		case flaps < 0.75:
			ctrl.LiveFly.Input.Flaps = 1.0
		default:
			ctrl.LiveFly.Input.Flaps = 0.0
		}
		ctrl.MarkDirty(app.DirtyTelemetry | app.DirtyLayout)
		return true
	case "B":
		if on, ok := mx.ToggleSwitch(kinematics.ChannelSW1); ok {
			if on {
				ctrl.LiveFly.Input.Airbrake = 1.0
			} else {
				ctrl.LiveFly.Input.Airbrake = 0.0
			}
			ctrl.MarkDirty(app.DirtyTelemetry | app.DirtyLayout)
		}
		return true
	case "G":
		if on, ok := mx.ToggleSwitch(kinematics.ChannelSW2); ok {
			if on {
				ctrl.LiveFly.Input.Gear = 1.0
			} else {
				ctrl.LiveFly.Input.Gear = 0.0
			}
			ctrl.MarkDirty(app.DirtyTelemetry | app.DirtyLayout)
		}
		return true
	case "C":
		mx.ToggleSwitch(kinematics.ChannelSW3)
		ctrl.MarkDirty(app.DirtyTelemetry | app.DirtyLayout)
		return true
	case "1", "2", "3", "4":
		ch := kinematics.InputChannel("sw" + k)
		if on, ok := mx.ToggleSwitch(ch); ok {
			if ch == kinematics.ChannelSW1 {
				if on {
					ctrl.LiveFly.Input.Airbrake = 1.0
				} else {
					ctrl.LiveFly.Input.Airbrake = 0.0
				}
			} else if ch == kinematics.ChannelSW2 {
				if on {
					ctrl.LiveFly.Input.Gear = 1.0
				} else {
					ctrl.LiveFly.Input.Gear = 0.0
				}
			}
			ctrl.MarkDirty(app.DirtyTelemetry | app.DirtyLayout)
		}
		return true
	case "R":
		if ctrl.LiveFly.StartMode == "runway" {
			ctrl.ResetLiveFlightRunway()
		} else {
			ctrl.ResetLiveFlightAirborne()
		}
		return true
	case "ESCAPE", "ESC":
		ctrl.StopLiveFlight()
		return true
	}
	return false
}
