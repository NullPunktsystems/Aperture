package export

import (
	"bytes"
	"fmt"
	"math"

	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
)

// ExportArduPilot generates an ArduPlane / QuadPlane (.param) file containing
// SERVO*_FUNCTION, RLL2SRV_*, PTCH2SRV_*, KFF_RDDRMIX, FLAP_*, airspeed/Q-feel
// scaling, and Q_* VTOL transition parameters.
func ExportArduPilot(in ExportInput) ([]byte, error) {
	if err := CheckLicenseGate(in.Model); err != nil {
		return nil, err
	}
	if err := ValidateExportInput(in); err != nil {
		return nil, err
	}

	vMin, vTrim, vMax, tkFlapDeg, landFlapDeg, elevTrimDeg := phaseSpeeds(in.Phases)
	qCorner := in.Mixer.QFeel.QCornerPa
	if qCorner <= 0 {
		qCorner = 0.5 * 1.225 * vTrim * vTrim
	}
	scalingSpeed := math.Sqrt(2.0 * qCorner / 1.225)

	// Scale PID loops cleanly from moments of inertia vs dynamic pressure surface authority.
	qS := qCorner * in.SRefM2
	rollAccel := math.Max(0.5, qS*in.BRefM*math.Abs(in.Aero.Clda)/in.IxxKgM2)
	pitchAccel := math.Max(0.5, qS*in.CRefM*math.Abs(in.Aero.Cmde)/in.IyyKgM2)

	rllP := clampRange(6.5/math.Sqrt(rollAccel), 0.4, 3.8)
	ptchP := clampRange(7.2/math.Sqrt(pitchAccel), 0.5, 4.2)

	// Differential aileron PWM travel asymmetry around 1500 us neutral.
	kDiff := clampRange(in.Mixer.AileronDifferential, 0.0, 0.8)
	ailUpPWM := int(math.Round(500.0 * (1.0 + 0.15*kDiff)))
	ailDnPWM := int(math.Round(500.0 / (1.0 + 0.55*kDiff)))
	if ailUpPWM > 600 {
		ailUpPWM = 600
	}

	tkFlapPct := int(math.Round(clampRange(100.0*tkFlapDeg/40.0, 0, 100)))
	landFlapPct := int(math.Round(clampRange(100.0*landFlapDeg/40.0, 0, 100)))

	var buf bytes.Buffer
	fmt.Fprintf(&buf, "# ArduPilot (ArduPlane / QuadPlane) Parameter File\n")
	fmt.Fprintf(&buf, "# Airframe: %s\n", in.AircraftName)
	fmt.Fprintf(&buf, "# Mass_kg: %.3f | CG_CAD_m: (%.4f, %.4f, %.4f)\n",
		in.MassKg, in.CGCAD.X, in.CGCAD.Y, in.CGCAD.Z)
	fmt.Fprintf(&buf, "# Inertia_kgm2: Ixx=%.4f Iyy=%.4f Izz=%.4f Ixz=%.4f\n",
		in.IxxKgM2, in.IyyKgM2, in.IzzKgM2, in.IxzKgM2)
	fmt.Fprintf(&buf, "# RefGeom: S=%.4f m^2 | b=%.4f m | c_bar=%.4f m\n",
		in.SRefM2, in.BRefM, in.CRefM)

	type param struct {
		name string
		val  string
	}
	params := []param{
		// Servo function assignments & differential travel stops
		{"SERVO1_FUNCTION", "4"}, // Left Aileron
		{"SERVO1_MIN", fmt.Sprintf("%d", 1500-ailUpPWM)},
		{"SERVO1_TRIM", "1500"},
		{"SERVO1_MAX", fmt.Sprintf("%d", 1500+ailDnPWM)},
		{"SERVO2_FUNCTION", "19"}, // Elevator
		{"SERVO2_MIN", "1100"},
		{"SERVO2_TRIM", fmt.Sprintf("%d", 1500+int(math.Round(elevTrimDeg*12.0)))},
		{"SERVO2_MAX", "1900"},
		{"SERVO3_FUNCTION", "70"}, // Throttle
		{"SERVO3_MIN", "1000"},
		{"SERVO3_TRIM", "1000"},
		{"SERVO3_MAX", "2000"},
		{"SERVO4_FUNCTION", "21"}, // Rudder
		{"SERVO4_MIN", "1100"},
		{"SERVO4_TRIM", "1500"},
		{"SERVO4_MAX", "1900"},
		{"SERVO5_FUNCTION", "84"}, // Flap Auto Left
		{"SERVO5_MIN", "1100"},
		{"SERVO5_TRIM", "1100"},
		{"SERVO5_MAX", "1900"},
		{"SERVO6_FUNCTION", "84"}, // Flap Auto Right
		{"SERVO6_MIN", "1100"},
		{"SERVO6_TRIM", "1100"},
		{"SERVO6_MAX", "1900"},
		{"SERVO7_FUNCTION", "4"}, // Right Aileron (independent differential servo)
		{"SERVO7_MIN", fmt.Sprintf("%d", 1500-ailDnPWM)},
		{"SERVO7_TRIM", "1500"},
		{"SERVO7_MAX", fmt.Sprintf("%d", 1500+ailUpPWM)},
		{"SERVO8_FUNCTION", "16"}, // Spoiler / Airbrake
		{"SERVO8_MIN", "1100"},
		{"SERVO8_TRIM", "1100"},
		{"SERVO8_MAX", "1900"},

		// Roll & Pitch attitude-to-servo controllers
		{"RLL2SRV_P", fmt.Sprintf("%.4f", rllP)},
		{"RLL2SRV_I", fmt.Sprintf("%.4f", 0.22*rllP)},
		{"RLL2SRV_D", fmt.Sprintf("%.4f", 0.05*rllP)},
		{"RLL2SRV_TCONST", "0.5000"},
		{"RLL2SRV_RMAX", "75"},
		{"PTCH2SRV_P", fmt.Sprintf("%.4f", ptchP)},
		{"PTCH2SRV_I", fmt.Sprintf("%.4f", 0.25*ptchP)},
		{"PTCH2SRV_D", fmt.Sprintf("%.4f", 0.06*ptchP)},
		{"PTCH2SRV_TCONST", "0.5000"},
		{"PTCH2SRV_RLL", "1.0500"},

		// ARI, Flap-to-Elevator Pitch Compensation, and Dynamic-Pressure Q-Feel Scaling
		{"KFF_RDDRMIX", fmt.Sprintf("%.4f", clampRange(in.Mixer.ARI.KARI, 0.0, 2.0))},
		{"KFF_FLAPMIX", fmt.Sprintf("%.4f", clampRange(in.Mixer.FlapPitch.Evaluate(math.Max(1.0, landFlapDeg))/25.0, -1.0, 1.0))},
		{"SCALING_SPEED", fmt.Sprintf("%.2f", scalingSpeed)},
		{"ARSPD_FBW_MIN", fmt.Sprintf("%.1f", vMin)},
		{"ARSPD_FBW_MAX", fmt.Sprintf("%.1f", vMax)},
		{"TRIM_ARSPD_CM", fmt.Sprintf("%d", int(math.Round(vTrim*100.0)))},
		{"PTCH_TRIM_DEG", fmt.Sprintf("%.2f", firstCruiseAlpha(in.Phases))},

		// Phase Flap Schedules
		{"FLAP_1_PERCNT", fmt.Sprintf("%d", tkFlapPct)},
		{"FLAP_1_SPEED", fmt.Sprintf("%.1f", vMin*1.35)},
		{"FLAP_2_PERCNT", fmt.Sprintf("%d", landFlapPct)},
		{"FLAP_2_SPEED", fmt.Sprintf("%.1f", vMin*1.15)},
		{"TKOFF_FLAP_PCNT", fmt.Sprintf("%d", tkFlapPct)},
		{"LAND_FLAP_PERCNT", fmt.Sprintf("%d", landFlapPct)},
	}

	// QuadPlane / Tiltrotor Q_* transition parameters.
	qEnable := 0
	qTiltMask := 0
	qTiltMax := 45.0
	qAssistSpeed := vMin * 1.10
	if in.Propulsion.IsVTOLTilt {
		qEnable = 1
		nEng := max(1, min(8, in.Propulsion.EngineCount))
		qTiltMask = (1 << nEng) - 1
		qTiltMax = clampRange(in.Propulsion.MaxTiltDeg, 15.0, 100.0)
		for _, ph := range in.Phases {
			if ph.ID == flightfcs.PhaseTransition && ph.RefSpeedMS > 0 {
				qAssistSpeed = ph.RefSpeedMS
			}
		}
	}
	params = append(params,
		param{"Q_ENABLE", fmt.Sprintf("%d", qEnable)},
		param{"Q_TILT_MASK", fmt.Sprintf("%d", qTiltMask)},
		param{"Q_TILT_MAX", fmt.Sprintf("%.1f", qTiltMax)},
		param{"Q_TILT_TYPE", "0"}, // Continuous servo tilt
		param{"Q_TILT_RATE_UP", "40"},
		param{"Q_TILT_RATE_DN", "25"},
		param{"Q_TRANSITION_MS", "4500"},
		param{"Q_ASSIST_SPEED", fmt.Sprintf("%.2f", qAssistSpeed)},
	)

	for _, p := range params {
		fmt.Fprintf(&buf, "%s,%s\n", p.name, p.val)
	}
	return buf.Bytes(), nil
}

func clampRange(v, lo, hi float64) float64 {
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func firstCruiseAlpha(phases []flightfcs.PhaseSchedule) float64 {
	for _, p := range phases {
		if p.ID == flightfcs.PhaseCruise {
			return p.Trim.AlphaTrimDeg
		}
	}
	return 2.0
}
