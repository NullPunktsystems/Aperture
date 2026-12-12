// Package aesa implements Aperture's Airborne Fire-Control AESA Radar Designer &
// Range Engine:
//   - Nose radome aperture diameter/elliptical fit against fuselage CAD stations
//   - T/R module count & triangular/rectangular lattice spacing (grating-lobe-free scan limit)
//   - GaN vs GaAs power-aperture product, electronic scan loss cos^1.3(theta), Taylor sidelobes
//   - Pulse-Doppler & LPI modes (Search, TWS, STT, SAR, GMTI)
//   - Exact Radar Range Equation (free-space closed-form + atmospheric/rain + Swerling 0-4 + clutter)
//   - RWR / ESM intercept range (LPI vs non-LPI).
package aesa

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const (
	SpeedOfLight = 299792458.0
	BoltzmannK   = 1.380649e-23
	T0RefK       = 290.0 // IEEE standard noise temperature [K]
)

// Semiconductor selects the T/R module RF amplifier technology.
type Semiconductor string

const (
	TechGaAs Semiconductor = "GaAs" // 4th/early-5th gen Gallium Arsenide (~8-12 W peak/module)
	TechGaN  Semiconductor = "GaN"  // Modern 5th/6th gen Gallium Nitride (~18-25 W peak/module)
)

// Mode selects the airborne radar operating mode.
type Mode string

const (
	ModeSearch Mode = "Search"
	ModeTWS    Mode = "TWS"
	ModeSTT    Mode = "STT"
	ModeSAR    Mode = "SAR"
	ModeGMTI   Mode = "GMTI"
)

// SwerlingModel selects the target RCS statistical fluctuation model (0..4).
type SwerlingModel int

const (
	Swerling0 SwerlingModel = 0 // Non-fluctuating constant RCS (0 dB fluctuation loss)
	Swerling1 SwerlingModel = 1 // Slow scan-to-scan Rayleigh (complex aircraft)
	Swerling2 SwerlingModel = 2 // Fast pulse-to-pulse Rayleigh (frequency agile)
	Swerling3 SwerlingModel = 3 // Slow dominant-scatterer + clutter (chi-square 4 DOF)
	Swerling4 SwerlingModel = 4 // Fast dominant-scatterer
)

// RadomeFit holds the maximum inscribed elliptical AESA aperture fitted into a fuselage nose.
type RadomeFit struct {
	BulkheadStationX float64 `json:"bulkhead_station_x_m"`
	ApertureWidthM   float64 `json:"aperture_width_m"`  // Azimuth major/minor axis [m]
	ApertureHeightM  float64 `json:"aperture_height_m"` // Elevation axis [m]
	EquivDiaM        float64 `json:"equiv_dia_m"`       // sqrt(W*H) [m]
	PhysicalAreaM2   float64 `json:"physical_area_m2"`  // pi/4 * W * H [m^2]
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// FitNoseAperture inspects the first fuselage of AircraftModel to find the maximum
// inscribed elliptical AESA aperture at the nose radar bulkhead (~14% of fuselage length,
// allowing wallClearanceM radial clearance for radome wall & gimbal ring).
func FitNoseAperture(m *model.AircraftModel, bulkheadFrac, wallClearanceM float64) RadomeFit {
	if !isFinite(bulkheadFrac) || bulkheadFrac <= 0 || bulkheadFrac >= 0.5 {
		bulkheadFrac = 0.14
	}
	if !isFinite(wallClearanceM) || wallClearanceM <= 0 {
		wallClearanceM = 0.08
	}
	if m == nil || len(m.Geometry.Fuselages) == 0 || len(m.Geometry.Fuselages[0].Sections) < 2 {
		d := 0.72
		return RadomeFit{
			BulkheadStationX: 2.0,
			ApertureWidthM:   d,
			ApertureHeightM:  d,
			EquivDiaM:        d,
			PhysicalAreaM2:   0.25 * math.Pi * d * d,
		}
	}
	fus := m.Geometry.Fuselages[0]
	secs := fus.Sections
	x0 := secs[0].StationX
	xEnd := secs[len(secs)-1].StationX
	if !isFinite(x0) || !isFinite(xEnd) {
		d := 0.72
		return RadomeFit{
			BulkheadStationX: 2.0,
			ApertureWidthM:   d,
			ApertureHeightM:  d,
			EquivDiaM:        d,
			PhysicalAreaM2:   0.25 * math.Pi * d * d,
		}
	}
	xBulk := x0 + bulkheadFrac*(xEnd-x0)

	// Linearly interpolate fuselage width & height at xBulk
	w, h := secs[0].Width, secs[0].Height
	for i := 1; i < len(secs); i++ {
		if xBulk <= secs[i].StationX || i == len(secs)-1 {
			dx := secs[i].StationX - secs[i-1].StationX
			t := 0.0
			if isFinite(dx) && dx > 1e-9 {
				t = (xBulk - secs[i-1].StationX) / dx
			}
			if !isFinite(t) || t < 0 {
				t = 0
			} else if t > 1 {
				t = 1
			}
			w = secs[i-1].Width + t*(secs[i].Width-secs[i-1].Width)
			h = secs[i-1].Height + t*(secs[i].Height-secs[i-1].Height)
			break
		}
	}
	if !isFinite(w) {
		w = 0.72 + 2.0*wallClearanceM
	}
	if !isFinite(h) {
		h = 0.72 + 2.0*wallClearanceM
	}
	apW := math.Max(0.30, w-2.0*wallClearanceM)
	apH := math.Max(0.30, h-2.0*wallClearanceM)
	xBulkCAD := xBulk
	if isFinite(fus.OriginCAD.X) {
		xBulkCAD += fus.OriginCAD.X
	}
	return RadomeFit{
		BulkheadStationX: xBulkCAD,
		ApertureWidthM:   apW,
		ApertureHeightM:  apH,
		EquivDiaM:        math.Sqrt(apW * apH),
		PhysicalAreaM2:   0.25 * math.Pi * apW * apH,
	}
}

// RadarSpec defines an airborne AESA fire-control radar architecture.
type RadarSpec struct {
	Name              string        `json:"name"`
	FreqHz            float64       `json:"freq_hz"`             // Carrier frequency [Hz] (e.g. 10 GHz X-band)
	ApertureWidthM    float64       `json:"aperture_width_m"`    // Physical aperture width [m]
	ApertureHeightM   float64       `json:"aperture_height_m"`   // Physical aperture height [m]
	Tech              Semiconductor `json:"tech"`                // GaN or GaAs
	TRPeakPowerW      float64       `json:"tr_peak_power_w"`     // Peak RF power per T/R module [W]
	DutyCycle         float64       `json:"duty_cycle"`          // Transmit duty factor (0.10..0.30)
	MaxScanDeg        float64       `json:"max_scan_deg"`        // Electronic scan limit [deg] (typically 60 deg)
	TriangularLattice bool          `json:"triangular_lattice"`  // True for 60-deg equilateral triangular lattice
	TaylorSidelobeDB  float64       `json:"taylor_sidelobe_db"`  // Receive Taylor weighting SLL (e.g. -35 dB)
	NoiseFigureDB     float64       `json:"noise_figure_db"`     // Receiver noise figure [dB] (~2.5 GaN, 3.5 GaAs)
	SystemLossDB      float64       `json:"system_loss_db"`      // Waveguide + radome + processing losses [dB]
	CoherentIntTimeS  float64       `json:"coherent_int_time_s"` // Coherent dwell integration time T_int [s]
	SNRMinDB          float64       `json:"snr_min_db"`          // Detection threshold SNR_min [dB] (typically 13.2 dB for Pd=0.9, Pfa=1e-6)
	LPIMode           bool          `json:"lpi_mode"`            // Low Probability of Intercept spread-spectrum waveform
	LPIProcessGainDB  float64       `json:"lpi_process_gain_db"` // Time-bandwidth product LPI gain [dB] (e.g. 20-30 dB)
}

// DerivedMetrics holds computed array physics from RadarSpec.
type DerivedMetrics struct {
	WavelengthM      float64 `json:"wavelength_m"`
	LatticeSpacingM  float64 `json:"lattice_spacing_m"` // Grating-lobe-free max spacing
	NumTRModules     int     `json:"num_tr_modules"`
	PeakPowerW       float64 `json:"peak_power_w"`
	AvgPowerW        float64 `json:"avg_power_w"`
	EffectiveAreaM2  float64 `json:"effective_area_m2"`
	PowerApertureWM2 float64 `json:"power_aperture_w_m2"` // P_avg * A_e [W*m^2]
	GainTxDB         float64 `json:"gain_tx_db"`
	GainRxDB         float64 `json:"gain_rx_db"`
	BeamwidthAzDeg   float64 `json:"beamwidth_az_deg"`
	BeamwidthElDeg   float64 `json:"beamwidth_el_deg"`
	SystemNoiseTempK float64 `json:"system_noise_temp_k"`
	GratingLobeFree  bool    `json:"grating_lobe_free"`
}

// Default5thGenAESA returns an AN/APG-77/81-class GaN LPI X-band fighter AESA fitted to fit.
func Default5thGenAESA(fit RadomeFit) RadarSpec {
	return RadarSpec{
		Name:              "5th-Gen GaN LPI AESA (APG-77v1/81 Class)",
		FreqHz:            10.0e9,
		ApertureWidthM:    fit.ApertureWidthM,
		ApertureHeightM:   fit.ApertureHeightM,
		Tech:              TechGaN,
		TRPeakPowerW:      18.0,
		DutyCycle:         0.20,
		MaxScanDeg:        60.0,
		TriangularLattice: true,
		TaylorSidelobeDB:  -38.0,
		NoiseFigureDB:     2.4,
		SystemLossDB:      4.5,
		CoherentIntTimeS:  0.040, // 40 ms coherent dwell
		SNRMinDB:          13.2,
		LPIMode:           true,
		LPIProcessGainDB:  26.0,
	}
}

// Default4thGenMSA returns an AN/APG-68-class 4th-gen pulse-Doppler mechanically scanned fighter radar.
func Default4thGenMSA(fit RadomeFit) RadarSpec {
	return RadarSpec{
		Name:              "4th-Gen Pulse-Doppler Fighter Radar (APG-68 Class)",
		FreqHz:            9.8e9,
		ApertureWidthM:    math.Min(fit.ApertureWidthM, 0.62),
		ApertureHeightM:   math.Min(fit.ApertureHeightM, 0.52),
		Tech:              TechGaAs,
		TRPeakPowerW:      6.5,
		DutyCycle:         0.10,
		MaxScanDeg:        60.0,
		TriangularLattice: false,
		TaylorSidelobeDB:  -28.0,
		NoiseFigureDB:     4.2,
		SystemLossDB:      6.5,
		CoherentIntTimeS:  0.025,
		SNRMinDB:          13.2,
		LPIMode:           false,
		LPIProcessGainDB:  0.0,
	}
}

// Derive computes exact array geometry, T/R module count, gains, beamwidths, and power-aperture product.
func (r RadarSpec) Derive() DerivedMetrics {
	freq := r.FreqHz
	if !isFinite(freq) || freq <= 0 {
		freq = 10e9
	}
	lam := SpeedOfLight / freq
	maxScanDeg := r.MaxScanDeg
	if !isFinite(maxScanDeg) || maxScanDeg <= 0 {
		maxScanDeg = 60.0
	} else if maxScanDeg > 89.0 {
		maxScanDeg = 89.0
	}
	maxScanRad := maxScanDeg * math.Pi / 180.0

	// Grating-lobe-free lattice spacing:
	// Rectangular: d <= lambda / (1 + sin(theta_max))
	// Equilateral triangular: d <= (2/sqrt(3)) * lambda / (1 + sin(theta_max))
	dMax := lam / (1.0 + math.Sin(maxScanRad))
	cellArea := dMax * dMax
	if r.TriangularLattice {
		dMax *= 2.0 / math.Sqrt(3.0)
		cellArea = 0.5 * math.Sqrt(3.0) * dMax * dMax
	}

	apW := r.ApertureWidthM
	if !isFinite(apW) || apW < 0.1 {
		apW = 0.1
	}
	apH := r.ApertureHeightM
	if !isFinite(apH) || apH < 0.1 {
		apH = 0.1
	}
	aPhys := 0.25 * math.Pi * apW * apH
	nTR := 1
	if isFinite(cellArea) && cellArea > 0 {
		nTRFloat := math.Floor(aPhys / cellArea)
		if !isFinite(nTRFloat) || nTRFloat > 1e9 {
			nTR = 1_000_000_000
		} else if nTRFloat >= 1 {
			nTR = int(nTRFloat)
		}
	}

	// Taper efficiency: uniform transmit (~0.88), Taylor receive (~0.74 for -35..-40 dB SLL)
	etaTx := 0.88
	etaRx := 0.78
	if isFinite(r.TaylorSidelobeDB) && r.TaylorSidelobeDB <= -35.0 {
		etaRx = 0.72
	}
	aEff := 0.5 * (etaTx + etaRx) * aPhys

	gTx := 4.0 * math.Pi * (etaTx * aPhys) / (lam * lam)
	gRx := 4.0 * math.Pi * (etaRx * aPhys) / (lam * lam)
	gainTxDB := 0.0
	if isFinite(gTx) && gTx > 0 {
		gainTxDB = 10.0 * math.Log10(gTx)
	}
	gainRxDB := 0.0
	if isFinite(gRx) && gRx > 0 {
		gainRxDB = 10.0 * math.Log10(gRx)
	}

	trPeak := r.TRPeakPowerW
	if !isFinite(trPeak) || trPeak < 0 {
		trPeak = 0
	}
	duty := r.DutyCycle
	if !isFinite(duty) || duty < 0 {
		duty = 0
	} else if duty > 1.0 {
		duty = 1.0
	}
	pPeak := float64(nTR) * trPeak
	pAvg := pPeak * duty

	nfDB := r.NoiseFigureDB
	if !isFinite(nfDB) {
		nfDB = 3.0
	} else if nfDB < -5.0 {
		nfDB = -5.0
	} else if nfDB > 60.0 {
		nfDB = 60.0
	}
	nfLin := math.Pow(10.0, nfDB/10.0)
	// Antenna sky noise ~100 K + receiver noise (F-1)*T0
	ts := 100.0 + (nfLin-1.0)*T0RefK
	if ts < 1.0 {
		ts = 1.0
	}

	// Half-power beamwidth ~ 1.15 * lambda / D (Taylor tapered)
	bwAz := (1.15 * lam / apW) * 180.0 / math.Pi
	bwEl := (1.15 * lam / apH) * 180.0 / math.Pi

	return DerivedMetrics{
		WavelengthM:      lam,
		LatticeSpacingM:  dMax,
		NumTRModules:     nTR,
		PeakPowerW:       pPeak,
		AvgPowerW:        pAvg,
		EffectiveAreaM2:  aEff,
		PowerApertureWM2: pAvg * aEff,
		GainTxDB:         gainTxDB,
		GainRxDB:         gainRxDB,
		BeamwidthAzDeg:   bwAz,
		BeamwidthElDeg:   bwEl,
		SystemNoiseTempK: ts,
		GratingLobeFree:  true,
	}
}

// FreeSpaceRangeM evaluates the exact closed-form monostatic Radar Range Equation:
//
//	R_max = [ (P_avg * G_t * G_r * lambda^2 * sigma * T_int) / ((4*pi)^3 * k_B * T_s * L_sys * SNR_min) ]^(1/4)
//
// All inputs are linear SI quantities (no dB).
func FreeSpaceRangeM(pAvgW, gTxLin, gRxLin, lambdaM, rcsM2, tIntS, tSysK, lossSysLin, snrMinLin float64) float64 {
	if !isFinite(pAvgW) || !isFinite(gTxLin) || !isFinite(gRxLin) || !isFinite(lambdaM) ||
		!isFinite(rcsM2) || !isFinite(tIntS) || !isFinite(tSysK) || !isFinite(lossSysLin) || !isFinite(snrMinLin) ||
		pAvgW <= 0 || gTxLin <= 0 || gRxLin <= 0 || lambdaM <= 0 || rcsM2 <= 0 || tIntS <= 0 || tSysK <= 0 || lossSysLin <= 0 || snrMinLin <= 0 {
		return 0
	}
	num := pAvgW * gTxLin * gRxLin * lambdaM * lambdaM * rcsM2 * tIntS
	fourPi := 4.0 * math.Pi
	den := fourPi * fourPi * fourPi * BoltzmannK * tSysK * lossSysLin * snrMinLin
	if isFinite(num) && isFinite(den) && den > 0 {
		res := math.Pow(num/den, 0.25)
		if isFinite(res) {
			return res
		}
	}
	// Fallback to log-space evaluation to avoid intermediate overflow/underflow
	logRatio := math.Log(pAvgW) + math.Log(gTxLin) + math.Log(gRxLin) + 2.0*math.Log(lambdaM) +
		math.Log(rcsM2) + math.Log(tIntS) -
		(3.0*math.Log(fourPi) + math.Log(BoltzmannK) + math.Log(tSysK) + math.Log(lossSysLin) + math.Log(snrMinLin))
	res := math.Exp(0.25 * logRatio)
	if !isFinite(res) {
		return 0
	}
	return res
}

// SwerlingLossDB returns the standard Blake/Skolnik fluctuation loss [dB] at Pd=0.90, Pfa=1e-6.
func SwerlingLossDB(m SwerlingModel) float64 {
	switch m {
	case Swerling0:
		return 0.0
	case Swerling1:
		return 8.3
	case Swerling2:
		return 2.4
	case Swerling3:
		return 4.3
	case Swerling4:
		return 1.3
	default:
		return 8.3
	}
}

// AtmosphericLossDBPerKm returns one-way clear-air gas + rain specific attenuation [dB/km]
// (ITU-R P.676 / P.838 fit for radar frequencies 0.1..40 GHz).
func AtmosphericLossDBPerKm(freqHz, altM, rainRateMmHr float64) float64 {
	if !isFinite(freqHz) || freqHz <= 0 {
		return 0
	}
	fGHz := freqHz * 1e-9
	if fGHz > 1000.0 {
		fGHz = 1000.0
	}
	if !isFinite(altM) {
		altM = 0
	} else if altM < -5000 {
		altM = -5000
	} else if altM > 86000 {
		altM = 86000
	}
	if !isFinite(rainRateMmHr) || rainRateMmHr < 0 {
		rainRateMmHr = 0
	}
	st := atmo.DefaultISA().Sample(altM)
	rhoRatio := st.Rho / atmo.Rho0
	// Clear-air O2 + H2O attenuation (peaks near 22 GHz H2O line)
	gas := (0.004 + 0.00018*fGHz*fGHz) * rhoRatio
	// Rain attenuation k * R^alpha (ITU-R P.838 X-band approx: k=0.0101, alpha=1.276 at 10 GHz)
	rain := 0.0
	if rainRateMmHr > 0 && altM < 6000.0 {
		kRain := 0.0001 * math.Pow(fGHz, 2.0)
		rain = kRain * math.Pow(rainRateMmHr, 1.2)
	}
	res := gas + rain
	if !isFinite(res) || res < 0 {
		return 0
	}
	return res
}

// RangeCondition configures operational propagation & tactical effects for RangeEquation.
type RangeCondition struct {
	TargetRCSM2    float64       `json:"target_rcs_m2"`
	ScanAngleDeg   float64       `json:"scan_angle_deg"`   // Off-boresight electronic scan angle [deg]
	Mode           Mode          `json:"mode"`             // Search, TWS, STT, SAR, GMTI
	Swerling       SwerlingModel `json:"swerling"`         // 0..4
	AltM           float64       `json:"alt_m"`            // Engagement altitude [m]
	RainRateMmHr   float64       `json:"rain_rate_mm_hr"`  // Rain rate [mm/hr]
	LookDown       bool          `json:"look_down"`        // True if looking down into ground clutter
	InDopplerNotch bool          `json:"in_doppler_notch"` // True if target is beaming (zero closing velocity)
}

// RangeResult holds the full detection range & link-budget breakdown.
type RangeResult struct {
	DetectionRangeM  float64 `json:"detection_range_m"`
	FreeSpaceRangeM  float64 `json:"free_space_range_m"`
	ScanLossDB       float64 `json:"scan_loss_db"` // Two-way electronic scan loss
	SwerlingLossDB   float64 `json:"swerling_loss_db"`
	AtmoLossTwoWayDB float64 `json:"atmo_loss_two_way_db"`
	ClutterLossDB    float64 `json:"clutter_loss_db"`
	ModeGainDB       float64 `json:"mode_gain_db"`
}

// DetectionRange computes the full tactical detection range including electronic scan loss
// (cos^1.3(theta) one-way => cos^2.6(theta) two-way), Swerling fluctuation loss, mode dwell
// factor, look-down ground clutter / Doppler notch, and iterative two-way atmospheric attenuation.
func (r RadarSpec) DetectionRange(cond RangeCondition) RangeResult {
	d := r.Derive()
	gTx := math.Pow(10.0, d.GainTxDB/10.0)
	gRx := math.Pow(10.0, d.GainRxDB/10.0)
	sysLossDB := r.SystemLossDB
	if !isFinite(sysLossDB) {
		sysLossDB = 0
	} else if sysLossDB < -20 {
		sysLossDB = -20
	} else if sysLossDB > 100 {
		sysLossDB = 100
	}
	snrMinDB := r.SNRMinDB
	if !isFinite(snrMinDB) {
		snrMinDB = 13.2
	} else if snrMinDB < -20 {
		snrMinDB = -20
	} else if snrMinDB > 100 {
		snrMinDB = 100
	}
	lSys := math.Pow(10.0, sysLossDB/10.0)
	snrMin := math.Pow(10.0, snrMinDB/10.0)
	tInt := r.CoherentIntTimeS
	if !isFinite(tInt) || tInt <= 0 {
		tInt = 0.03
	}

	rFree := FreeSpaceRangeM(d.AvgPowerW, gTx, gRx, d.WavelengthM, cond.TargetRCSM2, tInt, d.SystemNoiseTempK, lSys, snrMin)

	// Electronic scan loss: cos^1.3(theta) per way => 2 * (-13*log10(cos(theta))) dB two-way
	scanDeg := cond.ScanAngleDeg
	if !isFinite(scanDeg) {
		scanDeg = 0
	}
	scanRad := math.Abs(scanDeg) * math.Pi / 180.0
	if scanRad > 80.0*math.Pi/180.0 {
		scanRad = 80.0 * math.Pi / 180.0
	}
	scanLossDB := -26.0 * math.Log10(math.Cos(scanRad))

	swLossDB := SwerlingLossDB(cond.Swerling)

	// Mode dwell/gain adjustment relative to Search
	modeGainDB := 0.0
	switch cond.Mode {
	case ModeSTT:
		modeGainDB = 4.5 // Dedicated high-duty single-target dwell
	case ModeTWS:
		modeGainDB = 1.0
	case ModeSAR:
		modeGainDB = 6.0 // Long synthetic aperture coherent integration
	case ModeGMTI:
		modeGainDB = -1.5
	}

	// Look-down ground clutter & beaming Doppler notch penalty
	clutterLossDB := 0.0
	if cond.LookDown {
		clutterLossDB += 3.0
		if cond.InDopplerNotch {
			clutterLossDB += 12.0 // Target radial velocity near mainlobe clutter notch
		}
	}

	extraLossDB := scanLossDB + swLossDB + clutterLossDB - modeGainDB
	rBase := rFree * math.Pow(10.0, -extraLossDB/40.0)
	if !isFinite(rBase) || rBase < 0 {
		rBase = 0
	}

	// Fixed-point iteration for two-way atmospheric attenuation L_atmo(R)
	effFreqHz := SpeedOfLight / d.WavelengthM
	alpha := AtmosphericLossDBPerKm(effFreqHz, cond.AltM, cond.RainRateMmHr)
	rCur := rBase
	atmo2WayDB := 0.0
	if rBase > 0 {
		for i := 0; i < 20; i++ {
			atmo2WayDB = 2.0 * alpha * (rCur * 1e-3)
			rNext := rBase * math.Pow(10.0, -atmo2WayDB/40.0)
			if !isFinite(rNext) {
				rCur = 0
				atmo2WayDB = 0
				break
			}
			if math.Abs(rNext-rCur) < 1.0 {
				rCur = rNext
				break
			}
			rCur = 0.5 * (rCur + rNext)
		}
	}

	return RangeResult{
		DetectionRangeM:  rCur,
		FreeSpaceRangeM:  rFree,
		ScanLossDB:       scanLossDB,
		SwerlingLossDB:   swLossDB,
		AtmoLossTwoWayDB: atmo2WayDB,
		ClutterLossDB:    clutterLossDB,
		ModeGainDB:       modeGainDB,
	}
}

// RWRInterceptRangeM computes the maximum range [m] at which an adversary RWR / ESM
// receiver (sensitivity esmSensDBm [dBm], antenna gain esmGainDBi [dBi]) can intercept
// this radar's emissions. LPI spread-spectrum mode reduces peak PSD by LPIProcessGainDB.
func (r RadarSpec) RWRInterceptRangeM(esmSensDBm, esmGainDBi float64) float64 {
	if !isFinite(esmSensDBm) || !isFinite(esmGainDBi) {
		return 0
	}
	d := r.Derive()
	gTx := math.Pow(10.0, d.GainTxDB/10.0)
	gESM := math.Pow(10.0, esmGainDBi/10.0)
	sMinW := math.Pow(10.0, (esmSensDBm-30.0)/10.0)
	lESM := math.Pow(10.0, 3.0/10.0) // 3 dB polarization/cable mismatch

	// Effective peak ERP seen by wideband RWR: LPI spreads energy over wide bandwidth
	// and uses power management, reducing interceptable peak spectral density by LPIProcessGainDB.
	pEff := d.PeakPowerW
	if r.LPIMode && isFinite(r.LPIProcessGainDB) && r.LPIProcessGainDB > 0 {
		pEff /= math.Pow(10.0, r.LPIProcessGainDB/10.0)
	}
	num := pEff * gTx * gESM * d.WavelengthM * d.WavelengthM
	den := math.Pow(4.0*math.Pi, 2) * sMinW * lESM
	if !isFinite(num) || !isFinite(den) || den <= 0 || num <= 0 {
		return 0
	}
	res := math.Sqrt(num / den)
	if !isFinite(res) {
		return 0
	}
	return res
}
