package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"
	"strings"
	"sync"

	"gioui.org/f32"
	"gioui.org/font"
	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/op/clip"
	"gioui.org/op/paint"
	"gioui.org/unit"
	"gioui.org/widget"
	"gioui.org/widget/material"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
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

// LayoutFlyViewportOverlay renders the industrial CAD Fighter Test-Flight HUD directly
// over the 3D viewport: artificial horizon + pitch ladder (-20°..+20°), left Airspeed
// (KTAS / Mach) tape, right Altitude (m) + VSI tape, top heading tape, AoA / G-Load /
// Fuel (kg) / Thrust (kN) / Flap & Gear status indicators, and live flight controls.
// Strictly uses Nullpunkt Signal Orange + Precision Graphite (zero green fills).
func LayoutFlyViewportOverlay(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	if ctrl == nil || (!ctrl.LiveFlyActive && !ctrl.Viewport.ShowFlightHUD) {
		return layout.Dimensions{}
	}
	sz := gtx.Constraints.Max
	if sz.X < 280 || sz.Y < 200 {
		return layout.Dimensions{Size: sz}
	}

	pal := makeCADOverlayPalette(th)
	w := getFlyWidgets(ctrl)
	mx := ctrl.EnsureControlMixer()

	// Resolve telemetry: live 6-DOF sim when flying, or coupled nominal flight-test telemetry
	// when inspecting via the viewport Flight HUD toggle.
	t := ctrl.LiveFly.Telemetry
	fuelKg := 0.0
	if ctrl.LiveMass.FuelKg > 0 {
		fuelKg = ctrl.LiveMass.FuelKg
	} else if ctrl.LiveMass.MassKg > 0 {
		fuelFrac := ctrl.FuelFraction
		if fuelFrac <= 0 {
			fuelFrac = 0.28
		}
		fuelKg = ctrl.LiveMass.MassKg * fuelFrac * 0.35
	} else {
		fuelKg = 3420.0
	}
	flapDeg := ctrl.FlapDeg
	gearDown := ctrl.GearDeploy01 >= 0.5
	if ctrl.LiveFlyActive {
		flapDeg = ctrl.LiveFly.Input.Flaps * 30.0
		gearDown = ctrl.LiveFly.Input.Gear >= 0.5
		if t.FuelPct > 0 {
			fuelKg = 4200.0 * (t.FuelPct / 100.0)
		}
	} else {
		mach := ctrl.AeroMach
		if mach <= 0.05 {
			mach = 0.82
		}
		altM := ctrl.PropAltM
		if altM <= 10 {
			altM = 6500.0
		}
		aSound := 340.3 - 0.004*math.Min(altM, 11000.0)
		tasMS := mach * aSound
		thrustKN := ctrl.LiveProp.NetThrustKN
		if thrustKN <= 0.5 {
			thrustKN = 118.4
		}
		t = app.LiveFlyTelemetry{
			AirspeedMS:  tasMS,
			AirspeedKts: tasMS * 1.94384,
			Mach:        mach,
			AltM:        altM,
			AltFt:       altM * 3.28084,
			VSIMS:       4.2,
			VSIFpm:      4.2 * 196.85,
			HeadingDeg:  285.0,
			PitchDeg:    3.4,
			RollDeg:     -4.5,
			AoADeg:      3.8,
			BetaDeg:     0.2,
			GLoad:       1.08,
			ThrottlePct: math.Max(78.0, ctrl.PropPLA*100.0),
			ThrustKN:    thrustKN,
			FuelPct:     81.0,
			Afterburner: ctrl.PropPLA > 0.88,
		}
	}

	hudAccent := pal.signalOrange
	hudInk := pal.inkPrimary
	hudDim := pal.inkSecondary
	hudSteel := pal.steelBlue
	hudAmber := pal.amber
	hudRed := pal.crimson
	hudBg := pal.plateBg
	hudBorder := pal.plateBorder

	// 1. Subtle perspective runway / ground reference cues when low or on runway in Live Fly.
	if ctrl.LiveFlyActive && t.AltM < 250.0 {
		drawRunwayGroundCue(gtx, sz, ctrl.LiveFly.Ground, hudBorder, hudAccent)
	}

	// 2. Central Artificial Horizon, Pitch Ladder (-20..+20 deg), Boresight & Velocity Vector.
	cx := float32(sz.X) * 0.5
	cy := float32(sz.Y) * 0.47
	hudR := float32(min(sz.X, sz.Y)) * 0.30
	attBox := image.Rect(int(cx-hudR), int(cy-hudR*0.84), int(cx+hudR), int(cy+hudR*0.84))
	pxPerDeg := float32(attBox.Dy()) / 38.0

	attClip := clip.Rect(attBox).Push(gtx.Ops)
	rollRad := t.RollDeg * math.Pi / 180.0
	cosR := float32(math.Cos(-rollRad))
	sinR := float32(math.Sin(-rollRad))
	rotPt := func(lx, ly float32) f32.Point {
		return f32.Pt(cx+lx*cosR-ly*sinR, cy+lx*sinR+ly*cosR)
	}
	pitchShift := float32(t.PitchDeg) * pxPerDeg

	// Horizon line with center gap.
	var hor clip.Path
	hor.Begin(gtx.Ops)
	hor.MoveTo(rotPt(-hudR*0.95, pitchShift))
	hor.LineTo(rotPt(-30, pitchShift))
	hor.MoveTo(rotPt(30, pitchShift))
	hor.LineTo(rotPt(hudR*0.95, pitchShift))
	paint.FillShape(gtx.Ops, hudAccent, clip.Stroke{Path: hor.End(), Width: 2.0}.Op())

	// Pitch ladder rungs (+5, +10, +20 deg in crisp ink, -5, -10, -20 deg in muted amber).
	var ladderPos clip.Path
	ladderPos.Begin(gtx.Ops)
	for _, deg := range []float32{5, 10, 20} {
		ly := pitchShift - deg*pxPerDeg
		halfW := float32(36)
		if deg >= 10 {
			halfW = 54
		}
		ladderPos.MoveTo(rotPt(-halfW, ly))
		ladderPos.LineTo(rotPt(-16, ly))
		ladderPos.MoveTo(rotPt(16, ly))
		ladderPos.LineTo(rotPt(halfW, ly))
		ladderPos.MoveTo(rotPt(-halfW, ly))
		ladderPos.LineTo(rotPt(-halfW, ly+7))
		ladderPos.MoveTo(rotPt(halfW, ly))
		ladderPos.LineTo(rotPt(halfW, ly+7))
	}
	paint.FillShape(gtx.Ops, hudInk, clip.Stroke{Path: ladderPos.End(), Width: 1.5}.Op())

	var ladderNeg clip.Path
	ladderNeg.Begin(gtx.Ops)
	for _, deg := range []float32{-20, -10, -5} {
		ly := pitchShift - deg*pxPerDeg
		halfW := float32(36)
		if deg <= -10 {
			halfW = 54
		}
		ladderNeg.MoveTo(rotPt(-halfW, ly))
		ladderNeg.LineTo(rotPt(-16, ly))
		ladderNeg.MoveTo(rotPt(16, ly))
		ladderNeg.LineTo(rotPt(halfW, ly))
		ladderNeg.MoveTo(rotPt(-halfW, ly))
		ladderNeg.LineTo(rotPt(-halfW, ly-7))
		ladderNeg.MoveTo(rotPt(halfW, ly))
		ladderNeg.LineTo(rotPt(halfW, ly-7))
	}
	paint.FillShape(gtx.Ops, hudAmber, clip.Stroke{Path: ladderNeg.End(), Width: 1.5}.Op())

	// Pitch ladder degree labels (drawn after paths are closed).
	for _, deg := range []float32{-20, -10, 10, 20} {
		ly := pitchShift - deg*pxPerDeg
		const halfW = float32(54)
		lblPtL := rotPt(-halfW-30, ly-7)
		lblPtR := rotPt(halfW+6, ly-7)
		lblTxt := fmt.Sprintf("%+02.0f", deg)
		lblCol := hudInk
		if deg < 0 {
			lblCol = hudAmber
		}
		drawOverlayText(gtx, th, lblTxt, int(lblPtL.X), int(lblPtL.Y), unit.Sp(12), lblCol)
		drawOverlayText(gtx, th, lblTxt, int(lblPtR.X), int(lblPtR.Y), unit.Sp(12), lblCol)
	}

	// Aircraft boresight waterline (Signal Orange).
	var wl clip.Path
	wl.Begin(gtx.Ops)
	wl.MoveTo(f32.Pt(cx-26, cy))
	wl.LineTo(f32.Pt(cx-8, cy))
	wl.LineTo(f32.Pt(cx-8, cy+6))
	wl.MoveTo(f32.Pt(cx+8, cy+6))
	wl.LineTo(f32.Pt(cx+8, cy))
	wl.LineTo(f32.Pt(cx+26, cy))
	paint.FillShape(gtx.Ops, hudAccent, clip.Stroke{Path: wl.End(), Width: 2.2}.Op())

	// Flight-Path Marker (velocity vector) displaced by AoA & Beta (Steel-Blue).
	fpmX := cx + float32(t.BetaDeg)*pxPerDeg
	fpmY := cy + float32(t.AoADeg)*pxPerDeg
	var fpm clip.Path
	fpm.Begin(gtx.Ops)
	const rFPM = float32(7.0)
	for i := 0; i <= 16; i++ {
		ang := float64(i) * 2.0 * math.Pi / 16.0
		pt := f32.Pt(fpmX+rFPM*float32(math.Cos(ang)), fpmY+rFPM*float32(math.Sin(ang)))
		if i == 0 {
			fpm.MoveTo(pt)
		} else {
			fpm.LineTo(pt)
		}
	}
	fpm.MoveTo(f32.Pt(fpmX-18, fpmY))
	fpm.LineTo(f32.Pt(fpmX-rFPM, fpmY))
	fpm.MoveTo(f32.Pt(fpmX+rFPM, fpmY))
	fpm.LineTo(f32.Pt(fpmX+18, fpmY))
	fpm.MoveTo(f32.Pt(fpmX, fpmY-rFPM))
	fpm.LineTo(f32.Pt(fpmX, fpmY-13))
	paint.FillShape(gtx.Ops, hudSteel, clip.Stroke{Path: fpm.End(), Width: 1.8}.Op())
	attClip.Pop()

	// 3. Top Compass Heading Tape with scrolling ticks & lubber caret.
	hdgW := min(340, sz.X-240)
	if hdgW < 220 {
		hdgW = min(220, sz.X-24)
	}
	hdgBox := image.Rect(sz.X/2-hdgW/2, 10, sz.X/2+hdgW/2, 48)
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(hdgBox).Op())
	drawBoxOutline(gtx.Ops, hdgBox, hudBorder)
	paint.FillShape(gtx.Ops, hudAccent, clip.Rect{Min: image.Pt(hdgBox.Min.X, hdgBox.Min.Y), Max: image.Pt(hdgBox.Max.X, hdgBox.Min.Y+2)}.Op())

	// Draw compass tick marks across [-30..+30 deg] around current heading.
	hdgMidX := float32(hdgBox.Min.X+hdgBox.Max.X) * 0.5
	pxPerHdgDeg := float32(hdgW-24) / 60.0
	baseHdg := math.Floor(t.HeadingDeg/5.0) * 5.0
	var hdgTicks clip.Path
	hdgTicks.Begin(gtx.Ops)
	for off := -30.0; off <= 30.0; off += 5.0 {
		deg := baseHdg + off
		tx := hdgMidX + float32(deg-t.HeadingDeg)*pxPerHdgDeg
		if tx < float32(hdgBox.Min.X+8) || tx > float32(hdgBox.Max.X-8) {
			continue
		}
		tickH := float32(5)
		if int(math.Abs(deg))%10 == 0 {
			tickH = 9
		}
		hdgTicks.MoveTo(f32.Pt(tx, float32(hdgBox.Max.Y-2)))
		hdgTicks.LineTo(f32.Pt(tx, float32(hdgBox.Max.Y-2)-tickH))
	}
	paint.FillShape(gtx.Ops, hudDim, clip.Stroke{Path: hdgTicks.End(), Width: 1.2}.Op())

	// Center lubber caret.
	var caret clip.Path
	caret.Begin(gtx.Ops)
	caret.MoveTo(f32.Pt(hdgMidX, float32(hdgBox.Max.Y-11)))
	caret.LineTo(f32.Pt(hdgMidX-5, float32(hdgBox.Max.Y-3)))
	caret.LineTo(f32.Pt(hdgMidX+5, float32(hdgBox.Max.Y-3)))
	caret.Close()
	paint.FillShape(gtx.Ops, hudAccent, clip.Outline{Path: caret.End()}.Op())

	drawOverlayText(gtx, th, fmt.Sprintf("HDG %03.0f°", math.Mod(t.HeadingDeg+360, 360)), hdgBox.Min.X+10, hdgBox.Min.Y+8, unit.Sp(13), hudInk)
	modeBadge := "TEST HUD"
	modeCol := hudAccent
	if ctrl.LiveFlyActive {
		modeBadge = "AIRBORNE"
		modeCol = hudSteel
		if t.OnGround {
			modeBadge = "RUNWAY"
			modeCol = hudAmber
		}
		if t.StallWarn {
			modeBadge = "STALL WARN"
			modeCol = hudRed
		}
	}
	drawOverlayText(gtx, th, modeBadge, hdgBox.Max.X-92, hdgBox.Min.Y+8, unit.Sp(12), modeCol)

	// 4. Left Airspeed Tape (KTAS / Mach) with graduated scale ticks.
	spdBox := image.Rect(14, int(cy-104), 132, int(cy+104))
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(spdBox).Op())
	drawBoxOutline(gtx.Ops, spdBox, hudBorder)
	paint.FillShape(gtx.Ops, hudAccent, clip.Rect{Min: image.Pt(spdBox.Min.X, spdBox.Min.Y), Max: image.Pt(spdBox.Min.X+2, spdBox.Max.Y)}.Op())

	drawOverlayText(gtx, th, "KTAS", spdBox.Min.X+10, spdBox.Min.Y+8, unit.Sp(12), hudDim)
	var spdTicks clip.Path
	spdTicks.Begin(gtx.Ops)
	for i := -3; i <= 3; i++ {
		ty := cy + float32(i)*22
		tickW := float32(7)
		if i == 0 {
			tickW = 12
		}
		spdTicks.MoveTo(f32.Pt(float32(spdBox.Max.X-2), ty))
		spdTicks.LineTo(f32.Pt(float32(spdBox.Max.X-2)-tickW, ty))
	}
	paint.FillShape(gtx.Ops, hudDim, clip.Stroke{Path: spdTicks.End(), Width: 1.2}.Op())

	spdCallout := image.Rect(spdBox.Min.X+6, int(cy)-16, spdBox.Max.X-12, int(cy)+16)
	paint.FillShape(gtx.Ops, pal.signalTint, clip.Rect(spdCallout).Op())
	drawBoxOutline(gtx.Ops, spdCallout, hudAccent)
	drawOverlayText(gtx, th, fmt.Sprintf("%3.0f KT", t.AirspeedKts), spdCallout.Min.X+6, spdCallout.Min.Y+7, unit.Sp(14), hudInk)
	drawOverlayText(gtx, th, fmt.Sprintf("M %.2f", t.Mach), spdBox.Min.X+10, spdBox.Max.Y-44, unit.Sp(13), hudAccent)
	drawOverlayText(gtx, th, fmt.Sprintf("%.0f m/s", t.AirspeedMS), spdBox.Min.X+10, spdBox.Max.Y-24, unit.Sp(12), hudDim)

	// 5. Right Altitude (m) + VSI Tape with graduated scale ticks.
	altBox := image.Rect(sz.X-142, int(cy-104), sz.X-14, int(cy+104))
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(altBox).Op())
	drawBoxOutline(gtx.Ops, altBox, hudBorder)
	paint.FillShape(gtx.Ops, hudSteel, clip.Rect{Min: image.Pt(altBox.Max.X-2, altBox.Min.Y), Max: image.Pt(altBox.Max.X, altBox.Max.Y)}.Op())

	drawOverlayText(gtx, th, "ALT / m", altBox.Min.X+14, altBox.Min.Y+8, unit.Sp(12), hudDim)
	var altTicks clip.Path
	altTicks.Begin(gtx.Ops)
	for i := -3; i <= 3; i++ {
		ty := cy + float32(i)*22
		tickW := float32(7)
		if i == 0 {
			tickW = 12
		}
		altTicks.MoveTo(f32.Pt(float32(altBox.Min.X+2), ty))
		altTicks.LineTo(f32.Pt(float32(altBox.Min.X+2)+tickW, ty))
	}
	paint.FillShape(gtx.Ops, hudDim, clip.Stroke{Path: altTicks.End(), Width: 1.2}.Op())

	altCallout := image.Rect(altBox.Min.X+12, int(cy)-16, altBox.Max.X-6, int(cy)+16)
	paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(altCallout).Op())
	drawBoxOutline(gtx.Ops, altCallout, hudSteel)
	drawOverlayText(gtx, th, fmt.Sprintf("%5.0f m", t.AltM), altCallout.Min.X+6, altCallout.Min.Y+7, unit.Sp(14), hudInk)
	drawOverlayText(gtx, th, fmt.Sprintf("%.0f ft", t.AltFt), altBox.Min.X+14, altBox.Max.Y-44, unit.Sp(12), hudSteel)
	vsiCol := hudInk
	if t.VSIMS < -15 {
		vsiCol = hudAmber
	}
	drawOverlayText(gtx, th, fmt.Sprintf("VSI %+.1f m/s", t.VSIMS), altBox.Min.X+14, altBox.Max.Y-24, unit.Sp(12), vsiCol)

	// 6. Bottom-Left Telemetry: AoA / G-Load / Fuel (kg) / Thrust (kN) / Flap & Gear + Control Bars.
	blTop := sz.Y - 168
	if !ctrl.LiveFlyActive {
		blTop = sz.Y - 126
	}
	blBox := image.Rect(14, blTop, min(336, sz.X/2-8), sz.Y-34)
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(blBox).Op())
	drawBoxOutline(gtx.Ops, blBox, hudBorder)
	paint.FillShape(gtx.Ops, hudAccent, clip.Rect{Min: image.Pt(blBox.Min.X, blBox.Min.Y), Max: image.Pt(blBox.Min.X+2, blBox.Max.Y)}.Op())

	thrLabel := fmt.Sprintf("THR %3.0f%%", t.ThrottlePct)
	thrCol := hudAccent
	if t.Afterburner {
		thrLabel = fmt.Sprintf("AB  %3.0f%%", t.ThrottlePct)
		thrCol = hudAmber
	}
	gearTxt := "GEAR UP"
	gearCol := hudDim
	if gearDown {
		gearTxt = "GEAR DN"
		gearCol = hudAmber
	}
	drawOverlayText(gtx, th, fmt.Sprintf("AOA %+.1f°   G %+.2f   FUEL %.0f kg", t.AoADeg, t.GLoad, fuelKg), blBox.Min.X+10, blBox.Min.Y+8, unit.Sp(12), hudInk)
	drawOverlayText(gtx, th, fmt.Sprintf("%s · %.1f kN   FLAPS %2.0f°", thrLabel, t.ThrustKN, flapDeg), blBox.Min.X+10, blBox.Min.Y+28, unit.Sp(12), thrCol)
	drawOverlayText(gtx, th, fmt.Sprintf("%s   PITCH %+.1f°   ROLL %+.1f°", gearTxt, t.PitchDeg, t.RollDeg), blBox.Min.X+10, blBox.Min.Y+48, unit.Sp(12), gearCol)

	if ctrl.LiveFlyActive {
		bars := []struct {
			lbl string
			val float64
		}{
			{"PIT", ctrl.LiveFly.Input.Pitch},
			{"ROL", ctrl.LiveFly.Input.Roll},
			{"YAW", ctrl.LiveFly.Input.Yaw},
			{"FLP", ctrl.LiveFly.Input.Flaps},
		}
		barY := blBox.Min.Y + 72
		for _, b := range bars {
			drawOverlayText(gtx, th, b.lbl, blBox.Min.X+10, barY-2, unit.Sp(12), hudDim)
			trackX0 := blBox.Min.X + 48
			trackX1 := blBox.Max.X - 12
			track := image.Rect(trackX0, barY+3, trackX1, barY+10)
			paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(track).Op())
			midX := (trackX0 + trackX1) / 2
			fillX := midX + int(float64(trackX1-trackX0)*0.5*clampF64(b.val, -1, 1))
			xA, xB := min(midX, fillX), max(midX, fillX)
			if xB == xA {
				xB = xA + 2
			}
			paint.FillShape(gtx.Ops, hudAccent, clip.Rect(image.Rect(xA, barY+3, xB, barY+10)).Op())
			barY += 15
		}
	}

	// 7. Bottom-Right Interactive Quick-Toggle Flight Controls & Mode Actions.
	brW := min(374, sz.X/2-8)
	brTop := sz.Y - 158
	if !ctrl.LiveFlyActive {
		brTop = sz.Y - 96
	}
	brBox := image.Rect(sz.X-brW-14, brTop, sz.X-14, sz.Y-34)
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(brBox).Op())
	drawBoxOutline(gtx.Ops, brBox, hudBorder)

	brOff := op.Offset(brBox.Min).Push(gtx.Ops)
	brGtx := gtx
	brGtx.Constraints = layout.Exact(brBox.Size())
	layout.UniformInset(unit.Dp(8)).Layout(brGtx, func(gtx layout.Context) layout.Dimensions {
		if !ctrl.LiveFlyActive {
			return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &w.btnResetAir, "Launch 6-DOF Fly", true, func() {
								if !ctrl.LiveFlyActive {
									ctrl.ToggleLiveFlight()
								}
								ctrl.ResetLiveFlightAirborne()
							})
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &w.btnResetRunway, "Runway Takeoff", false, func() {
								if !ctrl.LiveFlyActive {
									ctrl.ToggleLiveFlight()
								}
								ctrl.ResetLiveFlightRunway()
							})
						}),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &w.btnExitFly, "Hide HUD", false, func() {
								ctrl.Viewport.ShowFlightHUD = false
								ctrl.MarkDirty(app.DirtyLayout)
							})
						}),
					)
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					lbl := material.Body2(th.Mat, "FIGHTER TEST-FLIGHT HUD · Live Aero / Prop / Plant")
					lbl.TextSize = unit.Sp(12)
					lbl.Color = hudDim
					lbl.MaxLines = 1
					return lbl.Layout(gtx)
				}),
			)
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &w.btnResetAir, "Airborne", ctrl.LiveFly.StartMode == "airborne", func() {
							ctrl.ResetLiveFlightAirborne()
						})
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(4)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, &w.btnResetRunway, "Runway Takeoff", ctrl.LiveFly.StartMode == "runway", func() {
							ctrl.ResetLiveFlightRunway()
						})
					}),
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions { return layout.Dimensions{} }),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layoutMachinedFlyButton(gtx, th, &w.btnExitFly, "EXIT FLY", true, func() {
							ctrl.StopLiveFlight()
						})
					}),
				)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				var swChildren []layout.FlexChild
				for i := 0; i < len(mx.Switches) && i < 4; i++ {
					sw := mx.Switches[i]
					clk := w.switchClick(sw.ID)
					swID := sw.ID
					swLbl := strings.ToUpper(string(sw.ID))
					if sw.Hotkey != "" {
						swLbl = fmt.Sprintf("%s[%s]", swLbl, sw.Hotkey)
					}
					swOn := sw.On
					swChildren = append(swChildren, layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, clk, swLbl, swOn, func() {
								if next, ok := mx.ToggleSwitch(swID); ok {
									if swID == kinematics.ChannelSW1 {
										if next {
											ctrl.LiveFly.Input.Airbrake = 1
										} else {
											ctrl.LiveFly.Input.Airbrake = 0
										}
									} else if swID == kinematics.ChannelSW2 {
										if next {
											ctrl.LiveFly.Input.Gear = 1
										} else {
											ctrl.LiveFly.Input.Gear = 0
										}
									}
									ctrl.SyncMixerToRig(nil, 0, true)
								}
							})
						})
					}))
				}
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx, swChildren...)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "W/S Pitch · A/D Roll · Q/E Yaw · Shift/Ctrl Thr")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = hudInk
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, "F Flaps · B Brake · G Gear · 1-4 Sw · R Reset · Esc Exit")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = hudDim
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
		)
	})
	brOff.Pop()

	return layout.Dimensions{Size: sz}
}

func drawRunwayGroundCue(gtx layout.Context, sz image.Point, g app.RunwayGroundTransform, dimCol, brightCol color.NRGBA) {
	cx := float32(sz.X) * 0.5
	horizonY := float32(sz.Y) * 0.62
	bottomY := float32(sz.Y) - 10

	var p clip.Path
	p.Begin(gtx.Ops)
	// Runway edge perspective lines.
	p.MoveTo(f32.Pt(cx-26, horizonY))
	p.LineTo(f32.Pt(cx-190, bottomY))
	p.MoveTo(f32.Pt(cx+26, horizonY))
	p.LineTo(f32.Pt(cx+190, bottomY))
	paint.FillShape(gtx.Ops, dimCol, clip.Stroke{Path: p.End(), Width: 1.5}.Op())

	// Moving runway centerline dashes driven by RunwayOffsetM.
	phase := float32(math.Mod(g.RunwayOffsetM, 50.0) / 50.0)
	if phase < 0 {
		phase += 1.0
	}
	var dashes clip.Path
	dashes.Begin(gtx.Ops)
	for i := 0; i < 6; i++ {
		t0 := (float32(i) + phase) / 6.0
		t1 := t0 + 0.08
		if t1 > 1.0 {
			t1 = 1.0
		}
		y0 := horizonY + t0*t0*(bottomY-horizonY)
		y1 := horizonY + t1*t1*(bottomY-horizonY)
		dashes.MoveTo(f32.Pt(cx, y0))
		dashes.LineTo(f32.Pt(cx, y1))
	}
	paint.FillShape(gtx.Ops, brightCol, clip.Stroke{Path: dashes.End(), Width: 2.0}.Op())
}

// BuildControlMixerRows constructs the interactive Custom Switches & Sliders Deck
// plus Movable Part Linker UI rows (all >= 12sp) for embedding in the Moving Surfaces
// and Flight docks.
func BuildControlMixerRows(th *theme.Theme, ctrl *app.Controller, st *MixerDeckState) []func(gtx layout.Context) layout.Dimensions {
	if ctrl == nil || st == nil {
		return nil
	}
	mx := ctrl.EnsureControlMixer()
	if st.nextChanIdx == nil {
		st.nextChanIdx = make(map[string]int)
	}
	var rows []func(gtx layout.Context) layout.Dimensions

	// 1. Custom Switches Deck Header + "+ Switch" button.
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Custom Switches", true, nil)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &st.btnAddSwitch, "+ Switch", false, func() {
						mx.AddCustomSwitch(fmt.Sprintf("Custom SW %d", len(mx.Switches)+1), "")
						ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			}),
		)
	})

	for i := range mx.Switches {
		sw := mx.Switches[i]
		swID := sw.ID
		even := i%2 == 1
		lbl := fmt.Sprintf("%s · %s", strings.ToUpper(string(sw.ID)), sw.Name)
		if sw.Hotkey != "" {
			lbl = fmt.Sprintf("%s [%s]", lbl, sw.Hotkey)
		}
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropRowToggle(gtx, th, lbl, sw.On, even, st.click("sw_"+string(swID)), func() {
				mx.ToggleSwitch(swID)
				ctrl.SyncMixerToRig(nil, 0, true)
			})
		})
	}

	// 2. Custom Sliders Deck Header + "+ Slider" button.
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "Custom Sliders", true, nil)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &st.btnAddSlider, "+ Slider", false, func() {
						mx.AddCustomSlider(fmt.Sprintf("Custom SL %d", len(mx.Sliders)+1), -1.0, 1.0)
						ctrl.MarkDirty(app.DirtyLayout)
					})
				})
			}),
		)
	})

	for i := range mx.Sliders {
		sl := mx.Sliders[i]
		slID := sl.ID
		slMin, slMax := sl.Min, sl.Max
		even := i%2 == 1
		fl := st.slider("sl_" + string(slID))
		components.SetSliderNorm(fl, sl.Value, slMin, slMax)
		lbl := fmt.Sprintf("%s · %s", strings.ToUpper(string(sl.ID)), sl.Name)
		valTxt := fmt.Sprintf("%+.2f", sl.Value)
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			d, ch := components.PropRowSlider(gtx, th, lbl, valTxt, even, fl)
			if ch {
				mx.SetSlider(slID, components.SliderValue(fl, slMin, slMax))
				ctrl.SyncMixerToRig(nil, 0, true)
			}
			return d
		})
	}

	// 3. Movable Part Linker Section.
	rows = append(rows, func(gtx layout.Context) layout.Dimensions {
		return components.PropCategoryHeader(gtx, th, nil, "Movable Part Linker", true, nil)
	})

	var parts []kinematics.MovingPart
	if ctrl.LiveRig != nil {
		parts = ctrl.LiveRig.Parts
	}
	avail := mx.AvailableChannels()

	for _, part := range parts {
		p := part
		partID := p.ID
		partName := p.Name
		if partName == "" {
			partName = p.ID
		}
		var deflDeg float64
		if ctrl.LiveRig != nil {
			deflDeg = ctrl.LiveRig.EffectiveAngleDeg(p)
		}

		// Surface header row with "+ Link Channel" button.
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Left: unit.Dp(6), Right: unit.Dp(6), Top: unit.Dp(4), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
						lbl := material.Body2(th.Mat, fmt.Sprintf("%s  (%.1f°)", partName, deflDeg))
						lbl.TextSize = unit.Sp(12)
						lbl.Color = th.Pal.TextPrimary
						lbl.MaxLines = 1
						return lbl.Layout(gtx)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ToolButton(gtx, th, st.click("addlk_"+partID), "+ Link", false, func() {
							if len(avail) == 0 {
								return
							}
							idx := st.nextChanIdx[partID] % len(avail)
							st.nextChanIdx[partID] = idx + 1
							mx.AddLink(partID, avail[idx], 1.0, false)
							ctrl.SyncMixerToRig(nil, 0, true)
						})
					}),
				)
			})
		})

		// Active links for this surface with Gain -/+, Invert, and Remove buttons.
		for lkIdx := range mx.Links {
			lk := mx.Links[lkIdx]
			if lk.TargetSurfaceID != partID {
				continue
			}
			idx := lkIdx
			chName := lk.Channel.Label()
			gainTxt := fmt.Sprintf("%s × %.2f", chName, lk.Gain)
			if lk.Invert {
				gainTxt += " INV"
			}
			keyBase := fmt.Sprintf("lk_%s_%d", partID, idx)
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Left: unit.Dp(12), Right: unit.Dp(6), Top: unit.Dp(1), Bottom: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							lbl := material.Body2(th.Mat, gainTxt)
							lbl.TextSize = unit.Sp(12)
							lbl.Color = th.Pal.AccentPrimary
							lbl.MaxLines = 1
							return lbl.Layout(gtx)
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, st.click(keyBase+"_gm"), "-", false, func() {
								if idx < len(mx.Links) {
									mx.Links[idx].Gain = math.Round((mx.Links[idx].Gain-0.25)*100) / 100
									ctrl.SyncMixerToRig(nil, 0, true)
								}
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, st.click(keyBase+"_gp"), "+", false, func() {
								if idx < len(mx.Links) {
									mx.Links[idx].Gain = math.Round((mx.Links[idx].Gain+0.25)*100) / 100
									ctrl.SyncMixerToRig(nil, 0, true)
								}
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, st.click(keyBase+"_inv"), "Inv", lk.Invert, func() {
								if idx < len(mx.Links) {
									mx.Links[idx].Invert = !mx.Links[idx].Invert
									ctrl.SyncMixerToRig(nil, 0, true)
								}
							})
						}),
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, st.click(keyBase+"_del"), "×", false, func() {
								mx.RemoveLink(idx)
								ctrl.SyncMixerToRig(nil, 0, true)
							})
						}),
					)
				})
			})
		}
	}

	return rows
}
