package panels

import (
	"image"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/dock"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

func TestUnitSwitcherDynamicFormattingAcrossSystems(t *testing.T) {
	th := theme.New()

	// SI
	th.Units = units.SystemSI
	siLen := components.FormatLength(th, 10.0)
	siMass := components.FormatMass(th, 100.0)
	siSpd := components.FormatSpeed(th, 50.0)
	siAlt := components.FormatAltitude(th, 1000.0)
	siForce := components.FormatForce(th, 1000.0)
	if !strings.Contains(siLen, "m") || !strings.Contains(siMass, "kg") || !strings.Contains(siSpd, "m/s") || !strings.Contains(siAlt, "m") || !strings.Contains(siForce, "N") {
		t.Fatalf("unexpected SI formatting: len=%q mass=%q spd=%q alt=%q force=%q", siLen, siMass, siSpd, siAlt, siForce)
	}

	// Aviation
	th.Units = units.SystemAviation
	avAlt := components.FormatAltitude(th, 1000.0)
	avSpd := components.FormatSpeed(th, 50.0)
	if !strings.Contains(avAlt, "ft") || !strings.Contains(avSpd, "kt") {
		t.Fatalf("unexpected Aviation formatting: alt=%q spd=%q", avAlt, avSpd)
	}
	if avAlt == siAlt || avSpd == siSpd {
		t.Fatalf("expected Aviation formatted values to differ from SI")
	}

	// Imperial
	th.Units = units.SystemImperial
	impLen := components.FormatLength(th, 10.0)
	impMass := components.FormatMass(th, 100.0)
	impForce := components.FormatForce(th, 1000.0)
	if !strings.Contains(impLen, "ft") || !strings.Contains(impMass, "lb") || !strings.Contains(impForce, "lbf") {
		t.Fatalf("unexpected Imperial formatting: len=%q mass=%q force=%q", impLen, impMass, impForce)
	}
}

func TestPanelsRenderWithSolverErrorsAndAllUnitSystems(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.Close()

	ctrl.SetSolverDiagnosticsForTest("VLM failed: singular matrix", "", "Structures failed: AeroDB nil")

	aeroDeck := &AeroDeckPanel{ctrl: ctrl}
	aeroPolar := &AeroPolarPanel{ctrl: ctrl}
	structVn := &StructVnPanel{ctrl: ctrl}
	flightFbw := &FlightPFDPanel{ctrl: ctrl}
	packCheck := NewPackagingCheckPanel(ctrl)
	safetyAc := NewSafetyAcousticsPanel(ctrl)

	th := theme.New()
	var router input.Router
	var ops op.Ops

	for _, sys := range []units.UnitSystem{units.SystemSI, units.SystemAviation, units.SystemImperial} {
		th.Units = sys
		for _, p := range []interface {
			Layout(layout.Context, *theme.Theme) layout.Dimensions
		}{aeroDeck, aeroPolar, structVn, flightFbw, packCheck, safetyAc} {
			ops.Reset()
			gtx := layout.Context{
				Ops:         &ops,
				Source:      router.Source(),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(900, 640)),
			}
			dims := p.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("panel returned zero dimensions under units=%v: %+v", sys, dims)
			}
		}
	}
}

func TestPropUAVB4ParityWithHeadlessPkgPropAndScrollableDock(t *testing.T) {
	spec := model.PropulsionSpec{
		Type:              "electric",
		BatteryCellsS:     6,
		BatteryCapacityAh: 5.0,
		BatteryMaxCRate:   25.0,
		PropDiamM:         0.3556,
		PropPitchM:        0.1778,
		PropBlades:        2,
		MotorKV:           580.0,
		MotorRmOhm:        0.045,
		MotorI0A:          1.2,
		ESCResistanceOhm:  0.008,
	}
	uiParams := DefaultElectricUAVParams(spec, 18.0, 150.0, 0.75)
	uiRes := ComputeElectricUAVSizing(uiParams)
	hdRes := prop.EvaluateElectricPowertrain(prop.DefaultElectricPowertrain(spec, 18.0, 150.0, 0.75))
	if uiRes != hdRes {
		t.Fatalf("prop_uav_b4 diverged from headless pkg/prop: ui=%+v hd=%+v", uiRes, hdRes)
	}

	// Verify Gongjang-core scrollable dock tab bar renders cleanly at narrow width with 6 tabs.
	var router input.Router
	var ops op.Ops
	th := theme.New()
	root := &dock.Node{
		ID:     "wave13-tabs",
		Active: 0,
		Tabs:   []dock.PanelID{"p1", "p2", "p3", "p4", "p5", "p6"},
	}
	reg := map[dock.PanelID]dock.Panel{}
	for _, id := range root.Tabs {
		reg[id] = &stubDockPanel{id: id, title: "Panel " + string(id)}
	}
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(320, 240)),
	}
	dims := root.Layout(gtx, th, reg)
	if dims.Size.X != 320 || dims.Size.Y != 240 {
		t.Fatalf("dock.Layout narrow scrollable tab bar returned %+v", dims.Size)
	}
}

type stubDockPanel struct {
	id    dock.PanelID
	title string
}

func (s *stubDockPanel) ID() dock.PanelID                                    { return s.id }
func (s *stubDockPanel) Title() string                                       { return s.title }
func (s *stubDockPanel) Layout(gtx layout.Context, _ *theme.Theme) layout.Dimensions { return layout.Dimensions{Size: gtx.Constraints.Max} }
