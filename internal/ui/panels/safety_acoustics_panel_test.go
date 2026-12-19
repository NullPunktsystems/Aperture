package panels

import (
	"context"
	"image"
	"math"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/flight/oei"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func buildTestTwinPropModel() *model.AircraftModel {
	return &model.AircraftModel{
		Schema:   "aperture/v1",
		Revision: "rev-twin-prop-1",
		Meta:     model.AircraftMetadata{Name: "Twin Prop Testbed"},
		Ref: model.ReferenceGeom{
			SRef:   18.5,
			BRef:   12.4,
			CRef:   1.55,
			MRCCAD: math3d.Vec3{X: 3.1, Y: 0, Z: 0.1},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:   "fuselage_twin",
				Name: "Main Fuselage",
				Role: "fuselage",
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.35, Height: 0.35, Shape: "ellipse"},
					{StationX: 2.4, Width: 1.45, Height: 1.50, Shape: "ellipse"},
					{StationX: 5.8, Width: 1.35, Height: 1.40, Shape: "ellipse"},
					{StationX: 9.2, Width: 0.40, Height: 0.45, Shape: "ellipse"},
				},
			}},
			Wings: []model.WingSpec{{
				ID:        "main_wing",
				Name:      "Main Wing",
				Role:      "main_wing",
				Symmetric: true,
				OriginCAD: math3d.Vec3{X: 2.6, Y: 0, Z: 0.15},
				Sections: []model.WingSection{
					{SpanY: 0.0, Chord: 1.85, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					{SpanY: 6.2, Chord: 1.15, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				},
			}},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID:             "eng_port",
				Name:           "Port Turboprop",
				Type:           "turboprop",
				Count:          1,
				ThrustPointCAD: math3d.Vec3{X: 2.1, Y: -2.6, Z: 0.12},
				MaxThrustN:     5200.0,
				PowerW:         260000.0,
				PropDiamM:      2.10,
				PropBlades:     4,
			},
			{
				ID:             "eng_stbd",
				Name:           "Starboard Turboprop",
				Type:           "turboprop",
				Count:          1,
				ThrustPointCAD: math3d.Vec3{X: 2.1, Y: 2.6, Z: 0.12},
				MaxThrustN:     5200.0,
				PowerW:         260000.0,
				PropDiamM:      2.10,
				PropBlades:     4,
			},
		},
		MassItems: []model.MassItem{
			{ID: "airframe", Name: "Airframe", Category: "structure", MassKg: 1450.0, CGCAD: math3d.Vec3{X: 3.1, Y: 0, Z: 0.05}},
		},
	}
}

func newTestTwinPropController(t *testing.T) *app.Controller {
	t.Helper()
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(buildTestTwinPropModel())
	return ctrl
}

func TestSafetyAcousticsPanel_AllTabsDarkAndDaylightLayout(t *testing.T) {
	ctrl := newTestTwinPropController(t)
	p := NewSafetyAcousticsPanel(ctrl)

	if p.ID() != "safety_acoustics" {
		t.Fatalf("ID() = %q, want safety_acoustics", p.ID())
	}
	if p.Title() == "" {
		t.Fatal("Title() must be non-empty")
	}

	snap := p.RecomputeSync(context.Background())
	if snap.GroundEffect == nil || snap.GroundEffect.IGE == nil || len(snap.HeightSweep) < 2 {
		t.Fatalf("expected valid IGE ground effect + sweep, got %+v (err=%q)", snap.GroundEffect, snap.LastError)
	}
	if snap.OEIVMC == nil || snap.OEICritical == nil {
		t.Fatalf("expected valid OEI V_MC result, got vmc=%v crit=%v (err=%q)", snap.OEIVMC, snap.OEICritical, snap.LastError)
	}
	if snap.CockpitVis == nil || snap.SensorFOV == nil {
		t.Fatalf("expected valid FOV results, got cockpit=%v sensor=%v (err=%q)", snap.CockpitVis, snap.SensorFOV, snap.LastError)
	}
	if snap.Observer == nil || snap.NoiseGrid == nil {
		t.Fatalf("expected valid acoustics results, got obs=%v grid=%v (err=%q)", snap.Observer, snap.NoiseGrid, snap.LastError)
	}

	th := theme.New()
	var ops op.Ops
	var router input.Router
	for themeIdx, mode := range []string{"PrecisionDark", "TechnicalDaylight"} {
		if themeIdx == 1 {
			th.ToggleTheme()
		}
		for tab := SafetyTabGroundEffect; tab <= SafetyTabAcoustics; tab++ {
			p.SetActiveTab(tab)
			ops.Reset()
			gtx := layout.Context{
				Ops:         &ops,
				Source:      router.Source(),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(460, 860)),
			}
			dims := p.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Errorf("%s tab %d returned empty dimensions %v", mode, tab, dims.Size)
			}
		}
	}
}

func TestSafetyAcousticsPanel_LiveModelBindingAcrossFourTabs(t *testing.T) {
	ctrl := newTestTwinPropController(t)
	p := NewSafetyAcousticsPanel(ctrl)

	var sceneDirtyCalls atomic.Int32
	p.OnSceneDirty = func() {
		sceneDirtyCalls.Add(1)
	}

	// 1. Tab 0 (#178 Mirror-VLM Ground Effect): low AGL enhances CL and cuts CDi vs high AGL.
	p.SetGroundEffectParams(2.2, 6.0, 0.16)
	if !p.WaitIdle(10 * time.Second) {
		t.Fatal("timeout waiting for low-AGL IGE solve")
	}
	lowIGE := p.Snapshot().GroundEffect
	if lowIGE == nil || lowIGE.CLRatio <= 1.0 || lowIGE.CDiRatio >= 1.0 {
		t.Fatalf("expected low-AGL ground effect CLRatio>1 and CDiRatio<1, got %+v", lowIGE)
	}

	p.SetGroundEffectParams(35.0, 6.0, 0.16)
	if !p.WaitIdle(10 * time.Second) {
		t.Fatal("timeout waiting for high-AGL IGE solve")
	}
	highIGE := p.Snapshot().GroundEffect
	if highIGE == nil || lowIGE.CLRatio <= highIGE.CLRatio {
		t.Fatalf("expected stronger ground effect at low AGL: low=%.4f high=%+v", lowIGE.CLRatio, highIGE)
	}

	// 2. Tab 1 (#179 OEI V_MC): live m.Propulsion binding + rudder/mode sensitivity.
	p.SetOEIParams(0, oei.InopFeathered, oei.BankMaxTowardLive, 26.0)
	if !p.WaitIdle(10 * time.Second) {
		t.Fatal("timeout waiting for feathered OEI solve")
	}
	featheredSnap := p.Snapshot()
	if featheredSnap.SyntheticTwinNote != "" {
		t.Errorf("expected real twin-engine binding with empty SyntheticTwinNote, got %q", featheredSnap.SyntheticTwinNote)
	}
	if len(featheredSnap.EngineIDs) != 2 || featheredSnap.EngineIDs[0] != "eng_port" || featheredSnap.EngineIDs[1] != "eng_stbd" {
		t.Fatalf("expected live EngineIDs [eng_port eng_stbd], got %v", featheredSnap.EngineIDs)
	}

	p.SetOEIParams(0, oei.InopWindmilling, oei.BankMaxTowardLive, 26.0)
	if !p.WaitIdle(10 * time.Second) {
		t.Fatal("timeout waiting for windmilling OEI solve")
	}
	windmillSnap := p.Snapshot()
	if windmillSnap.OEIVMC == nil || featheredSnap.OEIVMC == nil {
		t.Fatal("expected non-nil OEI V_MC snapshots")
	}
	if windmillSnap.OEIVMC.VMCEASMPS <= featheredSnap.OEIVMC.VMCEASMPS {
		t.Errorf("expected windmilling V_MC (%.2f, lim=%s) > feathered V_MC (%.2f, lim=%s); derivs=%+v",
			windmillSnap.OEIVMC.VMCEASMPS, windmillSnap.OEIVMC.LimitingControl,
			featheredSnap.OEIVMC.VMCEASMPS, featheredSnap.OEIVMC.LimitingControl,
			featheredSnap.LiveOEIDeriv)
	}

	// 3. Tab 2 (#180 FOV & Occlusion): occluders + prop disks + 3D toggle + Wave6FOVConfig sync.
	if p.ShowFOVCones() {
		t.Fatal("expected ShowFOVCones to default false")
	}
	p.SetShowFOVCones(true)
	if !p.ShowFOVCones() || sceneDirtyCalls.Load() < 1 {
		t.Fatalf("expected ShowFOVCones=true and OnSceneDirty fired, got show=%v calls=%d", p.ShowFOVCones(), sceneDirtyCalls.Load())
	}

	curParams := p.Params()
	snUp := curParams.Sensor
	snUp.OriginCAD = math3d.Vec3{X: 1.4, Y: 0, Z: -0.9}
	snUp.TiltDeg = 30.0 // Aim upward into fuselage belly
	p.SetFOVParams(curParams.Cockpit, snUp)
	if !p.WaitIdle(10 * time.Second) {
		t.Fatal("timeout waiting for upward FOV solve")
	}
	upSnap := p.Snapshot()
	if upSnap.OccluderCount < 2 || upSnap.PropDiskCount < 2 {
		t.Errorf("expected >=2 occluders (fuselage+wing) and >=2 prop disks, got occ=%d props=%d",
			upSnap.OccluderCount, upSnap.PropDiskCount)
	}
	if saved := ctrl.Wave6FOVConfig(); saved.Cockpit == nil || len(saved.Sensors) != 1 || math.Abs(saved.Sensors[0].TiltDeg-30.0) > 1e-6 {
		t.Errorf("expected Wave6FOVConfig persisted with TiltDeg=30, got %+v", saved)
	}
	show, _, _, occRes := p.FOVOverlayState()
	if !show || occRes == nil {
		t.Fatalf("expected FOVOverlayState(show=true, non-nil occRes), got show=%v occ=%v", show, occRes)
	}

	// 4. Tab 3 (#181 Acoustics dBA): live prop diameter + RPM/distance sensitivity.
	p.SetAcousticsParams(100.0, 2200.0, 4, 55.0)
	if !p.WaitIdle(10 * time.Second) {
		t.Fatal("timeout waiting for low-RPM acoustics solve")
	}
	lowRPM := p.Snapshot()
	if math.Abs(lowRPM.PropDiamM-2.10) > 1e-3 {
		t.Errorf("expected live PropDiamM=2.10 from model.Propulsion, got %.3f", lowRPM.PropDiamM)
	}

	p.SetAcousticsParams(100.0, 3200.0, 4, 55.0)
	if !p.WaitIdle(10 * time.Second) {
		t.Fatal("timeout waiting for high-RPM acoustics solve")
	}
	highRPM := p.Snapshot()
	if highRPM.Observer == nil || lowRPM.Observer == nil {
		t.Fatal("expected non-nil acoustics observer results")
	}
	if highRPM.Observer.DBALevel <= lowRPM.Observer.DBALevel || highRPM.Observer.BPFHz <= lowRPM.Observer.BPFHz {
		t.Errorf("expected higher RPM to raise dBA and BPF: low=(%.1f dBA, %.1f Hz) high=(%.1f dBA, %.1f Hz)",
			lowRPM.Observer.DBALevel, lowRPM.Observer.BPFHz, highRPM.Observer.DBALevel, highRPM.Observer.BPFHz)
	}

	p.SetAcousticsParams(300.0, 3200.0, 4, 55.0)
	if !p.WaitIdle(10 * time.Second) {
		t.Fatal("timeout waiting for far-observer acoustics solve")
	}
	farObs := p.Snapshot()
	if farObs.Observer == nil || farObs.Observer.DBALevel >= highRPM.Observer.DBALevel {
		t.Errorf("expected farther observer (300m) to be quieter than 100m: near=%.1f far=%+v",
			highRPM.Observer.DBALevel, farObs.Observer)
	}
}

func TestSafetyAcousticsPanel_ConcurrentRace(t *testing.T) {
	ctrl := newTestTwinPropController(t)
	p := NewSafetyAcousticsPanel(ctrl)
	p.RecomputeSync(context.Background())

	var wg sync.WaitGroup
	wg.Add(3)

	// Writer 1: mutate ground effect & OEI parameters concurrently.
	go func() {
		defer wg.Done()
		for i := 0; i < 12; i++ {
			p.SetGroundEffectParams(2.0+float64(i)*1.5, 4.0+float64(i%5), 0.15+0.02*float64(i%4))
			p.SetOEIParams(i%2, oei.InopMode(i%3), oei.BankMode(i%3), 20.0+float64(i%8))
		}
	}()

	// Writer 2: mutate FOV & acoustics parameters and toggle 3D overlay concurrently.
	go func() {
		defer wg.Done()
		for i := 0; i < 12; i++ {
			pr := p.Params()
			pr.Sensor.PanDeg = float64((i - 6) * 15)
			pr.Sensor.TiltDeg = -10.0 - float64(i%4)*10.0
			p.SetFOVParams(pr.Cockpit, pr.Sensor)
			p.SetShowFOVCones(i%2 == 0)
			p.SetAcousticsParams(80.0+float64(i)*20.0, 1800.0+float64(i)*120.0, 2+(i%4), 45.0+float64(i)*2.0)
			_, _, _, _ = p.FOVOverlayState()
		}
	}()

	// Reader / UI thread: lay out all 4 tabs and read snapshots concurrently.
	go func() {
		defer wg.Done()
		th := theme.New()
		var ops op.Ops
		var router input.Router
		for i := 0; i < 16; i++ {
			p.SetActiveTab(i % 4)
			_ = p.Snapshot()
			ops.Reset()
			gtx := layout.Context{
				Ops:         &ops,
				Source:      router.Source(),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(440, 820)),
			}
			dims := p.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Errorf("concurrent layout iter %d returned empty dims %v", i, dims.Size)
			}
		}
	}()

	wg.Wait()
	if !p.WaitIdle(15 * time.Second) {
		t.Fatal("timeout waiting for async solvers to drain after concurrent stress test")
	}
	if snap := p.Snapshot(); snap.Busy {
		t.Fatal("expected Busy=false after WaitIdle")
	}
}

func TestSafetyAcousticsPanelHQAndLiveVLMOEI(t *testing.T) {
	p := NewSafetyAcousticsPanel(nil)
	p.SetHQParams(flight.ClassIV, flight.PhaseCatA)
	snap := p.RecomputeSync(context.Background())
	if snap.HQReport == nil {
		t.Fatal("expected HQReport to be populated on RecomputeSync")
	}
	if snap.HQReport.Class != flight.ClassIV || snap.HQReport.Phase != flight.PhaseCatA {
		t.Fatalf("unexpected HQ class/phase: %+v", snap.HQReport)
	}
	if snap.HQReport.CAP <= 0 || snap.HQReport.PB2V <= 0 || len(snap.HQReport.Modes) < 3 {
		t.Fatalf("expected non-zero CAP, pb/2V, and dynamic modes, got %+v", snap.HQReport)
	}
	if snap.LiveOEIDeriv.CnDeltaR == 0 || snap.LiveOEIDeriv.ClDeltaA == 0 {
		t.Fatalf("expected live VLM OEI control derivatives, got %+v", snap.LiveOEIDeriv)
	}

	// Render the HQ 1797A tab cleanly.
	th := theme.New()
	var ops op.Ops
	var router input.Router
	p.SetActiveTab(SafetyTabHQ1797A)
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(440, 820)),
	}
	dims := p.Layout(gtx, th)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("HQ tab layout returned empty dims %v", dims.Size)
	}
}
