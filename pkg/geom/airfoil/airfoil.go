// Package airfoil implements Aperture's parametric and tabulated 2D airfoil
// generators (NACA 4/5/6-series, Kulfan CST, NASA SC(2) supercritical,
// supersonic biconvex & diamond, and Selig/Lednicer .dat I/O).
//
// Canonical point ordering: TE-upper (x=1) -> LE (x=0) -> TE-lower (x=1),
// normalized to chord c = 1.
package airfoil

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/safeio"
)

// Section is an evaluated 2D airfoil section in normalized [0,1] coordinates.
type Section struct {
	ID             string
	Points         []math3d.Vec2 // TE-upper -> LE -> TE-lower
	Upper          []math3d.Vec2 // LE (x=0) -> TE (x=1)
	Lower          []math3d.Vec2 // LE (x=0) -> TE (x=1)
	UpperCST       []float64
	LowerCST       []float64
	Chord          float64 // Dimensional chord (m); 1.0 if normalized
	ThicknessRatio float64 // max(t/c)
	MaxThickX      float64 // x/c of max thickness
	CamberRatio    float64 // max(camber/c)
	MaxCamberX     float64 // x/c of max camber
	LERadius       float64 // Leading-edge radius / c
	TEGap          float64 // Trailing-edge gap / c
}

var (
	cosineSpacing65 [65]float64
	pascalTable     [16][16]float64
)

func init() {
	for i := range cosineSpacing65 {
		beta := math.Pi * float64(i) / 64.0
		cosineSpacing65[i] = 0.5 * (1.0 - math.Cos(beta))
	}
	for n := 0; n < len(pascalTable); n++ {
		pascalTable[n][0] = 1
		pascalTable[n][n] = 1
		for k := 1; k < n; k++ {
			pascalTable[n][k] = pascalTable[n-1][k-1] + pascalTable[n-1][k]
		}
	}
}

func fillCosineSpacing(buf []float64) []float64 {
	n := len(buf)
	if n == 65 {
		copy(buf, cosineSpacing65[:])
		return buf
	}
	inv := math.Pi / float64(n-1)
	for i := 0; i < n; i++ {
		buf[i] = 0.5 * (1.0 - math.Cos(inv*float64(i)))
	}
	return buf
}

// CosineSpacing returns n points in [0, 1] clustered near 0 (LE) and 1 (TE).
func CosineSpacing(n int) []float64 {
	if n < 2 {
		n = 2
	}
	xs := make([]float64, n)
	return fillCosineSpacing(xs)
}

func formatNACA4ID(m, p, t float64) string {
	var buf [16]byte
	b := append(buf[:0], "NACA "...)
	b = strconv.AppendInt(b, int64(math.Round(m*100)), 10)
	b = strconv.AppendInt(b, int64(math.Round(p*10)), 10)
	ti := int64(math.Round(t * 100))
	if ti >= 0 && ti < 10 {
		b = append(b, '0')
	}
	b = strconv.AppendInt(b, ti, 10)
	return string(b)
}

// FromSpec evaluates a model.AirfoilSpec into a canonical Section with nPerSide points per surface.
func FromSpec(spec model.AirfoilSpec, nPerSide int) (*Section, error) {
	if nPerSide < 16 {
		nPerSide = 65
	}
	switch strings.ToLower(spec.Type) {
	case "", "naca4":
		code := spec.Code
		if code == "" {
			code = "0012"
		}
		return NACA4Code(code, nPerSide, spec.TEGap == 0)
	case "naca5":
		code := spec.Code
		if code == "" {
			code = "23012"
		}
		return NACA5Code(code, nPerSide, spec.TEGap == 0)
	case "naca6":
		t := spec.ThickMax
		if t <= 0 {
			t = 0.12
		}
		return NACA6(spec.Code, t, 0.2, nPerSide)
	case "cst":
		return FromCST(spec.Code, spec.UpperCST, spec.LowerCST, 0.5, 1.0, spec.TEGap, nPerSide)
	case "sc2":
		return SupercriticalSC2(spec.Code, nPerSide)
	case "biconvex":
		t := spec.ThickMax
		if t <= 0 {
			t = 0.06
		}
		return Biconvex(t, 0, nPerSide)
	case "diamond":
		t := spec.ThickMax
		if t <= 0 {
			t = 0.06
		}
		return Diamond(t, 0.5, nPerSide)
	case "selig":
		ref := strings.TrimSpace(spec.FileRef)
		if ref == "" {
			return nil, errors.New("airfoil: selig airfoil requires FileRef path or inline .dat content")
		}
		if strings.Contains(ref, "\n") {
			return ParseSelig(strings.NewReader(ref))
		}
		f, err := os.Open(ref)
		if err != nil {
			return nil, fmt.Errorf("airfoil: open selig .dat %q: %w", ref, err)
		}
		defer f.Close()
		return ParseSelig(f)
	default:
		return nil, fmt.Errorf("airfoil: unsupported type %q", spec.Type)
	}
}

// NACA4Code parses a 4-digit NACA string (e.g. "0012", "2412", "4415") and evaluates it.
func NACA4Code(code string, nPerSide int, closedTE bool) (*Section, error) {
	code = strings.TrimSpace(code)
	if len(code) != 4 {
		return nil, fmt.Errorf("airfoil: invalid NACA 4-digit code %q", code)
	}
	mDigit, err1 := strconv.Atoi(code[0:1])
	pDigit, err2 := strconv.Atoi(code[1:2])
	tDigits, err3 := strconv.Atoi(code[2:4])
	if err1 != nil || err2 != nil || err3 != nil {
		return nil, fmt.Errorf("airfoil: invalid NACA 4-digit code %q", code)
	}
	return NACA4(float64(mDigit)/100.0, float64(pDigit)/10.0, float64(tDigits)/100.0, nPerSide, closedTE), nil
}

// NACA4 generates a NACA 4-digit airfoil with max camber m, camber position p, thickness t.
func NACA4(m, p, t float64, nPerSide int, closedTE bool) *Section {
	if nPerSide < 2 {
		nPerSide = 2
	}
	var xs []float64
	var xBuf [129]float64
	if nPerSide == 65 {
		xs = cosineSpacing65[:]
	} else if nPerSide <= len(xBuf) {
		xs = fillCosineSpacing(xBuf[:nPerSide])
	} else {
		xs = CosineSpacing(nPerSide)
	}
	a4 := 0.1015
	if closedTE {
		a4 = 0.1036
	}
	n := len(xs)
	slab := make([]math3d.Vec2, 4*n-1)
	upper := slab[0:n:n]
	lower := slab[n : 2*n : 2*n]
	pts := slab[2*n : 4*n-1 : 4*n-1]

	hasCamber := m > 0 && p > 0 && p < 1
	var invP2, invOM2, twoMInvP2, twoMInvOM2, oneMinus2P float64
	if hasCamber {
		invP2 = m / (p * p)
		om := 1.0 - p
		invOM2 = m / (om * om)
		twoMInvP2 = 2.0 * invP2
		twoMInvOM2 = 2.0 * invOM2
		oneMinus2P = 1.0 - 2.0*p
	}
	fiveT := 5.0 * t

	for i, x := range xs {
		yt := fiveT * (0.2969*math.Sqrt(x) + x*(-0.1260+x*(-0.3516+x*(0.2843-a4*x))))
		if !hasCamber {
			upper[i] = math3d.Vec2{X: x, Y: yt}
			lower[i] = math3d.Vec2{X: x, Y: -yt}
			continue
		}
		var yc, dyc float64
		if x < p {
			yc = invP2 * (2.0*p*x - x*x)
			dyc = twoMInvP2 * (p - x)
		} else {
			yc = invOM2 * (oneMinus2P + 2.0*p*x - x*x)
			dyc = twoMInvOM2 * (p - x)
		}
		invHyp := 1.0 / math.Sqrt(1.0+dyc*dyc)
		st := dyc * invHyp
		ct := invHyp
		upper[i] = math3d.Vec2{X: x - yt*st, Y: yc + yt*ct}
		lower[i] = math3d.Vec2{X: x + yt*st, Y: yc - yt*ct}
	}
	upper[0] = math3d.Vec2{X: 0, Y: 0}
	lower[0] = math3d.Vec2{X: 0, Y: 0}
	if closedTE {
		upper[n-1] = math3d.Vec2{X: 1, Y: 0}
		lower[n-1] = math3d.Vec2{X: 1, Y: 0}
	}

	sec := buildSectionInto(formatNACA4ID(m, p, t), upper, lower, pts)
	sec.LERadius = 1.1019 * t * t
	return sec
}

// NACA5Code parses a 5-digit NACA code (e.g. "23012", "23112") and evaluates it.
func NACA5Code(code string, nPerSide int, closedTE bool) (*Section, error) {
	code = strings.TrimSpace(code)
	if len(code) != 5 {
		return nil, fmt.Errorf("airfoil: invalid NACA 5-digit code %q", code)
	}
	lDigit, err1 := strconv.Atoi(code[0:1])
	pDigit, err2 := strconv.Atoi(code[1:2])
	qDigit, err3 := strconv.Atoi(code[2:3])
	tDigits, err4 := strconv.Atoi(code[3:5])
	if err1 != nil || err2 != nil || err3 != nil || err4 != nil {
		return nil, fmt.Errorf("airfoil: invalid NACA 5-digit code %q", code)
	}
	clDesign := float64(lDigit) * 0.15
	p := float64(pDigit) * 0.05
	reflex := qDigit == 1
	t := float64(tDigits) / 100.0
	return NACA5(clDesign, p, reflex, t, nPerSide, closedTE), nil
}

// NACA5 generates a standard or reflex NACA 5-digit airfoil.
func NACA5(clDesign, p float64, reflex bool, t float64, nPerSide int, closedTE bool) *Section {
	// Standard Abbot & von Doenhoff (m, k1) constants for Cl_design = 0.3
	type n5Params struct{ p, m, k1, k2k1 float64 }
	stdTable := []n5Params{
		{0.05, 0.0580, 361.400, 0},
		{0.10, 0.1260, 51.640, 0},
		{0.15, 0.2025, 15.957, 0},
		{0.20, 0.2900, 6.643, 0},
		{0.25, 0.3910, 3.230, 0},
	}
	refTable := []n5Params{
		{0.10, 0.1300, 51.990, 0.000764},
		{0.15, 0.2170, 15.793, 0.00677},
		{0.20, 0.3180, 6.520, 0.0303},
		{0.25, 0.4410, 3.191, 0.1355},
	}
	tbl := stdTable
	if reflex {
		tbl = refTable
	}
	best := tbl[0]
	bestDist := math.Abs(p - best.p)
	for _, entry := range tbl[1:] {
		if d := math.Abs(p - entry.p); d < bestDist {
			best = entry
			bestDist = d
		}
	}
	m := best.m
	k1 := best.k1 * (clDesign / 0.3)
	k2k1 := best.k2k1

	xs := CosineSpacing(nPerSide)
	a4 := 0.1015
	if closedTE {
		a4 = 0.1036
	}
	upper := make([]math3d.Vec2, len(xs))
	lower := make([]math3d.Vec2, len(xs))

	for i, x := range xs {
		yt := 5.0 * t * (0.2969*math.Sqrt(x) - 0.1260*x - 0.3516*x*x + 0.2843*x*x*x - a4*x*x*x*x)
		var yc, dyc float64
		if !reflex {
			if x < m {
				yc = (k1 / 6.0) * (x*x*x - 3*m*x*x + m*m*(3-m)*x)
				dyc = (k1 / 6.0) * (3*x*x - 6*m*x + m*m*(3-m))
			} else {
				yc = (k1 * m * m * m / 6.0) * (1 - x)
				dyc = -(k1 * m * m * m / 6.0)
			}
		} else {
			if x < m {
				yc = (k1 / 6.0) * (math.Pow(x-m, 3) - k2k1*math.Pow(1-m, 3)*x - m*m*m*x + m*m*m)
				dyc = (k1 / 6.0) * (3*math.Pow(x-m, 2) - k2k1*math.Pow(1-m, 3) - m*m*m)
			} else {
				yc = (k1 / 6.0) * (k2k1*math.Pow(x-m, 3) - k2k1*math.Pow(1-m, 3)*x - m*m*m*x + m*m*m)
				dyc = (k1 / 6.0) * (3*k2k1*math.Pow(x-m, 2) - k2k1*math.Pow(1-m, 3) - m*m*m)
			}
		}
		theta := math.Atan(dyc)
		st, ct := math.Sincos(theta)
		upper[i] = math3d.Vec2{X: x - yt*st, Y: yc + yt*ct}
		lower[i] = math3d.Vec2{X: x + yt*st, Y: yc - yt*ct}
	}
	upper[0], lower[0] = math3d.Vec2{}, math3d.Vec2{}
	if closedTE {
		upper[len(xs)-1], lower[len(xs)-1] = math3d.Vec2{X: 1}, math3d.Vec2{X: 1}
	}
	sec := buildSection("NACA5", upper, lower)
	sec.LERadius = 1.1019 * t * t
	return sec
}

// NACA6 generates a NACA 6-series laminar-flow airfoil via analytical a=1.0 meanline
// and 64-series CST thickness approximation scaled to thickness ratio t.
func NACA6(code string, t, clDesign float64, nPerSide int) (*Section, error) {
	if t <= 0 || t >= 0.4 {
		return nil, fmt.Errorf("airfoil: invalid NACA 6-series thickness %g", t)
	}
	// Smooth 64A-series symmetric thickness CST weights normalized to t/c = 0.12
	baseThick := []float64{0.145, 0.195, 0.215, 0.185, 0.125, 0.085}
	scale := t / 0.12
	xs := CosineSpacing(nPerSide)
	upper := make([]math3d.Vec2, len(xs))
	lower := make([]math3d.Vec2, len(xs))

	for i, x := range xs {
		yt := EvalCST(x, baseThick, 0.5, 1.0, 0) * scale
		var yc, dyc float64
		if x > 1e-9 && x < 1-1e-9 {
			// Exact NACA a=1.0 uniform-load meanline: yc = -(Cl/(4*pi)) * ((1-x)ln(1-x) + x ln(x))
			yc = -(clDesign / (4.0 * math.Pi)) * ((1-x)*math.Log(1-x) + x*math.Log(x))
			dyc = -(clDesign / (4.0 * math.Pi)) * (math.Log(x) - math.Log(1-x))
		}
		theta := math.Atan(dyc)
		st, ct := math.Sincos(theta)
		upper[i] = math3d.Vec2{X: x - yt*st, Y: yc + yt*ct}
		lower[i] = math3d.Vec2{X: x + yt*st, Y: yc - yt*ct}
	}
	upper[0], lower[0] = math3d.Vec2{}, math3d.Vec2{}
	upper[len(xs)-1], lower[len(xs)-1] = math3d.Vec2{X: 1}, math3d.Vec2{X: 1}
	if code == "" {
		code = "NACA64A"
	}
	return buildSection(code, upper, lower), nil
}

// SupercriticalSC2 generates a NASA SC(2) supercritical airfoil (e.g. "SC(2)-0714", "SC(2)-0610")
// using high-order Kulfan CST weights calibrated to NASA TP-2969 (flat upper deck + aft cusped loading).
func SupercriticalSC2(code string, nPerSide int) (*Section, error) {
	// Default: NASA SC(2)-0714 (14% thick, Cl_design=0.7, aft cusped lower surface)
	upperW := []float64{0.235, 0.255, 0.235, 0.245, 0.210, 0.165}
	lowerW := []float64{-0.225, -0.230, -0.210, -0.145, -0.025, 0.085}
	teGap := 0.004
	name := "NASA SC(2)-0714"
	if strings.Contains(strings.ToUpper(code), "0610") {
		scale := 10.0 / 14.0
		for i := range upperW {
			upperW[i] *= scale
			lowerW[i] *= scale
		}
		name = "NASA SC(2)-0610"
	}
	return FromCST(name, upperW, lowerW, 0.5, 1.0, teGap, nPerSide)
}

// Biconvex generates a sharp-LE, sharp-TE supersonic circular-arc/parabolic biconvex airfoil.
func Biconvex(t, camber float64, nPerSide int) (*Section, error) {
	if math.IsNaN(t) || math.IsInf(t, 0) || t <= 0 || t >= 0.5 || math.IsNaN(camber) || math.IsInf(camber, 0) {
		return nil, fmt.Errorf("airfoil: invalid biconvex thickness %g camber %g", t, camber)
	}
	xs := CosineSpacing(nPerSide)
	upper := make([]math3d.Vec2, len(xs))
	lower := make([]math3d.Vec2, len(xs))
	for i, x := range xs {
		yt := 2.0 * t * x * (1.0 - x)
		yc := 4.0 * camber * x * (1.0 - x)
		upper[i] = math3d.Vec2{X: x, Y: yc + yt}
		lower[i] = math3d.Vec2{X: x, Y: yc - yt}
	}
	sec := buildSection(fmt.Sprintf("Biconvex-%.1f%%", t*100), upper, lower)
	sec.LERadius = 0
	return sec, nil
}

// Diamond generates a supersonic double-wedge (diamond) airfoil with max thickness at xMax.
func Diamond(t, xMax float64, nPerSide int) (*Section, error) {
	if math.IsNaN(t) || math.IsInf(t, 0) || t <= 0 || t >= 0.5 || math.IsNaN(xMax) || math.IsInf(xMax, 0) || xMax <= 0.05 || xMax >= 0.95 {
		return nil, fmt.Errorf("airfoil: invalid diamond params t=%g xMax=%g", t, xMax)
	}
	if nPerSide < 5 {
		nPerSide = 5
	}
	nFront := nPerSide / 2
	nBack := nPerSide - nFront
	xs := make([]float64, 0, nPerSide)
	for i := 0; i < nFront; i++ {
		xs = append(xs, xMax*float64(i)/float64(nFront))
	}
	for i := 0; i < nBack; i++ {
		xs = append(xs, xMax+(1.0-xMax)*float64(i)/float64(nBack-1))
	}
	upper := make([]math3d.Vec2, len(xs))
	lower := make([]math3d.Vec2, len(xs))
	halfT := 0.5 * t
	for i, x := range xs {
		var yt float64
		if x <= xMax {
			yt = halfT * (x / xMax)
		} else {
			yt = halfT * ((1.0 - x) / (1.0 - xMax))
		}
		upper[i] = math3d.Vec2{X: x, Y: yt}
		lower[i] = math3d.Vec2{X: x, Y: -yt}
	}
	sec := buildSection(fmt.Sprintf("Diamond-%.1f%%", t*100), upper, lower)
	sec.LERadius = 0
	return sec, nil
}

func evalClassFunc(psi, n1, n2 float64) float64 {
	if n1 == 0.5 && n2 == 1.0 {
		return math.Sqrt(psi) * (1.0 - psi)
	}
	return math.Pow(psi, n1) * math.Pow(1.0-psi, n2)
}

func evalBernstein(psi float64, weights []float64) float64 {
	order := len(weights) - 1
	if order < 0 {
		return 0
	}
	if order == 0 {
		return weights[0]
	}
	om := 1.0 - psi
	if order < len(pascalTable) {
		var pOm [16]float64
		pOm[0] = 1.0
		for k := 1; k <= order; k++ {
			pOm[k] = pOm[k-1] * om
		}
		row := &pascalTable[order]
		var shape float64
		pPsi := 1.0
		for i, w := range weights {
			shape += w * row[i] * pPsi * pOm[order-i]
			pPsi *= psi
		}
		return shape
	}
	var shape float64
	for i, w := range weights {
		shape += w * binomial(order, i) * math.Pow(psi, float64(i)) * math.Pow(om, float64(order-i))
	}
	return shape
}

// EvalCST evaluates Kulfan's Class-Shape Transformation at psi in [0, 1].
func EvalCST(psi float64, weights []float64, n1, n2, teOffset float64) float64 {
	if psi <= 0 {
		return 0
	}
	if psi >= 1 {
		return teOffset
	}
	return evalClassFunc(psi, n1, n2)*evalBernstein(psi, weights) + psi*teOffset
}

// FromCST constructs an airfoil Section from upper and lower CST Bernstein weights.
func FromCST(id string, upperW, lowerW []float64, n1, n2, teGap float64, nPerSide int) (*Section, error) {
	if len(upperW) == 0 || len(lowerW) == 0 {
		return nil, errors.New("airfoil: empty CST weights")
	}
	if nPerSide < 2 {
		nPerSide = 2
	}
	var xs []float64
	var xBuf [129]float64
	if nPerSide == 65 {
		xs = cosineSpacing65[:]
	} else if nPerSide <= len(xBuf) {
		xs = fillCosineSpacing(xBuf[:nPerSide])
	} else {
		xs = CosineSpacing(nPerSide)
	}
	n := len(xs)
	slab := make([]math3d.Vec2, 4*n-1)
	upper := slab[0:n:n]
	lower := slab[n : 2*n : 2*n]
	pts := slab[2*n : 4*n-1 : 4*n-1]
	halfTE := 0.5 * teGap

	if len(upperW) == len(lowerW) && len(upperW)-1 < len(pascalTable) {
		order := len(upperW) - 1
		row := &pascalTable[order]
		var pOm [16]float64
		pOm[0] = 1.0
		for i, x := range xs {
			if x <= 0 {
				upper[i] = math3d.Vec2{X: x, Y: 0}
				lower[i] = math3d.Vec2{X: x, Y: 0}
				continue
			}
			if x >= 1 {
				upper[i] = math3d.Vec2{X: x, Y: halfTE}
				lower[i] = math3d.Vec2{X: x, Y: -halfTE}
				continue
			}
			class := evalClassFunc(x, n1, n2)
			om := 1.0 - x
			for k := 1; k <= order; k++ {
				pOm[k] = pOm[k-1] * om
			}
			var sU, sL float64
			pPsi := 1.0
			for k := 0; k <= order; k++ {
				b := row[k] * pPsi * pOm[order-k]
				sU += upperW[k] * b
				sL += lowerW[k] * b
				pPsi *= x
			}
			te := x * halfTE
			upper[i] = math3d.Vec2{X: x, Y: class*sU + te}
			lower[i] = math3d.Vec2{X: x, Y: class*sL - te}
		}
	} else {
		for i, x := range xs {
			upper[i] = math3d.Vec2{X: x, Y: EvalCST(x, upperW, n1, n2, halfTE)}
			lower[i] = math3d.Vec2{X: x, Y: EvalCST(x, lowerW, n1, n2, -halfTE)}
		}
	}

	sec := buildSectionInto(id, upper, lower, pts)
	wSlab := make([]float64, len(upperW)+len(lowerW))
	copy(wSlab, upperW)
	copy(wSlab[len(upperW):], lowerW)
	sec.UpperCST = wSlab[0:len(upperW):len(upperW)]
	sec.LowerCST = wSlab[len(upperW) : len(wSlab) : len(wSlab)]
	if n1 == 0.5 && len(upperW) > 0 {
		sec.LERadius = 0.5 * upperW[0] * upperW[0]
	}
	return sec, nil
}

// FitCST fits Kulfan CST Bernstein weights of degree `order` to a surface curve (x in [0,1]).
func FitCST(pts []math3d.Vec2, order int, n1, n2, teOffset float64) ([]float64, error) {
	m := order + 1
	if len(pts) < m {
		return nil, errors.New("airfoil: insufficient points for CST fit")
	}
	// Normal equations (A^T A) w = A^T b
	ata := math3d.NewDenseMat(m, m)
	atb := make([]float64, m)
	basis := make([]float64, m)

	for _, p := range pts {
		psi := p.X
		if psi <= 1e-6 || psi >= 1.0-1e-6 {
			continue
		}
		class := math.Pow(psi, n1) * math.Pow(1.0-psi, n2)
		rhs := p.Y - psi*teOffset
		for i := 0; i < m; i++ {
			basis[i] = class * binomial(order, i) * math.Pow(psi, float64(i)) * math.Pow(1.0-psi, float64(order-i))
		}
		for i := 0; i < m; i++ {
			atb[i] += basis[i] * rhs
			for j := 0; j < m; j++ {
				ata.Set(i, j, ata.At(i, j)+basis[i]*basis[j])
			}
		}
	}
	// Tiny Tikhonov regularization for numerical stability
	for i := 0; i < m; i++ {
		ata.Set(i, i, ata.At(i, i)+1e-12)
	}
	return math3d.SolveLU(ata, atb)
}

// ParseSelig parses a Selig-format .dat airfoil coordinate file (header + TE-upper->LE->TE-lower).
func ParseSelig(r io.Reader) (*Section, error) {
	sc := bufio.NewScanner(r)
	var name string
	var pts []math3d.Vec2
	lineNo := 0
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		lineNo++
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) >= 2 {
			x, errX := strconv.ParseFloat(fields[0], 64)
			y, errY := strconv.ParseFloat(fields[1], 64)
			if errX == nil && errY == nil {
				if math.IsNaN(x) || math.IsInf(x, 0) || math.IsNaN(y) || math.IsInf(y, 0) {
					return nil, errors.New("airfoil: non-finite coordinate in Selig .dat")
				}
				pts = append(pts, math3d.Vec2{X: x, Y: y})
				continue
			}
		}
		if name == "" {
			name = line
		}
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	if len(pts) < 6 {
		return nil, errors.New("airfoil: too few points in Selig .dat")
	}
	// Find leading edge (min X) and split into Upper (LE->TE) and Lower (LE->TE).
	leIdx := 0
	for i := 1; i < len(pts); i++ {
		if pts[i].X < pts[leIdx].X {
			leIdx = i
		}
	}
	// Normalize chord to [0, 1]
	minX := pts[leIdx].X
	maxX := pts[0].X
	for _, p := range pts {
		if p.X > maxX {
			maxX = p.X
		}
	}
	chord := maxX - minX
	if math.IsNaN(chord) || math.IsInf(chord, 0) || chord <= 1e-12 {
		return nil, errors.New("airfoil: invalid or non-finite chord in Selig .dat")
	}
	upper := make([]math3d.Vec2, 0, leIdx+1)
	for i := leIdx; i >= 0; i-- {
		nx, ny := (pts[i].X-minX)/chord, pts[i].Y/chord
		if math.IsNaN(nx) || math.IsInf(nx, 0) || math.IsNaN(ny) || math.IsInf(ny, 0) {
			return nil, errors.New("airfoil: non-finite normalized coordinate in Selig .dat")
		}
		upper = append(upper, math3d.Vec2{X: nx, Y: ny})
	}
	lower := make([]math3d.Vec2, 0, len(pts)-leIdx)
	for i := leIdx; i < len(pts); i++ {
		nx, ny := (pts[i].X-minX)/chord, pts[i].Y/chord
		if math.IsNaN(nx) || math.IsInf(nx, 0) || math.IsNaN(ny) || math.IsInf(ny, 0) {
			return nil, errors.New("airfoil: non-finite normalized coordinate in Selig .dat")
		}
		lower = append(lower, math3d.Vec2{X: nx, Y: ny})
	}
	if name == "" {
		name = "SeligAirfoil"
	}
	return buildSection(name, upper, lower), nil
}

// WriteSelig writes a Section in canonical Selig .dat format.
func (s *Section) WriteSelig(w io.Writer) error {
	if _, err := fmt.Fprintf(w, "%s\n", s.ID); err != nil {
		return err
	}
	for _, p := range s.Points {
		if _, err := fmt.Fprintf(w, " %10.6f %10.6f\n", p.X, p.Y); err != nil {
			return err
		}
	}
	return nil
}

// CamberAt linearly interpolates camber y_c(x) and thickness t(x) at x in [0, 1].
func (s *Section) CamberAt(x float64) (yc, thick float64) {
	yu := interpSurfaceY(s.Upper, x)
	yl := interpSurfaceY(s.Lower, x)
	return 0.5 * (yu + yl), yu - yl
}

func interpSurfaceY(pts []math3d.Vec2, x float64) float64 {
	if len(pts) == 0 {
		return 0
	}
	if x <= pts[0].X {
		return pts[0].Y
	}
	last := len(pts) - 1
	if x >= pts[last].X {
		return pts[last].Y
	}
	for i := 0; i < last; i++ {
		if x >= pts[i].X && x <= pts[i+1].X {
			dx := pts[i+1].X - pts[i].X
			if dx <= 1e-15 {
				return pts[i].Y
			}
			t := (x - pts[i].X) / dx
			return pts[i].Y + t*(pts[i+1].Y-pts[i].Y)
		}
	}
	return pts[last].Y
}

// MaxSeligDatFileBytes caps Selig .dat airfoil files to prevent memory exhaustion (CWE-770).
const MaxSeligDatFileBytes = 4 << 20

// ImportSeligDatFromPath reads a Selig .dat airfoil file, validates it with ParseSelig,
// and embeds the raw .dat text inline in AirfoilSpec.FileRef so saved projects remain portable.
func ImportSeligDatFromPath(path string) (model.AirfoilSpec, error) {
	rawBytes, err := safeio.ReadFileBounded(path, MaxSeligDatFileBytes)
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("read selig .dat %q: %w", path, err)
	}
	rawText := strings.TrimSpace(string(rawBytes))
	if rawText == "" {
		return model.AirfoilSpec{}, fmt.Errorf("selig .dat %q is empty", path)
	}
	sec, err := ParseSelig(strings.NewReader(rawText))
	if err != nil {
		return model.AirfoilSpec{}, fmt.Errorf("parse selig .dat %q: %w", path, err)
	}
	code := strings.TrimSpace(sec.ID)
	if code == "" {
		code = strings.TrimSuffix(filepath.Base(path), filepath.Ext(path))
	}
	return model.AirfoilSpec{
		Type:     "selig",
		Code:     code,
		FileRef:  rawText,
		ThickMax: sec.ThicknessRatio,
	}, nil
}

func buildSection(id string, upper, lower []math3d.Vec2) *Section {
	pts := make([]math3d.Vec2, len(upper)+len(lower)-1)
	return buildSectionInto(id, upper, lower, pts)
}

func buildSectionInto(id string, upper, lower, pts []math3d.Vec2) *Section {
	// Assemble canonical TE-upper -> LE -> TE-lower loop without duplicating LE.
	k := 0
	for i := len(upper) - 1; i >= 0; i-- {
		pts[k] = upper[i]
		k++
	}
	for i := 1; i < len(lower); i++ {
		pts[k] = lower[i]
		k++
	}

	sec := &Section{
		ID:     id,
		Points: pts[:k],
		Upper:  upper,
		Lower:  lower,
		Chord:  1.0,
	}

	// Compute max thickness, max camber, and TE gap using O(N + 101) monotonic cursors.
	uLast := len(upper) - 1
	lLast := len(lower) - 1
	ui, li := 0, 0
	for i := 0; i <= 100; i++ {
		x := float64(i) * 0.01
		var yu, yl float64
		if len(upper) > 0 {
			if x <= upper[0].X {
				yu = upper[0].Y
			} else if x >= upper[uLast].X {
				yu = upper[uLast].Y
			} else {
				for ui < uLast-1 && upper[ui+1].X < x {
					ui++
				}
				dx := upper[ui+1].X - upper[ui].X
				if dx <= 1e-15 {
					yu = upper[ui].Y
				} else {
					yu = upper[ui].Y + ((x-upper[ui].X)/dx)*(upper[ui+1].Y-upper[ui].Y)
				}
			}
		}
		if len(lower) > 0 {
			if x <= lower[0].X {
				yl = lower[0].Y
			} else if x >= lower[lLast].X {
				yl = lower[lLast].Y
			} else {
				for li < lLast-1 && lower[li+1].X < x {
					li++
				}
				dx := lower[li+1].X - lower[li].X
				if dx <= 1e-15 {
					yl = lower[li].Y
				} else {
					yl = lower[li].Y + ((x-lower[li].X)/dx)*(lower[li+1].Y-lower[li].Y)
				}
			}
		}
		yc := 0.5 * (yu + yl)
		th := yu - yl
		if th > sec.ThicknessRatio {
			sec.ThicknessRatio = th
			sec.MaxThickX = x
		}
		if math.Abs(yc) > math.Abs(sec.CamberRatio) {
			sec.CamberRatio = yc
			sec.MaxCamberX = x
		}
	}
	sec.TEGap = math.Abs(upper[uLast].Y - lower[lLast].Y)
	return sec
}

func binomial(n, k int) float64 {
	if k < 0 || k > n {
		return 0
	}
	if k == 0 || k == n {
		return 1
	}
	if k > n-k {
		k = n - k
	}
	res := 1.0
	for i := 1; i <= k; i++ {
		res = res * float64(n-k+i) / float64(i)
	}
	return res
}
