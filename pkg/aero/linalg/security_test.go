package linalg

import (
	"math"
	"testing"
)

func TestFactorLURejectsNonFiniteMatrix(t *testing.T) {
	cases := [][]float64{
		{math.NaN(), 0, 0, 1},
		{1, math.NaN(), 0, 1},
		{math.Inf(1), 0, 0, 1},
		{1, 0, 0, math.Inf(-1)},
	}
	for i, mat := range cases {
		if _, err := FactorLU(2, mat); err == nil {
			t.Errorf("case %d: FactorLU accepted non-finite matrix", i)
		}
	}
}
