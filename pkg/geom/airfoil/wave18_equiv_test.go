package airfoil

import (
	"math"
	"testing"
)

func TestWave18EquivalenceNACA4AndCST(t *testing.T) {
	// Verify NACA 2412 against direct atan/sincos reference formula.
	sec := NACA4(0.02, 0.4, 0.12, 65, true)
	xs := CosineSpacing(65)
	for i, x := range xs {
		if i == 0 || i == len(xs)-1 {
			continue
		}
		yt := 5.0 * 0.12 * (0.2969*math.Sqrt(x) - 0.1260*x - 0.3516*x*x + 0.2843*x*x*x - 0.1036*x*x*x*x)
		var yc, dyc float64
		if x < 0.4 {
			yc = (0.02 / (0.4 * 0.4)) * (2*0.4*x - x*x)
			dyc = (2 * 0.02 / (0.4 * 0.4)) * (0.4 - x)
		} else {
			om := 0.6
			yc = (0.02 / (om * om)) * ((1 - 2*0.4) + 2*0.4*x - x*x)
			dyc = (2 * 0.02 / (om * om)) * (0.4 - x)
		}
		th := math.Atan(dyc)
		st, ct := math.Sincos(th)
		wantUX, wantUY := x-yt*st, yc+yt*ct
		wantLX, wantLY := x+yt*st, yc-yt*ct
		if math.Abs(sec.Upper[i].X-wantUX) > 1e-14 || math.Abs(sec.Upper[i].Y-wantUY) > 1e-14 {
			t.Fatalf("NACA4 upper[%d] mismatch: got %+v want (%v,%v)", i, sec.Upper[i], wantUX, wantUY)
		}
		if math.Abs(sec.Lower[i].X-wantLX) > 1e-14 || math.Abs(sec.Lower[i].Y-wantLY) > 1e-14 {
			t.Fatalf("NACA4 lower[%d] mismatch: got %+v want (%v,%v)", i, sec.Lower[i], wantLX, wantLY)
		}
	}

	// Verify FromCST against direct math.Pow Bernstein reference.
	uW := []float64{0.18, 0.22, 0.19, 0.16, 0.14}
	lW := []float64{-0.17, -0.15, -0.12, -0.09, -0.05}
	cst, err := FromCST("CST-Equiv", uW, lW, 0.5, 1.0, 0.002, 65)
	if err != nil {
		t.Fatal(err)
	}
	refCST := func(psi float64, w []float64, te float64) float64 {
		if psi <= 0 {
			return 0
		}
		if psi >= 1 {
			return te
		}
		c := math.Pow(psi, 0.5) * math.Pow(1.0-psi, 1.0)
		order := len(w) - 1
		var s float64
		for k, wk := range w {
			s += wk * binomial(order, k) * math.Pow(psi, float64(k)) * math.Pow(1.0-psi, float64(order-k))
		}
		return c*s + psi*te
	}
	for i, x := range xs {
		if d := math.Abs(cst.Upper[i].Y - refCST(x, uW, 0.001)); d > 1e-14 {
			t.Fatalf("CST upper[%d] mismatch: diff=%g", i, d)
		}
		if d := math.Abs(cst.Lower[i].Y - refCST(x, lW, -0.001)); d > 1e-14 {
			t.Fatalf("CST lower[%d] mismatch: diff=%g", i, d)
		}
	}
}
