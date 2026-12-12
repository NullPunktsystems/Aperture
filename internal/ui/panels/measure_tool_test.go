package panels

import (
	"math"
	"strings"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

func TestComputeMeasureDelta_TwoPoints(t *testing.T) {
	t.Parallel()

	a := math3d.Vec3{X: 1.0, Y: -2.0, Z: 0.5}
	b := math3d.Vec3{X: 4.0, Y: 2.0, Z: 0.5}
	r := ComputeMeasureDelta(a, b, "Fuselage", "Main Wing")
	if !r.Valid {
		t.Fatalf("expected valid MeasureReadout")
	}
	if math.Abs(r.DX-3.0) > 1e-9 || math.Abs(r.DY-4.0) > 1e-9 || math.Abs(r.DZ) > 1e-9 {
		t.Fatalf("unexpected deltas: (%v, %v, %v)", r.DX, r.DY, r.DZ)
	}
	if math.Abs(r.DistM-5.0) > 1e-9 {
		t.Fatalf("expected DistM=5.0, got %v", r.DistM)
	}
	if r.LabelA != "Fuselage" || r.LabelB != "Main Wing" {
		t.Fatalf("unexpected labels: %q -> %q", r.LabelA, r.LabelB)
	}

	zero := ComputeMeasureDelta(a, a, "", "")
	if !zero.Valid || zero.DistM != 0 {
		t.Fatalf("expected valid zero distance for identical points, got %+v", zero)
	}
}

func TestComputeMeasureDelta_NaNAndInfGuards(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name string
		a, b math3d.Vec3
	}{
		{"nan_ax", math3d.Vec3{X: math.NaN()}, math3d.Vec3{X: 1}},
		{"nan_by", math3d.Vec3{}, math3d.Vec3{Y: math.NaN()}},
		{"pos_inf_az", math3d.Vec3{Z: math.Inf(1)}, math3d.Vec3{}},
		{"neg_inf_bx", math3d.Vec3{}, math3d.Vec3{X: math.Inf(-1)}},
	}
	for _, tc := range cases {
		if r := ComputeMeasureDelta(tc.a, tc.b, "A", "B"); r.Valid {
			t.Errorf("%s: expected Valid=false, got %+v", tc.name, r)
		}
	}
}

func TestFormatMeasureUnits(t *testing.T) {
	t.Parallel()

	if got := FormatMeasureLength(2.5, units.SystemSI); got != "2.500 m" {
		t.Errorf("SI >=1m = %q, want 2.500 m", got)
	}
	if got := FormatMeasureLength(0.25, units.SystemSI); got != "250.00 mm" {
		t.Errorf("SI <1m = %q, want 250.00 mm", got)
	}
	if got := FormatMeasureLength(0.3048, units.SystemAviation); got != "1.000 ft" {
		t.Errorf("Aviation 0.3048m = %q, want 1.000 ft", got)
	}
	if got := FormatMeasureLength(0.3048, units.SystemImperial); got != "1.000 ft" {
		t.Errorf("Imperial 0.3048m = %q, want 1.000 ft", got)
	}
	if got := FormatMeasureDelta(-0.125, units.SystemSI); got != "-125.00 mm" {
		t.Errorf("signed SI mm = %q, want -125.00 mm", got)
	}
	if got := FormatMeasureDelta(1.5, units.SystemSI); got != "+1.500 m" {
		t.Errorf("signed SI m = %q, want +1.500 m", got)
	}
	if got := FormatMeasureLength(math.NaN(), units.SystemSI); got != "—" {
		t.Errorf("NaN length = %q, want —", got)
	}
	if got := FormatMeasureDelta(math.Inf(1), units.SystemImperial); got != "—" {
		t.Errorf("Inf delta = %q, want —", got)
	}

	r := ComputeMeasureDelta(math3d.Vec3{X: 1, Y: 0, Z: 0}, math3d.Vec3{X: 4, Y: 4, Z: 0}, "Nose", "Wing")
	sum := FormatMeasureSummary(r, units.SystemSI)
	for _, want := range []string{"CALIPER", "Nose -> Wing", "|Δ| 5.000 m", "ΔX +3.000 m", "ΔY +4.000 m", "ΔZ +0.000 m"} {
		if !strings.Contains(sum, want) {
			t.Errorf("FormatMeasureSummary(%q) missing %q", sum, want)
		}
	}
}

func TestMeasurePickPart_TwoPartsConsoleAndClear(t *testing.T) {
	t.Parallel()

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}

	// Missing / invalid part IDs must be rejected safely without mutating state.
	if _, ok := MeasurePickPart(ctrl, 99999, "", units.SystemSI); ok {
		t.Fatalf("expected invalid compID 99999 to return ok=false")
	}
	if _, ok := MeasurePickPart(ctrl, 0, "nonexistent_hw_id", units.SystemSI); ok {
		t.Fatalf("expected missing hardware ID to return ok=false")
	}
	if _, ok := MeasurePickPart(nil, 1, "", units.SystemSI); ok {
		t.Fatalf("expected nil controller to return ok=false")
	}

	// Pick Part A (fuselage compID=1) and Part B (wing compID=2).
	r1, ok := MeasurePickPart(ctrl, 1, "", units.SystemSI)
	if !ok || r1.Valid {
		t.Fatalf("first pick should succeed without complete readout yet: r1=%+v ok=%v", r1, ok)
	}
	if !ctrl.Viewport.RulerActive || !ctrl.Viewport.RulerHasP0 || ctrl.Viewport.RulerHasP1 {
		t.Fatalf("unexpected ruler state after pick 1: %+v", ctrl.Viewport)
	}

	r2, ok := MeasurePickPart(ctrl, 2, "", units.SystemSI)
	if !ok || !r2.Valid {
		t.Fatalf("second pick should yield valid 2-part readout: r2=%+v ok=%v", r2, ok)
	}
	if r2.LabelA == "" || r2.LabelB == "" {
		t.Fatalf("expected populated part labels, got %q -> %q", r2.LabelA, r2.LabelB)
	}
	if math.IsNaN(r2.DistM) || math.IsInf(r2.DistM, 0) || r2.DistM < 0 {
		t.Fatalf("expected finite non-negative DistM, got %v", r2.DistM)
	}

	// Verify console log recorded the CALIPER readout.
	foundLog := false
	for _, entry := range ctrl.ConsoleSnapshot() {
		if entry.Source == "CALIPER" && strings.Contains(entry.Message, "|Δ|") {
			foundLog = true
			break
		}
	}
	if !foundLog {
		t.Fatalf("expected CALIPER console log entry with |Δ| readout")
	}

	// Non-finite point pick must not corrupt existing measurement.
	if _, ok := MeasurePickPoint(ctrl, math3d.Vec3{X: math.NaN()}, "Bad", units.SystemSI); ok {
		t.Fatalf("expected NaN point pick to be rejected")
	}
	if !ctrl.Viewport.RulerHasP0 || !ctrl.Viewport.RulerHasP1 {
		t.Fatalf("NaN pick corrupted existing ruler state")
	}

	// 3rd pick starts a fresh measurement cycle.
	r3, ok := MeasurePickPoint(ctrl, math3d.Vec3{X: 2, Y: 1, Z: 0}, "Ref", units.SystemSI)
	if !ok || r3.Valid || !ctrl.Viewport.RulerHasP0 || ctrl.Viewport.RulerHasP1 {
		t.Fatalf("expected 3rd pick to reset P1 and start new measurement, got r3=%+v hasP0=%v hasP1=%v",
			r3, ctrl.Viewport.RulerHasP0, ctrl.Viewport.RulerHasP1)
	}

	// Clear resets both endpoints and labels.
	ClearMeasure(ctrl)
	if ctrl.Viewport.RulerHasP0 || ctrl.Viewport.RulerHasP1 || ctrl.Viewport.RulerLabelA != "" || ctrl.Viewport.RulerLabelB != "" {
		t.Fatalf("ClearMeasure did not reset ruler endpoints/labels")
	}

	// Toggle off exits measure mode cleanly.
	if active := ctrl.ToggleMeasureTool(); active {
		t.Fatalf("expected ToggleMeasureTool to turn off active ruler")
	}
	if ctrl.Viewport.RulerActive || ctrl.ActiveTool == "measure" {
		t.Fatalf("expected ruler inactive after toggle off")
	}
}
