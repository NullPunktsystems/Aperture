// Package ir implements Aperture's Infrared (IR) & Thermal Signature Engine:
//   - Exact Planck blackbody spectral radiance integrated over MWIR (3-5 um) and LWIR (8-14 um)
//   - Beer-Lambert atmospheric transmittance coupled to pkg/atmo (H2O, CO2, aerosol)
//   - Supersonic Eckert aerodynamic skin heating (recovery temperature)
//   - Aspect-angle visibility masking for axisymmetric vs 2D serrated/shielded stealth nozzles + plume
//   - Passive IRST detection range solver.
package ir

import (
	"math"

	"github.com/Ingeniumware/aperture/pkg/atmo"
)

// Exact SI 2019 radiation constants.
const (
	PlanckH    = 6.62607015e-34 // Planck constant [J*s]
	BoltzmannK = 1.380649e-23   // Boltzmann constant [J/K]
	SpeedLight = 299792458.0    // c0 [m/s]
	StefanB    = 5.670374419e-8 // Stefan-Boltzmann constant [W/(m^2*K^4)]

	// Spectral radiation constants c1L = 2*h*c^2, c2 = h*c/k_B
	c1L = 2.0 * PlanckH * SpeedLight * SpeedLight
	c2  = PlanckH * SpeedLight / BoltzmannK
)

// Band identifies an infrared atmospheric transmission window.
type Band string

const (
	BandMWIR Band = "MWIR" // 3.0 - 5.0 um (hot metal/plume, IRST & AAM seekers)
	BandLWIR Band = "LWIR" // 8.0 - 14.0 um (aerodynamic skin heating & cooled tailpipes)
)

// NozzleType classifies exhaust IR shielding geometry.
type NozzleType string

const (
	NozzleAxisymmetric NozzleType = "axisymmetric" // Conventional round nozzle (high tail-on & oblique visibility)
	NozzleStealth2D    NozzleType = "stealth_2d"   // 2D serrated/shielded stealth nozzle (F-22/B-2 class)
)

// PlanckSpectralRadiance returns blackbody spectral radiance L_lambda(lambda, T)
// in [W / (sr * m^2 * m)] at wavelength lambdaM [m] and temperature tempK [K].
func PlanckSpectralRadiance(lambdaM, tempK float64) float64 {
	if lambdaM <= 0 || tempK <= 1.0 {
		return 0
	}
	x := c2 / (lambdaM * tempK)
	if x > 700 {
		return 0
	}
	l5 := lambdaM * lambdaM * lambdaM * lambdaM * lambdaM
	return c1L / (l5 * math.Expm1(x))
}

// BandRadiance integrates Planck spectral radiance over [lambdaMinM, lambdaMaxM] [m]
// using 32-panel composite Simpson quadrature, returning [W / (sr * m^2)].
func BandRadiance(tempK, lambdaMinM, lambdaMaxM float64) float64 {
	if tempK <= 1.0 || lambdaMaxM <= lambdaMinM {
		return 0
	}
	const n = 32 // even
	h := (lambdaMaxM - lambdaMinM) / float64(n)
	sum := PlanckSpectralRadiance(lambdaMinM, tempK) + PlanckSpectralRadiance(lambdaMaxM, tempK)
	for i := 1; i < n; i++ {
		lam := lambdaMinM + float64(i)*h
		w := 2.0
		if i%2 == 1 {
			w = 4.0
		}
		sum += w * PlanckSpectralRadiance(lam, tempK)
	}
	return sum * h / 3.0
}

// BandBoundsM returns (lambdaMinM, lambdaMaxM) in meters for MWIR or LWIR.
func BandBoundsM(b Band) (float64, float64) {
	if b == BandLWIR {
		return 8.0e-6, 14.0e-6
	}
	return 3.0e-6, 5.0e-6
}

// EckertSkinTempK computes aerodynamic skin recovery temperature [K] at ambient
// static temperature staticTK [K], Mach number mach, and turbulent boundary-layer
// recovery factor r ~ Pr^(1/3) ~ 0.89 (for laminar use ~0.85).
func EckertSkinTempK(staticTK, mach, recoveryFactor float64) float64 {
	if recoveryFactor <= 0 {
		recoveryFactor = 0.89
	}
	return staticTK * (1.0 + recoveryFactor*0.5*(atmo.Gamma-1.0)*mach*mach)
}

// AtmosphericTransmittance computes Beer-Lambert band-averaged atmospheric
// transmittance tau in (0, 1] over slant path rangeM [m] at altitude altM [m]
// and relative humidity relHumidity in [0, 1], coupled to pkg/atmo ISA1976.
func AtmosphericTransmittance(b Band, rangeM, altM, relHumidity float64) float64 {
	if rangeM <= 0 {
		return 1.0
	}
	if relHumidity < 0 {
		relHumidity = 0
	}
	if relHumidity > 1 {
		relHumidity = 1
	}
	st := atmo.DefaultISA().SampleMoist(altM, relHumidity)
	rhoRatio := st.Rho / atmo.Rho0
	// Water vapor partial pressure ratio relative to sea-level 60% RH standard
	eH2O := relHumidity * atmo.SaturationVaporPressure(st.T)
	eRef := 0.60 * atmo.SaturationVaporPressure(atmo.T0)
	h2oRatio := eH2O / math.Max(1.0, eRef)

	// Extinction coefficient alpha [1/km] (LOWTRAN/MODTRAN mid-latitude clear-air fit):
	// MWIR: CO2 4.3um + H2O continuum; LWIR: H2O continuum dominates at low altitude
	var alphaPerKm float64
	if b == BandLWIR {
		alphaPerKm = 0.035*rhoRatio + 0.14*h2oRatio + 0.015*math.Exp(-altM/3500.0)
	} else {
		alphaPerKm = 0.055*rhoRatio + 0.095*h2oRatio + 0.020*math.Exp(-altM/3500.0)
	}
	rangeKm := rangeM * 1e-3
	return math.Exp(-alphaPerKm * rangeKm)
}

// TargetConfig describes the aircraft thermal & geometric parameters for IR signature analysis.
type TargetConfig struct {
	AltM            float64    `json:"alt_m"`             // Altitude [m]
	Mach            float64    `json:"mach"`              // Flight Mach number
	RelHumidity     float64    `json:"rel_humidity"`      // Relative humidity [0..1]
	WetAreaM2       float64    `json:"wet_area_m2"`       // Airframe wetted area [m^2]
	SkinEmissivity  float64    `json:"skin_emissivity"`   // Airframe IR emissivity (0.85 standard, 0.55 low-IR topcoat)
	NozzleType      NozzleType `json:"nozzle_type"`       // axisymmetric or stealth_2d
	NozzleExitArea  float64    `json:"nozzle_exit_area"`  // Total engine nozzle exit area [m^2]
	NozzleTempK     float64    `json:"nozzle_temp_k"`     // Hot tailpipe/nozzle metal wall temp [K]
	NozzleEmiss     float64    `json:"nozzle_emissivity"` // Nozzle emissivity (~0.85)
	PlumeTempK      float64    `json:"plume_temp_k"`      // Core exhaust plume temp [K] (e.g. 850 K mil, 1850 K AB)
	PlumeLengthM    float64    `json:"plume_length_m"`    // Effective hot plume length [m]
	PlumeEmiss      float64    `json:"plume_emissivity"`  // Band-effective gas emissivity (~0.18 dry, 0.35 AB)
	AfterburnerOn   bool       `json:"afterburner_on"`
}

// IRSTSpec characterizes a passive airborne Infrared Search & Track (IRST) sensor.
type IRSTSpec struct {
	Name   string  `json:"name"`
	Band   Band    `json:"band"`
	NEI    float64 `json:"nei_w_m2"` // Noise Equivalent Irradiance [W/m^2] (modern 5th-gen IRST ~ 1e-10..5e-10 W/m^2)
	SNRMin float64 `json:"snr_min"`  // Minimum detection SNR (typically 6.0)
}

// DefaultFighterIRST returns a modern long-wave/mid-wave fighter IRST (PIRATE/OLS-35/EOTS class).
func DefaultFighterIRST(b Band) IRSTSpec {
	if b == BandLWIR {
		return IRSTSpec{Name: "Modern LWIR Fighter IRST", Band: BandLWIR, NEI: 3.5e-10, SNRMin: 6.0}
	}
	return IRSTSpec{Name: "Modern MWIR Fighter IRST", Band: BandMWIR, NEI: 2.0e-10, SNRMin: 6.0}
}

// AspectSignature holds the radiant intensity [W/sr] breakdown at one azimuth aspect angle.
type AspectSignature struct {
	AzDeg            float64 `json:"az_deg"` // 0 = nose-on, 90 = beam, 180 = tail-on
	SkinTempK        float64 `json:"skin_temp_k"`
	SkinIntensityWsr float64 `json:"skin_intensity_w_sr"`
	NozzleIntWsr     float64 `json:"nozzle_intensity_w_sr"`
	PlumeIntWsr      float64 `json:"plume_intensity_w_sr"`
	TotalIntWsr      float64 `json:"total_intensity_w_sr"`
	IRSTDetectRangeM float64 `json:"irst_detect_range_m"`
}

// SignatureReport summarizes MWIR and LWIR signatures across key fighter aspects.
type SignatureReport struct {
	Band         Band              `json:"band"`
	SkinTempK    float64           `json:"skin_temp_k"`
	NoseOn       AspectSignature   `json:"nose_on"`  // 0 deg
	Beam         AspectSignature   `json:"beam"`     // 90 deg
	TailOn       AspectSignature   `json:"tail_on"`  // 180 deg
	PolarSamples []AspectSignature `json:"polar_samples"`
}

// EvaluateAspect computes radiant intensity [W/sr] and IRST detection range at azimuth azDeg
// (0 = nose-on, 90 = beam, 180 = tail-on).
func EvaluateAspect(cfg TargetConfig, sensor IRSTSpec, azDeg float64) AspectSignature {
	st := atmo.DefaultISA().SampleMoist(cfg.AltM, cfg.RelHumidity)
	tSkin := EckertSkinTempK(st.T, cfg.Mach, 0.89)
	lMin, lMax := BandBoundsM(sensor.Band)

	// Background sky/atmosphere radiance contrast (aircraft radiates against cold ambient sky)
	lSkin := BandRadiance(tSkin, lMin, lMax)
	lBg := BandRadiance(st.T*0.92, lMin, lMax)
	dLSkin := math.Max(0, lSkin-lBg)

	skinEmiss := cfg.SkinEmissivity
	if skinEmiss <= 0 {
		skinEmiss = 0.85
	}
	wetArea := cfg.WetAreaM2
	if wetArea <= 0 {
		wetArea = 100.0
	}

	azRad := azDeg * math.Pi / 180.0
	// Projected airframe area vs aspect: smallest nose/tail (~0.06*Swet), largest beam (~0.18*Swet)
	projSkinArea := wetArea * (0.06 + 0.12*math.Abs(math.Sin(azRad)))
	iSkin := skinEmiss * dLSkin * projSkinArea

	// Hot nozzle/tailpipe aspect-angle visibility masking:
	// cosTail = -cos(az): +1 at tail-on (180 deg), 0 at beam (90 deg), -1 at nose-on (0 deg).
	cosTail := -math.Cos(azRad)
	nozzleVis := 0.0
	if cfg.NozzleType == NozzleStealth2D {
		// 2D shielded/serrated nozzle hides hot turbine/tailpipe completely in front hemisphere
		// and heavily masks oblique rear angles (only narrow +/-45 deg rear cone sees cooled liner).
		if cosTail > 0.35 {
			nozzleVis = 0.28 * math.Pow((cosTail-0.35)/0.65, 1.8)
		}
	} else {
		// Axisymmetric round nozzle visible across entire rear hemisphere + grazing beam
		if cosTail > -0.10 {
			nozzleVis = math.Max(0, (cosTail+0.10)/1.10)
		}
	}
	nozzleEmiss := cfg.NozzleEmiss
	if nozzleEmiss <= 0 {
		nozzleEmiss = 0.85
	}
	nozzleArea := cfg.NozzleExitArea
	if nozzleArea <= 0 {
		nozzleArea = 0.65
	}
	// Effective nozzle wall temp is lower on stealth 2D actively cooled liner
	tNoz := cfg.NozzleTempK
	if tNoz <= 0 {
		tNoz = 780.0
	}
	if cfg.NozzleType == NozzleStealth2D {
		tNoz = st.T + 0.72*(tNoz-st.T)
	}
	iNozzle := nozzleEmiss * BandRadiance(tNoz, lMin, lMax) * nozzleArea * nozzleVis

	// Exhaust plume projected area: visible primarily from beam and rear; stealth 2D mixes
	// cold bypass air rapidly reducing effective plume length by ~45%.
	plumeLen := cfg.PlumeLengthM
	if plumeLen <= 0 {
		if cfg.AfterburnerOn {
			plumeLen = 8.0
		} else {
			plumeLen = 3.0
		}
	}
	if cfg.NozzleType == NozzleStealth2D {
		plumeLen *= 0.55
	}
	plumeDia := 2.0 * math.Sqrt(nozzleArea/math.Pi)
	// Projected plume area peaks at beam (sin(az)) with partial foreshortening at rear;
	// nose-on plume is largely occluded by fuselage except long afterburner plume.
	plumeVis := math.Abs(math.Sin(azRad)) + 0.35*math.Max(0, cosTail)
	if cosTail < -0.5 {
		if cfg.AfterburnerOn {
			plumeVis *= 0.25
		} else {
			plumeVis *= 0.05
		}
	}
	plumeEmiss := cfg.PlumeEmiss
	if plumeEmiss <= 0 {
		if cfg.AfterburnerOn {
			plumeEmiss = 0.32
		} else {
			plumeEmiss = 0.14
		}
	}
	tPlume := cfg.PlumeTempK
	if tPlume <= 0 {
		if cfg.AfterburnerOn {
			tPlume = 1750.0
		} else {
			tPlume = 820.0
		}
	}
	// Plume radiates strongly in MWIR (CO2/H2O molecular bands) and ~5x weaker in LWIR
	bandPlumeScale := 1.0
	if sensor.Band == BandLWIR {
		bandPlumeScale = 0.22
	}
	iPlume := bandPlumeScale * plumeEmiss * BandRadiance(tPlume, lMin, lMax) * (plumeLen * plumeDia) * plumeVis

	iTot := iSkin + iNozzle + iPlume
	rDet := SolveIRSTDetectionRange(iTot, cfg.AltM, cfg.RelHumidity, sensor)

	return AspectSignature{
		AzDeg:            azDeg,
		SkinTempK:        tSkin,
		SkinIntensityWsr: iSkin,
		NozzleIntWsr:     iNozzle,
		PlumeIntWsr:      iPlume,
		TotalIntWsr:      iTot,
		IRSTDetectRangeM: rDet,
	}
}

// SolveIRSTDetectionRange solves I_target * tau(R) / R^2 = NEI * SNR_min for R [m]
// using bracketed bisection (guaranteed monotonic convergence).
func SolveIRSTDetectionRange(intensityWsr, altM, relHumidity float64, sensor IRSTSpec) float64 {
	thresh := sensor.NEI * sensor.SNRMin
	if intensityWsr <= 0 || thresh <= 0 {
		return 0
	}
	// Upper bound is vacuum range sqrt(I / thresh)
	rVac := math.Sqrt(intensityWsr / thresh)
	lo := 0.0
	hi := math.Min(rVac, 500e3) // cap at 500 km optical horizon
	for iter := 0; iter < 50; iter++ {
		mid := 0.5 * (lo + hi)
		if mid < 1.0 {
			return 0
		}
		tau := AtmosphericTransmittance(sensor.Band, mid, altM, relHumidity)
		irrad := intensityWsr * tau / (mid * mid)
		if irrad >= thresh {
			lo = mid
		} else {
			hi = mid
		}
	}
	return 0.5 * (lo + hi)
}

// EvaluateSignature computes a 0..180 deg symmetric polar IR signature report (15-deg steps).
func EvaluateSignature(cfg TargetConfig, sensor IRSTSpec) SignatureReport {
	var samples []AspectSignature
	for az := 0.0; az <= 180.0; az += 15.0 {
		samples = append(samples, EvaluateAspect(cfg, sensor, az))
	}
	return SignatureReport{
		Band:         sensor.Band,
		SkinTempK:    samples[0].SkinTempK,
		NoseOn:       samples[0],
		Beam:         EvaluateAspect(cfg, sensor, 90.0),
		TailOn:       samples[len(samples)-1],
		PolarSamples: samples,
	}
}
