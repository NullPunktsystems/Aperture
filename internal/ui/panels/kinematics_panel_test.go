package panels

import (
	"image"
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestKinematicsPanelDarkAndDaylightRender(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	ctrl.SetModel(ac)
	panel := NewKinematicsPanel(ctrl)
	if !panel.HasWing() || !panel.HasPropulsion() {
		t.Fatalf("expected live wing and propulsion binding from Ref1C172: hasWing=%v hasProp=%v",
			panel.HasWing(), panel.HasPropulsion())
	}
	if panel.BoundWingID() != ac.Geometry.Wings[0].ID {
		t.Fatalf("BoundWingID() = %q, want %q", panel.BoundWingID(), ac.Geometry.Wings[0].ID)
	}
	if panel.BoundPropulsionID() != ac.Propulsion[0].ID {
		t.Fatalf("BoundPropulsionID() = %q, want %q", panel.BoundPropulsionID(), ac.Propulsion[0].ID)
	}

	th := theme.New()

	renderSizes := []image.Point{
		{X: 360, Y: 680},
		{X: 980, Y: 820},
	}

	// 1. Precision Dark theme render across presets.
	for _, preset := range []string{
		geomkin.PresetRetracted,
		geomkin.PresetIntermediate,
		geomkin.PresetDeployed,
	} {
		panel.ApplyPreset(preset)
		for _, sz := range renderSizes {
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Constraints: layout.Exact(sz),
			}
			dims := panel.Layout(gtx, th)
			if dims.Size.X <= 0 || dims.Size.Y <= 0 {
				t.Fatalf("PrecisionDark(%s) at %v returned invalid dims %v", preset, sz, dims.Size)
			}
		}
	}

	deployedMech := panel.MechanismSnapshot()
	panel.ApplyPreset(geomkin.PresetRetracted)
	retractedMech := panel.MechanismSnapshot()
	if !(deployedMech.SweepAngleDeg > retractedMech.SweepAngleDeg && deployedMech.Stowage.SpanM < retractedMech.Stowage.SpanM) {
		t.Fatalf("expected Deployed preset to increase sweep & reduce stowed span: ret=(%.1f deg, %.2f m) dep=(%.1f deg, %.2f m)",
			retractedMech.SweepAngleDeg, retractedMech.Stowage.SpanM,
			deployedMech.SweepAngleDeg, deployedMech.Stowage.SpanM)
	}

	// 2. Technical Daylight theme render + propulsion & tilt/TVC state updates.
	th.ToggleTheme()
	if th.Dark {
		t.Fatal("expected Technical Daylight theme after ToggleTheme()")
	}
	panel.TiltDeg = 90.0
	panel.GimbalPitchDeg = 5.0
	panel.GimbalYawDeg = -8.0
	panel.AirspeedMS = 45.0
	panel.dirty = true

	for _, sz := range renderSizes {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(sz),
		}
		dims := panel.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("TechnicalDaylight at %v returned invalid dims %v", sz, dims.Size)
		}
	}

	edfSnap := panel.EDFSnapshot()
	coaxSnap := panel.CoaxialSnapshot()
	if !(edfSnap.ShroudProfileDragN > 0 && math.Abs(coaxSnap.NetYawTorqueNm) < 1e-2) {
		t.Fatalf("unexpected propulsion telemetry at 45 m/s: shroudDrag=%.2f N, coaxNetQ=%.5f Nm",
			edfSnap.ShroudProfileDragN, coaxSnap.NetYawTorqueNm)
	}
}

func TestKinematicsPanelEmptyStateWithoutWingsOrPropulsion(t *testing.T) {
	empty := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta:   model.AircraftMetadata{ID: "empty_test", Name: "Empty"},
	}
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController(empty): %v", err)
	}
	ctrl.SetModel(empty)
	panel := NewKinematicsPanel(ctrl)
	if panel.HasWing() || panel.HasPropulsion() {
		t.Fatalf("expected empty-state model to report no wing and no propulsion")
	}
	if panel.BoundWingID() != "" || panel.BoundPropulsionID() != "" {
		t.Fatalf("expected empty bound IDs, got wing=%q prop=%q", panel.BoundWingID(), panel.BoundPropulsionID())
	}

	th := theme.New()
	var ops op.Ops
	gtx := layout.Context{Ops: &ops, Constraints: layout.Exact(image.Pt(480, 640))}
	dims := panel.Layout(gtx, th)
	if dims.Size.X <= 0 || dims.Size.Y <= 0 {
		t.Fatalf("empty-state KinematicsPanel.Layout returned degenerate dims %v", dims.Size)
	}
}
