package panels

import (
	"context"
	"errors"
	"fmt"
	"image"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op/clip"
	"github.com/NullPunktsystems/santokki/op/paint"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/santokki/widget"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/charts"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/appbase"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/filedialog"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

// MissionPanelSnapshot is a concurrency-safe read-only view of MissionPanel's
// latest asynchronous solver outputs for Stage 2 wiring and tests.
type MissionPanelSnapshot struct {
	Computing     bool
	Mission        mission.MissionPerfSummary
	MissionValid   bool
	TimeMarch      mission.MissionResult
	TimeMarchValid bool
	Rocket         mission.RocketAscentResult
	RocketValid   bool
	Motor         *mission.RocketMotor
	Envelope      mission.FlightEnvelopeResult
	EnvelopeValid bool
	LastError     string
	MotorStatus   string
}

// MissionPanel provides the unified interactive workspace for:
//   - Tab 0: Mission Performance & Payload-Range (#121)
//   - Tab 1: Sounding Rocket Ascent & .eng/.rse Motor Import (#122, #123)
//   - Tab 2: Interactive V-n Maneuver & Gust Envelope (#138)
//   - Tab 3: Interactive Altitude-Mach Flight Envelope (#138)
//
// All heavy solver calculations and motor file I/O execute asynchronously off
// the Gio layout thread with cancellation.
type MissionPanel struct {
	ctrl *app.Controller

	tab       int
	tabClicks [6]widget.Clickable
	tabList   widget.List
	stagingW8 *MissionStagingW8SubTab
	builder   MissionBuilderState

	// Interactive chart states
	chartPayloadRange charts.State
	chartClimb        charts.State
	chartRocketAlt    charts.State
	chartRocketThrust charts.State
	chartVn           charts.State
	chartAltMach      charts.State

	// Left control column state & sliders
	ctrlList   widget.List
	detailList widget.List
	propEnum   components.PropEnumState
	importClk  widget.Clickable
	recalcClk  widget.Clickable

	slCruiseAlt   widget.Float
	slCruiseMach  widget.Float
	slMaxPayload  widget.Float
	slMaxFuel     widget.Float
	slBatteryWh   widget.Float
	slRocketMass  widget.Float
	slRailLen     widget.Float
	slLaunchAngle widget.Float
	slEnvCLMax    widget.Float
	slEnvNPos     widget.Float
	slEnvNNeg     widget.Float
	slEnvMaxMach  widget.Float

	// User-editable parameters (guarded by mu when read by async workers)
	mu            sync.RWMutex
	inited        bool
	lastModelRev  model.RevisionID
	propMode      mission.PropulsionMode
	cruiseAltM    float64
	cruiseMach    float64
	maxPayloadKg  float64
	maxFuelKg     float64
	batteryWh     float64
	rocketDryKg   float64
	railLenM      float64
	launchAngDeg  float64
	envCLMax      float64
	envNLimitPos  float64
	envNLimitNeg  float64
	envMaxMach    float64
	motor         *mission.RocketMotor
	motorStatus   string
	missionRes     mission.MissionPerfSummary
	missionValid   bool
	timeMarchRes   mission.MissionResult
	timeMarchValid bool
	rocketRes      mission.RocketAscentResult
	rocketValid   bool
	envRes        mission.FlightEnvelopeResult
	envValid      bool
	lastErr       string
	computing     bool
	importing     bool
	seq           uint64
	cancel        context.CancelFunc
	doneCh        chan struct{}
}

// NewMissionPanel constructs a MissionPanel coupled to ctrl.
func NewMissionPanel(ctrl *app.Controller) *MissionPanel {
	p := &MissionPanel{ctrl: ctrl}
	p.ensureInit()
	return p
}

func (p *MissionPanel) ID() dock.PanelID { return "mission_perf" }
func (p *MissionPanel) Title() string    { return "Mission & Envelope" }

// SetTab selects the active sub-tab (0=Mission, 1=Rocket, 2=V-n, 3=Alt-Mach, 4=Multi-Stage, 5=Segments).
func (p *MissionPanel) SetTab(tab int) {
	if p == nil {
		return
	}
	if tab < 0 {
		tab = 0
	} else if tab > 5 {
		tab = 5
	}
	p.tab = tab
	if p.ctrl != nil {
		p.ctrl.MarkDirty(app.DirtyCharts)
	}
}

// Snapshot returns a thread-safe copy of the latest computed solver results.
func (p *MissionPanel) Snapshot() MissionPanelSnapshot {
	if p == nil {
		return MissionPanelSnapshot{}
	}
	p.mu.RLock()
	defer p.mu.RUnlock()
	return MissionPanelSnapshot{
		Computing:      p.computing,
		Mission:        p.missionRes,
		MissionValid:   p.missionValid,
		TimeMarch:      p.timeMarchRes,
		TimeMarchValid: p.timeMarchValid,
		Rocket:         p.rocketRes,
		RocketValid:   p.rocketValid,
		Motor:         p.motor,
		Envelope:      p.envRes,
		EnvelopeValid: p.envValid,
		LastError:     p.lastErr,
		MotorStatus:   p.motorStatus,
	}
}

// WaitIdle blocks until the current async recompute completes or timeout elapses.
func (p *MissionPanel) WaitIdle(timeout time.Duration) bool {
	if p == nil {
		return true
	}
	p.mu.RLock()
	ch := p.doneCh
	busy := p.computing
	p.mu.RUnlock()
	if !busy || ch == nil {
		return true
	}
	select {
	case <-ch:
		return true
	case <-time.After(timeout):
		return false
	}
}

func (p *MissionPanel) ensureInit() {
	p.mu.Lock()
	if p.inited {
		p.mu.Unlock()
		return
	}
	p.propMode = mission.PropFuel
	p.cruiseAltM = 3000.0
	p.cruiseMach = 0.22
	p.maxPayloadKg = 250.0
	p.maxFuelKg = 180.0
	p.batteryWh = 600.0
	p.rocketDryKg = 3.8
	p.railLenM = 3.0
	p.launchAngDeg = 90.0
	p.envCLMax = 1.45
	p.envNLimitPos = 3.8
	p.envNLimitNeg = -1.52
	p.envMaxMach = 0.85
	p.motor = mission.DefaultSampleMotor()
	if p.motor != nil {
		p.motorStatus = fmt.Sprintf("%s (%s, %.0f Ns)", p.motor.Name, p.motor.ImpulseClass, p.motor.TotalImpulseNs)
	}
	p.builder.segments = mission.DefaultMissionSegments(p.propMode, p.cruiseAltM, p.cruiseMach*320.0)
	p.inited = true
	p.mu.Unlock()

	p.syncFromControllerLocked(true)
	p.TriggerRecompute()
}

// syncFromControllerLocked refreshes default limits when the active AircraftModel changes.
func (p *MissionPanel) syncFromControllerLocked(force bool) {
	if p.ctrl == nil || p.ctrl.Store == nil {
		return
	}
	m := p.ctrl.Store.Snapshot()
	if m == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if !force && m.Revision == p.lastModelRev {
		return
	}
	p.lastModelRev = m.Revision

	if m.Structure.NLimitPos > 0 {
		p.envNLimitPos = m.Structure.NLimitPos
	}
	if m.Structure.NLimitNeg < 0 {
		p.envNLimitNeg = m.Structure.NLimitNeg
	}
	for _, pr := range m.Propulsion {
		pt := strings.ToLower(pr.Type)
		if pt == "electric" {
			p.propMode = mission.PropElectric
			if pr.BatteryCapacityAh > 0 && pr.BatteryCellsS > 0 {
				p.batteryWh = pr.BatteryCapacityAh * float64(pr.BatteryCellsS) * 3.7
			}
			break
		}
		if pt == "turbojet" || pt == "turbofan" {
			p.propMode = mission.PropFuel
			p.cruiseAltM = 10000.0
			p.cruiseMach = 0.78
			p.envMaxMach = 1.60
			break
		}
	}
	// Derive actual payload and fuel weights from model MassItems without
	// clobbering small UAV weights with hardcoded 20%/22% floors.
	var actualPay, actualFuel float64
	for _, it := range m.MassItems {
		if it.MassKg <= 0 {
			continue
		}
		cat := strings.ToLower(strings.TrimSpace(it.Category))
		switch cat {
		case "payload", "store":
			actualPay += it.MassKg
		case "fuel", "propellant":
			actualFuel += it.MassKg
		}
	}
	if actualPay > 0 {
		p.maxPayloadKg = actualPay
	} else if _, massSnap := p.ctrl.LiveAeroMassSnapshot(); massSnap.MassKg > 0 && p.maxPayloadKg > massSnap.MassKg*0.8 {
		p.maxPayloadKg = massSnap.MassKg * 0.15
	}
	if actualFuel > 0 {
		p.maxFuelKg = actualFuel
	} else if p.propMode == mission.PropElectric {
		p.maxFuelKg = 0
	} else if _, massSnap := p.ctrl.LiveAeroMassSnapshot(); massSnap.MassKg > 0 && p.maxFuelKg > massSnap.MassKg*0.8 {
		p.maxFuelKg = massSnap.MassKg * 0.15
	}
	if len(p.builder.segments) == 0 {
		spd := p.cruiseMach * 320.0
		if p.propMode == mission.PropElectric {
			spd = math.Min(math.Max(spd, 12.0), 28.0)
		}
		p.builder.segments = mission.DefaultMissionSegments(p.propMode, p.cruiseAltM, spd)
	}
}

// LoadMotorBytes parses a RASP (.eng) or RockSim (.rse) motor payload, updates
// the active sounding rocket motor, and triggers an async ascent recompute.
func (p *MissionPanel) LoadMotorBytes(filename string, data []byte) error {
	if p == nil {
		return errors.New("panels: nil MissionPanel")
	}
	motor, err := mission.ParseMotorFile(filename, data)
	if err != nil {
		p.mu.Lock()
		p.lastErr = err.Error()
		p.mu.Unlock()
		return err
	}
	p.mu.Lock()
	p.motor = motor
	p.motorStatus = fmt.Sprintf("%s (%s, %.0f Ns, %.2fs)", motor.Name, motor.ImpulseClass, motor.TotalImpulseNs, motor.BurnTimeS)
	p.lastErr = ""
	p.mu.Unlock()
	p.TriggerRecompute()
	return nil
}

// ImportMotorAsync opens the native file picker for .eng / .rse motor files off the UI thread.
func (p *MissionPanel) ImportMotorAsync() {
	if p == nil {
		return
	}
	p.mu.Lock()
	if p.importing {
		p.mu.Unlock()
		return
	}
	p.importing = true
	p.mu.Unlock()

	go func() {
		defer func() {
			p.mu.Lock()
			p.importing = false
			p.mu.Unlock()
			if p.ctrl != nil {
				p.ctrl.MarkDirty(app.DirtyLayout)
			}
		}()
		path, err := pickOpenFile("Import Rocket Motor (.eng / .rse)", "Rocket Motors (*.eng *.rse)", "*.eng;*.rse")
		if err != nil {
			if errors.Is(err, filedialog.ErrCanceled) {
				return
			}
			if p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Motor import failed: %v", err), 4*time.Second)
			}
			return
		}
		clean := filepath.Clean(strings.TrimSpace(path))
		if clean == "" {
			return
		}
		raw, err := os.ReadFile(clean)
		if err != nil {
			if p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Read motor file: %v", err), 4*time.Second)
			}
			return
		}
		if err := p.LoadMotorBytes(filepath.Base(clean), raw); err != nil {
			if p.ctrl != nil {
				p.ctrl.PushToast(appbase.ToastError, fmt.Sprintf("Invalid motor file: %v", err), 4*time.Second)
			}
			return
		}
		if p.ctrl != nil {
			p.ctrl.PushToast(appbase.ToastSuccess, "Imported motor "+filepath.Base(clean), 3*time.Second)
		}
	}()
}

// TriggerRecompute cancels any stale solver job and schedules a fresh background
// computation of Mission Performance, Sounding Rocket Ascent, and Flight Envelopes.
func (p *MissionPanel) TriggerRecompute() {
	if p == nil {
		return
	}
	// Snapshot controller state safely before spawning the goroutine.
	var snapModel *model.AircraftModel
	var sRef, bRef, mac, cd0, oswaldE, clMax, totalMass, slThrustN, tsfcKgNS float64
	if p.ctrl != nil {
		if p.ctrl.Store != nil {
			snapModel = p.ctrl.Store.Snapshot()
		}
		a, massSnap := p.ctrl.LiveAeroMassSnapshot()
		propSnap := p.ctrl.LivePropSnapshot()
		sRef = a.SRefM2
		mac = a.MAC
		cd0 = a.CD0Total
		oswaldE = a.OswaldE
		for _, cl := range a.CL {
			if cl > clMax {
				clMax = cl
			}
		}
		totalMass = massSnap.MassKg
		if propSnap.NetThrustKN > 0 {
			slThrustN = propSnap.NetThrustKN * 1000.0
		}
		if propSnap.TSFCgPerKNs > 0 {
			tsfcKgNS = propSnap.TSFCgPerKNs * 1e-6
		}
		if snapModel != nil && snapModel.Ref.BRef > 0 {
			bRef = snapModel.Ref.BRef
		}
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
	doneCh := make(chan struct{})
	p.doneCh = doneCh

	mode := p.propMode
	cruiseAlt := p.cruiseAltM
	cruiseMach := p.cruiseMach
	maxPay := p.maxPayloadKg
	maxFuel := p.maxFuelKg
	battWh := p.batteryWh
	rocketDry := p.rocketDryKg
	railLen := p.railLenM
	launchAng := p.launchAngDeg
	envCLMax := p.envCLMax
	envNPos := p.envNLimitPos
	envNNeg := p.envNLimitNeg
	envMaxMach := p.envMaxMach
	motor := p.motor
	segs := make([]mission.MissionSegment, len(p.builder.segments))
	copy(segs, p.builder.segments)
	p.mu.Unlock()

	if clMax > 0.5 && envCLMax <= 0 {
		envCLMax = clMax
	}
	if totalMass <= 0.05 {
		if mode == mission.PropElectric {
			totalMass = 2.0
		} else {
			totalMass = 1200.0
		}
	}
	oew := math.Max(0.05, totalMass-maxPay-maxFuel)
	if mode == mission.PropElectric {
		battMass := math.Min(totalMass*0.45, math.Max(0.05, battWh/180.0))
		oew = math.Max(0.05, totalMass-maxPay-battMass)
	}
	mtow := math.Max(oew+maxPay, totalMass)

	go func() {
		defer close(doneCh)
		if ctx.Err() != nil {
			return
		}
		pm := mission.BuildPerfModelFromAircraft(snapModel, sRef, bRef, cd0, oswaldE, envCLMax, slThrustN, tsfcKgNS)

		var errs []string
		mRes, mErr := mission.ComputeMissionPerformance(mission.MissionPerfInput{
			Model:        pm,
			Mode:         mode,
			OEWKg:        oew,
			MTOWKg:       mtow,
			MaxPayloadKg: maxPay,
			MaxFuelKg:    maxFuel,
			Battery: mission.BatterySpec{
				CapacityWh: math.Max(50.0, battWh),
				UsableFrac: 0.85,
				MotorEff:   0.88,
				PropEff:    0.78,
				MassKg:     math.Max(0.5, battWh/180.0),
			},
			CruiseAltM:  cruiseAlt,
			CruiseMach:  cruiseMach,
			LoiterAltM:  math.Max(300.0, cruiseAlt*0.6),
			ReserveFrac: 0.05,
		})
		if mErr != nil {
			errs = append(errs, mErr.Error())
		}

		tmOpts := mission.TimeMarchOptions{
			Mode:            mode,
			MinMassKg:       oew,
			PeukertExponent: 1.05,
			PeukertRefHours: 1.0,
			MinSoC:          0.05,
		}
		if mode == mission.PropElectric {
			if snapModel != nil {
				for _, pr := range snapModel.Propulsion {
					if strings.EqualFold(pr.Type, "electric") {
						ep := prop.DefaultElectricPowertrain(pr, math.Max(10.0, cruiseMach*320.0), cruiseAlt, 0.75)
						if battWh > 0 && ep.BatteryCellsS > 0 {
							ep.BatteryCapAh = battWh / (3.7 * float64(ep.BatteryCellsS))
						}
						ep.BatterySoC = 1.0
						batt := prop.NewBatteryPack2RC(ep, 288.15)
						tmOpts.ElectricPowertrain = &ep
						tmOpts.Battery = &batt
						if pr.Count > 0 {
							tmOpts.NumMotors = pr.Count
						}
						break
					}
				}
			}
			if tmOpts.Battery == nil {
				cells := 6
				capAh := math.Max(0.5, battWh/(3.7*float64(cells)))
				tmOpts.Battery = &prop.BatteryPack2RC{
					CapacityAh:  capAh,
					CellsSeries: cells,
					CellsPar:    1,
					R0Ohm:       0.004 * float64(cells) * (5.0 / math.Max(capAh, 1.0)),
					MaxCRate:    25.0,
					SoC:         1.0,
					TempK:       288.15,
				}
			}
		}
		tmRes := mission.RunTimeMarchingMissionWithOptions(pm, mtow, segs, tmOpts)

		if ctx.Err() != nil {
			return
		}
		var rRes mission.RocketAscentResult
		var rValid bool
		if motor != nil {
			bodyDia := math.Max(motor.DiameterM*1.25, 0.075)
			totLen := math.Max(motor.LengthM*4.2, 1.6)
			rAero := highspeed.RocketBodySpec{
				NoseLaw:      "von_karman",
				NoseLengthM:  bodyDia * 4.0,
				BodyDiaM:     bodyDia,
				TotalLengthM: totLen,
				FinSets: []highspeed.RocketFinSetSpec{{
					Count:      4,
					RootChordM: bodyDia * 2.2,
					TipChordM:  bodyDia * 0.9,
					SemiSpanM:  bodyDia * 1.15,
					SweepDistM: bodyDia * 1.0,
					XRootLEM:   totLen - bodyDia*2.4,
					BodyRadM:   0.5 * bodyDia,
				}},
				XCGWetM: totLen * 0.62,
				XCGDryM: totLen * 0.56,
			}
			var rErr error
			rRes, rErr = mission.SimulateRocketAscent(mission.RocketAscentConfig{
				DryAirframeMassKg: rocketDry,
				Motor:             motor,
				RocketAero:        rAero,
				LaunchAltM:        0,
				RailLengthM:       railLen,
				LaunchAngleDeg:    launchAng,
				DtS:               0.01,
			})
			if rErr != nil {
				errs = append(errs, rErr.Error())
			} else {
				rValid = true
			}
		}

		if ctx.Err() != nil {
			return
		}
		std := structures.StdFAR23Normal
		if envNPos >= 5.5 {
			std = structures.StdFAR23Acrobatic
		} else if envNPos >= 4.2 {
			std = structures.StdFAR23Utility
		}
		eRes, eErr := mission.ComputeFlightEnvelope(mission.FlightEnvelopeInput{
			Model:     pm,
			MassKg:    mtow,
			MAC:       mac,
			AltM:      0,
			CLMaxPos:  envCLMax,
			CLMaxNeg:  math.Max(0.6, 0.65*envCLMax),
			NLimitPos: envNPos,
			NLimitNeg: envNNeg,
			MaxMach:   envMaxMach,
			MaxAltM:   20000.0,
			AltSteps:  24,
			Standard:  std,
		})
		if eErr != nil {
			errs = append(errs, eErr.Error())
		}

		p.mu.Lock()
		if p.seq == mySeq {
			p.missionRes = mRes
			p.missionValid = mErr == nil
			p.timeMarchRes = tmRes
			p.timeMarchValid = true
			p.rocketRes = rRes
			p.rocketValid = rValid
			p.envRes = eRes
			p.envValid = eErr == nil
			p.lastErr = strings.Join(errs, "; ")
			p.computing = false
		}
		p.mu.Unlock()
		if p.ctrl != nil {
			p.ctrl.MarkDirty(app.DirtyCharts)
		}
	}()
}

// Layout renders the Mission & Envelope panel using Liquid Glass V4 theme tokens
// and Gongjang-core/pkg/ui/components primitives only.
func (p *MissionPanel) Layout(gtx layout.Context, th *theme.Theme) layout.Dimensions {
	p.ensureInit()
	p.syncFromControllerLocked(false)

	tabs := [6]string{"Mission", "Rocket", "V-n", "Alt-Mach", "Multi-Stage", "Segments"}
	p.tabList.Axis = layout.Horizontal
	snap := p.Snapshot()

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
					lbl := "Recompute"
					if snap.Computing {
						lbl = "Solving..."
					}
					return components.ToolButton(gtx, th, &p.recalcClk, lbl, snap.Computing, func() {
						p.TriggerRecompute()
					})
				}),
			)
		}),
		layout.Rigid(func(gtx layout.Context) layout.Dimensions {
			return p.layoutTelemetryStrip(gtx, th, snap)
		}),
		layout.Flexed(1, func(gtx layout.Context) layout.Dimensions {
			switch p.tab {
			case 1:
				return p.layoutRocketTab(gtx, th, snap)
			case 2:
				return p.layoutVnTab(gtx, th, snap)
			case 3:
				return p.layoutAltMachTab(gtx, th, snap)
			case 4:
				if p.stagingW8 == nil {
					p.stagingW8 = NewMissionStagingW8SubTab()
				}
				return p.stagingW8.Layout(gtx, th, p.ctrl)
			case 5:
				return p.layoutSegmentsTab(gtx, th, snap)
			default:
				return p.layoutMissionTab(gtx, th, snap)
			}
		}),
	)
}

func (p *MissionPanel) layoutTelemetryStrip(gtx layout.Context, th *theme.Theme, snap MissionPanelSnapshot) layout.Dimensions {
	h := gtx.Dp(unit.Dp(22))
	w := gtx.Constraints.Max.X
	paint.FillShape(gtx.Ops, th.Pal.BgPanel, clip.Rect{Max: image.Pt(w, h)}.Op())
	paint.FillShape(gtx.Ops, th.Pal.BorderSubtle, clip.Rect{Min: image.Pt(0, h-1), Max: image.Pt(w, h)}.Op())

	var c0, c1, c2, c3, c4 string
	switch p.tab {
	case 1:
		if snap.RocketValid {
			c0 = fmt.Sprintf("Apogee %.0f m", snap.Rocket.ApogeeAGLM)
			c1 = fmt.Sprintf("Rail Exit %.1f m/s", snap.Rocket.RailExitVelMS)
			c2 = fmt.Sprintf("Max-Q %.1f kPa", snap.Rocket.MaxQPa/1000.0)
			c3 = fmt.Sprintf("Max Mach M %.2f", snap.Rocket.MaxMach)
			c4 = fmt.Sprintf("Min SM %.2f cal", snap.Rocket.MinStaticMarginCal)
		} else {
			c0 = "Rocket Awaiting ascent simulation"
		}
	case 2:
		if snap.EnvelopeValid {
			vn := snap.Envelope.Vn
			c0 = fmt.Sprintf("Limits +%.1fg / %.1fg", vn.NMax, vn.NMin)
			c1 = fmt.Sprintf("Vs1 %.1f m/s", vn.VS1)
			c2 = fmt.Sprintf("Va %.1f m/s", vn.VA)
			c3 = fmt.Sprintf("Vc %.1f m/s", vn.VC)
			c4 = fmt.Sprintf("Vd %.1f m/s", vn.VD)
		} else {
			c0 = "V-n Awaiting envelope"
		}
	case 3:
		if snap.EnvelopeValid {
			c0 = fmt.Sprintf("Ceiling %.0f m", snap.Envelope.CeilingAltM)
			c1 = fmt.Sprintf("Max Mach M %.2f", snap.Envelope.MaxAchievableMach)
			c2 = fmt.Sprintf("Vs1 EAS %.1f m/s", snap.Envelope.MinStallSpeedEAS)
			c3 = fmt.Sprintf("q_max %.1f kPa", snap.Envelope.MaxQPa/1000.0)
		} else {
			c0 = "Alt-Mach Awaiting envelope"
		}
	default:
		if snap.MissionValid {
			c0 = fmt.Sprintf("Range %.0f km", snap.Mission.CruiseRangeM/1000.0)
			c1 = fmt.Sprintf("Loiter %.1f hr", snap.Mission.LoiterEnduranceS/3600.0)
			c2 = fmt.Sprintf("Max ROC %.1f m/s", snap.Mission.MaxClimbRateMS)
			c3 = fmt.Sprintf("Ceiling %.0f m", snap.Mission.ServiceCeilingM)
			c4 = fmt.Sprintf("TO Roll %.0f m", snap.Mission.Field.GroundRollM)
		} else {
			c0 = "Mission Awaiting performance solve"
		}
	}

	cellWidget := func(txt string, primary bool) layout.Widget {
		return func(gtx layout.Context) layout.Dimensions {
			if txt == "" {
				return layout.Dimensions{}
			}
			col := th.Pal.TextSecondary
			if primary {
				col = th.Pal.AccentPrimary
			}
			return components.StatusCell(gtx, th, txt, col)
		}
	}

	sgtx := gtx
	sgtx.Constraints = layout.Exact(image.Pt(w, h))
	layout.Flex{Axis: layout.Horizontal, Alignment: layout.Middle}.Layout(sgtx,
		layout.Rigid(cellWidget(c0, true)),
		layout.Rigid(cellWidget(c1, false)),
		layout.Rigid(cellWidget(c2, false)),
		layout.Rigid(cellWidget(c3, false)),
		layout.Rigid(cellWidget(c4, false)),
	)
	return layout.Dimensions{Size: image.Pt(w, h)}
}
