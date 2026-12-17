package montecarlo

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildMCTestAircraft() *model.AircraftModel {
	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "mc_survey_uav",
			Name:           "Monte Carlo Civil UAV",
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
	_ = ac.Finalize()
	return ac
}

func assertBitEqual(t *testing.T, label string, a, b float64) {
	t.Helper()
	if math.Float64bits(a) != math.Float64bits(b) {
		t.Fatalf("%s not bit-identical: single=%016x (%.17g) vs parallel=%016x (%.17g)",
			label, math.Float64bits(a), a, math.Float64bits(b), b)
	}
}

func TestParallelVsSingleThreadBitIdenticalAndBounds(t *testing.T) {
	ac := buildMCTestAircraft()
	evalFn, err := NewAircraftDispersionEvaluator(context.Background(), ac, AircraftEvalConfig{
		CruiseAltM:  1500.0,
		CruiseTAS:   42.0,
		FlightTimeS: 60.0,
	})
	if err != nil {
		t.Fatalf("NewAircraftDispersionEvaluator: %v", err)
	}

	minSM := 5.0
	maxLoadG := 3.2
	dists := []ParamDist{
		{Name: ParamStructuralMassDeltaKg, Kind: DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 0.45},
		{Name: ParamXCGShiftM, Kind: DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 0.015},
		{Name: ParamWingIncidenceErrDeg, Kind: DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 0.25},
		{Name: ParamWingTwistErrDeg, Kind: DistTriangular, Min: -0.60, Mode: 0.0, Max: 0.60},
		{Name: ParamFinCantErrDeg, Kind: DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 0.18},
		{Name: ParamThrustTolPct, Kind: DistUniform, Min: -3.5, Max: 3.5},
		{Name: ParamIspTolPct, Kind: DistTriangular, Min: -2.0, Mode: 0.0, Max: 1.5},
		{Name: ParamAtmoDensityTolPct, Kind: DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 2.0},
		{Name: ParamWindGustNorthMPS, Kind: DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 2.5},
		{Name: ParamWindGustEastMPS, Kind: DistNormalTrunc3Sigma, Mean: 0.0, Sigma: 2.2},
		{Name: ParamWindGustUpMPS, Kind: DistUniform, Min: -1.8, Max: 1.8},
	}

	baseCfg := Config{
		Seed:          0x2026A9E70055CAFE,
		NumSamples:    512,
		Distributions: dists,
		Constraints: []ConstraintBound{
			{Name: "min_static_margin", Metric: "static_margin_pct", Min: &minSM},
			{Name: "max_gust_load", Metric: "max_load_factor_g", Max: &maxLoadG},
		},
	}

	cfgSingle := baseCfg
	cfgSingle.Workers = 1
	rep1, err := Run(context.Background(), cfgSingle, evalFn)
	if err != nil {
		t.Fatalf("Run single-thread: %v", err)
	}

	cfgParallel := baseCfg
	cfgParallel.Workers = 8
	rep8, err := Run(context.Background(), cfgParallel, evalFn)
	if err != nil {
		t.Fatalf("Run 8-worker parallel: %v", err)
	}

	for key, st1 := range rep1.Metrics {
		st8, ok := rep8.Metrics[key]
		if !ok {
			t.Fatalf("metric %q missing in parallel report", key)
		}
		assertBitEqual(t, key+".Mean", st1.Mean, st8.Mean)
		assertBitEqual(t, key+".StdDev", st1.StdDev, st8.StdDev)
		assertBitEqual(t, key+".P5", st1.P5, st8.P5)
		assertBitEqual(t, key+".P50", st1.P50, st8.P50)
		assertBitEqual(t, key+".P95", st1.P95, st8.P95)
		assertBitEqual(t, key+".P99", st1.P99, st8.P99)
	}

	assertBitEqual(t, "Dispersion2D.EigenvalueMax", rep1.Dispersion2D.EigenvalueMax, rep8.Dispersion2D.EigenvalueMax)
	assertBitEqual(t, "Dispersion2D.EigenvalueMin", rep1.Dispersion2D.EigenvalueMin, rep8.Dispersion2D.EigenvalueMin)
	assertBitEqual(t, "Dispersion2D.CEP95Radius", rep1.Dispersion2D.CEP95Radius, rep8.Dispersion2D.CEP95Radius)
	assertBitEqual(t, "Constraints.PassProbability", rep1.Constraints.PassProbability, rep8.Constraints.PassProbability)

	if rep1.Dispersion2D.EigenvalueMax <= 0 || rep1.Dispersion2D.CEP95Radius <= rep1.Dispersion2D.CEP50Radius {
		t.Errorf("invalid 2D dispersion ellipse metrics: %+v", rep1.Dispersion2D)
	}
	if rep1.Constraints.PassProbability <= 0 || rep1.Constraints.PassProbability > 1.0 {
		t.Errorf("unexpected constraint pass probability: %+v", rep1.Constraints)
	}

	// Verify truncated +-3 sigma & bounded support on every sample draw.
	for _, s := range rep1.Samples {
		if math.Abs(s.Params[ParamStructuralMassDeltaKg]) > 3.0*0.45+1e-12 {
			t.Fatalf("normal +-3sigma bound violated: %g", s.Params[ParamStructuralMassDeltaKg])
		}
		if math.Abs(s.Params[ParamThrustTolPct]) > 3.5+1e-12 {
			t.Fatalf("uniform bound violated: %g", s.Params[ParamThrustTolPct])
		}
		if s.Params[ParamWingTwistErrDeg] < -0.60-1e-12 || s.Params[ParamWingTwistErrDeg] > 0.60+1e-12 {
			t.Fatalf("triangular bound violated: %g", s.Params[ParamWingTwistErrDeg])
		}
	}
}

func TestConvergenceShrinksAsInverseSqrtN(t *testing.T) {
	// True mean of Uniform[-10, 10] + 100 is 100.0; StdDev = 20 / sqrt(12) ~= 5.77350269.
	cfg := Config{
		Seed:       424242,
		NumSamples: 4096,
		Workers:    4,
		Distributions: []ParamDist{
			{Name: "x", Kind: DistUniform, Min: -10.0, Max: 10.0},
		},
	}
	rep, err := Run(context.Background(), cfg, func(_ context.Context, _ int, params map[string]float64) (TrialOutcome, error) {
		y := 100.0 + params["x"]
		return TrialOutcome{
			Metrics: map[string]float64{"y": y},
			Point2D: [2]float64{y, 0},
		}, nil
	})
	if err != nil {
		t.Fatalf("Run convergence study: %v", err)
	}

	conv := rep.Convergence["y"]
	if len(conv) < 6 {
		t.Fatalf("expected multiple convergence checkpoints, got %d", len(conv))
	}

	var sem64, sem4096 float64
	for _, pt := range conv {
		if pt.SampleCount == 64 {
			sem64 = pt.StdErrorOfMean
		}
		if pt.SampleCount == 4096 {
			sem4096 = pt.StdErrorOfMean
		}
	}
	if sem64 <= 0 || sem4096 <= 0 {
		t.Fatalf("missing n=64 or n=4096 checkpoints in convergence trace: %+v", conv)
	}
	// sqrt(4096 / 64) = 8.0 => StdErrorOfMean(64) / StdErrorOfMean(4096) must be ~8.0.
	ratio := sem64 / sem4096
	if math.Abs(ratio-8.0) > 0.6 {
		t.Fatalf("expected 1/sqrt(N) SEM ratio ~8.0 between N=64 and N=4096, got %.4f (sem64=%.4f sem4096=%.4f)",
			ratio, sem64, sem4096)
	}
	if math.Abs(rep.Metrics["y"].Mean-100.0) > 0.35 {
		t.Errorf("expected sample mean near 100.0 at N=4096, got %.4f", rep.Metrics["y"].Mean)
	}
}
