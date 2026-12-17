package geombridge

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildBlankCanvas2mUAV(b *testing.B) *model.AircraftModel {
	b.Helper()
	deg := math.Pi / 180.0
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "blank-2m-uav",
			Name:           "Blank Canvas 2m UAV",
			Classification: "uav",
		},
		Ref: model.ReferenceGeom{
			SRef:   0.42,
			BRef:   2.0,
			CRef:   0.22,
			MRCCAD: math3d.Vec3{X: 0.48, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fuselage",
					Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.00, Width: 0.02, Height: 0.02, Shape: "point"},
						{StationX: 0.25, Width: 0.14, Height: 0.13, Shape: "superellipse", ExpTop: 2.0, ExpBot: 2.0},
						{StationX: 0.70, Width: 0.14, Height: 0.13, Shape: "superellipse", ExpTop: 2.0, ExpBot: 2.0},
						{StationX: 1.25, Width: 0.05, Height: 0.05, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.38, Y: 0, Z: 0.05},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.26, SweepRad: 4 * deg, Dihedral: 2 * deg, TwistRad: 1 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
						{SpanY: 1.0, Chord: 0.16, SweepRad: 4 * deg, Dihedral: 2 * deg, TwistRad: -1 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
					},
				},
				{
					ID:        "hstab",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.08, Y: 0, Z: 0.02},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.13, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
						{SpanY: 0.34, Chord: 0.09, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
					},
				},
				{
					ID:        "vstab",
					Role:      "vstab",
					Symmetric: false,
					OriginCAD: math3d.Vec3{X: 1.05, Y: 0, Z: 0.02},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.16, SweepRad: 20 * deg, Dihedral: 90 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
						{SpanY: 0.24, Chord: 0.10, SweepRad: 20 * deg, Dihedral: 90 * deg, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0009"}},
					},
				},
			},
			Controls: []model.ControlSurfaceSpec{
				{ID: "aileron", ParentID: "main_wing", Type: "aileron", Slot: model.SlotAileron, EtaIn: 0.55, EtaOut: 0.95, HingeFracIn: 0.75, HingeFracOut: 0.75, Symmetric: true, AntiSym: true},
				{ID: "elevator", ParentID: "hstab", Type: "elevator", Slot: model.SlotElevator, EtaIn: 0.10, EtaOut: 0.95, HingeFracIn: 0.70, HingeFracOut: 0.70, Symmetric: true},
				{ID: "rudder", ParentID: "vstab", Type: "rudder", Slot: model.SlotRudder, EtaIn: 0.10, EtaOut: 0.95, HingeFracIn: 0.70, HingeFracOut: 0.70},
			},
		},
	}
	if err := m.Finalize(); err != nil {
		b.Fatalf("Finalize 2m UAV: %v", err)
	}
	return m
}

var (
	benchAeroRepSink   *AircraftAeroReport
	benchPolarSweepSnk *AeroPolarSweepResult
)

func BenchmarkEvaluateAircraftAero_BlankCanvas2mUAV(b *testing.B) {
	uav := buildBlankCanvas2mUAV(b)
	flow := FlowCondition{
		Mach:      0.08,
		AltitudeM: 300.0,
		AlphaRad:  4.0 * math.Pi / 180.0,
	}
	ctx := context.Background()

	var rep *AircraftAeroReport
	var err error
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rep, err = EvaluateAircraftAero(ctx, uav, flow)
		if err != nil {
			b.Fatalf("EvaluateAircraftAero: %v", err)
		}
	}
	b.StopTimer()
	if rep == nil || math.IsNaN(rep.CL) || rep.CL <= 0 {
		b.Fatalf("expected finite positive CL, got %v", rep)
	}
	benchAeroRepSink = rep
}

func BenchmarkRunAeroPolarSweep_BlankCanvas2mUAV(b *testing.B) {
	uav := buildBlankCanvas2mUAV(b)
	cfg := AeroSweepConfig{
		Mach:      0.08,
		AltitudeM: 300.0,
		AlphasDeg: []float64{-4, -2, 0, 2, 4, 6, 8, 10, 12, 14, 16, 18},
	}
	ctx := context.Background()

	var res *AeroPolarSweepResult
	var err error
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err = RunAeroPolarSweep(ctx, uav, cfg)
		if err != nil {
			b.Fatalf("RunAeroPolarSweep: %v", err)
		}
	}
	b.StopTimer()
	if res == nil || len(res.Points) != 12 {
		b.Fatalf("expected 12 polar points, got %v", res)
	}
	benchPolarSweepSnk = res
}
