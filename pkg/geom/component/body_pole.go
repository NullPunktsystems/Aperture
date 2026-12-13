package component

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const fuselagePoleMaxDimM = 0.005

func isFuselagePoleSection(sec model.FuselageSection) bool {
	if sec.Shape == "point" {
		return true
	}
	if len(sec.ContourYZ) >= 3 {
		return 2.0*model.FuselageSectionMaxRadius(sec) <= fuselagePoleMaxDimM
	}
	return sec.Width <= fuselagePoleMaxDimM && sec.Height <= fuselagePoleMaxDimM
}

// pchipSlopes computes Fritsch-Carlson monotone piecewise cubic Hermite tangents
// with shoulder and pole monotonicity guards to prevent overshoot ripples.
func pchipSlopes(x, y []float64) []float64 {
	n := len(x)
	m := make([]float64, n)
	if n == 2 {
		d := (y[1] - y[0]) / (x[1] - x[0])
		m[0], m[1] = d, d
		return m
	}
	h := make([]float64, n-1)
	d := make([]float64, n-1)
	for i := 0; i < n-1; i++ {
		h[i] = x[i+1] - x[i]
		d[i] = (y[i+1] - y[i]) / h[i]
	}
	for i := 1; i < n-1; i++ {
		if d[i-1]*d[i] <= 0 {
			m[i] = 0
		} else {
			w1 := 2.0*h[i] + h[i-1]
			w2 := h[i] + 2.0*h[i-1]
			m[i] = (w1 + w2) / (w1/d[i-1] + w2/d[i])
		}
	}
	m0 := ((2.0*h[0]+h[1])*d[0] - h[0]*d[1]) / (h[0] + h[1])
	if m0*d[0] <= 0 {
		m0 = 0
	} else if math.Abs(m0) > 2.5*math.Abs(d[0]) {
		m0 = math.Copysign(2.5*math.Abs(d[0]), d[0])
	}
	m[0] = m0

	mn := ((2.0*h[n-2]+h[n-3])*d[n-2] - h[n-2]*d[n-3]) / (h[n-2] + h[n-3])
	if mn*d[n-2] <= 0 {
		mn = 0
	} else if math.Abs(mn) > 2.5*math.Abs(d[n-2]) {
		mn = math.Copysign(2.5*math.Abs(d[n-2]), d[n-2])
	}
	m[n-1] = mn

	for i := 0; i < n-1; i++ {
		if h[i] <= 1e-9 || math.Abs(d[i]) < 1e-12 {
			m[i] = 0
			m[i+1] = 0
			continue
		}
		alpha := m[i] / d[i]
		beta := m[i+1] / d[i]
		if alpha < 0 {
			alpha = 0
			m[i] = 0
		}
		if beta < 0 {
			beta = 0
			m[i+1] = 0
		}
		if alpha == 0 && beta > 2.0 {
			beta = 2.0
			m[i+1] = beta * d[i]
		} else if beta == 0 && alpha > 2.0 {
			alpha = 2.0
			m[i] = alpha * d[i]
		}
		if s2 := alpha*alpha + beta*beta; s2 > 9.0 {
			tau := 3.0 / math.Sqrt(s2)
			m[i] = tau * alpha * d[i]
			m[i+1] = tau * beta * d[i]
		}
	}
	return m
}

func hermiteEval(y0, y1, m0, m1, h, u float64) float64 {
	u2 := u * u
	u3 := u2 * u
	h00 := 2*u3 - 3*u2 + 1
	h10 := u3 - 2*u2 + u
	h01 := -2*u3 + 3*u2
	h11 := u3 - u2
	return h00*y0 + h10*h*m0 + h01*y1 + h11*h*m1
}
