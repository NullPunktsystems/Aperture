// Package thermal implements Aperture's Supersonic / High-Mach Thermal-Structural
// Coupling solver (Ansys Mechanical + Fluent parity):
//   - Stagnation & Eckert laminar/turbulent recovery temperature T_r(M, h)
//   - Eckert reference-temperature Stanton number & Reynolds analogy convective h_c
//   - Fay-Riddell / Sutton-Graves stagnation-point convective h_c for nose & leading edges
//   - Newton-Raphson radiative equilibrium skin temperature T_eq across NoseRadome,
//     LeadingEdge, WingSkin, and TailSkin
//   - Transient 1D thermal soak across Mach-altitude mission profiles
//   - Constrained thermal expansion stress sigma_th = E * alpha_CTE * DeltaT and
//     material temperature-limit Margin of Safety across Al 7075-T6, CFRP IM7/8552,
//     Ti-6Al-4V, Inconel 718, and C/SiC CMC.
package thermal

import (
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

const (
	// StefanBoltzmann is the Stefan-Boltzmann constant [W/(m^2*K^4)].
	StefanBoltzmann = 5.670374419e-8
	// AirCp is dry air specific heat at constant pressure [J/(kg*K)].
	AirCp = 1004.5
	// AirPrandtl is dry air Prandtl number.
	AirPrandtl = 0.71
	// RefAmbientK is standard reference manufacturing temperature [K] (20 C).
	RefAmbientK = 293.15
)

// FlowRegime selects laminar or turbulent boundary-layer recovery and skin-friction correlations.
type FlowRegime string

const (
	RegimeLaminar   FlowRegime = "laminar"
	RegimeTurbulent FlowRegime = "turbulent"
	RegimeAuto      FlowRegime = "auto" // Transition at Re_x = 5e5
)

// ZoneKind identifies an airframe thermal zone.
type ZoneKind string

const (
	ZoneNoseRadome  ZoneKind = "nose_radome"
	ZoneLeadingEdge ZoneKind = "leading_edge"
	ZoneWingSkin    ZoneKind = "wing_skin"
	ZoneTailSkin    ZoneKind = "tail_skin"
)

// ThermalStatus classifies material thermal limit compliance.
type ThermalStatus string

const (
	StatusPass    ThermalStatus = "PASS"
	StatusCaution ThermalStatus = "CAUTION" // Within 10% of temperature limit or MoS < 0.15
	StatusFail    ThermalStatus = "FAIL"    // Exceeds material T_max or yield stress
)

// ThermalMaterial defines thermomechanical properties and temperature limits (SI).
type ThermalMaterial struct {
	Name          string  `json:"name"`
	MaxTempK      float64 `json:"max_temp_k"`      // Continuous service temperature limit [K]
	EModPa        float64 `json:"e_mod_pa"`        // Young's modulus [Pa]
	AlphaCTE      float64 `json:"alpha_cte_per_k"` // Linear coefficient of thermal expansion [1/K]
	SigmaYieldPa  float64 `json:"sigma_yield_pa"`  // Yield / allowable stress [Pa]
	DensityKgM3   float64 `json:"density_kg_m3"`   // Material density [kg/m^3]
	SpecificHeatJ float64 `json:"cp_j_kg_k"`       // Specific heat capacity [J/(kg*K)]
	Emissivity    float64 `json:"emissivity"`      // Default surface radiative emissivity [0..1]
}

// Standard aerospace thermal-structural material catalog.
var (
	MatAl7075T6 = ThermalMaterial{
		Name: "Al 7075-T6", MaxTempK: 420.0, EModPa: 71.7e9, AlphaCTE: 23.6e-6,
		SigmaYieldPa: 503e6, DensityKgM3: 2810.0, SpecificHeatJ: 960.0, Emissivity: 0.75,
	}
	MatCFRPIM7 = ThermalMaterial{
		Name: "CFRP IM7/8552", MaxTempK: 450.0, EModPa: 65.0e9, AlphaCTE: 2.0e-6,
		SigmaYieldPa: 620e6, DensityKgM3: 1580.0, SpecificHeatJ: 900.0, Emissivity: 0.85,
	}
	MatTi6Al4V = ThermalMaterial{
		Name: "Ti-6Al-4V", MaxTempK: 750.0, EModPa: 113.8e9, AlphaCTE: 8.6e-6,
		SigmaYieldPa: 880e6, DensityKgM3: 4430.0, SpecificHeatJ: 526.0, Emissivity: 0.65,
	}
	MatInconel718 = ThermalMaterial{
		Name: "Inconel 718", MaxTempK: 980.0, EModPa: 200.0e9, AlphaCTE: 13.0e-6,
		SigmaYieldPa: 1035e6, DensityKgM3: 8190.0, SpecificHeatJ: 435.0, Emissivity: 0.70,
	}
	MatCSiCCMC = ThermalMaterial{
		Name: "C/SiC CMC", MaxTempK: 1850.0, EModPa: 90.0e9, AlphaCTE: 3.5e-6,
		SigmaYieldPa: 300e6, DensityKgM3: 2100.0, SpecificHeatJ: 1100.0, Emissivity: 0.85,
	}
)

// AllMaterials returns the 5 built-in aerospace thermal-structural materials ordered by MaxTempK.
func AllMaterials() []ThermalMaterial {
	return []ThermalMaterial{MatAl7075T6, MatCFRPIM7, MatTi6Al4V, MatInconel718, MatCSiCCMC}
}

// ZoneSpec defines geometry and material for one thermal evaluation zone.
type ZoneSpec struct {
	Kind           ZoneKind        `json:"kind"`
	Name           string          `json:"name"`
	CharLengthM    float64         `json:"char_length_m"`    // Distance x from leading edge [m] (for skin zones)
	NoseRadiusM    float64         `json:"nose_radius_m"`    // Stagnation radius R_n [m] (for nose/LE zones)
	SweepRad       float64         `json:"sweep_rad"`        // Leading-edge sweep [rad] (reduces LE stagnation heating by cos^1.2)
	SkinThickM     float64         `json:"skin_thick_m"`     // Skin gauge for transient thermal soak [m]
	Emissivity     float64         `json:"emissivity"`       // Optional override (<= 0 uses Material.Emissivity)
	Regime         FlowRegime      `json:"regime"`           // Laminar, turbulent, or auto
	RestraintFrac  float64         `json:"restraint_frac"`   // Thermal expansion restraint factor in (0, 1] (default 0.5 for wing skin, 1.0 fully constrained)
	Material       ThermalMaterial `json:"material"`
}

// DefaultAirframeZones returns standard supersonic fighter/transport thermal zones
// (NoseRadome, LeadingEdge, WingSkin, TailSkin) using the specified material.
func DefaultAirframeZones(mat ThermalMaterial) []ZoneSpec {
	return []ZoneSpec{
		{Kind: ZoneNoseRadome, Name: "Nose Radome", NoseRadiusM: 0.08, SkinThickM: 0.004, Regime: RegimeLaminar, RestraintFrac: 0.5, Material: mat},
		{Kind: ZoneLeadingEdge, Name: "Wing Leading Edge", NoseRadiusM: 0.025, SweepRad: 35.0 * math.Pi / 180.0, SkinThickM: 0.0035, Regime: RegimeLaminar, RestraintFrac: 0.6, Material: mat},
		{Kind: ZoneWingSkin, Name: "Wing Box Skin", CharLengthM: 1.5, SkinThickM: 0.0025, Regime: RegimeTurbulent, RestraintFrac: 0.5, Material: mat},
		{Kind: ZoneTailSkin, Name: "Tail / Stabilizer Skin", CharLengthM: 0.9, SkinThickM: 0.0020, Regime: RegimeTurbulent, RestraintFrac: 0.5, Material: mat},
	}
}

// FlightCondition defines one steady Mach-altitude point.
type FlightCondition struct {
	Mach      float64
	AltitudeM float64
	DeltaTK   float64 // Optional ISA temperature offset [K]
}

// MaterialAssessment evaluates temperature-limit MoS and thermal stress for one material at skinTempK.
type MaterialAssessment struct {
	MaterialName   string        `json:"material_name"`
	MaxTempK       float64       `json:"max_temp_k"`
	SkinTempK      float64       `json:"skin_temp_k"`
	DeltaTRefK     float64       `json:"delta_t_ref_k"`
	ThermalStressPa float64      `json:"thermal_stress_pa"` // sigma_th = k_r * E * alpha_CTE * |DeltaT|
	MoSTemp        float64       `json:"mos_temp"`          // (T_max - T_ref) / max(T_skin - T_ref, 1) - 1, or (T_max/T_skin - 1)
	TempMarginK    float64       `json:"temp_margin_k"`     // T_max - T_skin [K]
	MoSStress      float64       `json:"mos_stress"`        // SigmaYield / max(sigma_th, 1) - 1
	Status         ThermalStatus `json:"status"`
}

// ZoneResult holds steady radiative-equilibrium thermal-structural outputs for one zone.
type ZoneResult struct {
	Zone            ZoneSpec             `json:"zone"`
	TInfK           float64              `json:"t_inf_k"`
	TStagK          float64              `json:"t_stag_k"`
	TRecoveryK      float64              `json:"t_recovery_k"`
	TEquilibriumK   float64              `json:"t_equilibrium_k"`
	TReferenceK     float64              `json:"t_reference_k"`
	ConvectiveHC    float64              `json:"convective_hc_w_m2k"`
	StantonNumber   float64              `json:"stanton_number"`
	ReynoldsRef     float64              `json:"reynolds_ref"`
	HeatFluxEqWM2   float64              `json:"heat_flux_eq_w_m2"` // Radiated = convected at T_eq
	PrimaryMat      MaterialAssessment   `json:"primary_material"`
	MaterialCatalog []MaterialAssessment `json:"material_catalog"`
}

// StagnationTemp returns exact isentropic stagnation temperature T0 = T_inf * (1 + (gamma-1)/2 * M^2).
func StagnationTemp(tInfK, mach float64) float64 {
	return tInfK * (1.0 + 0.5*(atmo.Gamma-1.0)*mach*mach)
}

// RecoveryTemp returns adiabatic wall recovery temperature T_r = T_inf * (1 + r * (gamma-1)/2 * M^2)
// where r = Pr^(1/2) (laminar) or Pr^(1/3) (turbulent).
func RecoveryTemp(tInfK, mach float64, turbulent bool) float64 {
	r := math.Sqrt(AirPrandtl)
	if turbulent {
		r = math.Cbrt(AirPrandtl)
	}
	return tInfK * (1.0 + r*0.5*(atmo.Gamma-1.0)*mach*mach)
}

// EckertRefTemp returns Eckert's reference temperature T* = T_inf + 0.50*(T_w - T_inf) + 0.22*(T_r - T_inf).
func EckertRefTemp(tInfK, tWallK, tRecK float64) float64 {
	tStar := tInfK + 0.50*(tWallK-tInfK) + 0.22*(tRecK-tInfK)
	if tStar < 50.0 {
		tStar = 50.0
	}
	return tStar
}

// computeConvectiveHC evaluates local convective heat transfer coefficient h_c [W/(m^2*K)],
// Stanton number St, Eckert T*, recovery T_r, and reference Reynolds number Re_x* at wall temp tWallK.
func computeConvectiveHC(zone ZoneSpec, atm atmo.AtmoState, mach, tWallK float64) (hc, stanton, tStar, tRec, reStar float64) {
	vInf := mach * atm.SpeedOfSound
	if vInf < 1.0 {
		vInf = 1.0
	}
	t0 := StagnationTemp(atm.T, mach)

	if zone.Kind == ZoneNoseRadome || zone.Kind == ZoneLeadingEdge {
		// Stagnation-point / leading-edge heating (Sutton-Graves / Fay-Riddell engineering correlation):
		//   q_stag = k_SG * sqrt(rho_inf / R_n) * V^3 * (1 - T_w / T_0)
		//   => h_c_stag = k_SG * sqrt(rho_inf / R_n) * V^3 / T_0  (with k_SG = 1.7415e-4 for Earth air)
		// For a swept cylindrical leading edge, 2D cylinder factor ~ 1/sqrt(2) and sweep reduction cos^1.2(Lambda).
		rNose := math.Max(zone.NoseRadiusM, 0.005)
		const kSG = 1.7415e-4
		tRec = t0
		tStar = EckertRefTemp(atm.T, tWallK, tRec)
		hc = kSG * math.Sqrt(atm.Rho/rNose) * (vInf * vInf * vInf) / math.Max(t0, 100.0)
		if zone.Kind == ZoneLeadingEdge {
			cosL := math.Max(0.25, math.Cos(zone.SweepRad))
			hc *= (1.0 / math.Sqrt2) * math.Pow(cosL, 1.2)
		}
		// Ensure reasonable minimum convective coupling at low subsonic Mach.
		if hc < 15.0 {
			hc = 15.0
		}
		stanton = hc / math.Max(atm.Rho*vInf*AirCp, 1e-6)
		reStar = atmo.ReynoldsNumber(atm.Rho, vInf, rNose, atm.Mu)
		return hc, stanton, tStar, tRec, reStar
	}

	// Flat-plate / wing / tail skin: Eckert Reference Temperature + Reynolds Analogy.
	xLen := math.Max(zone.CharLengthM, 0.1)
	reFree := atmo.ReynoldsNumber(atm.Rho, vInf, xLen, atm.Mu)
	turbulent := zone.Regime == RegimeTurbulent || (zone.Regime != RegimeLaminar && reFree >= 5e5)

	tRec = RecoveryTemp(atm.T, mach, turbulent)
	tStar = EckertRefTemp(atm.T, tWallK, tRec)
	rhoStar := atm.P / (atmo.RDry * tStar)
	muStar := atmo.SutherlandViscosity(tStar)
	reStar = math.Max(atmo.ReynoldsNumber(rhoStar, vInf, xLen, muStar), 1e3)

	var cfStar float64
	if turbulent {
		// Schultz-Grunow turbulent local skin-friction coefficient.
		logRe := math.Log10(reStar)
		cfStar = 0.370 / math.Pow(logRe, 2.584)
	} else {
		// Blasius laminar local skin-friction coefficient.
		cfStar = 0.664 / math.Sqrt(reStar)
	}
	// Colburn / Reynolds analogy: St = (Cf / 2) * Pr^(-2/3).
	stanton = 0.5 * cfStar * math.Pow(AirPrandtl, -2.0/3.0)
	hc = rhoStar * vInf * AirCp * stanton
	return hc, stanton, tStar, tRec, reStar
}

// AssessMaterial computes thermal expansion stress, temperature-limit Margin of Safety,
// and PASS/CAUTION/FAIL classification for material at skinTempK.
func AssessMaterial(mat ThermalMaterial, skinTempK, restraintFrac float64) MaterialAssessment {
	if restraintFrac <= 0 {
		restraintFrac = 1.0
	}
	if restraintFrac > 1.0 {
		restraintFrac = 1.0
	}
	dT := skinTempK - RefAmbientK
	sigmaTh := restraintFrac * mat.EModPa * mat.AlphaCTE * math.Abs(dT)
	tempMargin := mat.MaxTempK - skinTempK

	// Temperature-limit MoS relative to allowable temperature rise above reference ambient.
	var mosTemp float64
	if skinTempK <= RefAmbientK {
		mosTemp = (mat.MaxTempK - RefAmbientK) / 1.0
	} else {
		mosTemp = (mat.MaxTempK - RefAmbientK)/math.Max(skinTempK-RefAmbientK, 1e-6) - 1.0
	}
	mosStress := mat.SigmaYieldPa/math.Max(sigmaTh, 1.0) - 1.0

	status := StatusPass
	if skinTempK > mat.MaxTempK || mosStress < 0 {
		status = StatusFail
	} else if tempMargin < 35.0 || mosTemp < 0.20 || mosStress < 0.15 {
		status = StatusCaution
	}

	return MaterialAssessment{
		MaterialName:    mat.Name,
		MaxTempK:        mat.MaxTempK,
		SkinTempK:       skinTempK,
		DeltaTRefK:      dT,
		ThermalStressPa: sigmaTh,
		MoSTemp:         mosTemp,
		TempMarginK:     tempMargin,
		MoSStress:       mosStress,
		Status:          status,
	}
}

// SolveEquilibrium solves the radiative equilibrium energy balance:
//
//	h_c(T_eq) * (T_r - T_eq) = epsilon * sigma_SB * (T_eq^4 - T_inf^4)
//
// via damped Newton-Raphson for a single thermal zone at FlightCondition fc.
func SolveEquilibrium(zone ZoneSpec, fc FlightCondition) (*ZoneResult, error) {
	if fc.Mach < 0 {
		return nil, errors.New("thermal: Mach must be non-negative")
	}
	isa := atmo.ISA1976{DeltaT: fc.DeltaTK}
	atm := isa.Sample(fc.AltitudeM)

	eps := zone.Emissivity
	if eps <= 0 {
		eps = zone.Material.Emissivity
	}
	if eps <= 0 {
		eps = 0.80
	}
	t0 := StagnationTemp(atm.T, fc.Mach)

	// Initial guess near recovery temperature.
	hc, st, tStar, tRec, reStar := computeConvectiveHC(zone, atm, fc.Mach, math.Max(atm.T, 0.9*t0))
	tEq := tRec
	if tEq < atm.T {
		tEq = atm.T
	}

	// Outer fixed-point + inner Newton-Raphson so h_c(T_eq) and T_eq are mutually consistent.
	tInf4 := math.Pow(atm.T, 4)
	for outer := 0; outer < 12; outer++ {
		hc, st, tStar, tRec, reStar = computeConvectiveHC(zone, atm, fc.Mach, tEq)
		// Solve f(T) = eps*sigma*(T^4 - T_inf^4) + hc*(T - T_r) = 0 via Newton-Raphson.
		tNew := tEq
		for it := 0; it < 25; it++ {
			f := eps*StefanBoltzmann*(math.Pow(tNew, 4)-tInf4) + hc*(tNew-tRec)
			df := 4.0*eps*StefanBoltzmann*math.Pow(tNew, 3) + hc
			step := f / math.Max(df, 1e-12)
			tNew -= step
			if tNew < atm.T*0.5 {
				tNew = atm.T * 0.5
			}
			if math.Abs(step) < 1e-6 {
				break
			}
		}
		if math.Abs(tNew-tEq) < 1e-4 {
			tEq = tNew
			break
		}
		tEq = tNew
	}
	hc, st, tStar, tRec, reStar = computeConvectiveHC(zone, atm, fc.Mach, tEq)
	qRad := eps * StefanBoltzmann * (math.Pow(tEq, 4) - tInf4)

	restraint := zone.RestraintFrac
	if restraint <= 0 {
		restraint = 1.0
	}
	mat := zone.Material
	if mat.MaxTempK <= 0 {
		mat = MatTi6Al4V
	}
	primary := AssessMaterial(mat, tEq, restraint)

	allMats := AllMaterials()
	catalog := make([]MaterialAssessment, len(allMats))
	for i, m := range allMats {
		catalog[i] = AssessMaterial(m, tEq, restraint)
	}

	return &ZoneResult{
		Zone:            zone,
		TInfK:           atm.T,
		TStagK:          t0,
		TRecoveryK:      tRec,
		TEquilibriumK:   tEq,
		TReferenceK:     tStar,
		ConvectiveHC:    hc,
		StantonNumber:   st,
		ReynoldsRef:     reStar,
		HeatFluxEqWM2:   qRad,
		PrimaryMat:      primary,
		MaterialCatalog: catalog,
	}, nil
}

// MissionPoint defines one waypoint in a transient Mach-altitude mission profile.
type MissionPoint struct {
	TimeSec   float64
	Mach      float64
	AltitudeM float64
}

// TransientSample records the 1D thermal soak state at one time step.
type TransientSample struct {
	TimeSec         float64
	Mach            float64
	AltitudeM       float64
	SkinTempK       float64
	TRecoveryK      float64
	ConvectiveHC    float64
	NetHeatFluxWM2  float64
	ThermalStressPa float64
}

// TransientResult holds the full 1D thermal soak time history and peak thermal loads.
type TransientResult struct {
	Zone            ZoneSpec
	PeakSkinTempK   float64
	PeakTimeSec     float64
	PeakStressPa    float64
	PeakAssessment  MaterialAssessment
	Samples         []TransientSample
}

// SolveTransientSoak integrates the 1D lumped-capacitance skin energy equation:
//
//	rho * c_p * t_skin * dT_w/dt = h_c(T_w) * (T_r - T_w) - epsilon * sigma_SB * (T_w^4 - T_inf^4)
//
// across a piecewise-linear Mach-altitude mission profile using semi-implicit backward Euler
// (unconditionally stable for any time step dtSec).
func SolveTransientSoak(zone ZoneSpec, profile []MissionPoint, initialTempK, dtSec float64) (*TransientResult, error) {
	if len(profile) < 2 {
		return nil, errors.New("thermal: mission profile requires at least 2 points")
	}
	if dtSec <= 0 {
		dtSec = 1.0
	}
	mat := zone.Material
	if mat.DensityKgM3 <= 0 {
		mat = MatTi6Al4V
	}
	tSkin := math.Max(zone.SkinThickM, 0.0005)
	capHeat := mat.DensityKgM3 * mat.SpecificHeatJ * tSkin // [J/(m^2*K)]
	eps := zone.Emissivity
	if eps <= 0 {
		eps = mat.Emissivity
	}
	if eps <= 0 {
		eps = 0.80
	}
	restraint := zone.RestraintFrac
	if restraint <= 0 {
		restraint = 1.0
	}

	isa := atmo.DefaultISA()
	if initialTempK <= 0 {
		initialTempK = isa.Sample(profile[0].AltitudeM).T
	}

	tStart := profile[0].TimeSec
	tEnd := profile[len(profile)-1].TimeSec
	if tEnd <= tStart {
		return nil, errors.New("thermal: mission profile end time must exceed start time")
	}

	interpProfile := func(t float64) (mach, alt float64) {
		if t <= profile[0].TimeSec {
			return profile[0].Mach, profile[0].AltitudeM
		}
		last := profile[len(profile)-1]
		if t >= last.TimeSec {
			return last.Mach, last.AltitudeM
		}
		for i := 0; i < len(profile)-1; i++ {
			a, b := profile[i], profile[i+1]
			if t >= a.TimeSec && t <= b.TimeSec {
				f := (t - a.TimeSec) / math.Max(b.TimeSec-a.TimeSec, 1e-9)
				return a.Mach + f*(b.Mach-a.Mach), a.AltitudeM + f*(b.AltitudeM-a.AltitudeM)
			}
		}
		return last.Mach, last.AltitudeM
	}

	nSteps := int(math.Ceil((tEnd - tStart) / dtSec))
	samples := make([]TransientSample, 0, nSteps+1)
	tW := initialTempK
	peakT := tW
	peakTime := tStart
	peakStress := 0.0

	for step := 0; step <= nSteps; step++ {
		t := tStart + float64(step)*dtSec
		if t > tEnd {
			t = tEnd
		}
		mach, alt := interpProfile(t)
		atm := isa.Sample(alt)
		hc, _, _, tRec, _ := computeConvectiveHC(zone, atm, mach, tW)
		qNet := hc*(tRec-tW) - eps*StefanBoltzmann*(math.Pow(tW, 4)-math.Pow(atm.T, 4))
		sig := restraint * mat.EModPa * mat.AlphaCTE * math.Abs(tW-RefAmbientK)

		samples = append(samples, TransientSample{
			TimeSec:         t,
			Mach:            mach,
			AltitudeM:       alt,
			SkinTempK:       tW,
			TRecoveryK:      tRec,
			ConvectiveHC:    hc,
			NetHeatFluxWM2:  qNet,
			ThermalStressPa: sig,
		})
		if tW > peakT {
			peakT = tW
			peakTime = t
		}
		if sig > peakStress {
			peakStress = sig
		}

		if step < nSteps {
			dt := math.Min(dtSec, tEnd-t)
			// Linearized implicit Euler step:
			// C*(T_new - T_old)/dt = hc*(T_r - T_new) - eps*sigma*(T_old^4 + 4*T_old^3*(T_new - T_old) - T_inf^4)
			hRad := 4.0 * eps * StefanBoltzmann * math.Pow(tW, 3)
			num := capHeat*tW/dt + hc*tRec - eps*StefanBoltzmann*(math.Pow(tW, 4)-math.Pow(atm.T, 4)) + hRad*tW
			den := capHeat/dt + hc + hRad
			tW = math.Max(atm.T*0.5, num/den)
		}
	}

	return &TransientResult{
		Zone:           zone,
		PeakSkinTempK:  peakT,
		PeakTimeSec:    peakTime,
		PeakStressPa:   peakStress,
		PeakAssessment: AssessMaterial(mat, peakT, restraint),
		Samples:        samples,
	}, nil
}
