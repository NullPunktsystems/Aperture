package datagen

import (
	"bytes"
	"context"
	"testing"
)

func TestLatinHypercubeAndParallelGenEdgeGuards(t *testing.T) {
	t.Parallel()

	// Negative or zero sample counts must return nil instead of panicking in makeslice.
	if got := latinHypercube(-5, []float64{0, 1}, []float64{1, 2}, 42); got != nil {
		t.Fatalf("expected nil for n < 0, got %v", got)
	}
	if got := latinHypercube(0, []float64{0, 1}, []float64{1, 2}, 42); got != nil {
		t.Fatalf("expected nil for n == 0, got %v", got)
	}

	// Mismatched bounds len(hi) < len(lo) must clamp dimension safely without OOB panic.
	pts := latinHypercube(4, []float64{0, 10, 20}, []float64{1}, 7)
	if len(pts) != 4 || len(pts[0]) != 1 || pts[0][0] < 0 || pts[0][0] > 1 {
		t.Fatalf("unexpected clamped LHS points: %+v", pts)
	}

	// runParallelGen must reject nil writer/evaluator and handle 0 samples without spawning workers.
	spec := SurrogateSpec{InputNames: []string{"x0"}, OutputNames: []string{"y0"}}
	if _, err := runParallelGen(context.Background(), spec, nil, 4, "jsonl", nil, func(context.Context, []float64) ([]float64, bool) {
		return nil, false
	}); err == nil {
		t.Fatal("expected error for nil writer in runParallelGen")
	}
	var buf bytes.Buffer
	if _, err := runParallelGen(context.Background(), spec, nil, 4, "jsonl", &buf, nil); err == nil {
		t.Fatal("expected error for nil evaluator in runParallelGen")
	}
	n, err := runParallelGen(context.Background(), spec, nil, 8, "jsonl", &buf, func(context.Context, []float64) ([]float64, bool) {
		return []float64{1}, true
	})
	if err != nil || n != 0 {
		t.Fatalf("expected (0, nil) for empty sample batch, got (%d, %v)", n, err)
	}
}
