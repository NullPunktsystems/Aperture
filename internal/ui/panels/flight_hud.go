package panels

import (
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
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

// layoutMachinedFlyButton renders a razor-sharp machined aerospace CAD control button
// (2dp bevel, muted dark/light fill, 1px hairline border, 2px left status indicator bar).
func layoutMachinedFlyButton(gtx layout.Context, th *theme.Theme, clk *widget.Clickable, label string, active bool, onClick func()) layout.Dimensions {
	if clk != nil {
		for clk.Clicked(gtx) {
			if onClick != nil {
				onClick()
			}
		}
	}

	h := gtx.Dp(unit.Dp(24))

	var bg, hoverBg, border, fg color.NRGBA
	if active {
		if th.Dark {
			bg = color.NRGBA{R: 0x6E, G: 0x24, B: 0x24, A: 0xFF}
			hoverBg = color.NRGBA{R: 0x7E, G: 0x2C, B: 0x2C, A: 0xFF}
			border = color.NRGBA{R: 0xC9, G: 0x5B, B: 0x5B, A: 0xFF}
			fg = color.NRGBA{R: 0xF8, G: 0xE5, B: 0xE5, A: 0xFF}
		} else {
			bg = color.NRGBA{R: 0xF5, G: 0xDC, B: 0xDC, A: 0xFF}
			hoverBg = color.NRGBA{R: 0xEB, G: 0xCA, B: 0xCA, A: 0xFF}
			border = color.NRGBA{R: 0xB8, G: 0x3B, B: 0x3B, A: 0xFF}
			fg = color.NRGBA{R: 0x6E, G: 0x16, B: 0x16, A: 0xFF}
		}
	} else {
		bg = th.Pal.BgElevated
		hoverBg = th.Pal.BgHover
		border = th.Pal.BorderStrong
		fg = th.Pal.TextPrimary
	}

	draw := func(gtx layout.Context) layout.Dimensions {
		fill := bg
		if clk != nil && clk.Hovered() {
			fill = hoverBg
		}
		macro := op.Record(gtx.Ops)
		igtx := gtx
		igtx.Constraints.Min = image.Pt(0, h)
		igtx.Constraints.Max.Y = h
		dims := layout.Inset{Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(igtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(12)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = fg
				return lbl.Layout(gtx)
			})
		})
		call := macro.Stop()

		w := max(dims.Size.X, gtx.Constraints.Min.X)
		rect := image.Rect(0, 0, w, h)
		paint.FillShape(gtx.Ops, fill, clip.Rect(rect).Op())
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: clip.Rect(rect).Path(), Width: 1}.Op())
		call.Add(gtx.Ops)
		return layout.Dimensions{Size: rect.Max}
	}

	if clk == nil {
		return draw(gtx)
	}
	return clk.Layout(gtx, draw)
}

// LayoutFlyTopBarButton renders the machined industrial "FLY" (or muted crimson "EXIT FLY"
// when active) toggle button for the IDE top bar and flight docks.
func LayoutFlyTopBarButton(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	if ctrl == nil {
		return layout.Dimensions{}
	}
	w := getFlyWidgets(ctrl)
	active := ctrl.LiveFlyActive
	lbl := "FLY"
	if active {
		lbl = "EXIT FLY"
	}
	return layoutMachinedFlyButton(gtx, th, &w.btnFlyTop, lbl, active, func() {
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
