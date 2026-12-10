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

	"github.com/cinderflaer/aperture/internal/ui/app"
	"github.com/cinderflaer/aperture/internal/ui/components"
	"github.com/cinderflaer/aperture/internal/ui/theme"
	"github.com/cinderflaer/aperture/pkg/kinematics"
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

	h := gtx.Dp(unit.Dp(26))
	rad := gtx.Dp(unit.Dp(2))

	var bg, hoverBg, border, accent, fg color.NRGBA
	if active {
		if th.Dark {
			bg = color.NRGBA{R: 0x6E, G: 0x24, B: 0x24, A: 0xFF}
			hoverBg = color.NRGBA{R: 0x7E, G: 0x2C, B: 0x2C, A: 0xFF}
			border = color.NRGBA{R: 0xC9, G: 0x5B, B: 0x5B, A: 0xFF}
			accent = color.NRGBA{R: 0xE0, G: 0x6C, B: 0x6C, A: 0xFF}
			fg = color.NRGBA{R: 0xF8, G: 0xE5, B: 0xE5, A: 0xFF}
		} else {
			bg = color.NRGBA{R: 0xF5, G: 0xDC, B: 0xDC, A: 0xFF}
			hoverBg = color.NRGBA{R: 0xEB, G: 0xCA, B: 0xCA, A: 0xFF}
			border = color.NRGBA{R: 0xB8, G: 0x3B, B: 0x3B, A: 0xFF}
			accent = color.NRGBA{R: 0xB8, G: 0x3B, B: 0x3B, A: 0xFF}
			fg = color.NRGBA{R: 0x6E, G: 0x16, B: 0x16, A: 0xFF}
		}
	} else {
		if th.Dark {
			bg = color.NRGBA{R: 0x1F, G: 0x2A, B: 0x24, A: 0xFF}
			hoverBg = color.NRGBA{R: 0x26, G: 0x35, B: 0x2D, A: 0xFF}
			border = color.NRGBA{R: 0x3E, G: 0x7A, B: 0x56, A: 0xFF}
			accent = th.Pal.StatusNominal
			fg = color.NRGBA{R: 0xCB, G: 0xE8, B: 0xD6, A: 0xFF}
		} else {
			bg = color.NRGBA{R: 0xE4, G: 0xEC, B: 0xE7, A: 0xFF}
			hoverBg = color.NRGBA{R: 0xD7, G: 0xE4, B: 0xDC, A: 0xFF}
			border = th.Pal.StatusNominal
			accent = th.Pal.StatusNominal
			fg = color.NRGBA{R: 0x14, G: 0x4A, B: 0x28, A: 0xFF}
		}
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
		dims := layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10)}.Layout(igtx, func(gtx layout.Context) layout.Dimensions {
			return layout.Center.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				lbl := material.Body2(th.Mat, label)
				lbl.TextSize = unit.Sp(12.5)
				lbl.Font.Weight = font.SemiBold
				lbl.MaxLines = 1
				lbl.Color = fg
				return lbl.Layout(gtx)
			})
		})
		call := macro.Stop()

		w := max(dims.Size.X, gtx.Constraints.Min.X)
		rect := image.Rect(0, 0, w, h)
		rr := clip.UniformRRect(rect, rad)
		paint.FillShape(gtx.Ops, fill, rr.Op(gtx.Ops))
		barW := max(2, gtx.Dp(unit.Dp(2)))
		paint.FillShape(gtx.Ops, accent, clip.Rect{Min: image.Pt(1, 1), Max: image.Pt(1+barW, max(2, h-1))}.Op())
		paint.FillShape(gtx.Ops, border, clip.Stroke{Path: rr.Path(gtx.Ops), Width: 1}.Op())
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

// LayoutFlyViewportOverlay renders the military-aviation Fighter HUD, artificial horizon
// pitch ladder, airspeed/Mach & altitude/VSI tapes, compass heading tape, runway reference
// cue, live control-surface bars, and quick-toggle Custom Switches & Sliders over the 3D viewport.
func LayoutFlyViewportOverlay(gtx layout.Context, th *theme.Theme, ctrl *app.Controller) layout.Dimensions {
	if ctrl == nil || !ctrl.LiveFlyActive {
		return layout.Dimensions{}
	}
	sz := gtx.Constraints.Max
	if sz.X < 260 || sz.Y < 180 {
		return layout.Dimensions{Size: sz}
	}

	t := ctrl.LiveFly.Telemetry
	w := getFlyWidgets(ctrl)
	mx := ctrl.EnsureControlMixer()

	hudGreen := color.NRGBA{R: 0x34, G: 0xF5, B: 0x8D, A: 0xEE}
	hudDim := color.NRGBA{R: 0x34, G: 0xF5, B: 0x8D, A: 0x66}
	hudCyan := color.NRGBA{R: 0x38, G: 0xBD, B: 0xF8, A: 0xEE}
	hudAmber := color.NRGBA{R: 0xF5, G: 0x9E, B: 0x0B, A: 0xFF}
	hudRed := color.NRGBA{R: 0xEF, G: 0x44, B: 0x44, A: 0xFF}
	hudBg := color.NRGBA{R: 0x0A, G: 0x12, B: 0x10, A: 0xB8}

	// 1. Subtle perspective runway / ground reference cues when low or on runway.
	if t.AltM < 250.0 {
		drawRunwayGroundCue(gtx, sz, ctrl.LiveFly.Ground, hudDim, hudGreen)
	}

	// 2. Central Artificial Horizon, Pitch Ladder & Velocity Vector (FPM).
	cx := float32(sz.X) * 0.5
	cy := float32(sz.Y) * 0.46
	hudR := float32(min(sz.X, sz.Y)) * 0.30
	attBox := image.Rect(int(cx-hudR), int(cy-hudR*0.85), int(cx+hudR), int(cy+hudR*0.85))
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
	hor.LineTo(rotPt(-28, pitchShift))
	hor.MoveTo(rotPt(28, pitchShift))
	hor.LineTo(rotPt(hudR*0.95, pitchShift))
	paint.FillShape(gtx.Ops, hudGreen, clip.Stroke{Path: hor.End(), Width: 1.8}.Op())

	// Pitch ladder rungs (+5, +10, +20, +30 and -5, -10, -20).
	var ladder clip.Path
	ladder.Begin(gtx.Ops)
	for _, deg := range []float32{-20, -10, -5, 5, 10, 20, 30} {
		ly := pitchShift - deg*pxPerDeg
		halfW := float32(34)
		if math.Abs(float64(deg)) >= 10 {
			halfW = 48
		}
		tickDir := float32(6)
		if deg < 0 {
			tickDir = -6
		}
		ladder.MoveTo(rotPt(-halfW, ly))
		ladder.LineTo(rotPt(-14, ly))
		ladder.MoveTo(rotPt(14, ly))
		ladder.LineTo(rotPt(halfW, ly))
		ladder.MoveTo(rotPt(-halfW, ly))
		ladder.LineTo(rotPt(-halfW, ly+tickDir))
		ladder.MoveTo(rotPt(halfW, ly))
		ladder.LineTo(rotPt(halfW, ly+tickDir))
	}
	paint.FillShape(gtx.Ops, hudGreen, clip.Stroke{Path: ladder.End(), Width: 1.3}.Op())

	// Aircraft boresight waterline.
	var wl clip.Path
	wl.Begin(gtx.Ops)
	wl.MoveTo(f32.Pt(cx-24, cy))
	wl.LineTo(f32.Pt(cx-7, cy))
	wl.LineTo(f32.Pt(cx-7, cy+6))
	wl.MoveTo(f32.Pt(cx+7, cy+6))
	wl.LineTo(f32.Pt(cx+7, cy))
	wl.LineTo(f32.Pt(cx+24, cy))
	paint.FillShape(gtx.Ops, hudCyan, clip.Stroke{Path: wl.End(), Width: 2.0}.Op())

	// Flight-Path Marker (velocity vector) displaced by AoA & Beta.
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
	paint.FillShape(gtx.Ops, hudGreen, clip.Stroke{Path: fpm.End(), Width: 1.8}.Op())
	attClip.Pop()

	// 3. Top Compass Heading Tape.
	hdgW := min(260, sz.X/3)
	hdgBox := image.Rect(sz.X/2-hdgW/2, 10, sz.X/2+hdgW/2, 42)
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(hdgBox).Op())
	drawBoxOutline(gtx.Ops, hdgBox, hudDim)
	drawOverlayText(gtx, th, fmt.Sprintf("HDG %03.0f°", t.HeadingDeg), hdgBox.Min.X+10, hdgBox.Min.Y+8, unit.Sp(13), hudGreen)
	modeBadge := "AIRBORNE"
	modeCol := hudCyan
	if t.OnGround {
		modeBadge = "RUNWAY"
		modeCol = hudAmber
	}
	if t.StallWarn {
		modeBadge = "STALL WARN"
		modeCol = hudRed
	}
	drawOverlayText(gtx, th, modeBadge, hdgBox.Max.X-92, hdgBox.Min.Y+8, unit.Sp(12), modeCol)

	// 4. Left Airspeed / Mach Tape.
	spdBox := image.Rect(14, int(cy-82), 118, int(cy+82))
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(spdBox).Op())
	drawBoxOutline(gtx.Ops, spdBox, hudDim)
	drawOverlayText(gtx, th, "IAS / KT", spdBox.Min.X+8, spdBox.Min.Y+8, unit.Sp(12), hudDim)
	drawOverlayText(gtx, th, fmt.Sprintf("%3.0f KT", t.AirspeedKts), spdBox.Min.X+8, int(cy)-10, unit.Sp(15), hudGreen)
	drawOverlayText(gtx, th, fmt.Sprintf("M %.2f", t.Mach), spdBox.Min.X+8, spdBox.Max.Y-42, unit.Sp(13), hudCyan)
	drawOverlayText(gtx, th, fmt.Sprintf("%.0f m/s", t.AirspeedMS), spdBox.Min.X+8, spdBox.Max.Y-22, unit.Sp(12), hudDim)

	// 5. Right Altitude / VSI Tape.
	altBox := image.Rect(sz.X-128, int(cy-82), sz.X-14, int(cy+82))
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(altBox).Op())
	drawBoxOutline(gtx.Ops, altBox, hudDim)
	drawOverlayText(gtx, th, "ALT / FT", altBox.Min.X+8, altBox.Min.Y+8, unit.Sp(12), hudDim)
	drawOverlayText(gtx, th, fmt.Sprintf("%5.0f FT", t.AltFt), altBox.Min.X+8, int(cy)-10, unit.Sp(15), hudGreen)
	drawOverlayText(gtx, th, fmt.Sprintf("%.0f m", t.AltM), altBox.Min.X+8, altBox.Max.Y-42, unit.Sp(12), hudCyan)
	vsiCol := hudGreen
	if t.VSIMS < -15 {
		vsiCol = hudAmber
	}
	drawOverlayText(gtx, th, fmt.Sprintf("VSI %+.0f", t.VSIFpm), altBox.Min.X+8, altBox.Max.Y-22, unit.Sp(12), vsiCol)

	// 6. Bottom-Left Telemetry + Live Linked Control-Surface Bars.
	blBox := image.Rect(14, sz.Y-158, min(296, sz.X/2-8), sz.Y-12)
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(blBox).Op())
	drawBoxOutline(gtx.Ops, blBox, hudDim)
	thrLabel := fmt.Sprintf("THR %3.0f%%", t.ThrottlePct)
	thrCol := hudGreen
	if t.Afterburner {
		thrLabel = fmt.Sprintf("AB  %3.0f%%", t.ThrottlePct)
		thrCol = hudAmber
	}
	drawOverlayText(gtx, th, fmt.Sprintf("G %+.1f   AOA %+.1f°", t.GLoad, t.AoADeg), blBox.Min.X+10, blBox.Min.Y+8, unit.Sp(12), hudGreen)
	drawOverlayText(gtx, th, fmt.Sprintf("%s   %.1f kN   FUEL %.0f%%", thrLabel, t.ThrustKN, t.FuelPct), blBox.Min.X+10, blBox.Min.Y+28, unit.Sp(12), thrCol)

	// Compact control surface deflection bars.
	bars := []struct {
		lbl string
		val float64 // [-1..1]
	}{
		{"PIT", ctrl.LiveFly.Input.Pitch},
		{"ROL", ctrl.LiveFly.Input.Roll},
		{"YAW", ctrl.LiveFly.Input.Yaw},
		{"FLP", ctrl.LiveFly.Input.Flaps},
		{"BRK", ctrl.LiveFly.Input.Airbrake},
	}
	barY := blBox.Min.Y + 54
	for _, b := range bars {
		drawOverlayText(gtx, th, b.lbl, blBox.Min.X+10, barY-2, unit.Sp(12), hudDim)
		trackX0 := blBox.Min.X + 48
		trackX1 := blBox.Max.X - 14
		track := image.Rect(trackX0, barY+3, trackX1, barY+11)
		paint.FillShape(gtx.Ops, color.NRGBA{R: 0x16, G: 0x26, B: 0x20, A: 0xDD}, clip.Rect(track).Op())
		midX := (trackX0 + trackX1) / 2
		fillX := midX + int(float64(trackX1-trackX0)*0.5*clampF64(b.val, -1, 1))
		xA, xB := min(midX, fillX), max(midX, fillX)
		if xB == xA {
			xB = xA + 2
		}
		paint.FillShape(gtx.Ops, hudCyan, clip.Rect(image.Rect(xA, barY+3, xB, barY+11)).Op())
		barY += 18
	}

	// 7. Bottom-Right Interactive Quick-Toggle Custom Switches, Reset/Takeoff & Controls Legend.
	brW := min(370, sz.X/2-8)
	brBox := image.Rect(sz.X-brW-14, sz.Y-158, sz.X-14, sz.Y-12)
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(brBox).Op())
	drawBoxOutline(gtx.Ops, brBox, hudDim)

	brOff := op.Offset(brBox.Min).Push(gtx.Ops)
	brGtx := gtx
	brGtx.Constraints = layout.Exact(brBox.Size())
	layout.UniformInset(unit.Dp(8)).Layout(brGtx, func(gtx layout.Context) layout.Dimensions {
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
				// Quick-toggle custom switches (up to 4 shown inline in HUD).
				var swChildren []layout.FlexChild
				for i := 0; i < len(mx.Switches) && i < 4; i++ {
					sw := mx.Switches[i]
					clk := w.switchClick(sw.ID)
					swID := sw.ID
					swLbl := fmt.Sprintf("%s", strings.ToUpper(string(sw.ID)))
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
				lbl.Color = hudGreen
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
