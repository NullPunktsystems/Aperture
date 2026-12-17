package equations_test

import (
	"errors"
	"math"
	"reflect"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/model/equations"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestMultiLayerTopologicalEvaluationAndLivePropagation(t *testing.T) {
	t.Parallel()

	g := equations.NewGraph()

	// Intentionally register downstream equations before upstream equations to
	// verify true topological sorting rather than insertion-order luck.
	if err := g.SetEquation("htail_span", "sqrt(htail_ar * htail_area)"); err != nil {
		t.Fatalf("SetEquation htail_span: %v", err)
	}
	if err := g.SetEquation("htail_area", "v_h * wing_area * wing_mac / tail_arm"); err != nil {
		t.Fatalf("SetEquation htail_area: %v", err)
	}
	if err := g.SetEquation("tail_arm", "0.45 * wing_span"); err != nil {
		t.Fatalf("SetEquation tail_arm: %v", err)
	}
	if err := g.SetEquation("wing_mac", "(2/3) * root_chord * (1 + taper + taper^2) / (1 + taper)"); err != nil {
		t.Fatalf("SetEquation wing_mac: %v", err)
	}
	if err := g.SetEquation("wing_area", "0.5 * (1 + taper) * root_chord * wing_span"); err != nil {
		t.Fatalf("SetEquation wing_area: %v", err)
	}
	if err := g.SetEquation("root_chord", "2 * (wing_span / aspect_ratio) / (1 + taper)"); err != nil {
		t.Fatalf("SetEquation root_chord: %v", err)
	}
	if err := g.SetEquation("sweep_qc_rad", "atan(tan(deg2rad(sweep_le_deg)) - (1 - taper) / (aspect_ratio * (1 + taper)))"); err != nil {
		t.Fatalf("SetEquation sweep_qc_rad: %v", err)
	}

	mustSetVar(t, g, "wing_span", 12.0)
	mustSetVar(t, g, "aspect_ratio", 9.0)
	mustSetVar(t, g, "taper", 0.5)
	mustSetVar(t, g, "v_h", 0.55)
	mustSetVar(t, g, "htail_ar", 4.0)
	mustSetVar(t, g, "sweep_le_deg", 15.0)

	vals, err := g.Evaluate()
	if err != nil {
		t.Fatalf("Evaluate: %v", err)
	}

	// Analytical check for span = 12, AR = 9, taper = 0.5:
	// S = b^2 / AR = 144 / 9 = 16.0
	// c_r = 2*(12/9)/1.5 = 16/9 = 1.7777778
	// MAC = (2/3)*(16/9)*(1.75/1.5) = 1.382716049
	// tail_arm = 0.45 * 12 = 5.4
	// htail_area = 0.55 * 16.0 * MAC / 5.4
	wantArea := 16.0
	wantRoot := 16.0 / 9.0
	wantMAC := (2.0 / 3.0) * wantRoot * (1.75 / 1.5)
	wantTailArm := 5.4
	wantHTailArea := 0.55 * wantArea * wantMAC / wantTailArm
	wantHTailSpan := math.Sqrt(4.0 * wantHTailArea)

	assertNear(t, "wing_area", vals["wing_area"], wantArea, 1e-9)
	assertNear(t, "wing_mac", vals["wing_mac"], wantMAC, 1e-9)
	assertNear(t, "tail_arm", vals["tail_arm"], wantTailArm, 1e-9)
	assertNear(t, "htail_area", vals["htail_area"], wantHTailArea, 1e-9)
	assertNear(t, "htail_span", vals["htail_span"], wantHTailSpan, 1e-9)

	// Live propagation when upstream wing_span changes from 12.0m -> 15.0m.
	updated, err := g.UpdateVariable("wing_span", 15.0)
	if err != nil {
		t.Fatalf("UpdateVariable(wing_span=15): %v", err)
	}
	wantArea2 := 225.0 / 9.0 // 25.0 m^2
	wantRoot2 := 2.0 * (15.0 / 9.0) / 1.5
	wantMAC2 := (2.0 / 3.0) * wantRoot2 * (1.75 / 1.5)
	wantTailArm2 := 0.45 * 15.0 // 6.75 m
	wantHTailArea2 := 0.55 * wantArea2 * wantMAC2 / wantTailArm2

	assertNear(t, "updated wing_area", updated["wing_area"], wantArea2, 1e-9)
	assertNear(t, "updated tail_arm", updated["tail_arm"], wantTailArm2, 1e-9)
	assertNear(t, "updated htail_area", updated["htail_area"], wantHTailArea2, 1e-9)
}

func TestBuiltinMathFunctionsAndPrecedence(t *testing.T) {
	t.Parallel()

	expr, err := equations.ParseExpr(
		"clamp(min(10, max(2, -2^2 + 2^3^2 / 128)) + sin(pi/6) + cos(0) + rad2deg(atan2(1, 1)) - 45 + abs(-3) + sqrt(9) + rad2deg(asin(0.5)) + rad2deg(acos(0.5)) - 90 + rad2deg(atan(1)) - 45, 0, 20)",
	)
	if err != nil {
		t.Fatalf("ParseExpr: %v", err)
	}
	got, err := expr.Eval(nil)
	if err != nil {
		t.Fatalf("Eval: %v", err)
	}
	// -2^2 + 2^(3^2)/128 = -4 + 512/128 = 0 -> max(2, 0) = 2 -> min(10, 2) = 2
	// + sin(pi/6)=0.5 + cos(0)=1.0 + 45 - 45 + 3 + 3 + 30 + 60 - 90 + 45 - 45 = 9.5
	assertNear(t, "builtin math expression", got, 9.5, 1e-9)
}

func TestCycleDetection2NodeAnd3Node(t *testing.T) {
	t.Parallel()

	// 2-node cycle: a -> b -> a
	g2 := equations.NewGraph()
	if err := g2.SetEquation("a", "b + 1"); err != nil {
		t.Fatalf("SetEquation a: %v", err)
	}
	if err := g2.SetEquation("b", "2 * a"); err != nil {
		t.Fatalf("SetEquation b: %v", err)
	}
	_, err := g2.Evaluate()
	var ce2 *equations.CycleError
	if !errors.As(err, &ce2) {
		t.Fatalf("expected *CycleError for 2-node cycle, got %v", err)
	}
	want2 := []string{"a", "b", "a"}
	if !reflect.DeepEqual(ce2.Cycle, want2) {
		t.Fatalf("2-node cycle = %v, want %v", ce2.Cycle, want2)
	}

	// 3-node cycle: x -> y -> z -> x
	g3 := equations.NewGraph()
	mustSetVar(t, g3, "k", 2.0)
	_ = g3.SetEquation("y", "z * k")
	_ = g3.SetEquation("z", "x - 1")
	_ = g3.SetEquation("x", "y + 4")

	_, err = g3.TopologicalOrder()
	var ce3 *equations.CycleError
	if !errors.As(err, &ce3) {
		t.Fatalf("expected *CycleError for 3-node cycle, got %v", err)
	}
	want3 := []string{"x", "y", "z", "x"}
	if !reflect.DeepEqual(ce3.Cycle, want3) {
		t.Fatalf("3-node cycle = %v, want %v", ce3.Cycle, want3)
	}
}

func TestUndefinedDivisionByZeroAndNaNRejection(t *testing.T) {
	t.Parallel()

	// Undefined variable
	gUndef := equations.NewGraph()
	_ = gUndef.SetEquation("y", "missing_var * 2")
	if _, err := gUndef.Evaluate(); !errors.Is(err, equations.ErrUndefinedVariable) {
		t.Fatalf("expected ErrUndefinedVariable, got %v", err)
	}

	// Division by zero
	gDiv := equations.NewGraph()
	mustSetVar(t, gDiv, "num", 10.0)
	mustSetVar(t, gDiv, "den", 5.0)
	_ = gDiv.SetEquation("q", "num / (den - 5.0)")
	if _, err := gDiv.Evaluate(); !errors.Is(err, equations.ErrDivisionByZero) {
		t.Fatalf("expected ErrDivisionByZero, got %v", err)
	}

	// Negative power of zero -> division by zero
	gPowZero := equations.NewGraph()
	_ = gPowZero.SetEquation("z", "0 ^ -2")
	if _, err := gPowZero.Evaluate(); !errors.Is(err, equations.ErrDivisionByZero) {
		t.Fatalf("expected ErrDivisionByZero on 0^-2, got %v", err)
	}

	// NaN / Inf rejection on variable assignment and domain violation (sqrt(-1), asin(2))
	gNaN := equations.NewGraph()
	if err := gNaN.SetVariable("bad_nan", math.NaN()); !errors.Is(err, equations.ErrNonFinite) {
		t.Fatalf("expected ErrNonFinite on NaN variable, got %v", err)
	}
	if err := gNaN.SetVariable("bad_inf", math.Inf(1)); !errors.Is(err, equations.ErrNonFinite) {
		t.Fatalf("expected ErrNonFinite on Inf variable, got %v", err)
	}
	mustSetVar(t, gNaN, "neg", -4.0)
	_ = gNaN.SetEquation("bad_sqrt", "sqrt(neg)")
	if _, err := gNaN.Evaluate(); !errors.Is(err, equations.ErrNonFinite) {
		t.Fatalf("expected ErrNonFinite on sqrt(-4), got %v", err)
	}
}

func TestAircraftModelBindingsAndConcurrentAccess(t *testing.T) {
	t.Parallel()

	base := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "uav-eq", Name: "Parametric Research Glider", Classification: "uav"},
		Ref:  model.ReferenceGeom{SRef: 1.8, BRef: 3.0, CRef: 0.6},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "main_wing",
					Name:      "Main Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.5, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 0.75},
						{SpanY: 1.5, Chord: 0.45},
					},
				},
				{
					ID:        "htail",
					Name:      "Horizontal Tail",
					Role:      "hstab",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.85, Y: 0, Z: 0.1},
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 0.35},
						{SpanY: 0.5, Chord: 0.25},
					},
				},
			},
		},
	}
	if err := base.Finalize(); err != nil {
		t.Fatalf("base.Finalize: %v", err)
	}

	g := equations.NewGraph()
	if err := g.SeedFromModel(base); err != nil {
		t.Fatalf("SeedFromModel: %v", err)
	}
	_ = g.SetEquation("tail_arm", "0.45 * wing_span")
	_ = g.SetEquation("htail_x", "0.5 + tail_arm")
	_ = g.SetEquation("htail_area", "0.55 * wing_area * wing_mac / tail_arm")

	for _, b := range [][2]string{
		{"wing_span", "ref.b_ref"},
		{"wing_span", "wings.main_wing.span"},
		{"htail_x", "wings.htail.origin_cad.x"},
		{"htail_area", "wings.htail.area"},
	} {
		if err := g.Bind(b[0], b[1]); err != nil {
			t.Fatalf("Bind %v: %v", b, err)
		}
	}

	// Update wing_span from 3.0 -> 4.0 and verify concurrent ApplyToModel under -race.
	if _, err := g.UpdateVariable("wing_span", 4.0); err != nil {
		t.Fatalf("UpdateVariable: %v", err)
	}

	var wg sync.WaitGroup
	results := make([]*model.AircraftModel, 4)
	for i := range results {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			m, err := g.ApplyToModel(base)
			if err != nil {
				t.Errorf("ApplyToModel[%d]: %v", idx, err)
				return
			}
			results[idx] = m
		}(i)
	}
	wg.Wait()

	got := results[0]
	if got == nil {
		t.Fatal("nil result model")
	}
	if got.Revision == base.Revision {
		t.Fatal("expected updated RevisionID after parametric binding application")
	}
	assertNear(t, "Ref.BRef", got.Ref.BRef, 4.0, 1e-9)
	assertNear(t, "main_wing semi-span", got.Geometry.Wings[0].Sections[1].SpanY, 2.0, 1e-9)
	assertNear(t, "htail OriginCAD.X", got.Geometry.Wings[1].OriginCAD.X, 0.5+0.45*4.0, 1e-9)

	// Verify htail planform area matches 0.55 * 1.8 * 0.6 / 1.8 = 0.33 m^2.
	ht := got.Geometry.Wings[1]
	htArea := (ht.Sections[0].Chord + ht.Sections[1].Chord) * (ht.Sections[1].SpanY - ht.Sections[0].SpanY)
	assertNear(t, "htail scaled area", htArea, 0.33, 1e-9)
}

func mustSetVar(t *testing.T, g *equations.Graph, name string, val float64) {
	t.Helper()
	if err := g.SetVariable(name, val); err != nil {
		t.Fatalf("SetVariable(%q, %g): %v", name, val, err)
	}
}

func assertNear(t *testing.T, label string, got, want, tol float64) {
	t.Helper()
	if math.IsNaN(got) || math.IsInf(got, 0) || math.Abs(got-want) > tol {
		t.Fatalf("%s = %.10g, want %.10g (tol=%g)", label, got, want, tol)
	}
}
