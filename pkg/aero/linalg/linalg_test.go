package linalg

import (
	"context"
	"math"
	"testing"
)

func TestDenseLUAndMultiRHS(t *testing.T) {
	const n = 40
	a := make([]float64, n*n)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if i == j {
				a[i*n+j] = 10.0 + float64(i)*0.1
			} else {
				a[i*n+j] = 1.0 / (1.0 + math.Abs(float64(i-j)))
			}
		}
	}
	lu, err := FactorLU(n, a)
	if err != nil {
		t.Fatalf("FactorLU: %v", err)
	}
	for rhs := 0; rhs < 3; rhs++ {
		xTrue := make([]float64, n)
		for i := range xTrue {
			xTrue[i] = math.Sin(float64(i+1)*(float64(rhs)+0.7))
		}
		b := make([]float64, n)
		for i := 0; i < n; i++ {
			var s float64
			for j := 0; j < n; j++ {
				s += a[i*n+j] * xTrue[j]
			}
			b[i] = s
		}
		xGot, err := lu.Solve(b)
		if err != nil {
			t.Fatalf("Solve: %v", err)
		}
		for i := range xGot {
			if math.Abs(xGot[i]-xTrue[i]) > 1e-11 {
				t.Fatalf("rhs %d idx %d: got %.12g want %.12g", rhs, i, xGot[i], xTrue[i])
			}
		}
	}
}

func TestGMRES(t *testing.T) {
	const n = 60
	a := make([]float64, n*n)
	diagInv := make([]float64, n)
	for i := 0; i < n; i++ {
		for j := 0; j < n; j++ {
			if i == j {
				a[i*n+j] = 8.0 + 0.05*float64(i)
			} else if math.Abs(float64(i-j)) <= 3 {
				a[i*n+j] = 0.4 / float64(i-j)
			}
		}
		diagInv[i] = 1.0 / a[i*n+i]
	}
	xTrue := make([]float64, n)
	for i := range xTrue {
		xTrue[i] = math.Cos(float64(i) * 0.25)
	}
	b := make([]float64, n)
	matvec := func(x, y []float64) {
		for i := 0; i < n; i++ {
			var s float64
			row := a[i*n:]
			for j := 0; j < n; j++ {
				s += row[j] * x[j]
			}
			y[i] = s
		}
	}
	matvec(xTrue, b)
	res, err := GMRES(context.Background(), n, matvec, b, diagInv, 20, 100, 1e-11)
	if err != nil || !res.Converged {
		t.Fatalf("GMRES failed: err=%v res=%+v", err, res)
	}
	for i := range res.X {
		if math.Abs(res.X[i]-xTrue[i]) > 1e-9 {
			t.Fatalf("GMRES idx %d: got %.12g want %.12g", i, res.X[i], xTrue[i])
		}
	}
}
