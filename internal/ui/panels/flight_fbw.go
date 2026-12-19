package panels

import (
	"fmt"
	"image"
	"image/color"
	"math"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// FlightPFDPanel renders a pure-vector engineering Primary Flight Display with
// real quaternion-driven rotating & pitching artificial horizon, pitch ladder,
// flight-path marker, airspeed/altitude tapes, and a flat 24dp hairline telemetry strip.
type FlightPFDPanel struct{ ctrl *app.Controller }

func (p *FlightPFDPanel) ID() dock.PanelID { return "flight_pfd" }
func (p *FlightPFDPanel) Title() string    { return "Engineering PFD / HUD" }

func (p *FlightPFDPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	t := p.ctrl.SnapshotLivePhysics().LatestTelem
	phi, theta, _ := quatToEuler(t.Quat)
	thetaDeg := theta * 180.0 / math.Pi
	alphaDeg := t.Alpha * 180.0 / math.Pi
	betaDeg := t.Beta * 180.0 / math.Pi

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			if sz.X < 80 || sz.Y < 80 {
				return layout.Dimensions{Size: sz}
			}
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())

			// Central attitude indicator box (leaving >=76dp for left speed tape & right altitude/Nz tape)
			tapeW := max(gtx.Dp(unit.Dp(76)), min(96, sz.X/5))
			attBox := image.Rect(tapeW+6, 8, sz.X-tapeW-6, sz.Y-8)
			if attBox.Dx() < 40 || attBox.Dy() < 40 {
				return layout.Dimensions{Size: sz}
			}
			cx := float32(attBox.Min.X+attBox.Max.X) * 0.5
			cy := float32(attBox.Min.Y+attBox.Max.Y) * 0.5
			pxPerDeg := float32(attBox.Dy()) / 44.0

			// Draw clipped rotating & pitching artificial horizon
			attClip := clip.Rect(attBox).Push(gtx.Ops)
			cosR := float32(math.Cos(-phi))
			sinR := float32(math.Sin(-phi))
			rotPt := func(lx, ly float32) f32.Point {
				return f32.Pt(cx+lx*cosR-ly*sinR, cy+lx*sinR+ly*cosR)
			}

			pitchShift := float32(thetaDeg) * pxPerDeg
			// Horizon line
			var hor clip.Path
			hor.Begin(gtx.Ops)
			hor.MoveTo(rotPt(-float32(attBox.Dx()), pitchShift))
			hor.LineTo(rotPt(float32(attBox.Dx()), pitchShift))
			paint.FillShape(gtx.Ops, th.Pal.TextPrimary, clip.Stroke{Path: hor.End(), Width: 1.8}.Op())

			// Pitch ladder positive bars (+5, +10, +20 deg)
			var ladPos clip.Path
			ladPos.Begin(gtx.Ops)
			for _, deg := range []float32{5, 10, 20} {
				ly := pitchShift - deg*pxPerDeg
				halfW := float32(28)
				if deg == 10 || deg == 20 {
					halfW = 42
				}
				ladPos.MoveTo(rotPt(-halfW, ly))
				ladPos.LineTo(rotPt(-10, ly))
				ladPos.MoveTo(rotPt(10, ly))
				ladPos.LineTo(rotPt(halfW, ly))
				ladPos.MoveTo(rotPt(-halfW, ly))
				ladPos.LineTo(rotPt(-halfW, ly+5))
				ladPos.MoveTo(rotPt(halfW, ly))
				ladPos.LineTo(rotPt(halfW, ly+5))
			}
			paint.FillShape(gtx.Ops, th.Pal.TextPrimary, clip.Stroke{Path: ladPos.End(), Width: 1.2}.Op())

			// Pitch ladder negative bars (-5, -10, -20 deg)
			var ladNeg clip.Path
			ladNeg.Begin(gtx.Ops)
			for _, deg := range []float32{-20, -10, -5} {
				ly := pitchShift - deg*pxPerDeg
				halfW := float32(28)
				if deg == -10 || deg == -20 {
					halfW = 42
				}
				ladNeg.MoveTo(rotPt(-halfW, ly))
				ladNeg.LineTo(rotPt(-12, ly))
				ladNeg.MoveTo(rotPt(12, ly))
				ladNeg.LineTo(rotPt(halfW, ly))
				ladNeg.MoveTo(rotPt(-halfW, ly))
				ladNeg.LineTo(rotPt(-halfW, ly-5))
				ladNeg.MoveTo(rotPt(halfW, ly))
				ladNeg.LineTo(rotPt(halfW, ly-5))
			}
			paint.FillShape(gtx.Ops, th.Pal.SelectionCAD, clip.Stroke{Path: ladNeg.End(), Width: 1.2}.Op())

			// Fixed aircraft waterline symbol
			var wl clip.Path
			wl.Begin(gtx.Ops)
			wl.MoveTo(f32.Pt(cx-26, cy))
			wl.LineTo(f32.Pt(cx-8, cy))
			wl.LineTo(f32.Pt(cx-8, cy+6))
			wl.MoveTo(f32.Pt(cx+8, cy+6))
			wl.LineTo(f32.Pt(cx+8, cy))
			wl.LineTo(f32.Pt(cx+26, cy))
			paint.FillShape(gtx.Ops, th.Pal.SelectionCAD, clip.Stroke{Path: wl.End(), Width: 2.0}.Op())

			// Live Flight-Path Marker (FPM) driven by alpha & beta
			fpmX := cx + float32(betaDeg)*pxPerDeg
			fpmY := cy + float32(alphaDeg)*pxPerDeg
			var fpm clip.Path
			fpm.Begin(gtx.Ops)
			const rFPM = float32(6.0)
			for i := 0; i <= 16; i++ {
				ang := float64(i) * 2.0 * math.Pi / 16.0
				pt := f32.Pt(fpmX+rFPM*float32(math.Cos(ang)), fpmY+rFPM*float32(math.Sin(ang)))
				if i == 0 {
					fpm.MoveTo(pt)
				} else {
					fpm.LineTo(pt)
				}
			}
			fpm.MoveTo(f32.Pt(fpmX-14, fpmY))
			fpm.LineTo(f32.Pt(fpmX-rFPM, fpmY))
			fpm.MoveTo(f32.Pt(fpmX+rFPM, fpmY))
			fpm.LineTo(f32.Pt(fpmX+14, fpmY))
			fpm.MoveTo(f32.Pt(fpmX, fpmY-rFPM))
			fpm.LineTo(f32.Pt(fpmX, fpmY-12))
			paint.FillShape(gtx.Ops, th.Pal.AccentPrimary, clip.Stroke{Path: fpm.End(), Width: 1.6}.Op())
			attClip.Pop()

			// Border around attitude box
			drawBoxOutline(gtx.Ops, attBox, th.Pal.BorderStrong)

			// Left Airspeed Tape
			spdBox := image.Rect(4, 8, tapeW+2, sz.Y-8)
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect(spdBox).Op())
			drawBoxOutline(gtx.Ops, spdBox, th.Pal.BorderSubtle)
			drawOverlayText(gtx, th, "VCAS", spdBox.Min.X+4, spdBox.Min.Y+4, unit.Sp(12), th.Pal.TextSecondary)
			drawOverlayText(gtx, th, fmt.Sprintf("%.0f", t.Vcas), spdBox.Min.X+4, int(cy)-8, unit.Sp(12), th.Pal.TextPrimary)
			drawOverlayText(gtx, th, fmt.Sprintf("M %.2f", t.Mach), spdBox.Min.X+4, spdBox.Max.Y-20, unit.Sp(12), th.Pal.AccentPrimary)

			// Right Altitude Tape
			altBox := image.Rect(sz.X-tapeW-2, 8, sz.X-4, sz.Y-8)
			paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect(altBox).Op())
			drawBoxOutline(gtx.Ops, altBox, th.Pal.BorderSubtle)
			drawOverlayText(gtx, th, "ALT m", altBox.Min.X+4, altBox.Min.Y+4, unit.Sp(12), th.Pal.TextSecondary)
			drawOverlayText(gtx, th, fmt.Sprintf("%.0f", t.PosLLA[2]), altBox.Min.X+4, int(cy)-8, unit.Sp(12), th.Pal.TextPrimary)
			drawOverlayText(gtx, th, fmt.Sprintf("Nz %.2fg", t.Nz), altBox.Min.X+4, altBox.Max.Y-20, unit.Sp(12), th.Pal.SelectionCAD)

			return layout.Dimensions{Size: sz}
		}),
		// Compact flat 24dp hairline telemetry strip (Mach | TAS | Alt | Alpha | Nz | Thrust)
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			h := gtx.Dp(unit.Dp(24))
			w := gtx.Constraints.Max.X
			paint.FillShape(gtx.Ops, th.Pal.BgHeader, clip.Rect{Max: image.Pt(w, h)}.Op())
			paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Max: image.Pt(w, 1)}.Op())
			tas := t.Vtas
			if tas <= 0 {
				tas = t.Vcas
			}
			bgtx := gtx
			bgtx.Constraints = layout.Exact(image.Pt(w, h))
			layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(bgtx,
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, fmt.Sprintf("Mach %.2f", t.Mach), th.Pal.AccentPrimary)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, "TAS "+components.FormatSpeed(th, tas), color.NRGBA{})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, "Alt "+components.FormatAltitude(th, t.PosLLA[2]), color.NRGBA{})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, fmt.Sprintf("Alpha %+.1f°", alphaDeg), color.NRGBA{})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, fmt.Sprintf("Nz %.2fg", t.Nz), th.Pal.SelectionCAD)
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, "Thrust "+components.FormatForce(th, t.Thrust), th.Pal.TextSecondary)
				}),
			)
			return layout.Dimensions{Size: image.Pt(w, h)}
		}),
	)
}

// FCSGraphPanel renders a real vector Fly-By-Wire block diagram (blocks + directional arrows)
// coupled to live pkg/fcs Bode stability margins and flight envelope protections.
type FCSGraphPanel struct {
	ctrl       *app.Controller
	list       widget.List
	mixerDeck  MixerDeckState
	btnAutoFBW widget.Clickable
}

func (p *FCSGraphPanel) ID() dock.PanelID { return "fcs_graph" }
func (p *FCSGraphPanel) Title() string    { return "FBW FCS Block Diagram" }

func (p *FCSGraphPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	lf := p.ctrl.SnapshotLivePhysics().LiveFlight
	mg := lf.Margins
	lim := lf.EnvLimits

	passTag, passTone := "PASS", components.ToneNeutral
	if !mg.MIL9490Pass {
		passTag, passTone = "CHECK", components.ToneCaution
	}

	gmTone := components.ToneNeutral
	if mg.GainMarginDB < 6.0 {
		gmTone = components.ToneCaution
	}
	pmTone := components.ToneNeutral
	if mg.PhaseMarginDeg < 45.0 {
		pmTone = components.ToneCaution
	}

	marginRows := [][]components.TableCell{
		{{Text: "Gain Margin (GM)"}, {Text: fmt.Sprintf("%.1f dB", mg.GainMarginDB)}, {Text: ">= 6.0 dB"}, {Text: passTag, IsBadge: true, Tone: gmTone}},
		{{Text: "Phase Margin (PM)"}, {Text: fmt.Sprintf("%.1f deg", mg.PhaseMarginDeg)}, {Text: ">= 45.0 deg"}, {Text: passTag, IsBadge: true, Tone: pmTone}},
		{{Text: "Delay Margin"}, {Text: fmt.Sprintf("%.3f s", mg.DelayMarginS)}, {Text: "MIL-DTL-9490E"}, {Text: passTag, IsBadge: true, Tone: passTone}},
		{{Text: "Envelope Alpha / Nz"}, {Text: fmt.Sprintf("%.1f° / [%.1f, +%.1f]g", lim.AlphaMaxRad*180/math.Pi, lim.NzMin, lim.NzMax)}, {Text: fmt.Sprintf("p<=%.0f°/s · Vmo %.0f", lim.RollRateMax*180/math.Pi, lim.VmoMS)}, {Text: "ACTIVE", IsBadge: true, Tone: components.ToneAccent}},
	}

	evoSnap := p.ctrl.EvoSnapshot()
	mSnap := p.ctrl.Store.Snapshot()
	fbwGainsSummary := "Open-Loop / Default SAS"
	if evoSnap.LastFBWTune != nil && evoSnap.LastFBWTune.Summary != "" {
		fbwGainsSummary = evoSnap.LastFBWTune.Summary
	} else if len(mSnap.FCS.Gains) > 0 {
		fbwGainsSummary = fmt.Sprintf("Kp=%.2f Kd=%.2f Kr=%.2f Roll=%.2f",
			mSnap.FCS.Gains["kp_pitch"], mSnap.FCS.Gains["kd_pitch"],
			mSnap.FCS.Gains["yaw_damper_kr"], mSnap.FCS.Gains["roll_kp"])
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th, "FBW Control Architecture — MIL-DTL-9490E", func(gtx layout.Context) layout.Dimensions {
				return layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return toolbarLabel(gtx, th, fmt.Sprintf("GM %.1fdB · PM %.1f°", mg.GainMarginDB, mg.PhaseMarginDeg))
					}),
					layout.Rigid(layout.Spacer{Width: unit.Dp(8)}.Layout),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return components.ActionButton(gtx, th, &p.btnAutoFBW, "AI Auto-FBW Tune", true, color.NRGBA{}, func() {
							_, _ = p.ctrl.AutoTuneFBW()
						})
					}),
				)
			})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			sz := gtx.Constraints.Max
			if sz.X < 120 || sz.Y < 90 {
				return layout.Dimensions{Size: sz}
			}
			area := clip.Rect{Max: sz}.Push(gtx.Ops)
			defer area.Pop()
			paint.FillShape(gtx.Ops, th.Pal.BgCanvas, clip.Rect{Max: sz}.Op())

			// Forward path blocks (5 blocks in a clean horizontal row)
			labels := []string{"Stick Cmd", "Nz/Alpha", "GainSched", "NDI Alloc", "6-DOF Plant"}
			colors := []color.NRGBA{th.Pal.BgElevated, th.Pal.BgElevated, th.Pal.BgElevated, th.Pal.BgElevated, th.Pal.BgHeader}
			n := len(labels)
			marginX := 12
			gapX := 14
			blockW := max(48, (sz.X-2*marginX-(n-1)*gapX)/n)
			blockH := 32
			topY := max(16, sz.Y/2-42)

			// Draw forward path block rectangles first (never interleave clip.Path with FillShape)
			for i := 0; i < n; i++ {
				x0 := marginX + i*(blockW+gapX)
				box := image.Rect(x0, topY, x0+blockW, topY+blockH)
				paint.FillShape(gtx.Ops, colors[i], clip.Rect(box).Op())
				drawBoxOutline(gtx.Ops, box, th.Pal.AccentPrimary)
				drawOverlayText(gtx, th, labels[i], x0+5, topY+8, unit.Sp(12), th.Pal.TextPrimary)
			}

			// Draw feedback block
			fbY := topY + blockH + 30
			fbBox := image.Rect(sz.X/2-115, fbY-16, sz.X/2+115, fbY+16)
			paint.FillShape(gtx.Ops, th.Pal.BgElevated, clip.Rect(fbBox).Op())
			drawBoxOutline(gtx.Ops, fbBox, th.Pal.SelectionCAD)
			drawOverlayText(gtx, th, "IMU (p,q,r,Nz,Alpha) + EnvProtect", fbBox.Min.X+6, fbBox.Min.Y+8, unit.Sp(12), th.Pal.SelectionCAD)

			// Record all directional signal arrows in a single clean clip.Path
			var arrows clip.Path
			arrows.Begin(gtx.Ops)
			for i := 0; i < n-1; i++ {
				x0 := marginX + i*(blockW+gapX)
				ay := float32(topY + blockH/2)
				ax0 := float32(x0 + blockW)
				ax1 := float32(x0 + blockW + gapX)
				arrows.MoveTo(f32.Pt(ax0, ay))
				arrows.LineTo(f32.Pt(ax1, ay))
				arrows.MoveTo(f32.Pt(ax1-5, ay-3))
				arrows.LineTo(f32.Pt(ax1, ay))
				arrows.LineTo(f32.Pt(ax1-5, ay+3))
			}

			plantMidX := float32(marginX + (n-1)*(blockW+gapX) + blockW/2)
			sumMidX := float32(marginX + 1*(blockW+gapX) + blockW/2)
			arrows.MoveTo(f32.Pt(plantMidX, float32(topY+blockH)))
			arrows.LineTo(f32.Pt(plantMidX, float32(fbY)))
			arrows.LineTo(f32.Pt(float32(fbBox.Max.X), float32(fbY)))
			arrows.MoveTo(f32.Pt(float32(fbBox.Min.X), float32(fbY)))
			arrows.LineTo(f32.Pt(sumMidX, float32(fbY)))
			arrows.LineTo(f32.Pt(sumMidX, float32(topY+blockH)))
			arrows.MoveTo(f32.Pt(sumMidX-3, float32(topY+blockH+5)))
			arrows.LineTo(f32.Pt(sumMidX, float32(topY+blockH)))
			arrows.LineTo(f32.Pt(sumMidX+3, float32(topY+blockH+5)))
			paint.FillShape(gtx.Ops, th.Pal.TextSecondary, clip.Stroke{Path: arrows.End(), Width: 1.4}.Op())

			return layout.Dimensions{Size: sz}
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Bode Stability Margins, FBW Gains & Envelope Protections", true, nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			gainRows := append([][]components.TableCell(nil), marginRows...)
			gainTone := components.ToneNeutral
			gainBadge := "DEFAULT"
			if evoSnap.LastFBWTune != nil {
				gainTone = components.ToneNeutral
				gainBadge = "L1 TUNED"
			}
			gainRows = append(gainRows, []components.TableCell{
				{Text: "FBW PID Gains"},
				{Text: fbwGainsSummary},
				{Text: "MIL-STD-1797 L1"},
				{Text: gainBadge, IsBadge: true, Tone: gainTone},
			})
			return components.DenseGridTable(gtx, th,
				[]string{"Metric", "Measured", "Limit / Spec", "Status"},
				[]float32{1.2, 1.3, 1.0, 0.7},
				gainRows,
			)
		}),
		layout.Flexed(0.75, func(gtx layout.Context) layout.Dimensions {
			p.list.Axis = layout.Vertical
			mixerRows := BuildControlMixerRows(th, p.ctrl, &p.mixerDeck)
			return p.list.Layout(gtx, len(mixerRows), func(gtx layout.Context, i int) layout.Dimensions {
				return mixerRows[i](gtx)
			})
		}),
	)
}

// TelemetryStripPanel renders live 6-DOF RK4 strip charts from TelemetryRing with
// a flat 26dp desktop Flight Test maneuver toolbar.
type TelemetryStripPanel struct {
	ctrl        *app.Controller
	btnPlay     widget.Clickable
	btnReset    widget.Clickable
	btnDoublet  widget.Clickable
	btnPullUp   widget.Clickable
	btnRoll     widget.Clickable
	btnChNz     widget.Clickable
	btnChAlpha  widget.Clickable
	btnChMach   widget.Clickable
	channel     int // 0=Nz, 1=Alpha, 2=Mach
	chartStates [3]charts.State
	w8          telemetryW8State
}

func (p *TelemetryStripPanel) ID() dock.PanelID { return "flight_telemetry" }
func (p *TelemetryStripPanel) Title() string    { return "6-DOF Flight Test & Telemetry Strip" }

func (p *TelemetryStripPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	if p.ctrl.SnapshotLivePhysics().LiveFlight.SimRunning {
		p.ctrl.StepFlightSim(0.04)
		p.ctrl.MarkDirty(app.DirtyTelemetry | app.DirtyCharts)
	}
	p.ctrl.DrainTelemetry()
	snap := p.ctrl.SnapshotLivePhysics()
	lf := snap.LiveFlight

	playLabel := "Play"
	if lf.SimRunning {
		playLabel = "Pause"
	}

	narrowToolbar := gtx.Constraints.Max.X < gtx.Dp(unit.Dp(580))
	doubletLbl, pullUpLbl := "Pitch Doublet", "4g Pull-Up"
	if narrowToolbar {
		doubletLbl, pullUpLbl = "Doublet", "4g"
	}

	simControls := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return LayoutFlyTopBarButton(gtx, th, p.ctrl)
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnPlay, playLabel, lf.SimRunning, func() {
					p.ctrl.ToggleFlightPlay()
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnReset, "Reset", false, func() {
					p.ctrl.ResetFlightTrim()
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnDoublet, doubletLbl, lf.ActiveManeuver == "Pitch Doublet", func() {
					p.ctrl.TriggerFlightManeuver("Pitch Doublet")
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnPullUp, pullUpLbl, lf.ActiveManeuver == "4g Pull-Up", func() {
					p.ctrl.TriggerFlightManeuver("4g Pull-Up")
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.ToolButton(gtx, th, &p.btnRoll, "Roll", lf.ActiveManeuver == "Roll Input", func() {
				p.ctrl.TriggerFlightManeuver("Roll Input")
			})
		}),
	}

	channelControls := []layout.FlexChild{
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.w8.btnViewLive, "Live", p.w8.viewMode == 0, func() {
					p.w8.viewMode = 0
					p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCharts)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.w8.btnViewW8, "Trim/3211", p.w8.viewMode == 1, func() {
					p.w8.viewMode = 1
					p.ctrl.MarkDirty(app.DirtyLayout | app.DirtyCharts)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnChNz, "Nz", p.channel == 0, func() {
					p.w8.viewMode = 0
					p.channel = 0
					p.ctrl.MarkDirty(app.DirtyCharts)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.ToolButton(gtx, th, &p.btnChAlpha, "Alpha", p.channel == 1, func() {
					p.w8.viewMode = 0
					p.channel = 1
					p.ctrl.MarkDirty(app.DirtyCharts)
				})
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.ToolButton(gtx, th, &p.btnChMach, "Mach", p.channel == 2, func() {
				p.w8.viewMode = 0
				p.channel = 2
				p.ctrl.MarkDirty(app.DirtyCharts)
			})
		}),
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			if narrowToolbar {
				return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return flatToolbar(gtx, th, 26, simControls...)
					}),
					layout.Rigid(func(gtx layout.Context) layout.Dimensions {
						return flatToolbar(gtx, th, 26, channelControls...)
					}),
				)
			}
			all := make([]layout.FlexChild, 0, len(simControls)+1+len(channelControls))
			all = append(all, simControls...)
			all = append(all, layout.Rigid(func(gtx layout.Context) layout.Dimensions { return components.ToolSep(gtx, th) }))
			all = append(all, channelControls...)
			return flatToolbar(gtx, th, 26, all...)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			if p.w8.viewMode == 1 {
				return p.layoutW8TrimAndResponse(gtx, th)
			}
			hist := snap.TelemHistory
			xs := make([]float64, 0, len(hist))
			ys := make([]float64, 0, len(hist))
			for _, f := range hist {
				xs = append(xs, f.TimeSec)
				switch p.channel {
				case 1:
					ys = append(ys, f.Alpha*180.0/math.Pi)
				case 2:
					ys = append(ys, f.Mach)
				default:
					ys = append(ys, f.Nz)
				}
			}
			// Ensure at least 2 points for a clean line when parked at initial trim
			if len(xs) == 1 {
				xs = append(xs, xs[0]+1.0)
				ys = append(ys, ys[0])
			}
			yLabel, yUnit, sName := "Nz", "g", "Nz (g)"
			if p.channel == 1 {
				yLabel, yUnit, sName = "Alpha", "deg", "Alpha (deg)"
			} else if p.channel == 2 {
				yLabel, yUnit, sName = "Mach", "", "Mach"
			}
			sampleWord := "samples"
			if len(hist) == 1 {
				sampleWord = "sample"
			}
			chIdx := p.channel
			if chIdx < 0 || chIdx >= len(p.chartStates) {
				chIdx = 0
			}
			return charts.LayoutInteractive(gtx, th, &p.chartStates[chIdx], plot.PlotSpec{
				Kind:   plot.KindLine,
				Title:  fmt.Sprintf("Live 6-DOF RK4 %s (%s, %d %s)", sName, lf.ActiveManeuver, len(hist), sampleWord),
				XAxis:  plot.AxisSpec{Label: "Time", Unit: "s"},
				YAxis:  plot.AxisSpec{Label: yLabel, Unit: yUnit},
				Series: []plot.SeriesData{{Name: sName, X: xs, Y: ys}},
			})
		}),
	)
}

// SPlanePanel renders live MIL-STD-1797A linearized eigenvalues from pkg/flight/bridge TrimAndAudit
// with a flat hairline header and dense eigenmode table.
type SPlanePanel struct {
	ctrl       *app.Controller
	chartState charts.State
	w8         sPlaneW8State
}

func (p *SPlanePanel) ID() dock.PanelID { return "flight_splane" }
func (p *SPlanePanel) Title() string    { return "s-Plane Eigenmodes (Live)" }

func (p *SPlanePanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	lf := p.ctrl.SnapshotLivePhysics().LiveFlight
	hq := lf.HQ
	if hq == nil || len(hq.Modes) == 0 {
		msg := "Computing 12-state linearized eigenmodes..."
		if lf.TrimError != "" {
			msg = "Trim/Eigenmode error: " + lf.TrimError
		}
		return textLinesPanel(gtx, th, []string{msg})
	}

	var xs, ys []float64
	modeRows := make([][]components.TableCell, 0, len(hq.Modes))
	for _, md := range hq.Modes {
		xs = append(xs, md.Real)
		ys = append(ys, md.Imag)
		if math.Abs(md.Imag) > 1e-4 {
			xs = append(xs, md.Real)
			ys = append(ys, -md.Imag)
		}
		lvlTone := components.ToneNeutral
		if md.Level == 2 {
			lvlTone = components.ToneCaution
		} else if md.Level >= 3 {
			lvlTone = components.ToneCritical
		}
		modeRows = append(modeRows, []components.TableCell{
			{Text: md.Name},
			{Text: fmt.Sprintf("%+.3f", md.Real)},
			{Text: fmt.Sprintf("±%.3f", md.Imag)},
			{Text: fmt.Sprintf("%.2f", md.OmegaN)},
			{Text: fmt.Sprintf("%.2f", md.Zeta)},
			{Text: fmt.Sprintf("L%d", md.Level), IsBadge: true, Tone: lvlTone},
		})
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DockHeader(gtx, th,
				fmt.Sprintf("MIL-STD-1797A Flying Qualities — Level %d", hq.OverallLevel),
				func(gtx layout.Context) layout.Dimensions {
					return toolbarLabel(gtx, th, fmt.Sprintf("CAP %.2f · CH %d", hq.CAP, hq.CooperHarperEst))
				})
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			return charts.LayoutInteractive(gtx, th, &p.chartState, plot.PlotSpec{
				Kind:  plot.KindSPlane,
				Title: fmt.Sprintf("Linearized 12-State s-Plane Eigenmodes (Level %d)", hq.OverallLevel),
				XAxis: plot.AxisSpec{Label: "Real (sigma)", Unit: "1/s"},
				YAxis: plot.AxisSpec{Label: "Imag (j*omega)", Unit: "rad/s"},
				Series: []plot.SeriesData{{
					Name:   "Linearized Poles",
					X:      xs,
					Y:      ys,
					Points: true,
				}},
			})
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Dynamic Eigenmodes (MIL-STD-1797A)", true, nil)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.DenseGridTable(gtx, th,
				[]string{"Mode", "Real (1/s)", "Imag (rad/s)", "wn", "Zeta", "Level"},
				[]float32{1.3, 0.85, 0.9, 0.65, 0.65, 0.55},
				modeRows,
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutDynamicModeAnimator(gtx, th)
		}),
	)
}

func quatToEuler(q [4]float64) (roll, pitch, yaw float64) {
	w, x, y, z := q[0], q[1], q[2], q[3]
	if w == 0 && x == 0 && y == 0 && z == 0 {
		return 0, 0, 0
	}
	sinr := 2.0 * (w*x + y*z)
	cosr := 1.0 - 2.0*(x*x+y*y)
	roll = math.Atan2(sinr, cosr)

	sinp := 2.0 * (w*y - z*x)
	if math.Abs(sinp) >= 1.0 {
		pitch = math.Copysign(math.Pi/2.0, sinp)
	} else {
		pitch = math.Asin(sinp)
	}

	siny := 2.0 * (w*z + x*y)
	cosy := 1.0 - 2.0*(y*y+z*z)
	yaw = math.Atan2(siny, cosy)
	return roll, pitch, yaw
}

func drawBoxOutline(ops *op.Ops, r image.Rectangle, col color.NRGBA) {
	paint.FillShape(ops, col, clip.Rect{Min: image.Pt(r.Min.X, r.Min.Y), Max: image.Pt(r.Max.X, r.Min.Y+1)}.Op())
	paint.FillShape(ops, col, clip.Rect{Min: image.Pt(r.Min.X, r.Max.Y-1), Max: image.Pt(r.Max.X, r.Max.Y)}.Op())
	paint.FillShape(ops, col, clip.Rect{Min: image.Pt(r.Min.X, r.Min.Y), Max: image.Pt(r.Min.X+1, r.Max.Y)}.Op())
	paint.FillShape(ops, col, clip.Rect{Min: image.Pt(r.Max.X-1, r.Min.Y), Max: image.Pt(r.Max.X, r.Max.Y)}.Op())
}

func drawOverlayText(gtx layout.Context, th *theme.Theme, s string, x, y int, size unit.Sp, col color.NRGBA) {
	if x < 0 {
		x = 0
	}
	if y < 0 {
		y = 0
	}
	stack := op.Offset(image.Pt(x, y)).Push(gtx.Ops)
	cgtx := gtx
	cgtx.Constraints.Min = image.Point{}
	cgtx.Constraints.Max = image.Pt(max(1, gtx.Constraints.Max.X-x), max(1, gtx.Constraints.Max.Y-y))
	lbl := panelLabel(th, s)
	lbl.TextSize = size
	lbl.Color = col
	lbl.MaxLines = 1
	lbl.Layout(cgtx)
	stack.Pop()
}
