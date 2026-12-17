package panels

import (
	"image"
	"math"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"

	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestKinematicsPanelDarkAndDaylightRender(t *testing.T) {
	panel := NewKinematicsPanel()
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
	panel.AirspeedMS = 85.0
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
	if !(edfSnap.ShroudProfileDragN > 0 && math.Abs(coaxSnap.NetYawTorqueNm) < 1e-3) {
		t.Fatalf("unexpected propulsion telemetry at 85 m/s: shroudDrag=%.2f N, coaxNetQ=%.5f Nm",
			edfSnap.ShroudProfileDragN, coaxSnap.NetYawTorqueNm)
	}
}
