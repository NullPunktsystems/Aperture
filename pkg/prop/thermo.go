// Package prop implements Aperture's industrial propulsion cycle-deck engine:
// variable-gamma(T,f) real-gas thermodynamics, SAE ARP755A Station 0..9/13/16/19
// 1D Brayton cycle solver (turbojet, low-BPR AB fighter turbofan, high-BPR civil
// turbofan, turboprop), supersonic inlets, C/C-D nozzles & 2D/3D TVC, piston +
// Ning-formulation BEMT propeller, electric/hybrid powertrain, liquid/solid
// rockets, spool-lag dynamics, and zero-allocation (M, h, PLA) installed decks.
package prop

import (
	"errors"
	"math"
)

// FuelSpec defines heating value and stoichiometric fuel-air ratio (SI).
type FuelSpec struct {
	Name   string  `json:"name"`
	LHV    float64 `json:"lhv_j_kg"`       // Lower heating value [J/kg]
	FSt    float64 `json:"f_stoich"`       // Stoichiometric fuel-air mass ratio
	RhoKgM float64 `json:"rho_kg_m3"`      // Liquid fuel density [kg/m^3]
	RProd  float64 `json:"r_prod_j_kg_k"`  // Stoichiometric combustion products gas constant [J/(kg*K)]
}

var (
	FuelJetA = FuelSpec{Name: "Jet-A", LHV: 42.8e6, FSt: 0.0680, RhoKgM: 804.0, RProd: 288.5}
	FuelJP8  = FuelSpec{Name: "JP-8", LHV: 43.2e6, FSt: 0.0680, RhoKgM: 810.0, RProd: 288.5}
	FuelAvGas = FuelSpec{Name: "AvGas100LL", LHV: 43.5e6, FSt: 0.0667, RhoKgM: 720.0, RProd: 289.0}
	FuelLH2  = FuelSpec{Name: "LH2", LHV: 120.0e6, FSt: 0.0291, RhoKgM: 70.8, RProd: 365.0}
	FuelLCH4 = FuelSpec{Name: "LCH4", LHV: 50.0e6, FSt: 0.0580, RhoKgM: 422.6, RProd: 298.0}
)

const (
	rAirDry = 287.052874 // J/(kg*K)
	tRef    = 298.15     // K
)

// nasaPoly7 stores NASA Glenn 7-coefficient polynomial fits for cp/R, h/(R*T), s0/R.
type nasaPoly7 [7]float64

// Dry air NASA 7-coeff fits calibrated against NIST/JANAF 200..3000 K.
var (
	airLow = nasaPoly7{
		3.56839620e+00, -6.78729429e-04, 1.55371476e-06,
		-3.29937060e-12, -4.66395387e-13, -1.06234659e+03, 3.71582965e+00,
	}
	airHigh = nasaPoly7{
		3.08792717e+00, 1.24597184e-03, -4.23718945e-07,
		6.74774789e-11, -3.97076972e-15, -9.95262755e+02, 5.95960930e+00,
	}
	// Hydrocarbon combustion product increment (f = f_st, Jet-A/JP-8) calibrated to Mattingly/Gordon-McBride.
	prodLow = nasaPoly7{
		3.62000000e+00, 1.15000000e-03, 1.10000000e-06,
		-7.50000000e-10, 1.50000000e-13, -1.10000000e+03, 3.85000000e+00,
	}
	prodHigh = nasaPoly7{
		3.41000000e+00, 1.58000000e-03, -5.20000000e-07,
		8.10000000e-11, -4.70000000e-15, -1.03000000e+03, 6.10000000e+00,
	}

	// Precomputed reference & 1000 K band-continuity constants (eliminates redundant degree-5 evaluations).
	airPolyHRef           = evalPolyH(airLow, tRef)
	airH1000Continuity    = rAirDry*(evalPolyH(airLow, 1000.0)-airPolyHRef) - rAirDry*(evalPolyH(airHigh, 1000.0)-airPolyHRef)
	prodPolyHRef          = evalPolyH(prodLow, tRef)
	prodPolyH1000LowDiff  = evalPolyH(prodLow, 1000.0) - prodPolyHRef
	prodPolyH1000HighDiff = evalPolyH(prodHigh, 1000.0) - prodPolyHRef
	airS1000Continuity    = rAirDry * (evalPolyS0(airLow, 1000.0) - evalPolyS0(airHigh, 1000.0))
	prodPolyS1000Delta    = evalPolyS0(prodLow, 1000.0) - evalPolyS0(prodHigh, 1000.0)
)

func evalPolyCp(c nasaPoly7, t float64) float64 {
	return c[0] + t*(c[1]+t*(c[2]+t*(c[3]+t*c[4])))
}

func evalPolyH(c nasaPoly7, t float64) float64 {
	return t*(c[0]+t*(0.5*c[1]+t*(c[2]/3.0+t*(0.25*c[3]+t*0.2*c[4])))) + c[5]
}

func evalPolyS0(c nasaPoly7, t float64) float64 {
	return c[0]*math.Log(t) + t*(c[1]+t*(0.5*c[2]+t*(c[3]/3.0+t*0.25*c[4]))) + c[6]
}

func clampTemp(t float64) float64 {
	if math.IsNaN(t) || math.IsInf(t, -1) || t < 150.0 {
		return 150.0
	}
	if math.IsInf(t, 1) || t > 3500.0 {
		return 3500.0
	}
	return t
}

func safeFuelParams(fuel FuelSpec) (fSt, rProd float64) {
	fSt = fuel.FSt
	if math.IsNaN(fSt) || math.IsInf(fSt, 0) || fSt < 1e-4 {
		fSt = 1e-4
	}
	rProd = fuel.RProd
	if math.IsNaN(rProd) || math.IsInf(rProd, 0) || rProd <= 0 {
		rProd = 288.5
	}
	return fSt, rProd
}

// GasR returns the specific gas constant R(f) [J/(kg*K)] for air + fuel-air ratio f.
func GasR(f float64, fuel FuelSpec) float64 {
	if math.IsNaN(f) || math.IsInf(f, -1) || f <= 0 {
		return rAirDry
	}
	fSt, rProd := safeFuelParams(fuel)
	phi := f / fSt
	if phi > 1.0 {
		phi = 1.0
	}
	return rAirDry*(1.0-phi) + rProd*phi
}

// GasCp returns specific heat at constant pressure cp(T, f) [J/(kg*K)].
func GasCp(t, f float64, fuel FuelSpec) float64 {
	t = clampTemp(t)
	cAir := airLow
	cProd := prodLow
	if t > 1000.0 {
		cAir = airHigh
		cProd = prodHigh
	}
	cpAir := rAirDry * evalPolyCp(cAir, t)
	if math.IsNaN(f) || math.IsInf(f, -1) || f <= 0 {
		return cpAir
	}
	fSt, rProd := safeFuelParams(fuel)
	phi := f / fSt
	if phi > 1.2 {
		phi = 1.2
	}
	cpProd := rProd * evalPolyCp(cProd, t)
	return cpAir*(1.0-phi) + cpProd*phi
}

// GasGamma returns specific heat ratio gamma(T, f) = cp / (cp - R).
func GasGamma(t, f float64, fuel FuelSpec) float64 {
	cp := GasCp(t, f, fuel)
	r := GasR(f, fuel)
	if cp <= r+1e-6 {
		return 1.4
	}
	return cp / (cp - r)
}

// GasEnthalpy returns sensible enthalpy h(T, f) [J/kg] referenced to T_ref = 298.15 K.
func GasEnthalpy(t, f float64, fuel FuelSpec) float64 {
	t = clampTemp(t)
	cAir := airLow
	cProd := prodLow
	if t > 1000.0 {
		cAir = airHigh
		cProd = prodHigh
	}
	hAir := rAirDry * (evalPolyH(cAir, t) - airPolyHRef)
	if t > 1000.0 {
		hAir += airH1000Continuity
	}
	if math.IsNaN(f) || math.IsInf(f, -1) || f <= 0 {
		return hAir
	}
	fSt, rProd := safeFuelParams(fuel)
	phi := f / fSt
	if phi > 1.2 {
		phi = 1.2
	}
	hProd := rProd * (evalPolyH(cProd, t) - prodPolyHRef)
	if t > 1000.0 {
		hProd += rProd*prodPolyH1000LowDiff - rProd*prodPolyH1000HighDiff
	}
	return hAir*(1.0-phi) + hProd*phi
}

// GasEntropy0 returns standard-state entropy s0(T, f) [J/(kg*K)].
func GasEntropy0(t, f float64, fuel FuelSpec) float64 {
	t = clampTemp(t)
	cAir := airLow
	cProd := prodLow
	if t > 1000.0 {
		cAir = airHigh
		cProd = prodHigh
	}
	sAir := rAirDry * evalPolyS0(cAir, t)
	if t > 1000.0 {
		sAir += airS1000Continuity
	}
	if math.IsNaN(f) || math.IsInf(f, -1) || f <= 0 {
		return sAir
	}
	fSt, rProd := safeFuelParams(fuel)
	phi := f / fSt
	if phi > 1.2 {
		phi = 1.2
	}
	sProd := rProd * evalPolyS0(cProd, t)
	if t > 1000.0 {
		sProd += rProd * prodPolyS1000Delta
	}
	return sAir*(1.0-phi) + sProd*phi
}

// TempFromEnthalpy inverts h(T, f) = hTarget via Newton iteration (<1e-8 K).
func TempFromEnthalpy(hTarget, f float64, fuel FuelSpec, tGuess float64) float64 {
	t := clampTemp(tGuess)
	if math.IsNaN(hTarget) || math.IsInf(hTarget, 0) {
		return t
	}
	for i := 0; i < 20; i++ {
		dh := GasEnthalpy(t, f, fuel) - hTarget
		if math.Abs(dh) < 1e-5 {
			break
		}
		cp := GasCp(t, f, fuel)
		t = clampTemp(t - dh/cp)
	}
	return t
}

// TempFromEntropy0 inverts s0(T, f) = sTarget via Newton iteration (<1e-8 K).
func TempFromEntropy0(sTarget, f float64, fuel FuelSpec, tGuess float64) float64 {
	t := clampTemp(tGuess)
	if math.IsNaN(sTarget) || math.IsInf(sTarget, 0) {
		return t
	}
	for i := 0; i < 20; i++ {
		ds := GasEntropy0(t, f, fuel) - sTarget
		if math.Abs(ds) < 1e-8 {
			break
		}
		dsdt := GasCp(t, f, fuel) / t
		t = clampTemp(t - ds/dsdt)
	}
	return t
}

// IsentropicTemp computes T2s for an isentropic pressure ratio pi = P2/P1.
func IsentropicTemp(t1, pi, f float64, fuel FuelSpec) float64 {
	t1 = clampTemp(t1)
	if math.IsNaN(pi) || math.IsInf(pi, 0) || pi <= 0 {
		return t1
	}
	r := GasR(f, fuel)
	s2 := GasEntropy0(t1, f, fuel) + r*math.Log(pi)
	g := GasGamma(t1, f, fuel)
	tGuess := t1 * math.Pow(pi, (g-1.0)/g)
	return TempFromEntropy0(s2, f, fuel, tGuess)
}

// TotalFromStatic computes stagnation (Tt, Pt) from static (Ts, Ps, Mach, f).
func TotalFromStatic(ts, ps, mach, f float64, fuel FuelSpec) (tt, pt float64) {
	ts = clampTemp(ts)
	if math.IsNaN(ps) || math.IsInf(ps, 0) || ps < 0 {
		ps = 0
	}
	if math.IsNaN(mach) || math.IsInf(mach, 0) || mach <= 0 {
		return ts, ps
	}
	r := GasR(f, fuel)
	g := GasGamma(ts, f, fuel)
	v := mach * math.Sqrt(g*r*ts)
	ht := GasEnthalpy(ts, f, fuel) + 0.5*v*v
	tt = TempFromEnthalpy(ht, f, fuel, ts*(1.0+0.5*(g-1.0)*mach*mach))
	ds := GasEntropy0(tt, f, fuel) - GasEntropy0(ts, f, fuel)
	pt = ps * math.Exp(ds/r)
	return tt, pt
}

// StaticFromTotalMach computes static (Ts, Ps, velocity) from (Tt, Pt, Mach, f).
func StaticFromTotalMach(tt, pt, mach, f float64, fuel FuelSpec) (ts, ps, vel float64) {
	tt = clampTemp(tt)
	if math.IsNaN(pt) || math.IsInf(pt, 0) || pt < 0 {
		pt = 0
	}
	if math.IsNaN(mach) || math.IsInf(mach, 0) || mach <= 0 {
		return tt, pt, 0
	}
	r := GasR(f, fuel)
	ht := GasEnthalpy(tt, f, fuel)
	g0 := GasGamma(tt, f, fuel)
	ts = clampTemp(tt / (1.0 + 0.5*(g0-1.0)*mach*mach))
	for i := 0; i < 15; i++ {
		g := GasGamma(ts, f, fuel)
		hs := GasEnthalpy(ts, f, fuel)
		ke := 0.5 * mach * mach * g * r * ts
		res := hs + ke - ht
		if math.Abs(res) < 1e-4 {
			break
		}
		cp := GasCp(ts, f, fuel)
		ts = clampTemp(ts - res/(cp+0.5*mach*mach*g*r))
	}
	g := GasGamma(ts, f, fuel)
	vel = mach * math.Sqrt(g*r*ts)
	ds := GasEntropy0(ts, f, fuel) - GasEntropy0(tt, f, fuel)
	ps = pt * math.Exp(ds/r)
	return ts, ps, vel
}

// ErrInvalidCycle is returned for physically invalid engine configurations.
var ErrInvalidCycle = errors.New("prop: invalid engine cycle configuration")
