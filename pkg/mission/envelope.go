package mission

import (
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/structures"
)

// FlightEnvelopeInput configures coupled V-n and Altitude-Mach flight envelope generation.
type FlightEnvelopeInput struct {
	Model     AircraftPerfModel       `json:"-"`
	MassKg    float64                 `json:"mass_kg"`
	MAC       float64                 `json:"mac_m"`
	AltM      float64                 `json:"alt_m"`      // Reference altitude for V-n gust alleviation
	CLAlpha   float64                 `json:"cl_alpha"`   // Lift curve slope (1/rad, default 5.0)
	CLMaxPos  float64                 `json:"cl_max_pos"` // Positive CL_max (default from Model.CLMaxClean)
	CLMaxNeg  float64                 `json:"cl_max_neg"` // Negative CL_max magnitude (default 0.65*CLMaxPos)
	NLimitPos float64                 `json:"n_limit_pos"`
	NLimitNeg float64                 `json:"n_limit_neg"`
	VCEAS     float64                 `json:"vc_eas_m_s"` // Cruise EAS (0 = auto)
	VDEAS     float64                 `json:"vd_eas_m_s"` // Dive EAS (0 = auto)
	MaxMach   float64                 `json:"max_mach"`   // Thermal/structural Mach cap (default 2.0)
	MaxQPa    float64                 `json:"max_q_pa"`   // Structural dynamic pressure cap (0 = derived from V_D)
	MaxAltM   float64                 `json:"max_alt_m"`  // Upper altitude sweep bound (default 22000 m)
	AltSteps  int                     `json:"alt_steps"`  // Altitude sample count (default 28)
	Standard  structures.LoadStandard `json:"standard"`
}

// AltMachPoint stores the valid Mach corridor at one altitude slice.
type AltMachPoint struct {
	AltM          float64 `json:"alt_m"`
	MachMin       float64 `json:"mach_min"`        // 1-g stall / buffet left boundary
	MachMax       float64 `json:"mach_max"`        // Governing right boundary (min of thrust, q_max, MaxMach)
	MachThrustMax float64 `json:"mach_thrust_max"` // Pure T == D upper Mach
	MachQMax      float64 `json:"mach_q_max"`      // Dynamic pressure limit Mach
	MaxPsMS       float64 `json:"max_ps_m_s"`      // Peak 1-g Specific Excess Power at this altitude
}

// FlightEnvelopeResult holds the closed V-n diagram and closed Altitude-Mach flight envelope.
type FlightEnvelopeResult struct {
	Vn                structures.VnEnvelope `json:"vn"`
	AltMach           []AltMachPoint        `json:"alt_mach"`
	StallCurveMach    []float64             `json:"stall_curve_mach"`
	StallCurveAltM    []float64             `json:"stall_curve_alt_m"`
	UpperCurveMach    []float64             `json:"upper_curve_mach"`
	UpperCurveAltM    []float64             `json:"upper_curve_alt_m"`
	CeilingAltM       float64               `json:"ceiling_alt_m"`
	MaxAchievableMach float64               `json:"max_achievable_mach"`
	MinStallSpeedEAS  float64               `json:"min_stall_speed_eas_m_s"`
	MaxQPa            float64               `json:"max_q_pa"`
}

// ComputeFlightEnvelope builds a coupled V-n diagram (using real CL_max and NLimitPos/NLimitNeg)
// and an Altitude-Mach flight envelope bounded by 1-g stall, thrust ceiling, q_max, and MaxMach.
func ComputeFlightEnvelope(in FlightEnvelopeInput) (FlightEnvelopeResult, error) {
	if err := validatePerfModel(in.Model); err != nil {
		return FlightEnvelopeResult{}, err
	}
	if !isFinite(in.MassKg) || in.MassKg <= 0 {
		return FlightEnvelopeResult{}, errors.New("mission: MassKg must be finite and > 0")
	}
	altRef := in.AltM
	if !isFinite(altRef) || altRef < 0 {
		altRef = 0
	}
	mac := in.MAC
	if !isFinite(mac) || mac <= 0 {
		mac = math.Sqrt(in.Model.WingAreaM2) * 0.35
	}
	clAlpha := in.CLAlpha
	if !isFinite(clAlpha) || clAlpha <= 0.5 {
		clAlpha = 5.0
	}
	clMaxPos := in.CLMaxPos
	if !isFinite(clMaxPos) || clMaxPos <= 0 {
		clMaxPos = in.Model.CLMaxClean(0.2)
	}
	if !isFinite(clMaxPos) || clMaxPos < 0.5 {
		clMaxPos = 1.4
	}
	clMaxNeg := math.Abs(in.CLMaxNeg)
	if !isFinite(clMaxNeg) || clMaxNeg < 0.3 {
		clMaxNeg = math.Max(0.6, 0.65*clMaxPos)
	}

	std := in.Standard
	if std == "" {
		std = structures.StdFAR23Normal
	}
	isa := atmo.DefaultISA()
	atmRef := isa.Sample(altRef)

	vn := structures.GenerateVnEnvelope(structures.VnInput{
		Standard:   std,
		MassKg:     in.MassKg,
		WingAreaM2: in.Model.WingAreaM2,
		MAC:        mac,
		AltGeomM:   altRef,
		RhoKgM3:    atmRef.Rho,
		CLAlpha:    clAlpha,
		CLMaxPos:   clMaxPos,
		CLMaxNeg:   clMaxNeg,
		VCEAS:      in.VCEAS,
		VDEAS:      in.VDEAS,
		CustomNMax: in.NLimitPos,
		CustomNMin: in.NLimitNeg,
	})

	maxQPa := in.MaxQPa
	if !isFinite(maxQPa) || maxQPa <= 0 {
		maxQPa = 0.5 * atmo.Rho0 * vn.VD * vn.VD
	}
	maxMach := in.MaxMach
	if !isFinite(maxMach) || maxMach <= 0.05 {
		maxMach = 2.0
	}
	maxAlt := in.MaxAltM
	if !isFinite(maxAlt) || maxAlt <= 0 {
		maxAlt = 22000.0
	}
	altSteps := in.AltSteps
	if altSteps < 6 {
		altSteps = 28
	}
	if altSteps > 120 {
		altSteps = 120
	}

	const g0 = atmo.G0
	w := in.MassKg * g0

	evalExcess := func(altM, rho, speedOfSound, mach float64) (excessN, psMS float64) {
		v := mach * speedOfSound
		qS := 0.5 * rho * v * v * in.Model.WingAreaM2
		cl := w / math.Max(qS, 1e-3)
		cd := in.Model.CD0(mach) + in.Model.KInduced(mach)*cl*cl
		drag := qS * cd
		thrust, _ := in.Model.ThrustTSFC(mach, altM, 1.0)
		excessN = thrust - drag
		psMS = excessN * v / w
		return excessN, psMS
	}

	res := FlightEnvelopeResult{
		Vn:               vn,
		AltMach:          make([]AltMachPoint, 0, altSteps+1),
		MinStallSpeedEAS: vn.VS1,
		MaxQPa:           maxQPa,
	}

	for i := 0; i <= altSteps; i++ {
		alt := maxAlt * float64(i) / float64(altSteps)
		atm := isa.Sample(alt)
		if atm.Rho <= 1e-6 || atm.SpeedOfSound <= 1.0 {
			break
		}
		vStall := math.Sqrt(2.0 * w / (atm.Rho * in.Model.WingAreaM2 * clMaxPos))
		mStall := vStall / atm.SpeedOfSound
		vQMax := math.Sqrt(2.0 * maxQPa / atm.Rho)
		mQMax := vQMax / atm.SpeedOfSound
		mCap := math.Min(maxMach, mQMax)
		if mStall >= mCap {
			break
		}

		// Sweep Mach corridor [mStall, mCap] to find thrust-feasible interval [mLo, mHi].
		const mSamples = 48
		foundFeasible := false
		mFeasMin := mStall
		mFeasMax := mStall
		bestPs := -1e9
		prevM := mStall
		prevEx, _ := evalExcess(alt, atm.Rho, atm.SpeedOfSound, mStall)
		if prevEx >= 0 {
			foundFeasible = true
			mFeasMin = mStall
			mFeasMax = mStall
		}
		for j := 0; j <= mSamples; j++ {
			m := mStall + (mCap-mStall)*float64(j)/float64(mSamples)
			ex, ps := evalExcess(alt, atm.Rho, atm.SpeedOfSound, m)
			if ps > bestPs {
				bestPs = ps
			}
			if ex >= 0 {
				if !foundFeasible {
					// Refine lower crossing between prevM and m.
					if j > 0 && prevEx < 0 {
						frac := -prevEx / math.Max(ex-prevEx, 1e-9)
						mFeasMin = prevM + frac*(m-prevM)
					} else {
						mFeasMin = m
					}
					foundFeasible = true
				}
				mFeasMax = m
			} else if foundFeasible && prevEx >= 0 {
				// Refine upper thrust == drag crossing between prevM and m.
				frac := prevEx / math.Max(prevEx-ex, 1e-9)
				mFeasMax = prevM + frac*(m-prevM)
				break
			}
			prevM = m
			prevEx = ex
		}

		if !foundFeasible || mFeasMax <= mFeasMin {
			// Envelope closed below this altitude.
			if len(res.AltMach) > 0 {
				break
			}
			continue
		}

		pt := AltMachPoint{
			AltM:          alt,
			MachMin:       mFeasMin,
			MachMax:       mFeasMax,
			MachThrustMax: mFeasMax,
			MachQMax:      mQMax,
			MaxPsMS:       math.Max(0, bestPs),
		}
		res.AltMach = append(res.AltMach, pt)
		res.CeilingAltM = alt
		if mFeasMax > res.MaxAchievableMach {
			res.MaxAchievableMach = mFeasMax
		}
	}

	// Build closed-ready boundary series for direct interactive chart plotting.
	n := len(res.AltMach)
	res.StallCurveMach = make([]float64, 0, n+1)
	res.StallCurveAltM = make([]float64, 0, n+1)
	res.UpperCurveMach = make([]float64, 0, n+1)
	res.UpperCurveAltM = make([]float64, 0, n+1)
	for _, p := range res.AltMach {
		res.StallCurveMach = append(res.StallCurveMach, p.MachMin)
		res.StallCurveAltM = append(res.StallCurveAltM, p.AltM)
		res.UpperCurveMach = append(res.UpperCurveMach, p.MachMax)
		res.UpperCurveAltM = append(res.UpperCurveAltM, p.AltM)
	}
	// Join top of envelope cleanly at ceiling midpoint.
	if n > 0 {
		top := res.AltMach[n-1]
		midM := 0.5 * (top.MachMin + top.MachMax)
		res.StallCurveMach = append(res.StallCurveMach, midM)
		res.StallCurveAltM = append(res.StallCurveAltM, top.AltM)
		res.UpperCurveMach = append(res.UpperCurveMach, midM)
		res.UpperCurveAltM = append(res.UpperCurveAltM, top.AltM)
	}

	return res, nil
}
