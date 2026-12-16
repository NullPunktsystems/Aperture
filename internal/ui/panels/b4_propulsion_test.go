package panels_test

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/internal/ui/panels"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/plot"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func assertFiniteSeries(t *testing.T, spec plot.PlotSpec) {
	t.Helper()
	if len(spec.Series) == 0 {
		t.Fatalf("plot %q has zero series", spec.Title)
	}
	for _, s := range spec.Series {
		if len(s.X) < 2 || len(s.X) != len(s.Y) {
			t.Fatalf("plot %q series %q invalid lengths: len(X)=%d len(Y)=%d", spec.Title, s.Name, len(s.X), len(s.Y))
		}
		for i := range s.X {
			if math.IsNaN(s.X[i]) || math.IsInf(s.X[i], 0) || math.IsNaN(s.Y[i]) || math.IsInf(s.Y[i], 0) {
				t.Fatalf("plot %q series %q non-finite point at %d: (%v, %v)", spec.Title, s.Name, i, s.X[i], s.Y[i])
			}
		}
	}
}

func TestScaleAwareProjectWizards(t *testing.T) {
	wizards := panels.ScaleProjectWizards()
	if len(wizards) != 5 {
		t.Fatalf("expected 5 scale-aware project wizards, got %d", len(wizards))
	}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.WipeSecretsOnShutdown()

	expectedProp := map[string]string{
		"wizard_micro_uav":       "electric",
		"wizard_glider":          "electric",
		"wizard_ga":              "piston_prop",
		"wizard_transport":       "turbofan",
		"wizard_sounding_rocket": "rocket",
	}

	for _, w := range wizards {
		if !panels.IsScaleWizardID(w.ID) {
			t.Fatalf("IsScaleWizardID(%q) = false, want true", w.ID)
		}
		m, spec, err := panels.BuildScaleWizardModel(w.ID, "Test "+w.Name)
		if err != nil {
			t.Fatalf("BuildScaleWizardModel(%q): %v", w.ID, err)
		}
		if m.Ref.SRef <= 0 || m.Ref.BRef <= 0 || m.Ref.CRef <= 0 {
			t.Fatalf("wizard %q invalid ref geom: %+v", w.ID, m.Ref)
		}
		if math.IsNaN(m.Ref.SRef) || math.IsNaN(m.Ref.BRef) || math.IsNaN(m.Ref.CRef) {
			t.Fatalf("wizard %q NaN ref geom", w.ID)
		}
		if len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Wings) == 0 || len(m.Propulsion) == 0 {
			t.Fatalf("wizard %q missing geometry/propulsion: fuse=%d wing=%d prop=%d", w.ID, len(m.Geometry.Fuselages), len(m.Geometry.Wings), len(m.Propulsion))
		}
		if wantType := expectedProp[w.ID]; m.Propulsion[0].Type != wantType {
			t.Fatalf("wizard %q propulsion type = %q, want %q", w.ID, m.Propulsion[0].Type, wantType)
		}
		if len(m.MassItems) == 0 {
			t.Fatalf("wizard %q missing MassItems", w.ID)
		}
		var totalKg float64
		for _, it := range m.MassItems {
			totalKg += it.MassKg + it.FuelMassKg
		}
		if totalKg <= 0 {
			t.Fatalf("wizard %q invalid total mass: %v", w.ID, totalKg)
		}
		if spec.GridScaleM <= 0 || spec.MinSliderM <= 0 || spec.MaxSliderM <= spec.MinSliderM {
			t.Fatalf("wizard %q invalid grid/slider metadata: %+v", w.ID, spec)
		}

		if err := panels.ApplyScaleProjectWizard(ctrl, w.ID, "Applied "+w.Name); err != nil {
			t.Fatalf("ApplyScaleProjectWizard(%q): %v", w.ID, err)
		}
		active, ok := panels.ActiveScaleWizard(ctrl)
		if !ok || active.ID != w.ID {
			t.Fatalf("ActiveScaleWizard after %q = (%+v, %v), want ID=%q", w.ID, active, ok, w.ID)
		}
		snap := ctrl.Store.Snapshot()
		if snap.Propulsion[0].Type != expectedProp[w.ID] {
			t.Fatalf("applied wizard %q controller prop type = %q, want %q", w.ID, snap.Propulsion[0].Type, expectedProp[w.ID])
		}
	}

	if _, _, err := panels.BuildScaleWizardModel("nonexistent", "x"); err == nil {
		t.Fatalf("expected error for unknown wizard ID")
	}
}

func TestElectricUAVSizingMath(t *testing.T) {
	base := panels.ElectricUAVSizingParams{
		MotorKV:         650.0,
		MotorRmOhm:      0.045,
		MotorI0A:        1.2,
		BatteryCellsS:   6,
		BatteryCapAh:    5.0,
		BatteryMaxCRate: 25.0,
		PropDiamM:       0.3556, // 14 in
		PropPitchM:      0.1778, // 7 in
		PropBlades:      2,
		Throttle:        0.80,
		CruiseMS:        18.0,
		AltM:            150.0,
	}
	res := panels.ComputeElectricUAVSizing(base)
	for name, v := range map[string]float64{
		"PackOCVV":           res.PackOCVV,
		"TerminalVoltV":      res.TerminalVoltV,
		"StaticRPM":          res.StaticRPM,
		"CruiseRPM":          res.CruiseRPM,
		"StaticCurrentA":     res.StaticCurrentA,
		"CruiseCurrentA":     res.CruiseCurrentA,
		"ElecPowerW":         res.ElecPowerW,
		"ShaftPowerW":        res.ShaftPowerW,
		"StaticThrustN":      res.StaticThrustN,
		"CruiseThrustN":      res.CruiseThrustN,
		"HoverEnduranceMin":  res.HoverEnduranceMin,
		"CruiseEnduranceMin": res.CruiseEnduranceMin,
	} {
		if math.IsNaN(v) || math.IsInf(v, 0) || v <= 0 {
			t.Fatalf("ElectricUAVSizing %s = %v, want finite > 0", name, v)
		}
	}
	if res.StaticThrustN > 200.0 || res.StaticThrustN < 5.0 {
		t.Fatalf("14x7 6S UAV static thrust = %.2f N, want realistic 5..200 N", res.StaticThrustN)
	}
	if res.TerminalVoltV > res.PackOCVV {
		t.Fatalf("terminal voltage %.2f V exceeded OCV %.2f V", res.TerminalVoltV, res.PackOCVV)
	}
	if res.ShaftPowerW > res.ElecPowerW {
		t.Fatalf("shaft power %.1f W exceeded electrical power %.1f W", res.ShaftPowerW, res.ElecPowerW)
	}

	// Monotonicity: more series cells -> higher static thrust & RPM.
	moreS := base
	moreS.BatteryCellsS = 8
	resMoreS := panels.ComputeElectricUAVSizing(moreS)
	if resMoreS.StaticThrustN <= res.StaticThrustN || resMoreS.StaticRPM <= res.StaticRPM {
		t.Fatalf("expected 8S thrust/RPM (%.1f N, %.0f) > 6S (%.1f N, %.0f)",
			resMoreS.StaticThrustN, resMoreS.StaticRPM, res.StaticThrustN, res.StaticRPM)
	}

	// Monotonicity: larger battery capacity -> longer cruise endurance.
	moreAh := base
	moreAh.BatteryCapAh = 10.0
	resMoreAh := panels.ComputeElectricUAVSizing(moreAh)
	if resMoreAh.CruiseEnduranceMin <= res.CruiseEnduranceMin {
		t.Fatalf("expected 10Ah endurance (%.1f min) > 5Ah (%.1f min)", resMoreAh.CruiseEnduranceMin, res.CruiseEnduranceMin)
	}

	// Low C-rate cap triggers C-rate warning/over-limit.
	lowC := base
	lowC.BatteryMaxCRate = 2.0
	resLowC := panels.ComputeElectricUAVSizing(lowC)
	if !resLowC.CRateWarning || !resLowC.CRateOverLimit {
		t.Fatalf("expected C-rate warning & over-limit at 2C cap (load=%.2f C)", resLowC.CRateLoad)
	}

	// NaN/Inf inputs remain finite and safe.
	nanParams := base
	nanParams.MotorKV = math.NaN()
	nanParams.PropDiamM = math.Inf(1)
	resNaN := panels.ComputeElectricUAVSizing(nanParams)
	if math.IsNaN(resNaN.StaticThrustN) || math.IsInf(resNaN.StaticThrustN, 0) {
		t.Fatalf("NaN/Inf input leaked into StaticThrustN: %v", resNaN.StaticThrustN)
	}
}

func TestMultiEnginePropulsionListAndThrustPointDrag(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.WipeSecretsOnShutdown()

	if err := panels.ApplyScaleProjectWizard(ctrl, "wizard_micro_uav", "MultiProp UAV"); err != nil {
		t.Fatalf("ApplyScaleProjectWizard: %v", err)
	}
	if n := len(ctrl.Store.Snapshot().Propulsion); n != 1 {
		t.Fatalf("expected 1 initial propulsion unit, got %d", n)
	}

	// Add second & third units.
	if !panels.AddPropulsionUnit(ctrl, "electric") {
		t.Fatalf("AddPropulsionUnit #2 failed")
	}
	if !panels.AddPropulsionUnit(ctrl, "rocket") {
		t.Fatalf("AddPropulsionUnit #3 failed")
	}
	snap := ctrl.Store.Snapshot()
	if len(snap.Propulsion) != 3 {
		t.Fatalf("expected 3 propulsion units after adds, got %d", len(snap.Propulsion))
	}

	// Edit ThrustPointCAD via Stage-2 gizmo drag helper.
	newPos := math3d.Vec3{X: 1.25, Y: -0.65, Z: 0.15}
	if !panels.ApplyThrustPointDrag(ctrl, 1, newPos) {
		t.Fatalf("ApplyThrustPointDrag failed")
	}
	targets := panels.ThrustPointGizmoTargets(ctrl.Store.Snapshot())
	if len(targets) != 3 {
		t.Fatalf("ThrustPointGizmoTargets count = %d, want 3", len(targets))
	}
	if targets[1].PositionCAD != newPos {
		t.Fatalf("ThrustPointCAD = %+v, want %+v", targets[1].PositionCAD, newPos)
	}

	// Reject NaN position.
	if panels.ApplyThrustPointDrag(ctrl, 1, math3d.Vec3{X: math.NaN()}) {
		t.Fatalf("expected ApplyThrustPointDrag to reject NaN")
	}

	// Reorder unit 2 -> 0.
	movedID := ctrl.Store.Snapshot().Propulsion[2].ID
	if !panels.ReorderPropulsionUnit(ctrl, 2, 0) {
		t.Fatalf("ReorderPropulsionUnit(2, 0) failed")
	}
	if gotID := ctrl.Store.Snapshot().Propulsion[0].ID; gotID != movedID {
		t.Fatalf("after reorder Propulsion[0].ID = %q, want %q", gotID, movedID)
	}

	// Delete unit 0.
	if !panels.DeletePropulsionUnit(ctrl, 0) {
		t.Fatalf("DeletePropulsionUnit(0) failed")
	}
	if len(ctrl.Store.Snapshot().Propulsion) != 2 {
		t.Fatalf("expected 2 propulsion units after delete, got %d", len(ctrl.Store.Snapshot().Propulsion))
	}
}

func TestNonTurbinePropulsionChartsAndBraytonPreservation(t *testing.T) {
	// 1. Electric: BEMT eta_p(J), Spanwise dT/dr, and BatteryPack2RC discharge.
	uavM, _, err := panels.BuildScaleWizardModel("wizard_micro_uav", "UAV Charts")
	if err != nil {
		t.Fatalf("BuildScaleWizardModel(uav): %v", err)
	}
	uavParams := panels.DefaultElectricUAVParams(uavM.Propulsion[0], 18.0, 150.0, 0.75)
	elecBundle := panels.BuildPropulsionCharts(
		app.LivePropState{PropType: "electric", IsElectric: true, AltM: 150.0, PLA: 0.75},
		uavM, 0, &uavParams,
	)
	if elecBundle.Mode != panels.PropChartModeElectric || !elecBundle.HasAltLeft {
		t.Fatalf("expected PropChartModeElectric with AltLeft dT/dr, got mode=%v hasAlt=%v", elecBundle.Mode, elecBundle.HasAltLeft)
	}
	assertFiniteSeries(t, elecBundle.Left)
	assertFiniteSeries(t, elecBundle.AltLeft)
	assertFiniteSeries(t, elecBundle.Right)
	if len(elecBundle.Right.Series) < 2 {
		t.Fatalf("expected voltage + temp series in BatteryPack2RC chart, got %d", len(elecBundle.Right.Series))
	}

	// 2. Piston: BEMT eta_p(J) & altitude power lapse.
	gaM, _, err := panels.BuildScaleWizardModel("wizard_ga", "GA Charts")
	if err != nil {
		t.Fatalf("BuildScaleWizardModel(ga): %v", err)
	}
	pistonBundle := panels.BuildPropulsionCharts(
		app.LivePropState{PropType: "piston_prop", IsPiston: true, AltM: 1000.0, PLA: 0.85},
		gaM, 0, nil,
	)
	if pistonBundle.Mode != panels.PropChartModePiston {
		t.Fatalf("expected PropChartModePiston, got %v", pistonBundle.Mode)
	}
	assertFiniteSeries(t, pistonBundle.Left)
	assertFiniteSeries(t, pistonBundle.Right)
	// Verify power lapses with altitude (SL > 8 km).
	pwr := pistonBundle.Right.Series[0].Y
	if pwr[0] <= pwr[len(pwr)-1] {
		t.Fatalf("expected piston power to lapse with altitude: SL=%.1f kW, 8km=%.1f kW", pwr[0], pwr[len(pwr)-1])
	}

	// 3. Rocket: Thrust profile T(t) & burn-time mass/impulse.
	rkM, _, err := panels.BuildScaleWizardModel("wizard_sounding_rocket", "Rocket Charts")
	if err != nil {
		t.Fatalf("BuildScaleWizardModel(rocket): %v", err)
	}
	rkBundle := panels.BuildPropulsionCharts(
		app.LivePropState{PropType: "rocket", IsRocket: true, AltM: 0.0, PLA: 1.0},
		rkM, 0, nil,
	)
	if rkBundle.Mode != panels.PropChartModeRocket {
		t.Fatalf("expected PropChartModeRocket, got %v", rkBundle.Mode)
	}
	assertFiniteSeries(t, rkBundle.Left)
	assertFiniteSeries(t, rkBundle.Right)
	if len(rkBundle.Right.Series) < 2 {
		t.Fatalf("expected propellant mass + cumulative impulse series, got %d", len(rkBundle.Right.Series))
	}

	// 4. Turbine: Preserves SAE Brayton Tt/Pt charts.
	trM, _, err := panels.BuildScaleWizardModel("wizard_transport", "Transport Charts")
	if err != nil {
		t.Fatalf("BuildScaleWizardModel(transport): %v", err)
	}
	turbBundle := panels.BuildPropulsionCharts(
		app.LivePropState{
			PropType: "turbofan",
			Stations: []prop.StationState{
				{StationID: "0", Name: "Freestream", Tt: 288, Pt: 101325},
				{StationID: "3", Name: "HPC Exit", Tt: 820, Pt: 3200000},
				{StationID: "4", Name: "Turbine Inlet", Tt: 1650, Pt: 3050000},
				{StationID: "9", Name: "Nozzle Exit", Tt: 780, Pt: 185000},
			},
		},
		trM, 0, nil,
	)
	if turbBundle.Mode != panels.PropChartModeTurbine {
		t.Fatalf("expected PropChartModeTurbine, got %v", turbBundle.Mode)
	}
	if !strings.Contains(turbBundle.Left.Title, "SAE Station") {
		t.Fatalf("expected SAE Station Brayton chart for turbine mode, got %q", turbBundle.Left.Title)
	}
	assertFiniteSeries(t, turbBundle.Left)
	assertFiniteSeries(t, turbBundle.Right)

	// 5. Headless Gio layout smoke test for PropSchematicPanel across modes.
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.WipeSecretsOnShutdown()

	p := panels.NewPropSchematicPanel(ctrl)
	th := theme.New()
	for _, wid := range []string{"wizard_micro_uav", "wizard_ga", "wizard_sounding_rocket", "wizard_transport"} {
		if err := panels.ApplyScaleProjectWizard(ctrl, wid, wid); err != nil {
			t.Fatalf("ApplyScaleProjectWizard(%q): %v", wid, err)
		}
		gtx := makeTestContext(1280, 800)
		dims := p.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("PropSchematicPanel.Layout(%q) returned zero dims: %v", wid, dims.Size)
		}
	}
}
