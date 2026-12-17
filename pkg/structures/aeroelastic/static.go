// Package aeroelastic couples 3D cantilevered swept beam-torsion structural
// flexibility (EI(y), GJ(y), elastic axis x_EA, section CG x_CG) with 3D VLM
// and Theodorsen spanwise strip aerodynamics to compute static aeroelastic trim
// under maneuver load factors, torsional/swept divergence, aileron control
// reversal, and coupled modal bending-torsion V-g / V-f flutter curves.
package aeroelastic

import (
	"context"
	"errors"
	"math"
	"sort"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/linalg"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

const gravAccel = 9.80665

// BeamStation defines structural and aerodynamic properties at one semi-span station y in [0, SpanHalfM].
type BeamStation struct {
	YM                float64 // Semi-span coordinate y [m] (>= 0)
	ChordM            float64 // Streamwise chord c(y) [m]
	EI                float64 // Flapwise bending stiffness EI(y) [N*m^2]
	GJ                float64 // Torsional stiffness GJ(y) [N*m^2]
	XEAChordFrac      float64 // Elastic axis location x_EA / c from LE (default 0.35)
	XACChordFrac      float64 // Aerodynamic center location x_AC / c from LE (default 0.25)
	XCGChordFrac      float64 // Section center of gravity x_CG / c from LE (default 0.43)
	MassPerSpanKgM    float64 // Structural + fuel distributed mass per unit span m(y) [kg/m]
	PolarInertiaEAKgM float64 // Torsional mass moment of inertia about EA per unit span I_theta(y) [kg*m^2/m]
	ClAlpha           float64 // 2D section lift curve slope [1/rad] (default 2*pi)
	Cm0               float64 // Zero-lift pitching moment coefficient about AC
	TwistGeomRad      float64 // Built-in geometric twist [rad]
	AileronWeight     float64 // Outboard aileron span fraction weight in [0..1]
	ClDeltaA          float64 // Section lift derivative wrt aileron deflection [1/rad] (default 2.6)
	CmDeltaA          float64 // Section pitching-moment derivative wrt aileron deflection [1/rad] (< 0, default -0.58)
}

// WingSpec defines a coupled 3D structural + aerodynamic half-wing workbench model.
type WingSpec struct {
	Name                   string
	SpanHalfM              float64 // Wing semi-span b/2 [m]
	SweepEARad             float64 // Elastic-axis sweep angle Lambda [rad] (>0 aft sweep washout, <0 forward sweep)
	AircraftMassKg         float64 // Total aircraft mass M [kg] supported by full wing (both halves)
	RhoKgM3                float64 // Air density [kg/m^3] (default 1.225)
	Mach                   float64 // Subsonic Mach (< 0.85)
	StructuralDampingH     float64 // Modal bending structural damping ratio zeta_h (default 0.01)
	StructuralDampingTheta float64 // Modal torsion structural damping ratio zeta_theta (default 0.01)
	Disable3DVLM           bool    // If true, uses 2D Prandtl-Glauert strip theory instead of 3D VLM AIC
	VLMMesh                *aero.VLMMesh
	Stations               []BeamStation
}

// StaticTrimResult holds coupled aeroelastic deflection, twist, and spanwise load redistribution.
type StaticTrimResult struct {
	LoadFactorN              float64
	DynamicPressurePa        float64
	AirspeedMS               float64
	TrimAlphaRad             float64
	RigidTrimAlphaRad        float64
	Y                        []float64
	DeflectionWM             []float64 // Upward bending deflection w(y) [m]
	BendingSlopeRad          []float64 // Structural bending slope dw/ds [rad]
	StructuralTwistPhiRad    []float64 // Torsional twist about swept EA phi(y) [rad]
	ElasticTwistThetaRad     []float64 // Streamwise elastic incidence shift theta(y) [rad]
	LiftPerMNm1              []float64 // Coupled aeroelastic lift per unit span [N/m]
	RigidLiftPerMNm1         []float64 // Rigid-wing lift per unit span at same total lift [N/m]
	ShearN                   []float64 // Spanwise internal vertical shear V(y) [N]
	BendingMomentNm          []float64 // Spanwise internal bending moment M(y) [N*m]
	TorsionMomentNm          []float64 // Spanwise internal torque about EA T(y) [N*m]
	TipDeflectionM           float64
	TipTwistRad              float64
	RootBendingMomentNm      float64
	RigidRootBendingMomentNm float64
	QDivergencePa            float64
	VDivergenceMS            float64
}

// ReversalSample records elastic roll-control effectiveness at one airspeed / dynamic pressure.
type ReversalSample struct {
	DynamicPressurePa  float64
	AirspeedMS         float64
	EffectivenessRatio float64 // Cl_da_elastic(q) / Cl_da_rigid (1 at q=0, 0 at reversal, <0 reversed)
	ClDeltaElastic     float64
	ClDeltaRigid       float64
}

// ReversalResult summarizes aileron reversal dynamic pressure, airspeed, and effectiveness decay curve.
type ReversalResult struct {
	FoundReversal     bool
	QReversalPa       float64
	VReversalMS       float64
	QDivergenceAntiPa float64
	VDivergenceAntiMS float64
	ClDeltaRigid      float64
	Curve             []ReversalSample
}

// Workbench caches precomputed 3D structural flexibility matrices, 3D VLM
// symmetric/antisymmetric aerodynamic influence matrices, and divergence limits.
type Workbench struct {
	spec     WingSpec
	m        int
	st       []BeamStation
	dy       []float64
	sArc     []float64
	ds       []float64
	sRefFull float64
	bRefFull float64
	cosSweep float64
	sinSweep float64

	fWW []float64 // M x M bending deflection flexibility [m/N]
	fSW []float64 // M x M bending slope flexibility [rad/N]
	fTT []float64 // M x M torsion flexibility [rad/(N*m)]

	cSym   []float64 // M x M right-wing symmetric d(Cl_i)/d(alpha_j)
	cAnti  []float64 // M x M right-wing antisymmetric d(Cl_i)/d(alpha_j)
	kLSym  []float64 // M x M S_i * C_sym[i,j] [m^2]
	kLAnti []float64 // M x M S_i * C_anti[i,j] [m^2]
	gSym   []float64 // M x M symmetric aeroelastic feedback operator [1/Pa]
	gAnti  []float64 // M x M antisymmetric aeroelastic feedback operator [1/Pa]

	qDivSym  float64
	vDivSym  float64
	qDivAnti float64
	vDivAnti float64
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func finiteOr(v, fallback float64) float64 {
	if isFinite(v) {
		return v
	}
	return fallback
}

// StationsFromWingbox converts sized single-cell WingboxStationSpec sections
// into BeamStation distributions using closed-cell Bredt-Batho torsional stiffness GJ
// and skin+spar bending stiffness EI.
func StationsFromWingbox(boxes []structures.WingboxStationSpec, chords []float64, xEAFrac, xCGFrac float64) []BeamStation {
	n := len(boxes)
	if n == 0 {
		return nil
	}
	if !isFinite(xEAFrac) || xEAFrac <= 0 || xEAFrac >= 1 {
		xEAFrac = 0.35
	}
	if !isFinite(xCGFrac) || xCGFrac <= 0 || xCGFrac >= 1 {
		xCGFrac = 0.44
	}
	out := make([]BeamStation, n)
	for i, bx := range boxes {
		mat := bx.Material
		if !isFinite(mat.EModPa) || mat.EModPa <= 0 {
			mat = structures.MatAl7075T6
		}
		if !isFinite(mat.GModPa) || mat.GModPa <= 0 {
			nu := finiteOr(mat.Nu, 0.33)
			mat.GModPa = mat.EModPa / (2.0 * (1.0 + nu))
		}
		rhoMat := finiteOr(mat.RhoKgM3, 2810)
		if rhoMat <= 0 {
			rhoMat = 2810
		}

		w := math.Max(0.05, finiteOr(bx.BoxWidthM, 0.4))
		h := math.Max(0.02, finiteOr(bx.BoxHeightM, 0.12))
		tu := math.Max(0.0008, finiteOr(bx.SkinUpperM, 0.002))
		tl := math.Max(0.0008, finiteOr(bx.SkinLowerM, 0.002))
		twf := math.Max(0.001, finiteOr(bx.SparWebFrontM, 0.0025))
		twr := math.Max(0.001, finiteOr(bx.SparWebRearM, 0.0025))
		sa := math.Max(0, finiteOr(bx.StringerArea, 0))

		aUp := w*tu + sa
		aLo := w*tl + sa
		iyy := (aUp+aLo)*(0.5*h)*(0.5*h) + (twf+twr)*h*h*h/12.0
		ei := mat.EModPa * math.Max(1e-12, iyy)

		// Closed-cell Bredt-Batho torsional constant J = 4*A_cell^2 / oint(ds/t)
		aCell := w * h
		oint := w/tu + w/tl + h/twf + h/twr
		jTors := 4.0 * aCell * aCell / math.Max(1e-9, oint)
		gj := mat.GModPa * jTors

		c := w / 0.45
		if i < len(chords) && isFinite(chords[i]) && chords[i] > 0.05 {
			c = chords[i]
		}
		massPerM := math.Max(4.0, 1.35*(aUp+aLo+h*(twf+twr))*rhoMat)
		rGy := 0.24 * c
		dCG := (xCGFrac - xEAFrac) * c
		iPolar := massPerM * (rGy*rGy + dCG*dCG)

		ailW := 0.0
		if i >= (2*n)/3 {
			ailW = 1.0
		}
		out[i] = BeamStation{
			YM:                math.Max(0, finiteOr(bx.Y, 0)),
			ChordM:            c,
			EI:                ei,
			GJ:                gj,
			XEAChordFrac:      xEAFrac,
			XACChordFrac:      0.25,
			XCGChordFrac:      xCGFrac,
			MassPerSpanKgM:    massPerM,
			PolarInertiaEAKgM: iPolar,
			ClAlpha:           2.0 * math.Pi,
			AileronWeight:     ailW,
			ClDeltaA:          2.6,
			CmDeltaA:          -0.58,
		}
	}
	return out
}

// NewWorkbench validates spec, assembles structural beam-torsion flexibility
// matrices and 3D VLM symmetric/antisymmetric influence matrices, and computes
// symmetric and antisymmetric divergence boundaries.
func NewWorkbench(ctx context.Context, spec WingSpec) (*Workbench, error) {
	if !isFinite(spec.SpanHalfM) || spec.SpanHalfM <= 0.05 {
		return nil, errors.New("aeroelastic: SpanHalfM must be finite and > 0.05 m")
	}
	if len(spec.Stations) < 3 {
		return nil, errors.New("aeroelastic: at least 3 spanwise BeamStations are required")
	}
	if !isFinite(spec.SweepEARad) || math.Abs(spec.SweepEARad) >= 1.25 {
		return nil, errors.New("aeroelastic: SweepEARad must lie in (-1.25, +1.25) rad")
	}
	rho := finiteOr(spec.RhoKgM3, 1.225)
	if rho <= 0 {
		rho = 1.225
	}
	spec.RhoKgM3 = rho
	mach := math.Max(0, math.Min(0.85, finiteOr(spec.Mach, 0)))
	spec.Mach = mach
	betaPG := math.Sqrt(1.0 - mach*mach)
	if !isFinite(spec.AircraftMassKg) || spec.AircraftMassKg <= 0 {
		spec.AircraftMassKg = 1500.0
	}

	st := make([]BeamStation, len(spec.Stations))
	copy(st, spec.Stations)
	sort.Slice(st, func(i, j int) bool { return st[i].YM < st[j].YM })

	m := len(st)
	for i := range st {
		s := &st[i]
		if !isFinite(s.YM) || s.YM < 0 || s.YM > spec.SpanHalfM+1e-6 {
			return nil, errors.New("aeroelastic: station YM outside [0, SpanHalfM]")
		}
		if !isFinite(s.ChordM) || s.ChordM <= 0.02 {
			return nil, errors.New("aeroelastic: station ChordM must be > 0.02 m")
		}
		if !isFinite(s.EI) || s.EI <= 1.0 || !isFinite(s.GJ) || s.GJ <= 1.0 {
			return nil, errors.New("aeroelastic: station EI and GJ must be positive and finite")
		}
		if !isFinite(s.XEAChordFrac) || s.XEAChordFrac <= 0 {
			s.XEAChordFrac = 0.35
		}
		if !isFinite(s.XACChordFrac) || s.XACChordFrac <= 0 {
			s.XACChordFrac = 0.25
		}
		if !isFinite(s.XCGChordFrac) || s.XCGChordFrac <= 0 {
			s.XCGChordFrac = 0.43
		}
		if !isFinite(s.MassPerSpanKgM) || s.MassPerSpanKgM <= 0 {
			s.MassPerSpanKgM = 20.0
		}
		if !isFinite(s.PolarInertiaEAKgM) || s.PolarInertiaEAKgM <= 0 {
			rGy := 0.24 * s.ChordM
			dCG := (s.XCGChordFrac - s.XEAChordFrac) * s.ChordM
			s.PolarInertiaEAKgM = s.MassPerSpanKgM * (rGy*rGy + dCG*dCG)
		}
		if !isFinite(s.ClAlpha) || s.ClAlpha <= 0.5 {
			s.ClAlpha = 2.0 * math.Pi / betaPG
		}
		if !isFinite(s.ClDeltaA) || s.ClDeltaA == 0 {
			s.ClDeltaA = 0.42 * s.ClAlpha
		}
		if !isFinite(s.CmDeltaA) || s.CmDeltaA == 0 {
			s.CmDeltaA = -0.58
		}
		s.AileronWeight = math.Max(0, math.Min(1, finiteOr(s.AileronWeight, 0)))
		s.Cm0 = finiteOr(s.Cm0, 0)
		s.TwistGeomRad = finiteOr(s.TwistGeomRad, 0)
	}

	// Compute cell widths dy_i partitioning [0, SpanHalfM].
	dy := make([]float64, m)
	edges := make([]float64, m+1)
	edges[0] = 0
	for i := 0; i < m-1; i++ {
		edges[i+1] = 0.5 * (st[i].YM + st[i+1].YM)
	}
	edges[m] = spec.SpanHalfM
	var halfArea float64
	for i := 0; i < m; i++ {
		dy[i] = math.Max(1e-4, edges[i+1]-edges[i])
		halfArea += st[i].ChordM * dy[i]
	}

	cosL := math.Cos(spec.SweepEARad)
	sinL := math.Sin(spec.SweepEARad)
	sArc := make([]float64, m)
	ds := make([]float64, m)
	sEdges := make([]float64, m+1)
	for i := 0; i <= m; i++ {
		sEdges[i] = edges[i] / cosL
	}
	for i := 0; i < m; i++ {
		sArc[i] = st[i].YM / cosL
		ds[i] = dy[i] / cosL
	}

	// Assemble exact piecewise Euler-Bernoulli bending & Saint-Venant torsion flexibility matrices.
	fWW := make([]float64, m*m)
	fSW := make([]float64, m*m)
	fTT := make([]float64, m*m)
	for i := 0; i < m; i++ {
		si := sArc[i]
		for j := 0; j < m; j++ {
			sj := sArc[j]
			sLim := math.Min(si, sj)
			if sLim <= 1e-9 {
				continue
			}
			var iWW, iSW, iTT float64
			for k := 0; k < m; k++ {
				a := sEdges[k]
				if a >= sLim {
					break
				}
				b := math.Min(sEdges[k+1], sLim)
				h := b - a
				if h <= 1e-12 {
					continue
				}
				// 3-point Simpson quadrature on [a, b] with constant 1/EI_k, 1/GJ_k
				mid := 0.5 * (a + b)
				invEI := 1.0 / st[k].EI
				invGJ := 1.0 / st[k].GJ
				iTT += h * invGJ
				iSW += (h / 6.0) * ((sj - a) + 4.0*(sj-mid) + (sj - b)) * invEI
				iWW += (h / 6.0) * ((si-a)*(sj-a) + 4.0*(si-mid)*(sj-mid) + (si-b)*(sj-b)) * invEI
			}
			fWW[i*m+j] = iWW
			fSW[i*m+j] = iSW
			fTT[i*m+j] = iTT
		}
	}

	// Build aerodynamic strip influence matrices C_sym, C_anti (3D VLM or 2D strip).
	cSym, cAnti, err := buildAeroInfluence(ctx, spec, st, edges, betaPG)
	if err != nil {
		return nil, err
	}

	kLSym := make([]float64, m*m)
	kLAnti := make([]float64, m*m)
	for i := 0; i < m; i++ {
		areaI := st[i].ChordM * dy[i]
		for j := 0; j < m; j++ {
			kLSym[i*m+j] = areaI * cSym[i*m+j]
			kLAnti[i*m+j] = areaI * cAnti[i*m+j]
		}
	}

	// Assemble aeroelastic feedback operators G_sym and G_anti:
	// theta_i = sum_k [ cos^2(Lambda)*F_tt[i,k]*e_k - sin(Lambda)*F_sw[i,k] ] * (q * sum_j K_L[k,j] * alpha_j)
	buildG := func(kL []float64) []float64 {
		g := make([]float64, m*m)
		for i := 0; i < m; i++ {
			for k := 0; k < m; k++ {
				eAeroK := (st[k].XEAChordFrac - st[k].XACChordFrac) * st[k].ChordM
				structCoupling := cosL*cosL*fTT[i*m+k]*eAeroK - sinL*fSW[i*m+k]
				if structCoupling == 0 {
					continue
				}
				for j := 0; j < m; j++ {
					g[i*m+j] += structCoupling * kL[k*m+j]
				}
			}
		}
		return g
	}
	gSym := buildG(kLSym)
	gAnti := buildG(kLAnti)

	qDivS, vDivS := dominantDivergenceLimit(m, gSym, rho)
	qDivA, vDivA := dominantDivergenceLimit(m, gAnti, rho)

	return &Workbench{
		spec:     spec,
		m:        m,
		st:       st,
		dy:       dy,
		sArc:     sArc,
		ds:       ds,
		sRefFull: 2.0 * halfArea,
		bRefFull: 2.0 * spec.SpanHalfM,
		cosSweep: cosL,
		sinSweep: sinL,
		fWW:      fWW,
		fSW:      fSW,
		fTT:      fTT,
		cSym:     cSym,
		cAnti:    cAnti,
		kLSym:    kLSym,
		kLAnti:   kLAnti,
		gSym:     gSym,
		gAnti:    gAnti,
		qDivSym:  qDivS,
		vDivSym:  vDivS,
		qDivAnti: qDivA,
		vDivAnti: vDivA,
	}, nil
}

// Divergence returns the symmetric static torsional/swept-bending divergence
// dynamic pressure [Pa] and Equivalent/True Airspeed [m/s] (+Inf if divergence-free).
func (w *Workbench) Divergence() (qDivPa, vDivMS float64) {
	return w.qDivSym, w.vDivSym
}

// SolveStaticTrim computes coupled 3D static aeroelastic deflection w(y),
// elastic twist theta(y), trim angle of attack, and internal shear/bending/torsion
// loads at maneuver load factor n and dynamic pressure qPa [Pa].
func (w *Workbench) SolveStaticTrim(loadFactorN, qPa float64) (*StaticTrimResult, error) {
	if w == nil {
		return nil, errors.New("aeroelastic: nil Workbench")
	}
	if !isFinite(loadFactorN) || !isFinite(qPa) || qPa <= 0 {
		return nil, errors.New("aeroelastic: loadFactorN must be finite and qPa > 0")
	}
	if !math.IsInf(w.qDivSym, 1) && qPa >= 0.995*w.qDivSym {
		return nil, errors.New("aeroelastic: dynamic pressure reaches or exceeds static divergence boundary")
	}

	m := w.m
	cosL, sinL := w.cosSweep, w.sinSweep
	vMS := math.Sqrt(2.0 * qPa / w.spec.RhoKgM3)
	halfLiftReqN := 0.5 * loadFactorN * w.spec.AircraftMassKg * gravAccel

	// 1. Rigid baseline trim at identical required total lift.
	var rigidUnitLift, rigidBaseLift float64
	for i := 0; i < m; i++ {
		var rowUnit, rowGeom float64
		for j := 0; j < m; j++ {
			kij := w.kLSym[i*m+j]
			rowUnit += kij
			rowGeom += kij * w.st[j].TwistGeomRad
		}
		rigidUnitLift += qPa * rowUnit
		rigidBaseLift += qPa * rowGeom
	}
	if math.Abs(rigidUnitLift) < 1e-9 {
		return nil, errors.New("aeroelastic: degenerate zero-lift aerodynamic matrix")
	}
	alphaRigid := (halfLiftReqN - rigidBaseLift) / rigidUnitLift
	rigidLiftPerM := make([]float64, m)
	var rigidRootBM float64
	for i := 0; i < m; i++ {
		var li float64
		for j := 0; j < m; j++ {
			li += qPa * w.kLSym[i*m+j] * (alphaRigid + w.st[j].TwistGeomRad)
		}
		rigidLiftPerM[i] = li / w.dy[i]
		rigidRootBM += li * w.sArc[i]
	}

	// 2. Assemble (I - q * G_sym) for coupled elastic equilibrium.
	sys := make([]float64, m*m)
	for i := 0; i < m; i++ {
		for j := 0; j < m; j++ {
			val := -qPa * w.gSym[i*m+j]
			if i == j {
				val += 1.0
			}
			sys[i*m+j] = val
		}
	}
	lu, err := linalg.FactorLUInPlace(m, sys)
	if err != nil {
		return nil, err
	}

	// Fixed streamwise twist source (from built-in twist, Cm0, and inertial mass relief).
	wInert := make([]float64, m)
	tFixed := make([]float64, m)
	for k := 0; k < m; k++ {
		sk := &w.st[k]
		wk := loadFactorN * sk.MassPerSpanKgM * gravAccel * w.dy[k]
		wInert[k] = wk
		areaK := sk.ChordM * w.dy[k]
		tCm0 := qPa * areaK * sk.ChordM * sk.Cm0 * cosL
		// Upward force -wk at x_CG produces torque (x_EA - x_CG)*c*(-wk) = +(x_CG - x_EA)*c*wk about EA.
		tInert := (sk.XCGChordFrac - sk.XEAChordFrac) * sk.ChordM * wk * cosL
		tFixed[k] = tCm0 + tInert
	}

	rhsFixed := make([]float64, m)
	rhsUnitAlpha := make([]float64, m)
	for i := 0; i < m; i++ {
		var tf, gGeom, gOne float64
		for k := 0; k < m; k++ {
			// Inertial downward force -wInert[k] induces upward bending slope -F_sw*wInert,
			// shifting streamwise twist by -sin(Lambda)*(-F_sw*wInert) = +sin(Lambda)*F_sw*wInert.
			tf += cosL*w.fTT[i*m+k]*tFixed[k] + sinL*w.fSW[i*m+k]*wInert[k]
			gGeom += qPa * w.gSym[i*m+k] * w.st[k].TwistGeomRad
			gOne += qPa * w.gSym[i*m+k]
		}
		rhsFixed[i] = tf + gGeom
		rhsUnitAlpha[i] = gOne
	}

	thetaBase := make([]float64, m)
	thetaPerAlpha := make([]float64, m)
	lu.SolveInto(rhsFixed, thetaBase)
	lu.SolveInto(rhsUnitAlpha, thetaPerAlpha)

	var liftBase, liftPerAlpha float64
	for i := 0; i < m; i++ {
		for j := 0; j < m; j++ {
			kij := qPa * w.kLSym[i*m+j]
			liftBase += kij * (w.st[j].TwistGeomRad + thetaBase[j])
			liftPerAlpha += kij * (1.0 + thetaPerAlpha[j])
		}
	}
	if math.Abs(liftPerAlpha) < 1e-9 {
		return nil, errors.New("aeroelastic: zero coupled lift slope near divergence/reversal")
	}
	alphaTrim := (halfLiftReqN - liftBase) / liftPerAlpha

	theta := make([]float64, m)
	liftSt := make([]float64, m)
	liftPerM := make([]float64, m)
	fzNet := make([]float64, m)
	torqSt := make([]float64, m)
	for i := 0; i < m; i++ {
		theta[i] = thetaBase[i] + alphaTrim*thetaPerAlpha[i]
	}
	for i := 0; i < m; i++ {
		var li float64
		for j := 0; j < m; j++ {
			li += qPa * w.kLSym[i*m+j] * (alphaTrim + w.st[j].TwistGeomRad + theta[j])
		}
		liftSt[i] = li
		liftPerM[i] = li / w.dy[i]
		fzNet[i] = li - wInert[i]
		eAero := (w.st[i].XEAChordFrac - w.st[i].XACChordFrac) * w.st[i].ChordM
		torqSt[i] = tFixed[i] + eAero*cosL*li
	}

	yOut := make([]float64, m)
	deflW := make([]float64, m)
	slope := make([]float64, m)
	phi := make([]float64, m)
	shear := make([]float64, m)
	bm := make([]float64, m)
	tm := make([]float64, m)

	for i := 0; i < m; i++ {
		yOut[i] = w.st[i].YM
		var wi, si, pi float64
		for j := 0; j < m; j++ {
			wi += w.fWW[i*m+j] * fzNet[j]
			si += w.fSW[i*m+j] * fzNet[j]
			pi += w.fTT[i*m+j] * torqSt[j]
		}
		deflW[i] = wi
		slope[i] = si
		phi[i] = pi

		var vSum, mSum, tSum float64
		for j := i; j < m; j++ {
			vSum += fzNet[j]
			mSum += fzNet[j] * (w.sArc[j] - w.sArc[i])
			tSum += torqSt[j]
		}
		shear[i] = vSum
		bm[i] = mSum
		tm[i] = tSum
	}

	var rootBM float64
	for j := 0; j < m; j++ {
		rootBM += liftSt[j] * w.sArc[j]
	}

	return &StaticTrimResult{
		LoadFactorN:              loadFactorN,
		DynamicPressurePa:        qPa,
		AirspeedMS:               vMS,
		TrimAlphaRad:             alphaTrim,
		RigidTrimAlphaRad:        alphaRigid,
		Y:                        yOut,
		DeflectionWM:             deflW,
		BendingSlopeRad:          slope,
		StructuralTwistPhiRad:    phi,
		ElasticTwistThetaRad:     theta,
		LiftPerMNm1:              liftPerM,
		RigidLiftPerMNm1:         rigidLiftPerM,
		ShearN:                   shear,
		BendingMomentNm:          bm,
		TorsionMomentNm:          tm,
		TipDeflectionM:           deflW[m-1],
		TipTwistRad:              theta[m-1],
		RootBendingMomentNm:      rootBM,
		RigidRootBendingMomentNm: rigidRootBM,
		QDivergencePa:            w.qDivSym,
		VDivergenceMS:            w.vDivSym,
	}, nil
}
