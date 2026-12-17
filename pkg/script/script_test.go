package script

import (
	"bytes"
	"context"
	"errors"
	"math"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func buildScriptTestAircraft() *model.AircraftModel {
	ac := &model.AircraftModel{
		Schema: model.SchemaAircraft,
		Meta: model.AircraftMetadata{
			ID:             "script_test_uav",
			Name:           "Script Test Civil UAV",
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
			{ID: "battery", Name: "Main Battery", Category: "systems", MassKg: 10.0, CGCAD: math3d.Vec3{X: 0.70, Y: 0, Z: 0}},
			{ID: "payload", Name: "Survey Camera", Category: "payload", MassKg: 4.0, CGCAD: math3d.Vec3{X: 1.05, Y: 0, Z: 0}},
		},
	}
	_ = ac.Finalize()
	return ac
}

func Test2DSweepDeterminismAndTrimMassAero(t *testing.T) {
	ac := buildScriptTestAircraft()
	macro := `
# 2D Batch Parametric Sweep over Wing Semi-Span and Cruise Alpha
set cruise_mach = 0.22
run mass()
assert mass.total_kg > 14.0

sweep wing.wing_main.semi_span_m from 1.8 to 2.2 step 0.2 {
	run mass()
	run trim(alt=1200, eas=38)
	sweep alpha_deg from 2.0 to 6.0 step 2.0 {
		run aero(mach=cruise_mach, alpha=alpha_deg, alt=1200)
		assert aero.ld > 5.0
		assert aero.sm_pct > 2.0
		record
	}
}
`
	res1, err := Execute(context.Background(), macro, ac, Options{})
	if err != nil {
		t.Fatalf("Execute run 1 failed: %v", err)
	}
	res2, err := Execute(context.Background(), macro, ac, Options{})
	if err != nil {
		t.Fatalf("Execute run 2 failed: %v", err)
	}

	// 3 span values (1.8, 2.0, 2.2) x 3 alpha values (2.0, 4.0, 6.0) = 9 recorded rows.
	if len(res1.Rows) != 9 {
		t.Fatalf("expected 9 sweep rows, got %d", len(res1.Rows))
	}
	if !res1.AllAssertionsPassed {
		t.Fatalf("expected all assertions to pass, got %+v", res1.Assertions)
	}

	csv1, err := res1.FormatCSV()
	if err != nil {
		t.Fatalf("FormatCSV 1: %v", err)
	}
	csv2, err := res2.FormatCSV()
	if err != nil {
		t.Fatalf("FormatCSV 2: %v", err)
	}
	if csv1 != csv2 {
		t.Fatalf("CSV sweep output is not byte-identical across runs")
	}
	if !strings.Contains(csv1, "aero.ld") || !strings.Contains(csv1, "trim.alpha_deg") || !strings.Contains(csv1, "mass.total_kg") {
		t.Errorf("CSV missing expected metric columns: %s", strings.Split(csv1, "\n")[0])
	}

	json1, err := res1.FormatJSON()
	if err != nil {
		t.Fatalf("FormatJSON 1: %v", err)
	}
	json2, err := res2.FormatJSON()
	if err != nil {
		t.Fatalf("FormatJSON 2: %v", err)
	}
	if !bytes.Equal(json1, json2) {
		t.Fatalf("JSON sweep output is not byte-identical across runs")
	}

	// Baseline aircraft model must remain completely unmutated (Copy-on-Write isolation).
	if math.Abs(ac.Geometry.Wings[0].Sections[1].SpanY-2.0) > 1e-12 {
		t.Errorf("baseline aircraft model was mutated: SpanY=%g", ac.Geometry.Wings[0].Sections[1].SpanY)
	}
}

func TestAssertPassFailReporting(t *testing.T) {
	ac := buildScriptTestAircraft()
	macro := `
sweep alpha_deg from 0.0 to 4.0 step 4.0 {
	run aero(mach=0.25, alpha=alpha_deg)
	assert aero.cl > 0.30
	record
}
`
	// At alpha=0 deg on NACA 2412 (+2 deg incidence), CL < 0.30 or at alpha=4 deg CL > 0.30.
	// Let's also test an explicit threshold guaranteed to fail on row 0 and pass on row 1.
	macroExplicit := `
sweep x from 1.0 to 3.0 step 2.0 {
	assert x >= 2.0
	record
}
`
	res, err := Execute(context.Background(), macroExplicit, ac, Options{})
	if err != nil {
		t.Fatalf("Execute non-fail-fast failed: %v", err)
	}
	if res.AllAssertionsPassed {
		t.Fatalf("expected AllAssertionsPassed=false when row 0 fails")
	}
	if len(res.Assertions) != 2 || res.Assertions[0].Passed || !res.Assertions[1].Passed {
		t.Fatalf("unexpected assertion outcomes: %+v", res.Assertions)
	}
	if res.Rows[0].AssertionsPassed || !res.Rows[1].AssertionsPassed {
		t.Fatalf("unexpected per-row assertion flags: %+v", res.Rows)
	}

	// With FailFastAssertions=true, execution halts immediately with ErrAssertionFailed.
	_, err = Execute(context.Background(), macroExplicit, ac, Options{FailFastAssertions: true})
	if !errors.Is(err, ErrAssertionFailed) {
		t.Fatalf("expected ErrAssertionFailed with FailFastAssertions, got %v", err)
	}
	_ = macro
}

func TestBudgetGuardsAndContextCancellationNoLeak(t *testing.T) {
	ac := buildScriptTestAircraft()
	bigSweep := `
sweep a from 1.0 to 50.0 step 1.0 {
	sweep b from 1.0 to 50.0 step 1.0 {
		set c = a + b
		record
	}
}
`
	// 1. MaxSteps budget guard
	_, err := Execute(context.Background(), bigSweep, ac, Options{
		MaxSteps:       40,
		MaxSweepPoints: 5000,
	})
	if !errors.Is(err, ErrStepBudgetExceeded) {
		t.Fatalf("expected ErrStepBudgetExceeded, got %v", err)
	}

	// 2. MaxSweepPoints budget guard
	_, err = Execute(context.Background(), bigSweep, ac, Options{
		MaxSteps:       100000,
		MaxSweepPoints: 25,
	})
	if !errors.Is(err, ErrSweepBudgetExceeded) {
		t.Fatalf("expected ErrSweepBudgetExceeded, got %v", err)
	}

	// 3. Context timeout cancellation with zero goroutine leak
	runtime.GC()
	baseGoroutines := runtime.NumGoroutine()

	heavyAero := `
sweep a from 0.0 to 10.0 step 0.25 {
	sweep m from 0.15 to 0.55 step 0.05 {
		run aero(mach=m, alpha=a)
		record
	}
}
`
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Millisecond)
	defer cancel()
	_, err = Execute(ctx, heavyAero, ac, Options{
		MaxSteps:       100000,
		MaxSweepPoints: 10000,
	})
	if !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
		t.Fatalf("expected context timeout/cancel error, got %v", err)
	}

	time.Sleep(15 * time.Millisecond)
	runtime.GC()
	afterGoroutines := runtime.NumGoroutine()
	if afterGoroutines > baseGoroutines+1 {
		t.Fatalf("possible goroutine leak after script cancellation: before=%d after=%d", baseGoroutines, afterGoroutines)
	}
}
