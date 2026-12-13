//go:build internal_research

package datagen

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"strings"
	"testing"
)

func TestMultiPhysicsDatasetGenerators(t *testing.T) {
	type genCase struct {
		name      string
		spec      SurrogateSpec
		fn        func(ctx context.Context, n int, seed int64, workers int, format string, w *bytes.Buffer) (int, error)
		minValid  int
	}

	cases := []genCase{
		{
			name:     "stealth_rcs",
			spec:     StealthRCSSpec(),
			fn:       func(ctx context.Context, n int, seed int64, workers int, format string, w *bytes.Buffer) (int, error) { return GenerateStealthRCSDataset(ctx, n, seed, workers, format, w) },
			minValid: 12,
		},
		{
			name:     "propulsion_cycle",
			spec:     PropulsionCycleSpec(),
			fn:       func(ctx context.Context, n int, seed int64, workers int, format string, w *bytes.Buffer) (int, error) { return GeneratePropulsionCycleDataset(ctx, n, seed, workers, format, w) },
			minValid: 12,
		},
		{
			name:     "fbw_autotuner",
			spec:     FBWAutotunerSpec(),
			fn:       func(ctx context.Context, n int, seed int64, workers int, format string, w *bytes.Buffer) (int, error) { return GenerateFBWAutotunerDataset(ctx, n, seed, workers, format, w) },
			minValid: 12,
		},
		{
			name:     "structures_flutter",
			spec:     StructuresFlutterSpec(),
			fn:       func(ctx context.Context, n int, seed int64, workers int, format string, w *bytes.Buffer) (int, error) { return GenerateStructuresFlutterDataset(ctx, n, seed, workers, format, w) },
			minValid: 12,
		},
		{
			name:     "inverse_designer",
			spec:     InverseDesignerSpec(),
			fn:       func(ctx context.Context, n int, seed int64, workers int, format string, w *bytes.Buffer) (int, error) { return GenerateInverseDesignerDataset(ctx, n, seed, workers, format, w) },
			minValid: 12,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var buf bytes.Buffer
			n, err := tc.fn(context.Background(), 16, 42, 4, "jsonl", &buf)
			if err != nil {
				t.Fatalf("generator %s failed: %v", tc.name, err)
			}
			if n < tc.minValid {
				t.Fatalf("generator %s produced only %d/%d valid samples", tc.name, n, 16)
			}

			lines := strings.Split(strings.TrimSpace(buf.String()), "\n")
			if len(lines) != n {
				t.Fatalf("expected %d JSONL lines, got %d", n, len(lines))
			}

			outDim := len(tc.spec.OutputNames)
			inDim := len(tc.spec.InputNames)
			yMin := make([]float64, outDim)
			yMax := make([]float64, outDim)
			for d := range yMin {
				yMin[d] = math.Inf(1)
				yMax[d] = math.Inf(-1)
			}

			for li, line := range lines {
				var s Sample
				if err := json.Unmarshal([]byte(line), &s); err != nil {
					t.Fatalf("line %d invalid JSON: %v", li, err)
				}
				if len(s.X) != inDim || len(s.Y) != outDim {
					t.Fatalf("line %d dim mismatch: got (%d,%d), want (%d,%d)", li, len(s.X), len(s.Y), inDim, outDim)
				}
				for d, v := range s.X {
					if !isFinite(v) {
						t.Fatalf("line %d non-finite X[%d]", li, d)
					}
				}
				for d, v := range s.Y {
					if !isFinite(v) {
						t.Fatalf("line %d non-finite Y[%d]", li, d)
					}
					if v < yMin[d] {
						yMin[d] = v
					}
					if v > yMax[d] {
						yMax[d] = v
					}
				}
			}

			// Ensure outputs are non-degenerate (not all constants)
			nonDegenerate := 0
			for d := 0; d < outDim; d++ {
				if yMax[d]-yMin[d] > 1e-9 {
					nonDegenerate++
				}
			}
			if nonDegenerate < outDim-1 {
				t.Fatalf("generator %s has too many degenerate outputs (%d/%d varying)", tc.name, nonDegenerate, outDim)
			}
			t.Logf("%s: %d/16 valid finite samples (%d/%d outputs varying)", tc.name, n, nonDegenerate, outDim)
		})
	}
}
