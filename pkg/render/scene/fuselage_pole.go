package scene

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const sceneQuarterEllipseAlpha = 1.6568542494923806 // 4 * (sqrt(2) - 1)

type sceneParametricPoleBay struct {
	active  bool
	rounded bool
	alphaX  float64
	kW, kH  float64
	kR      float64
}

func clampScenePoleSlopeRatio(mShoulder, deltaDim, h float64) float64 {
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

func buildSceneParametricPoleBay(secs []model.FuselageSection, xs, ws, hs, mW, mH []float64, isRear bool) sceneParametricPoleBay {
	n := len(secs)
	if n < 2 {
		return sceneParametricPoleBay{}
	}
	var poleIdx, shIdx int
	if !isRear {
		poleIdx, shIdx = 0, 1
	} else {
		poleIdx, shIdx = n-1, n-2
	}
	if !isSceneFuselagePoleSection(secs[poleIdx]) || isSceneFuselagePoleSection(secs[shIdx]) {
		return sceneParametricPoleBay{}
	}
	var h0 float64
	if !isRear {
		h0 = xs[1] - xs[0]
	} else {
		h0 = xs[n-1] - xs[n-2]
	}
	rSh := model.FuselageSectionMaxRadius(secs[shIdx])
	if h0 <= 1e-9 || rSh <= 1e-9 {
		return sceneParametricPoleBay{}
	}
	if n == 2 {
		return sceneParametricPoleBay{active: true, rounded: false}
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
	if slope1 > 0 && (slope1 > slope0 || math.Abs(slope1-slope0) <= 0.12*math.Max(slope0, slope1)) {
		return sceneParametricPoleBay{active: true, rounded: false}
	}

	var kW, kH float64
	if !isRear {
		kW = clampScenePoleSlopeRatio(mW[shIdx], ws[shIdx], h0)
		kH = clampScenePoleSlopeRatio(mH[shIdx], hs[shIdx], h0)
	} else {
		kW = clampScenePoleSlopeRatio(-mW[shIdx], ws[shIdx], h0)
		kH = clampScenePoleSlopeRatio(-mH[shIdx], hs[shIdx], h0)
	}
	kR := math.Max(kW, kH)
	if len(secs[shIdx].ContourYZ) >= 3 {
		mR := 0.0
		if slope1 > 0 && h1 > 1e-9 {
			w1 := 2.0*h1 + h0
			w2 := h1 + 2.0*h0
			mR = (w1 + w2) / (w1/slope0 + w2/slope1)
		}
		kR = clampScenePoleSlopeRatio(mR, rSh, h0)
	}
	return sceneParametricPoleBay{
		active:  true,
		rounded: true,
		alphaX:  sceneQuarterEllipseAlpha + 0.65*kR,
		kW:      kW,
		kH:      kH,
		kR:      kR,
	}
}

func (p sceneParametricPoleBay) evalXFrac(v float64) float64 {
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

func (p sceneParametricPoleBay) evalScale(v, k float64) float64 {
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
	beta0 := math.Min(sceneQuarterEllipseAlpha*(1.0-0.75*k), 2.5*(1.0-k))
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

func (p sceneParametricPoleBay) evalCenter(v, yPole, ySh, mSh, h float64, isRear bool) float64 {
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
	v2 := v * v
	v3 := v2 * v
	return (2*v3-3*v2+1)*yPole + (-2*v3+3*v2)*ySh + (v3-v2)*mV1
}

func (p sceneParametricPoleBay) evalContourCoord(v, yPole, ySh, mSh, h float64, isRear bool) float64 {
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
	k := clampScenePoleSlopeRatio(mEff, dy, h)
	return yPole + dy*p.evalScale(v, k)
}
