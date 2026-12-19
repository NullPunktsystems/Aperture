// Package acoustics implements Aperture's pure-Go propeller and rotor aeroacoustic
// estimation solver (#181): helical tip Mach number, Blade-Passing Frequency (BPF)
// harmonics via Gutin steady-loading and Deming/Hanson thickness rotational noise,
// Brooks-Pope-Marcolini / Hubbard 1/3-octave broadband trailing-edge self-noise,
// ISO 9613-1 atmospheric absorption, spherical spreading, IEC 61672-1 A-weighting,
// and 2D ground-footprint flyover noise contour grids.
package acoustics

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

var (
	ErrNonFiniteInput    = errors.New("acoustics: non-finite input parameter")
	ErrInvalidRotor      = errors.New("acoustics: invalid rotor geometry or operating state")
	ErrInvalidObserver   = errors.New("acoustics: observer coincides with rotor hub or is too close")
	ErrSupersonicFlight  = errors.New("acoustics: freestream Mach must remain subsonic (< 0.92)")
	ErrInvalidGridBounds = errors.New("acoustics: invalid 2D noise contour grid bounds or resolution")
)

const pRefPa = 20.0e-6 // Standard acoustic reference pressure 20 uPa in air

var isoThirdOctaveHz = [24]float64{
	50, 63, 80, 100, 125, 160, 200, 250,
	315, 400, 500, 630, 800, 1000, 1250, 1600,
	2000, 2500, 3150, 4000, 5000, 6300, 8000, 10000,
}

// AtmosphereConfig defines ambient acoustic propagation properties.
// Zero fields automatically populate from ISA 1976 at AltitudeM.
type AtmosphereConfig struct {
	AltitudeM             float64 // Geometric altitude [m]
	TempK                 float64 // Ambient temperature [K] (0 uses ISA at AltitudeM)
	PressurePa            float64 // Ambient static pressure [Pa] (0 uses ISA at AltitudeM)
	DensityKgM3           float64 // Ambient density [kg/m^3] (0 uses ISA at AltitudeM)
	SpeedOfSoundMPS       float64 // Speed of sound [m/s] (0 uses ISA at AltitudeM)
	RelativeHumidityPct   float64 // Relative humidity in [0, 100] (0 defaults to 60%)
	DisableAtmoAbsorption bool    // When true, disables ISO 9613-1 molecular attenuation (pure 1/r^2 spreading)
}

// RotorConfig specifies propeller or open-rotor geometry, operating loads, and pose in CAD frame.
type RotorConfig struct {
	ID                   string
	NumBlades            int         // Blade count B >= 1
	DiameterM            float64     // Rotor outer diameter D > 0 [m]
	RPM                  float64     // Rotational speed > 0 [rev/min]
	ThrustN              float64     // Steady aerodynamic thrust >= 0 [N]
	TorqueNm             float64     // Shaft torque >= 0 [N*m] (if 0 and ShaftPowerW > 0, derived as P / Omega)
	ShaftPowerW          float64     // Optional shaft power >= 0 [W]
	FlightSpeedMPS       float64     // Forward flight true airspeed V_inf >= 0 [m/s]
	MeanChordM           float64     // Mean blade chord [m] (0 defaults to 0.075 * DiameterM)
	ThicknessRatio       float64     // Blade section t/c (0 defaults to 0.12)
	NumHarmonics         int         // Number of BPF harmonics m = 1..M (0 defaults to 10)
	InflowDistortionFrac float64     // Unsteady inflow on-axis harmonic leakage in [0, 0.25] (0 defaults to 0.015)
	HubCAD               math3d.Vec3 // Rotor hub position in CAD frame (+X aft, +Y right, +Z up) [m]
	ForwardAxisCAD       math3d.Vec3 // Unit forward flight/thrust vector (zero defaults to (-1, 0, 0))
	Atmosphere           AtmosphereConfig
}

// HarmonicTone holds acoustic metrics for the m-th Blade-Passing Frequency harmonic.
type HarmonicTone struct {
	HarmonicOrder int
	FrequencyHz   float64
	LoadingSPLDB  float64
	ThicknessSPL  float64
	TotalSPLDB    float64
	AWeightedDBA  float64
}

// BroadbandBand holds 1/3-octave trailing-edge / vortex broadband self-noise at center frequency FrequencyHz.
type BroadbandBand struct {
	FrequencyHz  float64
	SPLDB        float64
	AWeightedDBA float64
}

// ObserverResult holds tonal, broadband, unweighted OASPL, and A-weighted dBA metrics at one observer.
type ObserverResult struct {
	DistanceM         float64
	PolarAngleDeg     float64 // 0 deg = upstream ahead of rotor, 90 deg = rotor plane, 180 deg = wake aft
	BPFHz             float64
	RotationalTipMach float64
	HelicalTipMach    float64
	FreestreamMach    float64
	TonalOASPLDB      float64
	BroadbandOASPLDB  float64
	OASPLDB           float64
	DBALevel          float64
	Harmonics         []HarmonicTone
	BroadbandSpectrum []BroadbandBand
}

// ContourGridConfig configures a 2D ground-footprint noise contour evaluation during level/pitched flyover.
type ContourGridConfig struct {
	Rotor              RotorConfig
	AdditionalRotors   []RotorConfig // Optional multi-engine / multi-rotor sources summed incoherently
	FlyoverAltitudeM   float64       // Aircraft reference height above ground plane z_ground = 0 [m]
	PitchAttitudeDeg   float64       // Aircraft nose-up pitch relative to horizontal ground [deg]
	XMinM, XMaxM       float64       // Ground X range [m] (+X aft along ground track)
	YMinM, YMaxM       float64       // Ground Y sideline range [m] (+Y starboard)
	NX, NY             int           // Grid sample counts (>= 2)
	GroundReflectionDB float64       // Ground acoustic reflection increment [dB] (e.g. 3.0 dB hard surface)
	ThresholdsDBA      []float64     // Optional dBA thresholds for footprint area integration (e.g. 55, 65, 75)
}

// NoiseContourGrid holds 2D ground-footprint OASPL (dB) and A-weighted (dBA) fields.
type NoiseContourGrid struct {
	XCoordsM             []float64
	YCoordsM             []float64
	OASPLDB              [][]float64 // [NY][NX]
	DBA                  [][]float64 // [NY][NX]
	PeakOASPLDB          float64
	PeakDBA              float64
	PeakGroundXY         [2]float64
	AreaAboveThresholdM2 map[float64]float64
}

type resolvedAtmo struct {
	tempK, pressPa, rho, c0, mu, rh float64
	disableAbs                      bool
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func resolveAtmosphere(ac AtmosphereConfig) (resolvedAtmo, error) {
	for _, v := range []float64{ac.AltitudeM, ac.TempK, ac.PressurePa, ac.DensityKgM3, ac.SpeedOfSoundMPS, ac.RelativeHumidityPct} {
		if !isFinite(v) {
			return resolvedAtmo{}, ErrNonFiniteInput
		}
	}
	alt := ac.AltitudeM
	if alt < -500 {
		alt = -500
	}
	isa := atmo.DefaultISA().Sample(alt)

	out := resolvedAtmo{
		tempK:      ac.TempK,
		pressPa:    ac.PressurePa,
		rho:        ac.DensityKgM3,
		c0:         ac.SpeedOfSoundMPS,
		rh:         ac.RelativeHumidityPct,
		disableAbs: ac.DisableAtmoAbsorption,
	}
	if out.tempK <= 0 {
		out.tempK = isa.T
	}
	if out.pressPa <= 0 {
		out.pressPa = isa.P
	}
	if out.rho <= 0 {
		out.rho = isa.Rho
	}
	if out.c0 <= 0 {
		out.c0 = atmo.SpeedOfSound(out.tempK)
	}
	if out.rh == 0 {
		out.rh = 60.0
	}
	if out.rh < 0 || out.rh > 100.0 {
		return resolvedAtmo{}, fmt.Errorf("%w: RelativeHumidityPct=%.2f must be in [0, 100]", ErrInvalidRotor, out.rh)
	}
	out.mu = atmo.SutherlandViscosity(out.tempK)
	return out, nil
}

// AWeightingDB returns the IEC 61672-1 A-weighting filter gain [dB] at frequencyHz.
//syubil:no_nan
func AWeightingDB(frequencyHz float64) float64 {
	if math.IsNaN(frequencyHz) || math.IsInf(frequencyHz, 0) || frequencyHz <= 0 {
		return -200.0
	}
	f2 := frequencyHz * frequencyHz
	const (
		c1 = 20.6 * 20.6
		c2 = 107.7 * 107.7
		c3 = 737.9 * 737.9
		c4 = 12194.0 * 12194.0
	)
	num := c4 * f2 * f2
	rad := (f2 + c2) * (f2 + c3)
	if math.IsNaN(rad) || math.IsInf(rad, 0) || rad < 0 {
		return -200.0
	}
	den := (f2 + c1) * math.Sqrt(rad) * (f2 + c4)
	if math.IsNaN(den) || math.IsInf(den, 0) || den <= 0 || math.IsNaN(num) || math.IsInf(num, 0) || num <= 0 {
		return -200.0
	}
	ratio := num / den
	if math.IsNaN(ratio) || math.IsInf(ratio, 0) || ratio <= 0 {
		return -200.0
	}
	return 20.0*math.Log10(ratio) + 2.00
}

// AtmosphericAbsorptionDBPerM computes the ISO 9613-1 pure-tone atmospheric attenuation
// coefficient alpha [dB/m] at frequencyHz, ambient temperature tempK, pressurePa, and relHumidityPct.
//syubil:no_nan
//syubil:no_div_zero
func AtmosphericAbsorptionDBPerM(frequencyHz, tempK, pressurePa, relHumidityPct float64) float64 {
	if math.IsNaN(frequencyHz) || math.IsInf(frequencyHz, 0) || frequencyHz <= 0 ||
		math.IsNaN(tempK) || math.IsInf(tempK, 0) || tempK <= 0 ||
		math.IsNaN(pressurePa) || math.IsInf(pressurePa, 0) || pressurePa <= 0 ||
		math.IsNaN(relHumidityPct) || math.IsInf(relHumidityPct, 0) {
		return 0
	}
	if relHumidityPct < 0 {
		relHumidityPct = 0
	} else if relHumidityPct > 100 {
		relHumidityPct = 100
	}
	const (
		tRef   = 293.15   // 20 C reference [K]
		t01    = 273.16   // Triple-point temperature [K]
		pRefAt = 101325.0 // Reference sea-level pressure [Pa]
	)
	pr := pressurePa / pRefAt
	tr := tempK / tRef
	if pr <= 0 || tr <= 0 {
		return 0
	}

	// Molar concentration of water vapor h [%].
	psatOverPr := math.Pow(10.0, -6.8346*math.Pow(t01/tempK, 1.261)+4.6151)
	h := relHumidityPct * psatOverPr / pr
	if math.IsNaN(h) || math.IsInf(h, 0) || h < 0 {
		h = 0
	}

	// Oxygen and nitrogen relaxation frequencies [Hz].
	frO := pr * (24.0 + 4.04e4*h*(0.02+h)/(0.391+h))
	frN := pr * math.Pow(tr, -0.5) * (9.0 + 280.0*h*math.Exp(-4.170*(math.Pow(tr, -1.0/3.0)-1.0)))
	if frO <= 0 || frN <= 0 || math.IsNaN(frO) || math.IsNaN(frN) {
		return 0
	}

	f2 := frequencyHz * frequencyHz
	termClass := 1.84e-11 * (1.0 / pr) * math.Sqrt(tr)
	termO := 0.01275 * math.Exp(-2239.1/tempK) / (frO + f2/frO)
	termN := 0.1068 * math.Exp(-3352.0/tempK) / (frN + f2/frN)
	alphaNpPerM := f2 * (termClass + math.Pow(tr, -2.5)*(termO+termN))
	out := 8.686 * alphaNpPerM
	if math.IsNaN(out) || math.IsInf(out, 0) || out < 0 {
		return 0
	}
	return out
}

// HelicalTipMach computes (BPFHz, RotationalTipMach, HelicalTipMach) for cfg.
func HelicalTipMach(cfg RotorConfig) (bpfHz, mRot, mTip float64, err error) {
	atm, _, _, _, _, _, err := validateRotor(&cfg)
	if err != nil {
		return 0, 0, 0, err
	}
	radius := 0.5 * cfg.DiameterM
	omega := 2.0 * math.Pi * cfg.RPM / 60.0
	vRot := omega * radius
	vHel := math.Hypot(vRot, cfg.FlightSpeedMPS)
	bpfHz = float64(cfg.NumBlades) * cfg.RPM / 60.0
	return bpfHz, vRot / atm.c0, vHel / atm.c0, nil
}

func validateRotor(cfg *RotorConfig) (atm resolvedAtmo, chord, thick, torque, inflow float64, nHarm int, err error) {
	if cfg == nil {
		return resolvedAtmo{}, 0, 0, 0, 0, 0, ErrInvalidRotor
	}
	if !cfg.HubCAD.IsFinite() || !cfg.ForwardAxisCAD.IsFinite() {
		return resolvedAtmo{}, 0, 0, 0, 0, 0, ErrNonFiniteInput
	}
	for _, v := range []float64{
		cfg.DiameterM, cfg.RPM, cfg.ThrustN, cfg.TorqueNm, cfg.ShaftPowerW,
		cfg.FlightSpeedMPS, cfg.MeanChordM, cfg.ThicknessRatio, cfg.InflowDistortionFrac,
	} {
		if !isFinite(v) {
			return resolvedAtmo{}, 0, 0, 0, 0, 0, ErrNonFiniteInput
		}
	}
	if cfg.NumBlades < 1 || cfg.DiameterM <= 0 || cfg.RPM <= 0 ||
		cfg.ThrustN < 0 || cfg.TorqueNm < 0 || cfg.ShaftPowerW < 0 || cfg.FlightSpeedMPS < 0 {
		return resolvedAtmo{}, 0, 0, 0, 0, 0, fmt.Errorf(
			"%w: blades=%d D=%.3f m RPM=%.1f T=%.1f N",
			ErrInvalidRotor, cfg.NumBlades, cfg.DiameterM, cfg.RPM, cfg.ThrustN,
		)
	}
	atm, err = resolveAtmosphere(cfg.Atmosphere)
	if err != nil {
		return resolvedAtmo{}, 0, 0, 0, 0, 0, err
	}
	if cfg.FlightSpeedMPS/atm.c0 >= 0.92 {
		return resolvedAtmo{}, 0, 0, 0, 0, 0, fmt.Errorf("%w: M_inf=%.3f", ErrSupersonicFlight, cfg.FlightSpeedMPS/atm.c0)
	}
	chord = cfg.MeanChordM
	if chord == 0 {
		chord = 0.075 * cfg.DiameterM
	}
	if chord < 0 {
		return resolvedAtmo{}, 0, 0, 0, 0, 0, ErrInvalidRotor
	}
	thick = cfg.ThicknessRatio
	if thick == 0 {
		thick = 0.12
	}
	if thick <= 0 || thick > 0.50 {
		return resolvedAtmo{}, 0, 0, 0, 0, 0, fmt.Errorf("%w: ThicknessRatio=%.3f", ErrInvalidRotor, thick)
	}
	omega := 2.0 * math.Pi * cfg.RPM / 60.0
	torque = cfg.TorqueNm
	if torque == 0 && cfg.ShaftPowerW > 0 {
		torque = cfg.ShaftPowerW / omega
	}
	inflow = cfg.InflowDistortionFrac
	if inflow == 0 {
		inflow = 0.015
	}
	if inflow < 0 || inflow > 0.50 {
		return resolvedAtmo{}, 0, 0, 0, 0, 0, ErrInvalidRotor
	}
	nHarm = cfg.NumHarmonics
	if nHarm <= 0 {
		nHarm = 10
	}
	if nHarm > 40 {
		nHarm = 40
	}
	return atm, chord, thick, torque, inflow, nHarm, nil
}

// EvaluateObserver computes the complete tonal + broadband acoustic spectrum, OASPL [dB],
// and A-weighted SPL [dBA] at observerCAD for a single propeller or rotor.
func EvaluateObserver(cfg RotorConfig, observerCAD math3d.Vec3, groundReflectionDB float64) (*ObserverResult, error) {
	if !observerCAD.IsFinite() || !isFinite(groundReflectionDB) {
		return nil, ErrNonFiniteInput
	}
	atm, chord, thick, torque, inflow, nHarm, err := validateRotor(&cfg)
	if err != nil {
		return nil, err
	}
	return evalObserverValidated(&cfg, atm, chord, thick, torque, inflow, nHarm, observerCAD, groundReflectionDB)
}

func evalObserverValidated(
	cfg *RotorConfig,
	atm resolvedAtmo,
	chord, thick, torque, inflow float64,
	nHarm int,
	observerCAD math3d.Vec3,
	groundReflDB float64,
) (*ObserverResult, error) {
	rel := observerCAD.Sub(cfg.HubCAD)
	dist := rel.Norm()
	minDist := math.Max(0.25, 0.25*cfg.DiameterM)
	if dist < minDist {
		return nil, fmt.Errorf("%w: r=%.3f m < %.3f m", ErrInvalidObserver, dist, minDist)
	}

	fwd := cfg.ForwardAxisCAD
	if fwd.NormSq() < 1e-12 {
		fwd = math3d.Vec3{X: -1, Y: 0, Z: 0}
	} else {
		fwd = fwd.Normalized()
	}
	cosTheta := math.Max(-1.0, math.Min(1.0, rel.Dot(fwd)/dist))
	theta := math.Acos(cosTheta)
	sinTheta := math.Sin(theta)

	radius := 0.5 * cfg.DiameterM
	rEff := 0.80 * radius
	omega := 2.0 * math.Pi * cfg.RPM / 60.0
	vRot := omega * radius
	vHel := math.Hypot(vRot, cfg.FlightSpeedMPS)
	mRot := vRot / atm.c0
	mTip := vHel / atm.c0
	mInf := cfg.FlightSpeedMPS / atm.c0
	mEff := 0.80 * mRot
	bpf := float64(cfg.NumBlades) * cfg.RPM / 60.0

	doppler := math.Max(0.20, 1.0-mInf*cosTheta)
	vBlade := 0.68 * thick * chord * chord * radius
	pRef2 := pRefPa * pRefPa

	// Gutin phase-coupled axial thrust + azimuthal drag dipole force amplitude.
	fDipole := math.Abs(cfg.ThrustN*cosTheta - (torque*atm.c0)/(omega*rEff*rEff))

	harmonics := make([]HarmonicTone, nHarm)
	var tonalEnergy, tonalEnergyA float64

	for m := 1; m <= nHarm; m++ {
		nOrder := m * cfg.NumBlades
		fm := float64(m) * bpf
		arg := float64(nOrder) * mEff * sinTheta / doppler
		jAbs := math.Abs(math.Jn(nOrder, arg))
		jLoad := math.Hypot(jAbs, inflow*math.Pow(0.45, float64(m-1)))

		wm := float64(nOrder) * omega
		pLoad := (wm / (2.0 * math.Sqrt2 * math.Pi * atm.c0 * dist * doppler)) * fDipole * jLoad
		pThick := (atm.rho * float64(cfg.NumBlades) * wm * wm * vBlade) /
			(2.0 * math.Sqrt2 * math.Pi * dist * doppler * doppler) * jAbs

		var alphaDB float64
		if !atm.disableAbs {
			alphaDB = AtmosphericAbsorptionDBPerM(fm, atm.tempK, atm.pressPa, atm.rh) * dist
		}
		atten := groundReflDB - alphaDB
		aGain := AWeightingDB(fm)

		splLoad := pressureSqToDB(pLoad*pLoad, pRef2) + atten
		splThick := pressureSqToDB(pThick*pThick, pRef2) + atten
		splTot := pressureSqToDB(pLoad*pLoad+pThick*pThick, pRef2) + atten
		splA := splTot + aGain

		harmonics[m-1] = HarmonicTone{
			HarmonicOrder: m,
			FrequencyHz:   fm,
			LoadingSPLDB:  splLoad,
			ThicknessSPL:  splThick,
			TotalSPLDB:    splTot,
			AWeightedDBA:  splA,
		}
		tonalEnergy += dbToEnergy(splTot)
		tonalEnergyA += dbToEnergy(splA)
	}

	// Brooks-Pope-Marcolini / Hubbard 1/3-octave broadband trailing-edge & tip-vortex self-noise.
	vEff := math.Hypot(0.80*vRot, cfg.FlightSpeedMPS)
	m75 := math.Max(1e-3, vEff/atm.c0)
	reC := math.Max(1e4, atm.rho*vEff*chord/atm.mu)
	deltaStar := chord * 0.058 * math.Pow(reC, -0.2)
	dirBB := 0.5 * (1.0 + cosTheta*cosTheta) / (doppler * doppler)
	stPeak := 0.02 * math.Pow(math.Max(0.05, m75), -0.6)
	fPeak := math.Max(80.0, stPeak*vEff/math.Max(1e-6, deltaStar))

	bands := make([]BroadbandBand, len(isoThirdOctaveHz))
	var bbEnergy, bbEnergyA float64
	baseScale := (deltaStar * math.Pow(m75, 5.0) * float64(cfg.NumBlades) * radius * dirBB) / (dist * dist)

	for i, fc := range isoThirdOctaveHz {
		ratio := fc / fPeak
		shape := 2.0 / (ratio*ratio + 1.0/(ratio*ratio))
		var alphaDB float64
		if !atm.disableAbs {
			alphaDB = AtmosphericAbsorptionDBPerM(fc, atm.tempK, atm.pressPa, atm.rh) * dist
		}
		splBB := 10.0*math.Log10(math.Max(1e-30, baseScale*shape)) + 131.5 - alphaDB + groundReflDB
		splBBA := splBB + AWeightingDB(fc)
		bands[i] = BroadbandBand{
			FrequencyHz:  fc,
			SPLDB:        splBB,
			AWeightedDBA: splBBA,
		}
		bbEnergy += dbToEnergy(splBB)
		bbEnergyA += dbToEnergy(splBBA)
	}

	tonalDB := energyToDB(tonalEnergy)
	bbDB := energyToDB(bbEnergy)
	oaspl := energyToDB(tonalEnergy + bbEnergy)
	dba := energyToDB(tonalEnergyA + bbEnergyA)

	return &ObserverResult{
		DistanceM:         dist,
		PolarAngleDeg:     theta * 180.0 / math.Pi,
		BPFHz:             bpf,
		RotationalTipMach: mRot,
		HelicalTipMach:    mTip,
		FreestreamMach:    mInf,
		TonalOASPLDB:      tonalDB,
		BroadbandOASPLDB:  bbDB,
		OASPLDB:           oaspl,
		DBALevel:          dba,
		Harmonics:         harmonics,
		BroadbandSpectrum: bands,
	}, nil
}

func pressureSqToDB(p2, pRef2 float64) float64 {
	if p2 <= 1e-36 {
		return -120.0
	}
	return 10.0 * math.Log10(p2/pRef2)
}

func dbToEnergy(db float64) float64 {
	if db <= -120.0 {
		return 0
	}
	return math.Pow(10.0, 0.1*db)
}

func energyToDB(e float64) float64 {
	if e <= 1e-24 {
		return -120.0
	}
	return 10.0 * math.Log10(e)
}

// ComputeNoiseContourGrid evaluates a 2D ground-footprint noise contour grid on z_ground = 0
// for one or more aircraft rotors flying at FlyoverAltitudeM and PitchAttitudeDeg.
func ComputeNoiseContourGrid(cfg ContourGridConfig) (*NoiseContourGrid, error) {
	for _, v := range []float64{
		cfg.FlyoverAltitudeM, cfg.PitchAttitudeDeg,
		cfg.XMinM, cfg.XMaxM, cfg.YMinM, cfg.YMaxM, cfg.GroundReflectionDB,
	} {
		if !isFinite(v) {
			return nil, ErrNonFiniteInput
		}
	}
	for _, th := range cfg.ThresholdsDBA {
		if !isFinite(th) {
			return nil, ErrNonFiniteInput
		}
	}
	if cfg.FlyoverAltitudeM <= 0 || cfg.NX < 2 || cfg.NY < 2 || cfg.XMaxM <= cfg.XMinM || cfg.YMaxM <= cfg.YMinM {
		return nil, fmt.Errorf(
			"%w: alt=%.2f m X=[%.1f, %.1f] Y=[%.1f, %.1f] N=%dx%d",
			ErrInvalidGridBounds, cfg.FlyoverAltitudeM, cfg.XMinM, cfg.XMaxM, cfg.YMinM, cfg.YMaxM, cfg.NX, cfg.NY,
		)
	}

	// Pitch all rotor hubs and forward thrust axes into the Ground Frame (z_ground = 0).
	allRotors := make([]RotorConfig, 0, 1+len(cfg.AdditionalRotors))
	allRotors = append(allRotors, cfg.Rotor)
	allRotors = append(allRotors, cfg.AdditionalRotors...)

	type preppedRotor struct {
		cfg                         RotorConfig
		atm                         resolvedAtmo
		chord, thick, torque, inflw float64
		nHarm                       int
	}
	pitchRad := cfg.PitchAttitudeDeg * math.Pi / 180.0
	cp, sp := math.Cos(pitchRad), math.Sin(pitchRad)
	rotPt := func(p math3d.Vec3) math3d.Vec3 {
		return math3d.Vec3{
			X: p.X*cp + p.Z*sp,
			Y: p.Y,
			Z: cfg.FlyoverAltitudeM - p.X*sp + p.Z*cp,
		}
	}
	rotVec := func(v math3d.Vec3) math3d.Vec3 {
		return math3d.Vec3{
			X: v.X*cp + v.Z*sp,
			Y: v.Y,
			Z: -v.X*sp + v.Z*cp,
		}
	}

	prepped := make([]preppedRotor, len(allRotors))
	for i := range allRotors {
		r := allRotors[i]
		if r.ForwardAxisCAD.NormSq() < 1e-12 {
			r.ForwardAxisCAD = math3d.Vec3{X: -1, Y: 0, Z: 0}
		}
		r.HubCAD = rotPt(r.HubCAD)
		r.ForwardAxisCAD = rotVec(r.ForwardAxisCAD).Normalized()
		if r.Atmosphere.AltitudeM == 0 {
			r.Atmosphere.AltitudeM = 0.5 * cfg.FlyoverAltitudeM
		}
		atm, chord, thick, torque, inflw, nHarm, err := validateRotor(&r)
		if err != nil {
			return nil, fmt.Errorf("rotor %d: %w", i, err)
		}
		if r.HubCAD.Z <= math.Max(0.25, 0.25*r.DiameterM) {
			return nil, fmt.Errorf("%w: pitched rotor %d hub z=%.3f m too close to ground", ErrInvalidObserver, i, r.HubCAD.Z)
		}
		prepped[i] = preppedRotor{
			cfg: r, atm: atm, chord: chord, thick: thick, torque: torque, inflw: inflw, nHarm: nHarm,
		}
	}

	xs := make([]float64, cfg.NX)
	ys := make([]float64, cfg.NY)
	dx := (cfg.XMaxM - cfg.XMinM) / float64(cfg.NX-1)
	dy := (cfg.YMaxM - cfg.YMinM) / float64(cfg.NY-1)
	for ix := 0; ix < cfg.NX; ix++ {
		xs[ix] = cfg.XMinM + float64(ix)*dx
	}
	for iy := 0; iy < cfg.NY; iy++ {
		ys[iy] = cfg.YMinM + float64(iy)*dy
	}

	oasplGrid := make([][]float64, cfg.NY)
	dbaGrid := make([][]float64, cfg.NY)
	peakOASPL := -200.0
	peakDBA := -200.0
	var peakXY [2]float64
	cellArea := dx * dy
	areaMap := make(map[float64]float64, len(cfg.ThresholdsDBA))
	for _, th := range cfg.ThresholdsDBA {
		areaMap[th] = 0
	}

	for iy, y := range ys {
		oasplGrid[iy] = make([]float64, cfg.NX)
		dbaGrid[iy] = make([]float64, cfg.NX)
		for ix, x := range xs {
			obs := math3d.Vec3{X: x, Y: y, Z: 0}
			var sumOASPL, sumDBA float64
			for k := range prepped {
				pr := &prepped[k]
				res, err := evalObserverValidated(&pr.cfg, pr.atm, pr.chord, pr.thick, pr.torque, pr.inflw, pr.nHarm, obs, cfg.GroundReflectionDB)
				if err != nil {
					return nil, err
				}
				sumOASPL += dbToEnergy(res.OASPLDB)
				sumDBA += dbToEnergy(res.DBALevel)
			}
			cellOASPL := energyToDB(sumOASPL)
			cellDBA := energyToDB(sumDBA)
			oasplGrid[iy][ix] = cellOASPL
			dbaGrid[iy][ix] = cellDBA

			if cellOASPL > peakOASPL {
				peakOASPL = cellOASPL
			}
			if cellDBA > peakDBA {
				peakDBA = cellDBA
				peakXY = [2]float64{x, y}
			}

			// Interior cell weight for trapezoidal area integration over grid domain.
			wx, wy := 1.0, 1.0
			if ix == 0 || ix == cfg.NX-1 {
				wx = 0.5
			}
			if iy == 0 || iy == cfg.NY-1 {
				wy = 0.5
			}
			wArea := cellArea * wx * wy
			for _, th := range cfg.ThresholdsDBA {
				if cellDBA >= th {
					areaMap[th] += wArea
				}
			}
		}
	}

	return &NoiseContourGrid{
		XCoordsM:             xs,
		YCoordsM:             ys,
		OASPLDB:              oasplGrid,
		DBA:                  dbaGrid,
		PeakOASPLDB:          peakOASPL,
		PeakDBA:              peakDBA,
		PeakGroundXY:         peakXY,
		AreaAboveThresholdM2: areaMap,
	}, nil
}
