package aero_test

import (
	"context"
	"math"
	"slices"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/groundeffect"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/aero/slipstream"
	"github.com/NullPunktsystems/Aperture/pkg/aero/strip"
	"github.com/NullPunktsystems/Aperture/pkg/aero/wake"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/structures/aeroelastic"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	benchWave56FloatSink float64
	benchWave56IntSink   int
)

func percentileMS(sortedNS []int64, p float64) float64 {
	if len(sortedNS) == 0 {
		return 0
	}
	idx := int(float64(len(sortedNS)-1) * p)
	if idx < 0 {
		idx = 0
	}
	if idx >= len(sortedNS) {
		idx = len(sortedNS) - 1
	}
	return float64(sortedNS[idx]) / 1e6
}

func reportLatencyMetrics(b *testing.B, durs []int64) {
	b.StopTimer()
	if len(durs) > 0 {
		slices.Sort(durs)
		b.ReportMetric(percentileMS(durs, 0.50), "p50_ms")
		b.ReportMetric(percentileMS(durs, 0.95), "p95_ms")
		b.ReportMetric(percentileMS(durs, 0.99), "p99_ms")
	}
}

func buildWave562mUAV(tb testing.TB) *model.AircraftModel {
	tb.Helper()
	deg := math.Pi / 180.0
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "wave56-2m-uav",
			Name:           "Wave56 2m UAV",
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
		tb.Fatalf("Finalize 2m UAV: %v", err)
	}
	return m
}

func BenchmarkWave56_SlipstreamViscousStrip(b *testing.B) {
	ctx := context.Background()
	mesh := l2.BuildPlanformMesh("UAV-2m-Blown", 2.0, 16, 4,
		func(eta float64) float64 { return 0.26 - 0.10*math.Abs(eta) },
		func(eta float64) float64 { return 0.04 * math.Abs(eta) },
	)
	slipCfg := slipstream.Config{
		VInfMS:  24.0,
		RhoKgM3: 1.225,
		Alpha:   5.0 * math.Pi / 180.0,
		Rotors: []slipstream.RotorSpec{
			{ID: "prop_L", DiskCenterCAD: math3d.Vec3{X: -0.15, Y: -0.45, Z: 0}, RadiusM: 0.18, ThrustN: 12.0, RPM: 5400, RotationSense: -1},
			{ID: "prop_R", DiskCenterCAD: math3d.Vec3{X: -0.15, Y: +0.45, Z: 0}, RadiusM: 0.18, ThrustN: 12.0, RPM: 5400, RotationSense: +1},
		},
	}
	polar := strip.NewParametricPolar(strip.ParametricPolarSpec{
		AirfoilID:     "NACA-2412-Visc",
		ClAlpha:       2.0 * math.Pi,
		Alpha0L:       -2.0 * math.Pi / 180.0,
		ClMax:         1.42,
		ClMin:         -1.15,
		CdMin:         0.0085,
		StallWidthRad: 0.14,
	})
	stripCfg := strip.Config{
		Alpha:        5.0 * math.Pi / 180.0,
		Mach:         0.07,
		ReynoldsMAC:  3.5e5,
		DefaultPolar: polar,
	}

	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		sRes, err := slipstream.Solve(ctx, mesh, slipCfg)
		if err != nil {
			b.Fatalf("slipstream.Solve: %v", err)
		}
		stRes, err := strip.Solve(ctx, mesh, stripCfg)
		if err != nil {
			b.Fatalf("strip.Solve: %v", err)
		}
		benchWave56FloatSink = sRes.CL + stRes.CL
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	reportLatencyMetrics(b, durs)
}

func BenchmarkWave56_Wake3D(b *testing.B) {
	ctx := context.Background()
	mesh := l2.BuildPlanformMesh("UAV-2m-Wake", 2.0, 14, 3,
		func(eta float64) float64 { return 0.26 - 0.10*math.Abs(eta) },
		func(eta float64) float64 { return 0.04 * math.Abs(eta) },
	)
	alpha := 5.0 * math.Pi / 180.0
	sol, err := l2.Solve(ctx, mesh, l2.Config{Alpha: alpha, Mach: 0.08})
	if err != nil {
		b.Fatalf("l2.Solve: %v", err)
	}
	seeds := wake.BuildSpanwiseRake(-0.3, -1.05, 1.05, 12, []float64{-0.05, 0.05})
	bounds := math3d.BBox3{
		Min: math3d.Vec3{X: -0.5, Y: -2.0, Z: -1.0},
		Max: math3d.Vec3{X: 4.5, Y: 2.0, Z: 1.0},
	}

	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		ru, err := wake.RollUpWake(mesh, sol.Gamma, wake.RollUpConfig{
			Alpha:              alpha,
			DownstreamSpanMult: 2.0,
			NumSteps:           16,
			UseRK4:             true,
		})
		if err != nil {
			b.Fatalf("RollUpWake: %v", err)
		}
		field, err := wake.NewField(mesh, sol.Gamma, wake.FieldConfig{
			VInfMS:    24.0,
			Alpha:     alpha,
			CoreModel: wake.CoreVatistas,
		})
		if err != nil {
			b.Fatalf("NewField: %v", err)
		}
		field.AttachRolledWake(ru)
		lines, err := wake.TraceStreamlines(ctx, field, wake.TraceConfig{
			Seeds:            seeds,
			Method:           wake.MethodRK4,
			StepSizeM:        0.08,
			MaxSteps:         48,
			Bounds:           bounds,
			ComputeVorticity: true,
		})
		if err != nil {
			b.Fatalf("TraceStreamlines: %v", err)
		}
		benchWave56IntSink = len(lines)
		benchWave56FloatSink = ru.CDiTrefftz
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	reportLatencyMetrics(b, durs)
}

func BenchmarkWave56_AeroelasticFlutter(b *testing.B) {
	const m = 16
	const spanHalf = 6.096
	const chord = 1.8288
	stations := make([]aeroelastic.BeamStation, m)
	for i := 0; i < m; i++ {
		y := spanHalf * (float64(i) + 0.5) / float64(m)
		ail := 0.0
		if y >= 0.62*spanHalf {
			ail = 1.0
		}
		stations[i] = aeroelastic.BeamStation{
			YM:                y,
			ChordM:            chord,
			EI:                9.77e6,
			GJ:                0.987e6,
			XEAChordFrac:      0.33,
			XACChordFrac:      0.25,
			XCGChordFrac:      0.43,
			MassPerSpanKgM:    35.71,
			PolarInertiaEAKgM: 8.64,
			ClAlpha:           2.0 * math.Pi,
			AileronWeight:     ail,
			ClDeltaA:          2.65,
			CmDeltaA:          -0.62,
		}
	}
	spec := aeroelastic.WingSpec{
		Name:                   "Goland-Cantilever",
		SpanHalfM:              spanHalf,
		SweepEARad:             0.0,
		AircraftMassKg:         2400.0,
		RhoKgM3:                1.225,
		Mach:                   0.20,
		StructuralDampingH:     0.005,
		StructuralDampingTheta: 0.005,
		Stations:               stations,
	}
	wb, err := aeroelastic.NewWorkbench(context.Background(), spec)
	if err != nil {
		b.Fatalf("NewWorkbench: %v", err)
	}
	sweepCfg := aeroelastic.FlutterSweepConfig{
		VMinMS:   20.0,
		VMaxMS:   280.0,
		NumSteps: 90,
		VDiveMS:  120.0,
	}

	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		res, err := wb.SolveCoupledFlutter(sweepCfg)
		if err != nil {
			b.Fatalf("SolveCoupledFlutter: %v", err)
		}
		benchWave56FloatSink = res.VFlutterMS
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	reportLatencyMetrics(b, durs)
}

func BenchmarkWave56_MirrorVLM_GroundEffect_IGE(b *testing.B) {
	ctx := context.Background()
	mesh := l2.BuildPlanformMesh("UAV-2m-IGE", 2.0, 16, 4,
		func(eta float64) float64 { return 0.26 - 0.10*math.Abs(eta) },
		func(eta float64) float64 { return 0.04 * math.Abs(eta) },
	)
	cfg := groundeffect.Config{
		HeightAGL:     0.40, // h/b = 0.20 strong IGE
		Alpha:         5.0 * math.Pi / 180.0,
		Mach:          0.08,
		ComputeDerivs: true,
	}

	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		res, err := groundeffect.Solve(ctx, mesh, cfg)
		if err != nil {
			b.Fatalf("groundeffect.Solve: %v", err)
		}
		benchWave56FloatSink = res.CL + res.CDi
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	reportLatencyMetrics(b, durs)
}

func BenchmarkWave56_Coupled1gTrim(b *testing.B) {
	ctx := context.Background()
	uav := buildWave562mUAV(b)
	req := geombridge.CoupledTrimRequest{
		MassKg:      4.5,
		AltitudeM:   300.0,
		AirspeedMS:  22.0,
		LoadFactorG: 1.0,
	}

	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		res, err := geombridge.SolveCoupled1gTrim(ctx, uav, req)
		if err != nil {
			b.Fatalf("SolveCoupled1gTrim: %v", err)
		}
		benchWave56FloatSink = res.AlphaDeg + res.ControlDeflDeg
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	reportLatencyMetrics(b, durs)
}

func BenchmarkWave56_BarrowmanRocketCP(b *testing.B) {
	spec := highspeed.RocketBodySpec{
		NoseLaw:      "von_karman",
		NoseLengthM:  0.65,
		BodyDiaM:     0.15,
		TotalLengthM: 3.10,
		WetAreaM2:    1.62,
		Transitions: []highspeed.RocketTransitionSpec{
			{XStartM: 2.85, LengthM: 0.25, Dia1M: 0.15, Dia2M: 0.11},
		},
		FinSets: []highspeed.RocketFinSetSpec{
			{
				Count:      4,
				RootChordM: 0.32,
				TipChordM:  0.14,
				SemiSpanM:  0.16,
				SweepDistM: 0.14,
				XRootLEM:   2.52,
				BodyRadM:   0.075,
			},
		},
		XCGWetM:     1.78,
		XCGDryM:     1.54,
		PoweredBurn: true,
	}

	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		res := highspeed.EvaluateBarrowmanRocket(spec, 1.85, 4200.0)
		benchWave56FloatSink = res.XCP + res.CNAlphaTotal + res.CDTotal
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	reportLatencyMetrics(b, durs)
}
