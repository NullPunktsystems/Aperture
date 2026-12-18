package sim6dof_test

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/flight/sim6dof"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/prop"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	benchSnapSink sim6dof.TelemetrySnapshot
	benchBEMTSink float64
)

func readProcessRSSMB() float64 {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		return 0
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "VmRSS:") {
			fields := strings.Fields(line)
			if len(fields) >= 2 {
				if kb, err := strconv.ParseFloat(fields[1], 64); err == nil {
					return kb / 1024.0
				}
			}
			break
		}
	}
	return 0
}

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

func reportTickMetrics(b *testing.B, durs []int64) {
	b.StopTimer()
	if len(durs) > 0 {
		slices.Sort(durs)
		b.ReportMetric(percentileMS(durs, 0.50), "p50_ms")
		b.ReportMetric(percentileMS(durs, 0.95), "p95_ms")
		b.ReportMetric(percentileMS(durs, 0.99), "p99_ms")
	}
	if rss := readProcessRSSMB(); rss > 0 {
		b.ReportMetric(rss, "rss_mb")
	}
}

func build2mUAVModel(tb testing.TB) *model.AircraftModel {
	tb.Helper()
	deg := math.Pi / 180.0
	m := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "sim6dof-2m-uav",
			Name:           "2m Civil Survey UAV",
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

func loadNaraX1Model(tb testing.TB) *model.AircraftModel {
	tb.Helper()
	bundlePath := filepath.Join("..", "..", "..", "examples", "nara-x1", "nara_x1.aperture")
	bundle, err := storage.LoadProjectBundleFile(bundlePath)
	if err != nil {
		tb.Fatalf("LoadProjectBundleFile(%q): %v", bundlePath, err)
	}
	m := bundle.Aircraft
	if m.Revision == "" {
		_ = m.Finalize()
	}
	return m
}

func buildEVTOLBEMTSpec() prop.BEMTPropSpec {
	const n = 10
	rHub := 0.12
	rTip := 0.75
	stations := make([]prop.BladeStation, n)
	for i := 0; i < n; i++ {
		frac := float64(i) / float64(n-1)
		r := rHub + (rTip-rHub)*(0.05+0.90*frac)
		stations[i] = prop.BladeStation{
			RadiusM:  r,
			ChordM:   0.14 - 0.05*frac,
			TwistRad: (32.0 - 18.0*frac) * math.Pi / 180.0,
			ClAlpha:  5.8,
			Cd0:      0.011,
			ClMax:    1.4,
			Alpha0L:  -2.0 * math.Pi / 180.0,
		}
	}
	return prop.BEMTPropSpec{
		NumBlades: 4,
		RadiusM:   rTip,
		HubRadius: rHub,
		Stations:  stations,
	}
}

func BenchmarkSim6DOFTick_2mUAV(b *testing.B) {
	uav := build2mUAVModel(b)
	adb, err := sim6dof.BuildGeometryAeroDB(context.Background(), uav, 300.0)
	if err != nil {
		b.Fatalf("BuildGeometryAeroDB(2mUAV): %v", err)
	}
	sim, err := sim6dof.NewSimulator(sim6dof.Config{
		Mode:      sim6dof.ModeAircraft,
		AeroDB:    adb,
		Substeps:  sim6dof.DefaultSubsteps,
		FixedMass: true,
		Mass: sim6dof.MassInertia{
			DryMassKg: 4.5,
			BatteryWh: 220.0,
			Ixx:       0.45,
			Iyy:       0.62,
			Izz:       0.98,
			CGWetCAD:  uav.Ref.MRCCAD,
		},
		Propulsion: sim6dof.PropulsionConfig{
			MaxThrustSLN:  28.0,
			TauSpoolS:     0.12,
			ElecWattsPerN: 18.0,
		},
	})
	if err != nil {
		b.Fatalf("NewSimulator(2mUAV): %v", err)
	}
	cmd, err := sim.TrimLevelFlight(300.0, 22.0)
	if err != nil {
		b.Fatalf("TrimLevelFlight(2mUAV): %v", err)
	}
	cmd.Pitch = 0.05
	cmd.Roll = 0.03

	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		benchSnapSink = sim.Step60Hz(cmd)
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	reportTickMetrics(b, durs)
}

func BenchmarkSim6DOFTick_NaraX1(b *testing.B) {
	nara := loadNaraX1Model(b)
	adb, err := sim6dof.BuildGeometryAeroDB(context.Background(), nara, 3000.0)
	if err != nil {
		b.Fatalf("BuildGeometryAeroDB(NaraX1): %v", err)
	}
	sim, err := sim6dof.NewSimulator(sim6dof.Config{
		Mode:      sim6dof.ModeAircraft,
		AeroDB:    adb,
		Substeps:  sim6dof.DefaultSubsteps,
		FixedMass: true,
		Mass: sim6dof.MassInertia{
			DryMassKg:  11500.0,
			FuelMassKg: 3500.0,
			Ixx:        24000.0,
			Iyy:        92000.0,
			Izz:        108000.0,
			Ixz:        1800.0,
			CGWetCAD:   nara.Ref.MRCCAD,
		},
		Propulsion: sim6dof.PropulsionConfig{
			MaxThrustSLN:    110000.0,
			BoostMultiplier: 1.55,
			TauSpoolS:       0.35,
			TSFCKgPerNs:     2.2e-5,
		},
	})
	if err != nil {
		b.Fatalf("NewSimulator(NaraX1): %v", err)
	}
	cmd, err := sim.TrimLevelFlight(3000.0, 220.0)
	if err != nil {
		b.Fatalf("TrimLevelFlight(NaraX1): %v", err)
	}
	cmd.Pitch = 0.08
	cmd.Roll = -0.04

	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		benchSnapSink = sim.Step60Hz(cmd)
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	reportTickMetrics(b, durs)
}

func BenchmarkSim6DOFTick_eVTOL_BEMT(b *testing.B) {
	adb, err := sim6dof.BuildParametricAeroDB(sim6dof.ParametricAeroSpec{
		CL0:     0.22,
		CLAlpha: 5.2,
		CD0:     0.032,
		OswaldE: 0.78,
		CmAlpha: -0.65,
	})
	if err != nil {
		b.Fatalf("BuildParametricAeroDB(eVTOL): %v", err)
	}
	bemtSpec := buildEVTOLBEMTSpec()
	isa := atmo.DefaultISA()

	sim, err := sim6dof.NewSimulator(sim6dof.Config{
		Mode:      sim6dof.ModeAircraft,
		AeroDB:    adb,
		Atmo:      isa,
		Substeps:  sim6dof.DefaultSubsteps,
		FixedMass: true,
		Mass: sim6dof.MassInertia{
			DryMassKg: 1450.0,
			BatteryWh: 120000.0,
			Ixx:       1850.0,
			Iyy:       2600.0,
			Izz:       3900.0,
		},
		Propulsion: sim6dof.PropulsionConfig{
			MaxThrustSLN:  18000.0,
			TauSpoolS:     0.08,
			ElecWattsPerN: 14.5,
		},
	})
	if err != nil {
		b.Fatalf("NewSimulator(eVTOL): %v", err)
	}
	cmd, err := sim.TrimLevelFlight(450.0, 48.0)
	if err != nil {
		b.Fatalf("TrimLevelFlight(eVTOL): %v", err)
	}
	cmd.Pitch = 0.04

	const numRotors = 4.0
	const baseOmega = 210.0 // rad/s (~2005 RPM)
	durs := make([]int64, 0, b.N)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		t0 := time.Now()
		snap := sim.Step60Hz(cmd)
		rho := isa.Sample(math.Max(snap.AltM, 0)).Rho
		res := sim6dof.SolveBEMTZeroAlloc(bemtSpec, math.Max(snap.TAS, 0.5), rho, baseOmega*(0.5+0.5*cmd.Throttle), 0.0)
		benchBEMTSink = res.ThrustN * numRotors
		benchSnapSink = snap
		durs = append(durs, time.Since(t0).Nanoseconds())
	}
	reportTickMetrics(b, durs)
}

func TestSolveBEMTZeroAllocParityAndZeroAllocs(t *testing.T) {
	spec := buildEVTOLBEMTSpec()
	cases := []struct {
		name  string
		v0    float64
		rho   float64
		omega float64
		dBeta float64
	}{
		{"hover", 0.0, 1.225, 220.0, 0.0},
		{"climb", 18.0, 1.18, 210.0, 0.04},
		{"cruise", 48.0, 1.05, 195.0, 0.12},
		{"high_speed", 72.0, 0.90, 240.0, 0.22},
		{"nan_guard", math.NaN(), 1.225, 200.0, 0.0},
	}
	for _, tc := range cases {
		ref := prop.SolveBEMT(spec, tc.v0, tc.rho, tc.omega, tc.dBeta)
		got := sim6dof.SolveBEMTZeroAlloc(spec, tc.v0, tc.rho, tc.omega, tc.dBeta)
		pairs := [][2]float64{
			{got.ThrustN, ref.ThrustN},
			{got.TorqueNm, ref.TorqueNm},
			{got.PowerW, ref.PowerW},
			{got.Efficiency, ref.Efficiency},
			{got.AdvanceRatio, ref.AdvanceRatio},
			{got.CT, ref.CT},
			{got.CP, ref.CP},
			{got.VSlipMS, ref.VSlipMS},
		}
		for idx, p := range pairs {
			if diff := math.Abs(p[0] - p[1]); diff > 1e-11 {
				t.Fatalf("%s field[%d] drift %.3e > 1e-11 (got=%.17g want=%.17g)", tc.name, idx, diff, p[0], p[1])
			}
		}
	}

	allocs := testing.AllocsPerRun(50, func() {
		res := sim6dof.SolveBEMTZeroAlloc(spec, 48.0, 1.15, 210.0, 0.05)
		benchBEMTSink = res.ThrustN
	})
	if allocs != 0 {
		t.Fatalf("SolveBEMTZeroAlloc allocated %.1f allocs/run, want 0", allocs)
	}
}
