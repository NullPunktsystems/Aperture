package panels

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop/rotorcraft"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// Wave5AeroTab* constants identify top-level tabs inside Wave5AeroPanel.
const (
	Wave5TabEVTOL      = 0
	Wave5TabSlipstream = 1
	Wave5TabFlutter    = 2
	Wave5TabRocket     = 3
)

// Wave5EVTOLSnapshot holds a concurrency-safe view of interactive eVTOL / rotorcraft
// transition corridor, hover disk loading, and endurance trade outputs (#140).
type Wave5EVTOLSnapshot struct {
	Computing       bool
	Architecture    rotorcraft.HybridArchitecture
	GrossMassKg     float64
	NumRotors       int
	RotorRadiusM    float64
	TipSpeedMS      float64
	BatteryWh       float64
	CruiseSpeedMS   float64
	Hover           *rotorcraft.HoverResult
	Transition      *rotorcraft.TransitionCorridorResult
	Endurance       *rotorcraft.EnduranceResult
	PayloadTrade    []rotorcraft.PayloadTradePoint
	LastError       string
	HasCustomRun    bool
}

// Wave5AeroPanel provides the unified Wave 5 Aero/Flight/Rocket engineering
// workbench panel for Stage 2 mounting:
//   - Tab 0: eVTOL / Rotorcraft Transition Corridor, Hover & Endurance (#140)
//   - Tab 1: Slipstream Blown-Wing & Nonlinear Viscous Strip Polars (#141, #142)
//   - Tab 2: 3D Aeroelastic Static Trim, Reversal & Modal V-g/V-f Flutter (#144)
//   - Tab 3: Multi-Stage Sounding Rocket & Dual-Deploy Recovery (#148)
//
// All solver evaluations run asynchronously off the Gio UI thread.
type Wave5AeroPanel struct {
	ctrl *app.Controller

	// Exported Stage 2 sub-tab hooks
	AeroStruct   *AeroStructW8SubTab
	Staging      *MissionStagingW8SubTab
	OnSceneDirty func()

	tab       int
	tabClicks [4]widget.Clickable
	tabList   widget.List

	// eVTOL state guarded by mu
	mu            sync.RWMutex
	arch          rotorcraft.HybridArchitecture
	grossMassKg   float64
	numRotors     int
	rotorRadiusM  float64
	tipSpeedMS    float64
	batteryWh     float64
	cruiseSpeedMS float64
	hoverRes      *rotorcraft.HoverResult
	transRes      *rotorcraft.TransitionCorridorResult
	endurRes      *rotorcraft.EnduranceResult
	payloadTrade  []rotorcraft.PayloadTradePoint
	hasCustomRun  bool
	computing     bool
	lastErr       string
	seq           uint64
	cancel        context.CancelFunc
	doneCh        chan struct{}

	// eVTOL Gio widget state (UI thread only)
	evtolCtrlList  widget.List
	archEnum       components.PropEnumState
	evtolChartEnum components.PropEnumState
	evtolChartIdx  int // 0=Power vs Airspeed, 1=Payload-Endurance & Range
	runEVTOLClk    widget.Clickable
	slGrossMass    widget.Float
	slNumRotors    widget.Float
	slRotorRadius  widget.Float
	slTipSpeed     widget.Float
	slBatteryWh    widget.Float
	slCruiseSpeed  widget.Float

	chartCorridor  charts.State
	chartPower     charts.State
	chartEndurance charts.State
}

// NewWave5AeroPanel constructs the top-level Wave 5 Aero/Flight/Rocket panel
// coupled to ctrl (ctrl may be nil for standalone headless tests).
func NewWave5AeroPanel(ctrl *app.Controller) *Wave5AeroPanel {
	p := &Wave5AeroPanel{
		ctrl:          ctrl,
		AeroStruct:    NewAeroStructW8SubTab(),
		Staging:       NewMissionStagingW8SubTab(),
		arch:          rotorcraft.ArchTiltRotor,
		grossMassKg:   28.0,
		numRotors:     4,
		rotorRadiusM:  0.42,
		tipSpeedMS:    155.0,
		batteryWh:     1800.0,
		cruiseSpeedMS: 38.0,
	}
	p.AeroStruct.OnSceneDirty = func() {
		if p.OnSceneDirty != nil {
			p.OnSceneDirty()
		}
	}
	p.syncEVTOLDefaultsFromModel()
	return p
}

// ID implements dock.Panel.
func (p *Wave5AeroPanel) ID() dock.PanelID { return "wave5_aero" }

// Title implements dock.Panel.
func (p *Wave5AeroPanel) Title() string { return "Wave 5 Aero & Flight" }

// SetTab selects the active Wave 5 sub-tab (0=eVTOL, 1=Slipstream/Strip, 2=Flutter, 3=Rocket).
func (p *Wave5AeroPanel) SetTab(tab int) {
	if p == nil {
		return
	}
	if tab < 0 {
		tab = 0
	} else if tab > Wave5TabRocket {
		tab = Wave5TabRocket
	}
	p.tab = tab
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyCharts | app.DirtyLayout)
	}
}

func (p *Wave5AeroPanel) syncEVTOLDefaultsFromModel() {
	if p.ctrl == nil {
		return
	}
	m, hw := p.ctrl.ModelAndHardwareSnapshot()
	if m == nil {
		return
	}
	roll := mass.BuildUnifiedMassRollup(m, hw, mass.RollupOptions{
		OML: mass.OMLMassOptions{IncludeDefaultAutoShell: true},
	})
	p.mu.Lock()
	if roll.SAWE.TotalMassKg >= 2.0 {
		p.grossMassKg = clampPanelFloat(roll.SAWE.TotalMassKg, 2.0, 5000.0)
	}
	if m.Ref.BRef > 0.5 {
		p.rotorRadiusM = clampPanelFloat(0.20*m.Ref.BRef, 0.14, 4.0)
	}
	for _, pr := range m.Propulsion {
		if pr.PropDiamM > 0.05 {
			p.rotorRadiusM = clampPanelFloat(0.5*pr.PropDiamM, 0.14, 4.0)
		}
		if pr.Count >= 2 && pr.Count <= 12 {
			p.numRotors = pr.Count
		}
		if pr.BatteryCapacityAh > 0 && pr.BatteryCellsS > 0 {
			p.batteryWh = clampPanelFloat(pr.BatteryCapacityAh*float64(pr.BatteryCellsS)*3.7, 100.0, 250000.0)
		}
	}
	p.mu.Unlock()
}

// EVTOLSnapshot returns a concurrency-safe snapshot of eVTOL parameters and results.
// Falls back to ctrl.Wave5Snapshot().Transition when no custom run has completed yet.
func (p *Wave5AeroPanel) EVTOLSnapshot() Wave5EVTOLSnapshot {
	if p == nil {
		return Wave5EVTOLSnapshot{}
	}
	p.mu.RLock()
	tradeCopy := append([]rotorcraft.PayloadTradePoint(nil), p.payloadTrade...)
	out := Wave5EVTOLSnapshot{
		Computing:     p.computing,
		Architecture:  p.arch,
		GrossMassKg:   p.grossMassKg,
		NumRotors:     p.numRotors,
		RotorRadiusM:  p.rotorRadiusM,
		TipSpeedMS:    p.tipSpeedMS,
		BatteryWh:     p.batteryWh,
		CruiseSpeedMS: p.cruiseSpeedMS,
		Hover:         p.hoverRes,
		Transition:    p.transRes,
		Endurance:     p.endurRes,
		PayloadTrade:  tradeCopy,
		LastError:     p.lastErr,
		HasCustomRun:  p.hasCustomRun,
	}
	p.mu.RUnlock()

	if out.Transition == nil && p.ctrl != nil {
		if w5 := p.ctrl.Wave5Snapshot(); w5.Transition != nil {
			out.Transition = w5.Transition
		}
	}
	return out
}

// SetEVTOLEnvelope updates interactive eVTOL transition & hover parameters.
func (p *Wave5AeroPanel) SetEVTOLEnvelope(arch rotorcraft.HybridArchitecture, grossMassKg float64, numRotors int, radiusM, tipSpeedMS, batteryWh, cruiseSpeedMS float64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	if arch == rotorcraft.ArchTiltRotor || arch == rotorcraft.ArchLiftPlusCruise {
		p.arch = arch
	}
	if finiteW8(grossMassKg) {
		p.grossMassKg = clampPanelFloat(grossMassKg, 2.0, 5000.0)
	}
	if numRotors >= 1 && numRotors <= 16 {
		p.numRotors = numRotors
	}
	if finiteW8(radiusM) {
		p.rotorRadiusM = clampPanelFloat(radiusM, 0.12, 4.5)
	}
	if finiteW8(tipSpeedMS) {
		p.tipSpeedMS = clampPanelFloat(tipSpeedMS, 60.0, 240.0)
	}
	if finiteW8(batteryWh) {
		p.batteryWh = clampPanelFloat(batteryWh, 100.0, 250000.0)
	}
	if finiteW8(cruiseSpeedMS) {
		p.cruiseSpeedMS = clampPanelFloat(cruiseSpeedMS, 12.0, 140.0)
	}
	p.mu.Unlock()
}

// RunEVTOLAsync runs hover MBET, hybrid transition corridor, and Peukert battery
// endurance/payload-range trade curves asynchronously off the Gio UI thread (#140).
func (p *Wave5AeroPanel) RunEVTOLAsync() {
	if p == nil {
		return
	}
	var m *model.AircraftModel
	var altM, clAlpha, cd0, oswaldE float64
	if p.ctrl != nil {
		m, _ = p.ctrl.ModelAndHardwareSnapshot()
		a, _ := p.ctrl.LiveAeroMassSnapshot()
		altM = math.Max(0, a.AltM)
		clAlpha = a.CLAlpha
		cd0 = a.CD0Total
		oswaldE = a.OswaldE
	}

	p.mu.Lock()
	if p.cancel != nil {
		p.cancel()
	}
	ctx, cancel := context.WithCancel(context.Background())
	p.cancel = cancel
	p.seq++
	mySeq := p.seq
	p.computing = true
	p.lastErr = ""
	doneCh := make(chan struct{})
	p.doneCh = doneCh

	arch := p.arch
	grossKg := p.grossMassKg
	numRotors := p.numRotors
	radiusM := p.rotorRadiusM
	tipSpeed := p.tipSpeedMS
	battWh := p.batteryWh
	vCruise := p.cruiseSpeedMS
	p.mu.Unlock()

	go func() {
		defer close(doneCh)
		defer cancel()

		sRef := 0.85
		bRef := 2.80
		cRef := 0.30
		if m != nil {
			if m.Ref.SRef > 0.2 {
				sRef = m.Ref.SRef
			}
			if m.Ref.BRef > 0.8 {
				bRef = m.Ref.BRef
			}
			if m.Ref.CRef > 0.1 {
				cRef = m.Ref.CRef
			}
		}
		if cd0 <= 0.005 {
			cd0 = 0.026
		}
		if oswaldE < 0.4 || oswaldE > 1.0 {
			oswaldE = 0.80
		}

		rotorCfg := rotorcraft.RotorConfig{
			NumRotors:  numRotors,
			RadiusM:    radiusM,
			NumBlades:  3,
			TipSpeedMS: tipSpeed,
		}

		var hoverOut rotorcraft.HoverResult
		var transOut rotorcraft.TransitionCorridorResult
		var endurOut rotorcraft.EnduranceResult
		var tradeOut []rotorcraft.PayloadTradePoint
		var err error

		if ctx.Err() != nil {
			err = ctx.Err()
		}
		if err == nil {
			hoverOut, err = rotorcraft.EvaluateHover(rotorCfg, grossKg, altM, 0)
		}
		if err == nil && ctx.Err() == nil {
			spec := rotorcraft.TransitionSpec{
				Architecture: arch,
				GrossMassKg:  grossKg,
				AltM:         altM,
				VCruiseMS:    vCruise,
				Wing: rotorcraft.WingAeroModel{
					WingAreaM2: sRef,
					WingspanM:  bRef,
					MACM:       cRef,
					CLAlpha:    clAlpha,
					CD0:        cd0,
					OswaldE:    oswaldE,
				},
				LiftRotor: rotorCfg,
			}
			transOut, err = rotorcraft.SolveTransitionCorridor(spec)
		}
		if err == nil && ctx.Err() == nil {
			vNom := 44.4 // 12S LiPo/Li-Ion nominal
			if battWh > 10000 {
				vNom = 400.0 // HV eVTOL bus
			}
			capAh := math.Max(battWh/vNom, 1.0)
			emptyKg := math.Max(grossKg*0.78, 1.0)
			payloadKg := math.Max(grossKg-emptyKg, 0.0)
			endSpec := rotorcraft.EnduranceSpec{
				Rotor: rotorCfg,
				Battery: rotorcraft.BatteryPackConfig{
					NominalVoltageV: vNom,
					CapacityAh:      capAh,
					UsableDoD:       0.80,
					InternalResOhm:  0.015,
				},
				EmptyMassKg:     emptyKg,
				PayloadMassKg:   payloadKg,
				FlatPlateAreaM2: math.Max(sRef*cd0, 0.04),
				AltM:            altM,
				HoverTimeS:      180.0,
				CruiseSpeedMS:   vCruise,
			}
			endurOut, err = rotorcraft.EstimateEnduranceAndRange(endSpec)
			if err == nil {
				maxPay := math.Max(grossKg*0.35, 2.0)
				payloads := make([]float64, 7)
				for i := range payloads {
					payloads[i] = maxPay * float64(i) / float64(len(payloads)-1)
				}
				tradeOut, _ = rotorcraft.EvaluatePayloadTrade(endSpec, payloads)
			}
		}

		p.mu.Lock()
		if p.seq == mySeq {
			p.computing = false
			if err != nil {
				if !errors.Is(err, context.Canceled) {
					p.lastErr = err.Error()
				}
			} else {
				hcp := hoverOut
				tcp := transOut
				ecp := endurOut
				p.hoverRes = &hcp
				p.transRes = &tcp
				p.endurRes = &ecp
				p.payloadTrade = tradeOut
				p.hasCustomRun = true
				p.lastErr = ""
			}
		}
		p.mu.Unlock()

		if p.ctrl != nil {
			p.ctrl.MarkDirty(app.DirtyCharts | app.DirtyLayout)
		}
	}()
}

// WaitIdle blocks until all active async solvers in Wave5AeroPanel finish or timeout elapses.
func (p *Wave5AeroPanel) WaitIdle(timeout time.Duration) bool {
	if p == nil {
		return true
	}
	deadline := time.Now().Add(timeout)

	p.mu.RLock()
	busy := p.computing
	ch := p.doneCh
	p.mu.RUnlock()
	if busy && ch != nil {
		rem := time.Until(deadline)
		if rem <= 0 {
			return false
		}
		select {
		case <-ch:
		case <-time.After(rem):
			return false
		}
	}
	if p.AeroStruct != nil {
		if rem := time.Until(deadline); rem <= 0 || !p.AeroStruct.WaitIdle(rem) {
			return false
		}
	}
	if p.Staging != nil {
		if rem := time.Until(deadline); rem <= 0 || !p.Staging.WaitIdle(rem) {
			return false
		}
	}
	return true
}

// Layout renders the Wave 5 Aero/Flight/Rocket workbench panel.
func (p *Wave5AeroPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	tabs := [4]string{"eVTOL Transition", "Slipstream & Polars", "Aeroelastic Flutter", "Multi-Stage Rocket"}
	p.tabList.Axis = layout.Horizontal

	evSnap := p.EVTOLSnapshot()
	asSnap := p.AeroStruct.Snapshot(p.ctrl)
	stSnap := p.Staging.Snapshot(p.ctrl)

	busyCount := 0
	if evSnap.Computing {
		busyCount++
	}
	if asSnap.CoupledComputing {
		busyCount++
	}
	if asSnap.FlutterComputing {
		busyCount++
	}
	if stSnap.Computing {
		busyCount++
	}
	statusText := "Idle"
	statusCol := th.Pal.TextMuted
	if busyCount > 0 {
		statusText = fmt.Sprintf("Solving (%d)", busyCount)
		statusCol = th.Pal.AccentPrimary
	}

	return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return flatToolbar(gtx, th, 28,
				layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
					return p.tabList.Layout(gtx, len(tabs), func(gtx layout.Context, idx int) layout.Dimensions {
						return layout.Inset{Right: unit.Dp(2)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
							return components.ToolButton(gtx, th, &p.tabClicks[idx], tabs[idx], p.tab == idx, func() {
								p.SetTab(idx)
							})
						})
					})
				}),
				layout.Rigid(func(gtx layout.Context) layout.Dimensions {
					return components.StatusCell(gtx, th, statusText, statusCol)
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutSummaryBar(gtx, th, evSnap, asSnap, stSnap)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch p.tab {
			case Wave5TabSlipstream:
				return p.AeroStruct.LayoutSlipstreamStrip(gtx, th, p.ctrl)
			case Wave5TabFlutter:
				return p.AeroStruct.LayoutFlutter(gtx, th, p.ctrl)
			case Wave5TabRocket:
				return p.Staging.Layout(gtx, th, p.ctrl)
			default:
				return p.layoutEVTOLTab(gtx, th, evSnap)
			}
		}),
	)
}

func (p *Wave5AeroPanel) layoutSummaryBar(gtx layout.Context, th *theme.Theme, ev Wave5EVTOLSnapshot, as AeroStructW8Snapshot, st MissionStagingW8Snapshot) layout.Dimensions {
	h := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	evCell := "eVTOL: --"
	if ev.Transition != nil {
		evCell = fmt.Sprintf("eVTOL: Vconv %.0f m/s", ev.Transition.FullConversionSpeedMS)
	}
	slipCell := "Slipstream: --"
	if as.Slipstream != nil {
		slipCell = fmt.Sprintf("dCL %+.2f", as.Slipstream.DeltaCL)
	}
	flutCell := "Flutter: --"
	if as.Aeroelastic != nil && as.Aeroelastic.Flutter != nil {
		if as.Aeroelastic.Flutter.FoundFlutter {
			flutCell = fmt.Sprintf("Vf %.0f m/s", as.Aeroelastic.Flutter.VFlutterMS)
		} else {
			flutCell = "Vf Clear"
		}
	}
	rockCell := "Rocket: --"
	if st.Result != nil {
		rockCell = fmt.Sprintf("Apogee %.0f m", st.Result.ApogeeAltAGLM)
	}

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(w, h))
	layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, evCell, th.Pal.AccentPrimary)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, slipCell, th.Pal.TextPrimary)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, flutCell, th.Pal.TextPrimary)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return components.StatusCell(gtx, th, rockCell, th.Pal.TextMuted)
		}),
	)
	return layout.Dimensions{Size: image.Pt(w, h)}
}

func (p *Wave5AeroPanel) layoutEVTOLTab(gtx layout.Context, th *theme.Theme, snap Wave5EVTOLSnapshot) layout.Dimensions {
	components.SetSliderNorm(&p.slGrossMass, snap.GrossMassKg, 2.0, 2500.0)
	components.SetSliderNorm(&p.slNumRotors, float64(snap.NumRotors), 2.0, 12.0)
	components.SetSliderNorm(&p.slRotorRadius, snap.RotorRadiusM, 0.14, 3.0)
	components.SetSliderNorm(&p.slTipSpeed, snap.TipSpeedMS, 80.0, 230.0)
	components.SetSliderNorm(&p.slBatteryWh, snap.BatteryWh, 200.0, 120000.0)
	components.SetSliderNorm(&p.slCruiseSpeed, snap.CruiseSpeedMS, 15.0, 110.0)

	archLabels := []string{"Tilt-Rotor", "Lift+Cruise"}
	activeArch := archLabels[0]
	if snap.Architecture == rotorcraft.ArchLiftPlusCruise {
		activeArch = archLabels[1]
	}
	chartLabels := []string{"Transition Power", "Payload & Endurance"}
	activeChart := chartLabels[0]
	if p.evtolChartIdx == 1 {
		activeChart = chartLabels[1]
	}

	left := func(gtx layout.Context) layout.Dimensions {
		runLabel := "Solve eVTOL Corridor"
		if snap.Computing {
			runLabel = "Solving..."
		}
		rows := []layout.Widget{
			func(gtx layout.Context) layout.Dimensions {
				return components.PropCategoryHeader(gtx, th, nil, "eVTOL Architecture & Rotors", true, nil)
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowEnum(gtx, th, &p.archEnum, "Architecture", activeArch, archLabels, false, func(sel string) {
					next := rotorcraft.ArchTiltRotor
					if sel == archLabels[1] {
						next = rotorcraft.ArchLiftPlusCruise
					}
					p.SetEVTOLEnvelope(next, snap.GrossMassKg, snap.NumRotors, snap.RotorRadiusM, snap.TipSpeedMS, snap.BatteryWh, snap.CruiseSpeedMS)
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				return components.PropRowEnum(gtx, th, &p.evtolChartEnum, "Lower Chart", activeChart, chartLabels, true, func(sel string) {
					if sel == chartLabels[1] {
						p.evtolChartIdx = 1
					} else {
						p.evtolChartIdx = 0
					}
				})
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Gross Mass", fmt.Sprintf("%.1f kg", snap.GrossMassKg), &p.slGrossMass, snap.GrossMassKg, 2.0, 2500.0)
				if ev.Changed || ev.DragEnd {
					p.SetEVTOLEnvelope(snap.Architecture, ev.Value, snap.NumRotors, snap.RotorRadiusM, snap.TipSpeedMS, snap.BatteryWh, snap.CruiseSpeedMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Rotor Count", fmt.Sprintf("%d", snap.NumRotors), &p.slNumRotors, float64(snap.NumRotors), 2.0, 12.0)
				if ev.Changed || ev.DragEnd {
					p.SetEVTOLEnvelope(snap.Architecture, snap.GrossMassKg, int(math.Round(ev.Value)), snap.RotorRadiusM, snap.TipSpeedMS, snap.BatteryWh, snap.CruiseSpeedMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Rotor Radius", fmt.Sprintf("%.2f m", snap.RotorRadiusM), &p.slRotorRadius, snap.RotorRadiusM, 0.14, 3.0)
				if ev.Changed || ev.DragEnd {
					p.SetEVTOLEnvelope(snap.Architecture, snap.GrossMassKg, snap.NumRotors, ev.Value, snap.TipSpeedMS, snap.BatteryWh, snap.CruiseSpeedMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Tip Speed", fmt.Sprintf("%.0f m/s", snap.TipSpeedMS), &p.slTipSpeed, snap.TipSpeedMS, 80.0, 230.0)
				if ev.Changed || ev.DragEnd {
					p.SetEVTOLEnvelope(snap.Architecture, snap.GrossMassKg, snap.NumRotors, snap.RotorRadiusM, ev.Value, snap.BatteryWh, snap.CruiseSpeedMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Battery Pack", fmt.Sprintf("%.0f Wh", snap.BatteryWh), &p.slBatteryWh, snap.BatteryWh, 200.0, 120000.0)
				if ev.Changed || ev.DragEnd {
					p.SetEVTOLEnvelope(snap.Architecture, snap.GrossMassKg, snap.NumRotors, snap.RotorRadiusM, snap.TipSpeedMS, ev.Value, snap.CruiseSpeedMS)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				dims, ev := components.FlyoutSliderRowCoalesced(gtx, th, "Cruise Speed", fmt.Sprintf("%.1f m/s", snap.CruiseSpeedMS), &p.slCruiseSpeed, snap.CruiseSpeedMS, 15.0, 110.0)
				if ev.Changed || ev.DragEnd {
					p.SetEVTOLEnvelope(snap.Architecture, snap.GrossMassKg, snap.NumRotors, snap.RotorRadiusM, snap.TipSpeedMS, snap.BatteryWh, ev.Value)
				}
				return dims
			},
			func(gtx layout.Context) layout.Dimensions {
				return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
					return components.ToolButton(gtx, th, &p.runEVTOLClk, runLabel, snap.Computing, func() {
						p.RunEVTOLAsync()
					})
				})
			},
		}

		if snap.LastError != "" {
			rows = append(rows, func(gtx layout.Context) layout.Dimensions {
				return components.PropRowText(gtx, th, "Solver Error", snap.LastError, false)
			})
		}

		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Hover & Corridor Telemetry", true, nil)
		})
		if snap.Hover != nil {
			hv := snap.Hover
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Disk Loading", fmt.Sprintf("%.1f N/m2 (%.1f kg/m2)", hv.DiskLoadingNm2, hv.DiskLoadingKgM2), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Figure of Merit", fmt.Sprintf("%.3f (Tip M %.2f)", hv.FigureOfMerit, hv.TipMach), true)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Hover Elec Power", fmt.Sprintf("%.2f kW", hv.TotalElecPowerW/1000.0), false)
				},
			)
		}
		if snap.Transition != nil {
			tr := snap.Transition
			feasTxt := "YES"
			if !tr.AllPointsFeasible {
				feasTxt = "PARTIAL"
			}
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Wing Stall / Conv", fmt.Sprintf("%.1f / %.1f m/s", tr.StallSpeedWingBorneMS, tr.FullConversionSpeedMS), true)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Peak / Cruise kW", fmt.Sprintf("%.2f / %.2f kW", tr.PeakTransitionPowerW/1000.0, tr.CruisePowerW/1000.0), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Corridor Feasible", feasTxt, true)
				},
			)
		}
		if snap.Endurance != nil {
			en := snap.Endurance
			rows = append(rows,
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Hover Endurance", fmt.Sprintf("%.1f min", en.PureHoverEnduranceMin), false)
				},
				func(gtx layout.Context) layout.Dimensions {
					return components.PropRowText(gtx, th, "Mission Range", fmt.Sprintf("%.1f km", en.MissionRangeKM), true)
				},
			)
		}

		p.evtolCtrlList.Axis = layout.Vertical
		return p.evtolCtrlList.Layout(gtx, len(rows), func(gtx layout.Context, i int) layout.Dimensions {
			return rows[i](gtx)
		})
	}

	right := func(gtx layout.Context) layout.Dimensions {
		if snap.Transition == nil {
			msg := "Click 'Solve eVTOL Corridor' to evaluate hover disk loading, transition corridor bounds, and battery endurance."
			if snap.Computing {
				msg = "Solving hybrid eVTOL hover MBET, longitudinal transition corridor, and endurance trade..."
			}
			return textLinesPanel(gtx, th, []string{msg})
		}

		sched := snap.Transition.Schedule
		vVec := make([]float64, 0, len(sched))
		optTilt := make([]float64, 0, len(sched))
		minTilt := make([]float64, 0, len(sched))
		maxTilt := make([]float64, 0, len(sched))
		elecKW := make([]float64, 0, len(sched))
		shaftKW := make([]float64, 0, len(sched))
		for _, pt := range sched {
			vVec = append(vVec, pt.AirspeedMS)
			optTilt = append(optTilt, pt.TiltDeg)
			minTilt = append(minTilt, pt.CorridorMinTiltDeg)
			maxTilt = append(maxTilt, pt.CorridorMaxTiltDeg)
			elecKW = append(elecKW, pt.ElecPowerW/1000.0)
			shaftKW = append(shaftKW, pt.ShaftPowerW/1000.0)
		}

		return layout.Flex{Axis: layout.Vertical}.Layout(gtx,
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				return charts.LayoutInteractive(gtx, th, &p.chartCorridor, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: fmt.Sprintf("eVTOL Transition Corridor (%s)", activeArch),
					XAxis: plot.AxisSpec{Label: "Airspeed", Unit: "m/s"},
					YAxis: plot.AxisSpec{Label: "Tilt Angle", Unit: "deg"},
					Series: []plot.SeriesData{
						{Name: "Optimal Tilt", X: vVec, Y: optTilt},
						{Name: "Corridor Min Tilt", X: vVec, Y: minTilt},
						{Name: "Corridor Max Tilt", X: vVec, Y: maxTilt},
					},
				})
			}),
			layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
				if p.evtolChartIdx == 1 && len(snap.PayloadTrade) > 0 {
					payKg := make([]float64, 0, len(snap.PayloadTrade))
					endMin := make([]float64, 0, len(snap.PayloadTrade))
					rngKm := make([]float64, 0, len(snap.PayloadTrade))
					for _, pt := range snap.PayloadTrade {
						payKg = append(payKg, pt.PayloadKg)
						endMin = append(endMin, pt.HoverEnduranceMin)
						rngKm = append(rngKm, pt.MissionRangeKM)
					}
					return charts.LayoutInteractive(gtx, th, &p.chartEndurance, plot.PlotSpec{
						Kind:  plot.KindLine,
						Title: "Payload vs Hover Endurance & Mission Range",
						XAxis: plot.AxisSpec{Label: "Payload", Unit: "kg"},
						YAxis: plot.AxisSpec{Label: "Endurance [min] / Range [km]"},
						Series: []plot.SeriesData{
							{Name: "Hover Endurance [min]", X: payKg, Y: endMin},
							{Name: "Mission Range [km]", X: payKg, Y: rngKm},
						},
					})
				}
				return charts.LayoutInteractive(gtx, th, &p.chartPower, plot.PlotSpec{
					Kind:  plot.KindLine,
					Title: "Transition Power Required vs Airspeed",
					XAxis: plot.AxisSpec{Label: "Airspeed", Unit: "m/s"},
					YAxis: plot.AxisSpec{Label: "Power", Unit: "kW"},
					Series: []plot.SeriesData{
						{Name: "Electrical Power [kW]", X: vVec, Y: elecKW},
						{Name: "Shaft Power [kW]", X: vVec, Y: shaftKW},
					},
				})
			}),
		)
	}

	return layoutW8SplitPane(gtx, left, right)
}
