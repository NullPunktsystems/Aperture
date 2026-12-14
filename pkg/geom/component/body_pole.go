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

const quarterEllipseAlpha = 1.6568542494923806 // 4 * (sqrt(2) - 1)

// parametricPoleBay describes a parametric Hermite (x(v), r(v)) loft on a
// station-based front or rear pole bay (v=0 at pole, v=1 at shoulder).
// Rounded poles enforce exact dx/dv(0)=0 (90-degree pole tangent, zero nipple)
// and strict monotonic convexity; sharp conical poles preserve exact linear taper.
type parametricPoleBay struct {
	active  bool
	rounded bool
	alphaX  float64
	kW, kH  float64
	kR      float64
}

func clampPoleSlopeRatio(mShoulder, deltaDim, h float64) float64 {
	if math.Abs(deltaDim) <= 1e-9 || h <= 1e-9 {
		return 0
	}
	k := mShoulder / (deltaDim / h)
	if math.IsNaN(k) || math.IsInf(k, 0) || k <= 0 {
		return 0
	}
	if k > 0.85 {
		return 0.85
	}
	return k
}

func buildParametricPoleBay(secs []model.FuselageSection, xs, ws, hs, mW, mH []float64, isRear bool) parametricPoleBay {
	n := len(secs)
	if n < 2 {
		return parametricPoleBay{}
	}
	var poleIdx, shIdx int
	if !isRear {
		poleIdx, shIdx = 0, 1
	} else {
		poleIdx, shIdx = n-1, n-2
	}
	if !isFuselagePoleSection(secs[poleIdx]) || isFuselagePoleSection(secs[shIdx]) {
		return parametricPoleBay{}
	}
	var h0 float64
	if !isRear {
		h0 = xs[1] - xs[0]
	} else {
		h0 = xs[n-1] - xs[n-2]
	}
	rSh := model.FuselageSectionMaxRadius(secs[shIdx])
	if h0 <= 1e-9 || rSh <= 1e-9 {
		return parametricPoleBay{}
	}
	if n == 2 {
		return parametricPoleBay{active: true, rounded: false}
	}

	slope0 := rSh / h0
	var h1, rAdj float64
	if !isRear {
		h1 = xs[2] - xs[1]
		rAdj = model.FuselageSectionMaxRadius(secs[2])
	} else {
		h1 = xs[n-2] - xs[n-3]
		rAdj = model.FuselageSectionMaxRadius(secs[n-3])
	}
	slope1 := 0.0
	if h1 > 1e-9 {
		slope1 = (rAdj - rSh) / h1
	}
	// Sharp conical pole when consecutive bay slopes match linearly or flare outward.
	if slope1 > 0 && (slope1 > slope0 || math.Abs(slope1-slope0) <= 0.12*math.Max(slope0, slope1)) {
		return parametricPoleBay{active: true, rounded: false}
	}

	var kW, kH float64
	if !isRear {
		kW = clampPoleSlopeRatio(mW[shIdx], ws[shIdx], h0)
		kH = clampPoleSlopeRatio(mH[shIdx], hs[shIdx], h0)
	} else {
		kW = clampPoleSlopeRatio(-mW[shIdx], ws[shIdx], h0)
		kH = clampPoleSlopeRatio(-mH[shIdx], hs[shIdx], h0)
	}
	kR := math.Max(kW, kH)
	if len(secs[shIdx].ContourYZ) >= 3 {
		mR := 0.0
		if slope1 > 0 && h1 > 1e-9 {
			w1 := 2.0*h1 + h0
			w2 := h1 + 2.0*h0
			mR = (w1 + w2) / (w1/slope0 + w2/slope1)
		}
		kR = clampPoleSlopeRatio(mR, rSh, h0)
	}
	return parametricPoleBay{
		active:  true,
		rounded: true,
		alphaX:  quarterEllipseAlpha + 0.65*kR,
		kW:      kW,
		kH:      kH,
		kR:      kR,
	}
}

func (p parametricPoleBay) evalXFrac(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	if !p.rounded {
		return v
	}
	v2 := v * v
	v3 := v2 * v
	x := (-2*v3 + 3*v2) + p.alphaX*(v3-v2)
	if x < 0 {
		return 0
	}
	if x > 1 {
		return 1
	}
	return x
}

func (p parametricPoleBay) evalScale(v, k float64) float64 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	if !p.rounded {
		return v
	}
	beta1 := p.alphaX * k
	beta0 := math.Min(quarterEllipseAlpha*(1.0-0.75*k), 2.5*(1.0-k))
	v2 := v * v
	v3 := v2 * v
	r := (v3-2*v2+v)*beta0 + (-2*v3 + 3*v2) + (v3-v2)*beta1
	if r < 0 {
		return 0
	}
	if r > 1 {
		return 1
	}
	return r
}

func (p parametricPoleBay) evalCenter(v, yPole, ySh, mSh, h float64, isRear bool) float64 {
	if v <= 0 {
		return yPole
	}
	if v >= 1 {
		return ySh
	}
	if !p.rounded {
		return yPole + v*(ySh-yPole)
	}
	dy := ySh - yPole
	mV1 := mSh * h * p.alphaX
	if isRear {
		mV1 = -mV1
	}
	if mV1*dy <= 0 {
		mV1 = 0
	} else if maxM := 2.5 * math.Abs(dy); math.Abs(mV1) > maxM {
		mV1 = math.Copysign(maxM, dy)
	}
	return hermiteEval(yPole, ySh, 0, mV1, 1.0, v)
}

func (p parametricPoleBay) evalContourCoord(v, yPole, ySh, mSh, h float64, isRear bool) float64 {
	if v <= 0 {
		return yPole
	}
	if v >= 1 {
		return ySh
	}
	dy := ySh - yPole
	if math.Abs(dy) <= 1e-12 {
		return yPole
	}
	if !p.rounded {
		return yPole + v*dy
	}
	mEff := mSh
	if isRear {
		mEff = -mSh
	}
	k := clampPoleSlopeRatio(mEff, dy, h)
	return yPole + dy*p.evalScale(v, k)
}

func evalResampledBayValues(
	i, n int,
	h, u float64,
	useFrontPole, useRearPole bool,
	frontPole, rearPole parametricPoleBay,
	xs, czs, ws, hs, mCZ, mW, mH []float64,
) (xVal, czVal, wVal, hVal, xFrac float64) {
	switch {
	case useFrontPole:
		xFrac = frontPole.evalXFrac(u)
		xVal = xs[0] + h*xFrac
		czVal = frontPole.evalCenter(u, czs[0], czs[1], mCZ[1], h, false)
		wVal = math.Max(0, ws[1]*frontPole.evalScale(u, frontPole.kW))
		hVal = math.Max(0, hs[1]*frontPole.evalScale(u, frontPole.kH))
	case useRearPole:
		v := 1.0 - u
		xFrac = 1.0 - rearPole.evalXFrac(v)
		xVal = xs[n-1] - h*rearPole.evalXFrac(v)
		czVal = rearPole.evalCenter(v, czs[n-1], czs[n-2], mCZ[n-2], h, true)
		wVal = math.Max(0, ws[n-2]*rearPole.evalScale(v, rearPole.kW))
		hVal = math.Max(0, hs[n-2]*rearPole.evalScale(v, rearPole.kH))
	default:
		xFrac = u
		xVal = xs[i] + u*h
		czVal = hermiteEval(czs[i], czs[i+1], mCZ[i], mCZ[i+1], h, u)
		wVal = math.Max(0, hermiteEval(ws[i], ws[i+1], mW[i], mW[i+1], h, u))
		hVal = math.Max(0, hermiteEval(hs[i], hs[i+1], mH[i], mH[i+1], h, u))
	}
	return xVal, czVal, wVal, hVal, xFrac
}

func evalResampledBayContour(
	i, n int,
	h, u float64,
	useFrontPole, useRearPole bool,
	frontPole, rearPole parametricPoleBay,
	contourPts [][][2]float64,
	contourMY, contourMZ [][]float64,
) [][2]float64 {
	mPts := len(contourPts[i])
	blended := make([][2]float64, mPts)
	for k := 0; k < mPts; k++ {
		switch {
		case useFrontPole:
			blended[k] = [2]float64{
				frontPole.evalContourCoord(u, contourPts[0][k][0], contourPts[1][k][0], contourMY[k][1], h, false),
				frontPole.evalContourCoord(u, contourPts[0][k][1], contourPts[1][k][1], contourMZ[k][1], h, false),
			}
		case useRearPole:
			v := 1.0 - u
			blended[k] = [2]float64{
				rearPole.evalContourCoord(v, contourPts[n-1][k][0], contourPts[n-2][k][0], contourMY[k][n-2], h, true),
				rearPole.evalContourCoord(v, contourPts[n-1][k][1], contourPts[n-2][k][1], contourMZ[k][n-2], h, true),
			}
		default:
			blended[k] = [2]float64{
				hermiteEval(contourPts[i][k][0], contourPts[i+1][k][0], contourMY[k][i], contourMY[k][i+1], h, u),
				hermiteEval(contourPts[i][k][1], contourPts[i+1][k][1], contourMZ[k][i], contourMZ[k][i+1], h, u),
			}
		}
	}
	return blended
}
