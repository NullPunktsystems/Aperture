package app

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestNacellePickTransformDeleteAndPropellerLifecycle(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	m := kinematics.NewBlankAircraft("NacelleTest", "uav")
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}

	// Add nacelle & verify selection / canonical compID resolution.
	if !ctrl.AddNacellePrimitive() {
		t.Fatalf("AddNacellePrimitive failed")
	}
	nacs := ctrl.ListNacelles()
	if len(nacs) != 1 {
		t.Fatalf("ListNacelles len = %d, want 1", len(nacs))
	}
	cid := ctrl.NacelleCompID(0)
	if cid == 0 || ctrl.SelectedComp != cid {
		t.Fatalf("expected new nacelle selected: compID=%d selected=%d", cid, ctrl.SelectedComp)
	}
	if idx, ok := ctrl.ResolveNacelleIndex(cid); !ok || idx != 0 {
		t.Fatalf("ResolveNacelleIndex(%d) = (%d, %v), want (0, true)", cid, idx, ok)
	}

	// Transform: Move + Scale + Undo.
	origPos := nacs[0].OriginCAD
	origLen := nacs[0].Length
	if !ctrl.MoveNacelle(0, math3d.Vec3{X: 0.4, Y: 0.2, Z: -0.1}) {
		t.Fatalf("MoveNacelle failed")
	}
	moved := ctrl.ListNacelles()[0].OriginCAD
	if math.Abs(moved.X-(origPos.X+0.4)) > 1e-6 || math.Abs(moved.Y-(origPos.Y+0.2)) > 1e-6 {
		t.Fatalf("MoveNacelle result = %+v, want +%v from %+v", moved, math3d.Vec3{X: 0.4, Y: 0.2, Z: -0.1}, origPos)
	}
	if !ctrl.ScaleNacelle(0, 1.5, 1.2) {
		t.Fatalf("ScaleNacelle failed")
	}
	if math.Abs(ctrl.ListNacelles()[0].Length-origLen*1.5) > 1e-6 {
		t.Fatalf("ScaleNacelle length = %g, want %g", ctrl.ListNacelles()[0].Length, origLen*1.5)
	}

	// Add parametric propeller & update parameters.
	if !ctrl.AddParametricPropeller(0.80, 0.50, 3, 0.14, component.PropConfigPusher) {
		t.Fatalf("AddParametricPropeller failed")
	}
	nacs = ctrl.ListNacelles()
	if len(nacs) != 2 {
		t.Fatalf("expected 2 nacelles after AddParametricPropeller, got %d", len(nacs))
	}
	ps, ok := component.PropellerSpecFromNacelle(nacs[1])
	if !ok || ps.Blades != 3 || ps.Config != component.PropConfigPusher || math.Abs(ps.DiameterM-0.80) > 1e-4 {
		t.Fatalf("unexpected propeller spec: ok=%v %+v", ok, ps)
	}
	if !ctrl.UpdatePropellerParams(1, 0.95, 0.62, 4, 0.16, component.PropConfigTractor) {
		t.Fatalf("UpdatePropellerParams failed")
	}
	ps2, ok := component.PropellerSpecFromNacelle(ctrl.ListNacelles()[1])
	if !ok || ps2.Blades != 4 || ps2.Config != component.PropConfigTractor || math.Abs(ps2.DiameterM-0.95) > 1e-4 {
		t.Fatalf("updated propeller spec mismatch: ok=%v %+v", ok, ps2)
	}

	// Delete nacelle & verify count drops + selection clears.
	if !ctrl.SelectNacelle(0) {
		t.Fatalf("SelectNacelle(0) failed")
	}
	if !ctrl.DeleteNacelle(0) {
		t.Fatalf("DeleteNacelle(0) failed")
	}
	if len(ctrl.ListNacelles()) != 1 {
		t.Fatalf("expected 1 nacelle after delete, got %d", len(ctrl.ListNacelles()))
	}
	if ctrl.SelectedComp != 0 {
		t.Fatalf("expected selection cleared after deleting selected nacelle, got %d", ctrl.SelectedComp)
	}
}

func TestSetWingRadialCountOffsetsFinOutsideBody(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	m := kinematics.NewBlankAircraft("RocketFinOffset", "rocket")
	m.Geometry.Fuselages = []model.FuselageSpec{
		{
			ID: "body", Role: "fuselage", OriginCAD: math3d.Vec3{X: 0, Y: 0, Z: 0},
			Sections: []model.FuselageSection{
				{StationX: 0, Width: 0.20, Height: 0.20, Shape: "ellipse"},
				{StationX: 2.0, Width: 0.20, Height: 0.20, Shape: "ellipse"},
			},
		},
	}
	m.Geometry.Wings = []model.WingSpec{
		{
			ID: "fin", Role: "vstab", OriginCAD: math3d.Vec3{X: 1.5, Y: 0, Z: 0},
			Sections: []model.WingSection{
				{SpanY: 0, Chord: 0.2, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
				{SpanY: 0.14, Chord: 0.1, Dihedral: 0.5 * math.Pi, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0006"}},
			},
		},
	}
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	if !ctrl.SetWingRadialCount(0, 4) {
		t.Fatalf("SetWingRadialCount failed")
	}
	got := ctrl.Store.Snapshot().Geometry.Wings[0]
	if got.RadialCount != 4 || math.Abs(got.OriginCAD.Z-0.10) > 1e-6 {
		t.Fatalf("expected RadialCount=4 and OriginCAD.Z=0.10, got radial=%d origin=%+v", got.RadialCount, got.OriginCAD)
	}
}
