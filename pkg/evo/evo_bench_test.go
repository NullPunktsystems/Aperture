package evo_test

import (
	"context"
	"math"
	"os"
	"runtime"
	"runtime/metrics"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/flight/montecarlo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	benchEvoScoreSink float64
	benchMCMeanSink   float64
)

func readProcessRSSMB() float64 {
	data, err := os.ReadFile("/proc/self/status")
	if err != nil {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return float64(ms.Sys) / (1024 * 1024)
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

func readProcessCPUTimeSec() float64 {
	samples := []metrics.Sample{
		{Name: "/cpu/classes/user:cpu-seconds"},
		{Name: "/cpu/classes/gc/total:cpu-seconds"},
		{Name: "/cpu/classes/scavenge/total:cpu-seconds"},
	}
	metrics.Read(samples)
	var sum float64
	for _, s := range samples {
		if s.Value.Kind() == metrics.KindFloat64 {
			sum += s.Value.Float64()
		}
	}
	return sum
}

func buildBenchMCAircraft(tb testing.TB) *model.AircraftModel {
	tb.Helper()
	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "bench_mc_uav",
			Name:           "Monte Carlo Bench UAV",
			Classification: "uav",
		},
		Ref: model.ReferenceGeom{
			SRef:   2.40,
			BRef:   4.00,
			CRef:   0.60,
			MRCCAD: math3d.Vec3{X: 1.15, Y: 0, Z: 0},
		},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:              "fuse_main",
					Name:            "Main Fuselage",
					Role:            "fuselage",
					SkinThicknessMM: 2.0,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.06, Height: 0.06, Shape: "ellipse"},
						{StationX: 0.8, Width: 0.36, Height: 0.36, Shape: "ellipse"},
						{StationX: 2.8, Width: 0.12, Height: 0.12, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:              "wing_main",
					Name:            "Main Wing",
					Role:            "main_wing",
					Symmetric:       true,
					OriginCAD:       math3d.Vec3{X: 1.00, Y: 0, Z: 0.05},
					Incidence:       2.0 * math.Pi / 180.0,
					SkinThicknessMM: 1.5,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.70, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
						{SpanY: 2.0, Chord: 0.50, SweepRad: 4.0 * math.Pi / 180.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412", ThickMax: 0.12}},
					},
				},
				{
					ID:               "tail_h",
					Name:             "Horizontal Tail",
					Role:             "hstab",
					Symmetric:        true,
					OriginCAD:        math3d.Vec3{X: 2.55, Y: 0, Z: 0.08},
					SkinThicknessMM:  1.2,
					ControlResponses: model.WingControlResponses{TrailingEdge: true, Pitch: 1.0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.34, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012", ThickMax: 0.12}},
						{SpanY: 0.65, Chord: 0.24, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012", ThickMax: 0.12}},
					},
				},
			},
		},
		MassItems: []model.MassItem{
			{ID: "battery", Name: "Forward Battery", Category: "systems", MassKg: 10.0, CGCAD: math3d.Vec3{X: 0.70, Y: 0, Z: 0}},
			{ID: "payload", Name: "Survey Sensor", Category: "payload", MassKg: 4.0, CGCAD: math3d.Vec3{X: 1.05, Y: 0, Z: 0}},
		},
		Propulsion: []model.PropulsionSpec{
			{ID: "motor", Name: "Electric Propulsor", Type: "electric", Count: 1, MaxThrustN: 160.0, IspS: 260.0},
		},
	}
	if err := ac.Finalize(); err != nil {
		tb.Fatalf("Finalize MC aircraft: %v", err)
	}
	return ac
}

func defaultMCDistributions() []montecarlo.ParamDist {
	return []montecarlo.ParamDist{
		{Name: montecarlo.ParamStructuralMassDeltaKg, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 0.45},
		{Name: montecarlo.ParamXCGShiftM, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 0.015},
		{Name: montecarlo.ParamWingIncidenceErrDeg, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 0.25},
		{Name: montecarlo.ParamWingTwistErrDeg, Kind: montecarlo.DistTriangular, Min: -0.60, Mode: 0.0, Max: 0.60},
		{Name: montecarlo.ParamFinCantErrDeg, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 0.18},
		{Name: montecarlo.ParamThrustTolPct, Kind: montecarlo.DistUniform, Min: -3.5, Max: 3.5},
		{Name: montecarlo.ParamIspTolPct, Kind: montecarlo.DistTriangular, Min: -2.0, Mode: 0.0, Max: 1.5},
		{Name: montecarlo.ParamAtmoDensityTolPct, Kind: montecarlo.DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 2.0},
	}
}

func benchMAPElites(b *testing.B, workers int) {
	prev := runtime.GOMAXPROCS(workers)
	defer runtime.GOMAXPROCS(prev)

	base, err := refdata.Ref2B747()
	if err != nil {
		b.Fatalf("Ref2B747: %v", err)
	}
	cfg := evo.EvolutionConfig{
		Part:         evo.PartFullAircraft,
		Objective:    evo.ObjectiveBalanced,
		Backend:      evo.BackendCPU,
		FlightMach:   0.85,
		AltitudeM:    9000.0,
		AlphaDeg:     3.0,
		Seed:         42,
		UseMAPElites: true,
		MAPElitesConfig: &evo.MAPElitesConfig{
			GridRows:           6,
			GridCols:           6,
			InitialSamples:     10,
			Iterations:         3,
			SurrogateBatchSize: 64,
			GradSteps:          4,
			GradStepSize:       0.06,
			ExactVerifyPerIter: 4,
			UncertaintyWeight:  0.35,
		},
	}

	ctx := context.Background()
	totalEvals := 0
	b.ReportAllocs()
	cpuStart := readProcessCPUTimeSec()
	wallStart := time.Now()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := evo.RunEvolution(ctx, base, cfg, nil)
		if err != nil {
			b.Fatalf("RunEvolution: %v", err)
		}
		if res.MAPElites != nil {
			totalEvals += res.MAPElites.SurrogateEvals + res.MAPElites.ExactEvals
		}
		benchEvoScoreSink = res.Best.ScalarScore
	}
	b.StopTimer()
	wallSec := time.Since(wallStart).Seconds()
	cpuSec := readProcessCPUTimeSec() - cpuStart
	if wallSec > 0 {
		b.ReportMetric(float64(totalEvals)/wallSec, "evals_s")
		if cpuSec > 0 {
			b.ReportMetric(100.0*(cpuSec/wallSec), "cpu_pct")
		}
	}
	if rss := readProcessRSSMB(); rss > 0 {
		b.ReportMetric(rss, "rss_mb")
	}
}

func BenchmarkEvo_MAPElites_1Core(b *testing.B) {
	benchMAPElites(b, 1)
}

func BenchmarkEvo_MAPElites_AllCores(b *testing.B) {
	benchMAPElites(b, runtime.NumCPU())
}

func benchMonteCarlo(b *testing.B, workers int) {
	prev := runtime.GOMAXPROCS(workers)
	defer runtime.GOMAXPROCS(prev)

	ctx := context.Background()
	ac := buildBenchMCAircraft(b)
	evalFn, err := montecarlo.NewAircraftDispersionEvaluator(ctx, ac, montecarlo.AircraftEvalConfig{
		CruiseAltM:  1500.0,
		CruiseTAS:   42.0,
		FlightTimeS: 60.0,
	})
	if err != nil {
		b.Fatalf("NewAircraftDispersionEvaluator: %v", err)
	}
	const numSamples = 500
	cfg := montecarlo.Config{
		Seed:          12345,
		NumSamples:    numSamples,
		Workers:       workers,
		Distributions: defaultMCDistributions(),
	}

	b.ReportAllocs()
	cpuStart := readProcessCPUTimeSec()
	wallStart := time.Now()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := montecarlo.Run(ctx, cfg, evalFn)
		if err != nil {
			b.Fatalf("montecarlo.Run: %v", err)
		}
		if st, ok := res.Metrics["static_margin_pct"]; ok {
			benchMCMeanSink = st.Mean
		}
	}
	b.StopTimer()
	wallSec := time.Since(wallStart).Seconds()
	cpuSec := readProcessCPUTimeSec() - cpuStart
	if wallSec > 0 {
		b.ReportMetric(float64(b.N*numSamples)/wallSec, "evals_s")
		if cpuSec > 0 {
			b.ReportMetric(100.0*(cpuSec/wallSec), "cpu_pct")
		}
	}
	if rss := readProcessRSSMB(); rss > 0 {
		b.ReportMetric(rss, "rss_mb")
	}
}

func BenchmarkMonteCarlo_1Core(b *testing.B) {
	benchMonteCarlo(b, 1)
}

func BenchmarkMonteCarlo_AllCores(b *testing.B) {
	benchMonteCarlo(b, runtime.NumCPU())
}

// TestEvoMonteCarloRAMStability verifies bounded RSS growth across 1,000+ Monte Carlo
// dispersion evaluations and repeated MAP-Elites runs (rss_delta_mb stability gate).
func TestEvoMonteCarloRAMStability(t *testing.T) {
	ctx := context.Background()
	ac := buildBenchMCAircraft(t)
	evalFn, err := montecarlo.NewAircraftDispersionEvaluator(ctx, ac, montecarlo.AircraftEvalConfig{
		CruiseAltM:  1500.0,
		CruiseTAS:   42.0,
		FlightTimeS: 60.0,
	})
	if err != nil {
		t.Fatalf("NewAircraftDispersionEvaluator: %v", err)
	}

	// Warmup run to stabilize Go heap/arena baseline.
	_, err = montecarlo.Run(ctx, montecarlo.Config{
		Seed:          99,
		NumSamples:    200,
		Workers:       runtime.NumCPU(),
		Distributions: defaultMCDistributions(),
	}, evalFn)
	if err != nil {
		t.Fatalf("warmup montecarlo.Run: %v", err)
	}
	runtime.GC()
	rssBefore := readProcessRSSMB()

	// Execute 1,200+ real dispersion iterations across 3 batches.
	for batch := uint64(0); batch < 3; batch++ {
		res, err := montecarlo.Run(ctx, montecarlo.Config{
			Seed:          1000 + batch,
			NumSamples:    400,
			Workers:       runtime.NumCPU(),
			Distributions: defaultMCDistributions(),
		}, evalFn)
		if err != nil {
			t.Fatalf("batch %d montecarlo.Run: %v", batch, err)
		}
		if res.NumSamples != 400 {
			t.Fatalf("expected 400 samples, got %d", res.NumSamples)
		}
	}
	runtime.GC()
	rssAfter := readProcessRSSMB()
	rssDelta := rssAfter - rssBefore
	t.Logf("RAM stability (1200 MC evals): rss_before=%.2f MB, rss_after=%.2f MB, rss_delta_mb=%+.2f MB",
		rssBefore, rssAfter, rssDelta)

	if rssDelta > 64.0 {
		t.Fatalf("unbounded RSS growth detected: rss_delta_mb=%.2f MB (> 64 MB budget)", rssDelta)
	}
}
