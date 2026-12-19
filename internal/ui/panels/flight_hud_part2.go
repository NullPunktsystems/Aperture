package panels

import (
	"fmt"
	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"image"
	"image/color"
	"math"
	"strings"
)

// FlightHUDRects captures the five non-overlapping HUD boxes computed for a
// given viewport pixel size, Live Fly state, and display DPI scale.
type FlightHUDRects struct {
	Heading     image.Rectangle
	Airspeed    image.Rectangle
	Altitude    image.Rectangle
	BottomLeft  image.Rectangle
	BottomRight image.Rectangle
}

// ComputeFlightHUDLayout calculates DPI-scaled, non-overlapping bounding boxes
// for the Fighter Test-Flight HUD panels so HDG/AIRBORNE, Mach/m/s, ft/VSI, and
// bottom-left telemetry vs. PIT/ROL/YAW/FLP bars never overlap at any viewport size.
func ComputeFlightHUDLayout(sz image.Point, liveFly bool, pxPerDp float32) FlightHUDRects {
	if pxPerDp <= 0 {
		pxPerDp = 1
	}
	dp := func(v float32) int {
		return int(math.Round(float64(v * pxPerDp)))
	}
	margin := dp(14)
	gap := dp(10)
	bottomPad := dp(16)

	// 1. Top Heading Tape box (taller header + dedicated tick band).
	hdgW := min(dp(340), max(dp(230), sz.X-dp(40)))
	if hdgW > sz.X-2*margin {
		hdgW = max(dp(160), sz.X-2*margin)
	}
	hdgH := dp(54)
	hdgBox := image.Rect(sz.X/2-hdgW/2, dp(10), sz.X/2+hdgW/2, dp(10)+hdgH)

	// 2. Bottom-Left Telemetry + Control Bars & Bottom-Right Quick Controls.
	blH := dp(94)
	brH := dp(94)
	if liveFly {
		blH = dp(188)
		brH = dp(164)
	}
	maxHalfW := max(dp(160), (sz.X-2*margin-gap)/2)
	blW := min(dp(356), maxHalfW)
	brW := min(dp(384), maxHalfW)
	blBox := image.Rect(margin, max(hdgBox.Max.Y+gap, sz.Y-bottomPad-blH), margin+blW, sz.Y-bottomPad)
	brBox := image.Rect(sz.X-margin-brW, max(hdgBox.Max.Y+gap, sz.Y-bottomPad-brH), sz.X-margin, sz.Y-bottomPad)

	// 3. Left Airspeed & Right Altitude tapes centered between top heading and bottom panels.
	tapeTopMin := hdgBox.Max.Y + gap
	tapeBotMax := min(blBox.Min.Y, brBox.Min.Y) - gap
	availH := tapeBotMax - tapeTopMin
	tapeH := min(dp(236), max(dp(140), availH))
	tapeMidY := (tapeTopMin + tapeBotMax) / 2
	tapeY0 := tapeMidY - tapeH/2
	tapeY1 := tapeY0 + tapeH
	if tapeY0 < tapeTopMin {
		tapeY0 = tapeTopMin
		tapeY1 = min(tapeBotMax, tapeY0+tapeH)
	}

	spdW := min(dp(134), max(dp(108), sz.X/5))
	altW := min(dp(148), max(dp(116), sz.X/5))
	spdBox := image.Rect(margin, tapeY0, margin+spdW, tapeY1)
	altBox := image.Rect(sz.X-margin-altW, tapeY0, sz.X-margin, tapeY1)

	return FlightHUDRects{
		Heading:     hdgBox,
		Airspeed:    spdBox,
		Altitude:    altBox,
		BottomLeft:  blBox,
		BottomRight: brBox,
	}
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

	// Resolve telemetry strictly from actual 6-DOF / model physics (0 fuel & 0 thrust when unpowered).
	t := ctrl.LiveFly.Telemetry
	fuelKg := 0.0
	flapDeg := ctrl.FlapDeg
	gearDown := ctrl.GearDeploy01 >= 0.5
	if ctrl.LiveFlyActive {
		flapDeg = ctrl.LiveFly.Input.Flaps * 30.0
		gearDown = ctrl.LiveFly.Input.Gear >= 0.5
		fuelKg = math.Max(0, t.FuelKg)
	} else {
		fuelKg = math.Max(0, math.Max(ctrl.LiveMass.FuelKg, ctrl.LiveHWMass.FuelMassKg))
		mach := ctrl.AeroMach
		if mach < 0 {
			mach = 0
		}
		altM := ctrl.PropAltM
		if altM < 0 {
			altM = 0
		}
		aSound := 340.3 - 0.004*math.Min(altM, 11000.0)
		tasMS := mach * aSound
		thrustKN := math.Max(0, ctrl.LiveProp.NetThrustKN)
		thrPct := 0.0
		if thrustKN > 0 {
			thrPct = clampF64(ctrl.PropPLA*100.0, 0, 115.0)
		}
		fuelPct := 0.0
		if fuelKg > 0 {
			fuelPct = clampF64(ctrl.FuelFraction*100.0, 0, 100.0)
			if fuelPct <= 0 {
				fuelPct = 100.0
			}
		}
		t = app.LiveFlyTelemetry{
			AirspeedMS:  tasMS,
			AirspeedKts: tasMS * 1.94384,
			Mach:        mach,
			AltM:        altM,
			AltFt:       altM * 3.28084,
			VSIMS:       0.0,
			VSIFpm:      0.0,
			HeadingDeg:  0.0,
			PitchDeg:    0.0,
			RollDeg:     0.0,
			AoADeg:      0.0,
			BetaDeg:     0.0,
			GLoad:       1.0,
			ThrottlePct: thrPct,
			ThrustKN:    thrustKN,
			FuelKg:      fuelKg,
			FuelPct:     fuelPct,
			Afterburner: thrustKN > 0 && ctrl.PropPLA > 1.01,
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

	rects := ComputeFlightHUDLayout(sz, ctrl.LiveFlyActive, gtx.Metric.PxPerDp)

	// 1. Subtle perspective runway / ground reference cues when low or on runway in Live Fly.
	if ctrl.LiveFlyActive && t.AltM < 250.0 {
		drawRunwayGroundCue(gtx, sz, ctrl.LiveFly.Ground, hudBorder, hudAccent)
	}

	// 2. Central Artificial Horizon, Pitch Ladder (-20..+20 deg), Boresight & Velocity Vector.
	cx := float32(sz.X) * 0.5
	cy := float32(rects.Airspeed.Min.Y+rects.Airspeed.Max.Y) * 0.5
	hudR := float32(min(sz.X, sz.Y)) * 0.28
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

	// 3. Top Compass Heading Tape with non-overlapping flex header + dedicated tick band.
	hdgBox := rects.Heading
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(hdgBox).Op())
	drawBoxOutline(gtx.Ops, hdgBox, hudBorder)
	paint.FillShape(gtx.Ops, hudAccent, clip.Rect{Min: image.Pt(hdgBox.Min.X, hdgBox.Min.Y), Max: image.Pt(hdgBox.Max.X, hdgBox.Min.Y+2)}.Op())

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
	hdgHdrOff := op.Offset(hdgBox.Min).Push(gtx.Ops)
	hdgHdrGtx := gtx
	hdgHdrGtx.Constraints = layout.Exact(image.Pt(hdgBox.Dx(), gtx.Dp(unit.Dp(26))))
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(6)}.Layout(hdgHdrGtx, func(gtx layout.Context) layout.Dimensions {
		gtx.Constraints.Min.Y = 0
		return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = 0
				lbl := panelLabel(th, fmt.Sprintf("HDG %03.0f°", math.Mod(t.HeadingDeg+360, 360)))
				lbl.TextSize = unit.Sp(13)
				lbl.Color = hudInk
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return layout.Dimensions{Size: image.Pt(gtx.Dp(unit.Dp(8)), 1)}
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				gtx.Constraints.Min.Y = 0
				lbl := panelLabel(th, modeBadge)
				lbl.TextSize = unit.Sp(12)
				lbl.Color = modeCol
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
		)
	})
	hdgHdrOff.Pop()

	// Draw compass tick marks cleanly in the lower tick band below header text.
	hdgMidX := float32(hdgBox.Min.X+hdgBox.Max.X) * 0.5
	pxPerHdgDeg := float32(max(1, hdgBox.Dx()-gtx.Dp(unit.Dp(24)))) / 60.0
	baseHdg := math.Floor(t.HeadingDeg/5.0) * 5.0
	var hdgTicks clip.Path
	hdgTicks.Begin(gtx.Ops)
	for off := -30.0; off <= 30.0; off += 5.0 {
		deg := baseHdg + off
		tx := hdgMidX + float32(deg-t.HeadingDeg)*pxPerHdgDeg
		if tx < float32(hdgBox.Min.X+8) || tx > float32(hdgBox.Max.X-8) {
			continue
		}
		tickH := float32(gtx.Dp(unit.Dp(5)))
		if int(math.Abs(deg))%10 == 0 {
			tickH = float32(gtx.Dp(unit.Dp(9)))
		}
		hdgTicks.MoveTo(f32.Pt(tx, float32(hdgBox.Max.Y-2)))
		hdgTicks.LineTo(f32.Pt(tx, float32(hdgBox.Max.Y-2)-tickH))
	}
	paint.FillShape(gtx.Ops, hudDim, clip.Stroke{Path: hdgTicks.End(), Width: 1.2}.Op())

	// Center lubber caret.
	caretH := float32(gtx.Dp(unit.Dp(9)))
	caretW := float32(gtx.Dp(unit.Dp(5)))
	var caret clip.Path
	caret.Begin(gtx.Ops)
	caret.MoveTo(f32.Pt(hdgMidX, float32(hdgBox.Max.Y-2)-caretH))
	caret.LineTo(f32.Pt(hdgMidX-caretW, float32(hdgBox.Max.Y-2)))
	caret.LineTo(f32.Pt(hdgMidX+caretW, float32(hdgBox.Max.Y-2)))
	caret.Close()
	paint.FillShape(gtx.Ops, hudAccent, clip.Outline{Path: caret.End()}.Op())

	// 4. Left Airspeed Tape (KTAS / Mach / m/s) with dedicated footer below divider.
	spdBox := rects.Airspeed
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(spdBox).Op())
	drawBoxOutline(gtx.Ops, spdBox, hudBorder)
	paint.FillShape(gtx.Ops, hudAccent, clip.Rect{Min: image.Pt(spdBox.Min.X, spdBox.Min.Y), Max: image.Pt(spdBox.Min.X+2, spdBox.Max.Y)}.Op())

	footerH := gtx.Dp(unit.Dp(52))
	spdFooterY := spdBox.Max.Y - footerH
	spdTapeMidY := float32(spdBox.Min.Y+gtx.Dp(unit.Dp(26))+spdFooterY) * 0.5
	drawOverlayText(gtx, th, "KTAS", spdBox.Min.X+gtx.Dp(unit.Dp(10)), spdBox.Min.Y+gtx.Dp(unit.Dp(6)), unit.Sp(12), hudDim)

	var spdTicks clip.Path
	spdTicks.Begin(gtx.Ops)
	tickStep := float32(gtx.Dp(unit.Dp(18)))
	for i := -2; i <= 2; i++ {
		ty := spdTapeMidY + float32(i)*tickStep
		if ty < float32(spdBox.Min.Y+gtx.Dp(unit.Dp(24))) || ty > float32(spdFooterY-gtx.Dp(unit.Dp(4))) {
			continue
		}
		tickW := float32(gtx.Dp(unit.Dp(7)))
		if i == 0 {
			tickW = float32(gtx.Dp(unit.Dp(11)))
		}
		spdTicks.MoveTo(f32.Pt(float32(spdBox.Max.X-2), ty))
		spdTicks.LineTo(f32.Pt(float32(spdBox.Max.X-2)-tickW, ty))
	}
	paint.FillShape(gtx.Ops, hudDim, clip.Stroke{Path: spdTicks.End(), Width: 1.2}.Op())

	calloutHalfH := gtx.Dp(unit.Dp(16))
	spdCallout := image.Rect(spdBox.Min.X+gtx.Dp(unit.Dp(8)), int(spdTapeMidY)-calloutHalfH, spdBox.Max.X-gtx.Dp(unit.Dp(14)), int(spdTapeMidY)+calloutHalfH)
	paint.FillShape(gtx.Ops, pal.signalTint, clip.Rect(spdCallout).Op())
	drawBoxOutline(gtx.Ops, spdCallout, hudAccent)
	spdValOff := op.Offset(spdCallout.Min).Push(gtx.Ops)
	spdValGtx := gtx
	spdValGtx.Constraints = layout.Exact(spdCallout.Size())
	layout.Center.Layout(spdValGtx, func(gtx layout.Context) layout.Dimensions {
		lbl := panelLabel(th, fmt.Sprintf("%3.0f KT", t.AirspeedKts))
		lbl.TextSize = unit.Sp(14)
		lbl.Color = hudInk
		lbl.MaxLines = 1
		return lbl.Layout(gtx)
	})
	spdValOff.Pop()

	paint.FillShape(gtx.Ops, hudBorder, clip.Rect{Min: image.Pt(spdBox.Min.X+2, spdFooterY), Max: image.Pt(spdBox.Max.X, spdFooterY+1)}.Op())
	spdFootOff := op.Offset(image.Pt(spdBox.Min.X, spdFooterY+1)).Push(gtx.Ops)
	spdFootGtx := gtx
	spdFootGtx.Constraints = layout.Exact(image.Pt(spdBox.Dx(), footerH-1))
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(spdFootGtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, fmt.Sprintf("M %.2f", t.Mach))
				lbl.TextSize = unit.Sp(13)
				lbl.Color = hudAccent
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, components.FormatSpeed(th, t.AirspeedMS))
				lbl.TextSize = unit.Sp(12)
				lbl.Color = hudDim
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
		)
	})
	spdFootOff.Pop()

	// 5. Right Altitude (m) + ft / VSI Tape with dedicated footer below divider.
	altBox := rects.Altitude
	paint.FillShape(gtx.Ops, hudBg, clip.Rect(altBox).Op())
	drawBoxOutline(gtx.Ops, altBox, hudBorder)
	paint.FillShape(gtx.Ops, hudSteel, clip.Rect{Min: image.Pt(altBox.Max.X-2, altBox.Min.Y), Max: image.Pt(altBox.Max.X, altBox.Max.Y)}.Op())

	altFooterY := altBox.Max.Y - footerH
	altTapeMidY := float32(altBox.Min.Y+gtx.Dp(unit.Dp(26))+altFooterY) * 0.5
	altHeader := "ALT / " + components.UnitSuffix(th.Units, components.QuantityAltitude)
	drawOverlayText(gtx, th, altHeader, altBox.Min.X+gtx.Dp(unit.Dp(14)), altBox.Min.Y+gtx.Dp(unit.Dp(6)), unit.Sp(12), hudDim)

	var altTicks clip.Path
	altTicks.Begin(gtx.Ops)
	for i := -2; i <= 2; i++ {
		ty := altTapeMidY + float32(i)*tickStep
		if ty < float32(altBox.Min.Y+gtx.Dp(unit.Dp(24))) || ty > float32(altFooterY-gtx.Dp(unit.Dp(4))) {
			continue
		}
		tickW := float32(gtx.Dp(unit.Dp(7)))
		if i == 0 {
			tickW = float32(gtx.Dp(unit.Dp(11)))
		}
		altTicks.MoveTo(f32.Pt(float32(altBox.Min.X+2), ty))
		altTicks.LineTo(f32.Pt(float32(altBox.Min.X+2)+tickW, ty))
	}
	paint.FillShape(gtx.Ops, hudDim, clip.Stroke{Path: altTicks.End(), Width: 1.2}.Op())

	altCallout := image.Rect(altBox.Min.X+gtx.Dp(unit.Dp(14)), int(altTapeMidY)-calloutHalfH, altBox.Max.X-gtx.Dp(unit.Dp(8)), int(altTapeMidY)+calloutHalfH)
	paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(altCallout).Op())
	drawBoxOutline(gtx.Ops, altCallout, hudSteel)
	altValOff := op.Offset(altCallout.Min).Push(gtx.Ops)
	altValGtx := gtx
	altValGtx.Constraints = layout.Exact(altCallout.Size())
	layout.Center.Layout(altValGtx, func(gtx layout.Context) layout.Dimensions {
		lbl := panelLabel(th, components.FormatAltitude(th, t.AltM))
		lbl.TextSize = unit.Sp(14)
		lbl.Color = hudInk
		lbl.MaxLines = 1
		return lbl.Layout(gtx)
	})
	altValOff.Pop()

	vsiCol := hudInk
	if t.VSIMS < -15 {
		vsiCol = hudAmber
	}
	paint.FillShape(gtx.Ops, hudBorder, clip.Rect{Min: image.Pt(altBox.Min.X, altFooterY), Max: image.Pt(altBox.Max.X-2, altFooterY+1)}.Op())
	altFootOff := op.Offset(image.Pt(altBox.Min.X, altFooterY+1)).Push(gtx.Ops)
	altFootGtx := gtx
	altFootGtx.Constraints = layout.Exact(image.Pt(altBox.Dx(), footerH-1))
	layout.Inset{Left: unit.Dp(12), Right: unit.Dp(8), Top: unit.Dp(5), Bottom: unit.Dp(5)}.Layout(altFootGtx, func(gtx layout.Context) layout.Dimensions {
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, fmt.Sprintf("%.0f ft", t.AltFt))
				lbl.TextSize = unit.Sp(12)
				lbl.Color = hudSteel
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, fmt.Sprintf("VSI %+.1f m/s", t.VSIMS))
				lbl.TextSize = unit.Sp(12)
				lbl.Color = vsiCol
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
		)
	})
	altFootOff.Pop()

	// 6. Bottom-Left Telemetry: AoA / G-Load / Fuel (kg) / Thrust (kN) / Flap & Gear + Control Bars.
	blBox := rects.BottomLeft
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

	blOff := op.Offset(blBox.Min).Push(gtx.Ops)
	blGtx := gtx
	blGtx.Constraints = layout.Exact(blBox.Size())
	layout.Inset{Left: unit.Dp(10), Right: unit.Dp(10), Top: unit.Dp(8), Bottom: unit.Dp(8)}.Layout(blGtx, func(gtx layout.Context) layout.Dimensions {
		rows := []layout.FlexChild{
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, fmt.Sprintf("AOA %+.1f°   G %+.2f   FUEL %s", t.AoADeg, t.GLoad, components.FormatMass(th, fuelKg)))
				lbl.TextSize = unit.Sp(12)
				lbl.Color = hudInk
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, fmt.Sprintf("%s · %s   FLAPS %2.0f°", thrLabel, components.FormatForce(th, t.ThrustKN*1000.0), flapDeg))
				lbl.TextSize = unit.Sp(12)
				lbl.Color = thrCol
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, fmt.Sprintf("%s   PITCH %+.1f°   ROLL %+.1f°", gearTxt, t.PitchDeg, t.RollDeg))
				lbl.TextSize = unit.Sp(12)
				lbl.Color = gearCol
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
		}
		if ctrl.LiveFlyActive {
			layoutBar := func(label string, val float64) layout.FlexChild {
				return layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					rowH := gtx.Dp(unit.Dp(16))
					rgtx := gtx
					rgtx.Constraints.Min.Y = 0
					rgtx.Constraints.Max.Y = rowH
					return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(rgtx,
						layout.Rigid(func(gtx layout.Context) layout.Dimensions {
							lblW := gtx.Dp(unit.Dp(36))
							lgtx := gtx
							lgtx.Constraints.Min.X = lblW
							lgtx.Constraints.Max.X = lblW
							lgtx.Constraints.Min.Y = 0
							lbl := panelLabel(th, label)
							lbl.TextSize = unit.Sp(12)
							lbl.Color = hudDim
							lbl.MaxLines = 1
							return lbl.Layout(lgtx)
						}),
						layout.Rigid(layout.Spacer{Width: unit.Dp(6)}.Layout),
						layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
							trackW := gtx.Constraints.Max.X
							trackH := gtx.Dp(unit.Dp(8))
							if trackW < 8 {
								return layout.Dimensions{Size: image.Pt(trackW, trackH)}
							}
							track := image.Rect(0, 0, trackW, trackH)
							paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(track).Op())
							midX := trackW / 2
							fillX := midX + int(float64(trackW)*0.5*clampF64(val, -1, 1))
							xA, xB := min(midX, fillX), max(midX, fillX)
							if xB-xA < 2 {
								xB = min(trackW, xA+2)
							}
							paint.FillShape(gtx.Ops, hudAccent, clip.Rect(image.Rect(xA, 0, xB, trackH)).Op())
							return layout.Dimensions{Size: image.Pt(trackW, trackH)}
						}),
					)
				})
			}
			rows = append(rows,
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					divH := 1
					paint.FillShape(gtx.Ops, hudBorder, clip.Rect{Max: image.Pt(gtx.Constraints.Max.X, divH)}.Op())
					return layout.Dimensions{Size: image.Pt(gtx.Constraints.Max.X, divH)}
				}),
				layout.Rigid(layout.Spacer{Height: unit.Dp(6)}.Layout),
				layoutBar("PIT", ctrl.LiveFly.Input.Pitch),
				layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
				layoutBar("ROL", ctrl.LiveFly.Input.Roll),
				layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
				layoutBar("YAW", ctrl.LiveFly.Input.Yaw),
				layout.Rigid(layout.Spacer{Height: unit.Dp(4)}.Layout),
				layoutBar("FLP", ctrl.LiveFly.Input.Flaps),
			)
		}
		return layout.Flex{Axis: layout.Vertical}.Layout(gtx, rows...)
	})
	blOff.Pop()

	// 7. Bottom-Right Interactive Quick-Toggle Flight Controls & Mode Actions.
	brBox := rects.BottomRight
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
					lbl := panelLabel(th, "FIGHTER TEST-FLIGHT HUD · Live Aero / Prop / Plant")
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
						return components.Button(gtx, th, &w.btnExitFly, "EXIT FLY", components.ButtonDanger, components.ButtonCompact, true, func() {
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
				lbl := panelLabel(th, "W/S Pitch · A/D Roll · Q/E Yaw · Shift/Ctrl Thr")
				lbl.TextSize = unit.Sp(12)
				lbl.Color = hudInk
				lbl.MaxLines = 1
				return lbl.Layout(gtx)
			}),
			layout.Rigid(func(gtx layout.Context) layout.Dimensions {
				lbl := panelLabel(th, "F Flaps · B Brake · G Gear · 1-4 Sw · R Reset · Esc Exit")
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
		slVal := sl.Value
		fl := st.slider("sl_" + string(slID))
		lbl := fmt.Sprintf("%s · %s", strings.ToUpper(string(sl.ID)), sl.Name)
		valTxt := fmt.Sprintf("%+.2f", slVal)
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			d, ev := components.FlyoutSliderRowCoalesced(gtx, th, lbl, valTxt, fl, slVal, slMin, slMax)
			if ev.Changed || ev.DragEnd {
				mx.SetSlider(slID, ev.Value)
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
						lbl := panelLabel(th, fmt.Sprintf("%s  (%.1f°)", partName, deflDeg))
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
							lbl := panelLabel(th, gainTxt)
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
