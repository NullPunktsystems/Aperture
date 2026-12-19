package export

import (
	"math"
	"strconv"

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

	sqrtRoll := math.Sqrt(rollAccel)
	sqrtPitch := math.Sqrt(pitchAccel)
	rllP := clampRange(6.5/sqrtRoll, 0.4, 3.8)
	ptchP := clampRange(7.2/sqrtPitch, 0.5, 4.2)

	// Differential aileron PWM travel asymmetry around 1500 us neutral.
	kDiff := clampRange(in.Mixer.AileronDifferential, 0.0, 0.8)
	ailUpPWM := int(math.Round(500.0 * (1.0 + 0.15*kDiff)))
	ailDnPWM := int(math.Round(500.0 / (1.0 + 0.55*kDiff)))
	if ailUpPWM > 600 {
		ailUpPWM = 600
	}

	tkFlapPct := int(math.Round(clampRange(100.0*tkFlapDeg/40.0, 0, 100)))
	landFlapPct := int(math.Round(clampRange(100.0*landFlapDeg/40.0, 0, 100)))

	buf := make([]byte, 0, 2048)
	buf = append(buf, "# ArduPilot (ArduPlane / QuadPlane) Parameter File\n# Airframe: "...)
	buf = append(buf, in.AircraftName...)
	buf = append(buf, "\n# Mass_kg: "...)
	buf = strconv.AppendFloat(buf, in.MassKg, 'f', 3, 64)
	buf = append(buf, " | CG_CAD_m: ("...)
	buf = strconv.AppendFloat(buf, in.CGCAD.X, 'f', 4, 64)
	buf = append(buf, ", "...)
	buf = strconv.AppendFloat(buf, in.CGCAD.Y, 'f', 4, 64)
	buf = append(buf, ", "...)
	buf = strconv.AppendFloat(buf, in.CGCAD.Z, 'f', 4, 64)
	buf = append(buf, ")\n# Inertia_kgm2: Ixx="...)
	buf = strconv.AppendFloat(buf, in.IxxKgM2, 'f', 4, 64)
	buf = append(buf, " Iyy="...)
	buf = strconv.AppendFloat(buf, in.IyyKgM2, 'f', 4, 64)
	buf = append(buf, " Izz="...)
	buf = strconv.AppendFloat(buf, in.IzzKgM2, 'f', 4, 64)
	buf = append(buf, " Ixz="...)
	buf = strconv.AppendFloat(buf, in.IxzKgM2, 'f', 4, 64)
	buf = append(buf, "\n# RefGeom: S="...)
	buf = strconv.AppendFloat(buf, in.SRefM2, 'f', 4, 64)
	buf = append(buf, " m^2 | b="...)
	buf = strconv.AppendFloat(buf, in.BRefM, 'f', 4, 64)
	buf = append(buf, " m | c_bar="...)
	buf = strconv.AppendFloat(buf, in.CRefM, 'f', 4, 64)
	buf = append(buf, " m\n"...)

	servo1Fn := "4"  // Left Aileron
	servo2Fn := "19" // Elevator
	servo4Fn := "21" // Rudder
	servo2Rev := "0"
	switch in.Topology {
	case TopologyFlyingWing:
		servo1Fn = "77" // Elevon Left
		servo2Fn = "78" // Elevon Right
		servo4Fn = "0"  // Disabled (tailless)
	case TopologyVTail:
		servo2Fn = "79" // V-Tail Left Ruddervator
		servo4Fn = "80" // V-Tail Right Ruddervator
	case TopologyCanard:
		servo2Fn = "19" // Forward Canard Pitch
		servo2Rev = "1" // Inverted relative to aft elevator
	}

	rllRateP := clampRange(0.28*rllP, 0.04, 0.45)
	rllRateFF := clampRange(0.55/sqrtRoll, 0.10, 1.20)
	ptchRateP := clampRange(0.30*ptchP, 0.04, 0.50)
	ptchRateFF := clampRange(0.60/sqrtPitch, 0.10, 1.40)

	// TECS climb/sink and cruise throttle estimates from thrust-to-weight and L/D.
	twRatio := in.Propulsion.MaxThrustN / math.Max(in.MassKg*9.80665, 1.0)
	clmbMax := clampRange(math.Max(2.5, vTrim*(twRatio-0.10)), 2.5, 15.0)
	sinkMin := clampRange(vMin*0.08, 1.0, 4.0)
	sinkMax := clampRange(vMin*0.20, 3.0, 10.0)
	cruiseThr := int(math.Round(clampRange(100.0*(0.12/math.Max(twRatio, 0.15)), 25.0, 75.0)))

	addStr := func(name, val string) {
		buf = append(buf, name...)
		buf = append(buf, ',')
		buf = append(buf, val...)
		buf = append(buf, '\n')
	}
	addInt := func(name string, val int) {
		buf = append(buf, name...)
		buf = append(buf, ',')
		buf = strconv.AppendInt(buf, int64(val), 10)
		buf = append(buf, '\n')
	}
	addFloat := func(name string, val float64, prec int) {
		buf = append(buf, name...)
		buf = append(buf, ',')
		buf = strconv.AppendFloat(buf, val, 'f', prec, 64)
		buf = append(buf, '\n')
	}

	// Servo function assignments & differential travel stops
	addStr("SERVO1_FUNCTION", servo1Fn)
	addInt("SERVO1_MIN", 1500-ailUpPWM)
	addStr("SERVO1_TRIM", "1500")
	addInt("SERVO1_MAX", 1500+ailDnPWM)
	addStr("SERVO2_FUNCTION", servo2Fn)
	addStr("SERVO2_REVERSED", servo2Rev)
	addStr("SERVO2_MIN", "1100")
	addInt("SERVO2_TRIM", 1500+int(math.Round(elevTrimDeg*12.0)))
	addStr("SERVO2_MAX", "1900")
	addStr("SERVO3_FUNCTION", "70")
	addStr("SERVO3_MIN", "1000")
	addStr("SERVO3_TRIM", "1000")
	addStr("SERVO3_MAX", "2000")
	addStr("SERVO4_FUNCTION", servo4Fn)
	addStr("SERVO4_MIN", "1100")
	addStr("SERVO4_TRIM", "1500")
	addStr("SERVO4_MAX", "1900")
	addStr("SERVO5_FUNCTION", "84")
	addStr("SERVO5_MIN", "1100")
	addStr("SERVO5_TRIM", "1100")
	addStr("SERVO5_MAX", "1900")
	addStr("SERVO6_FUNCTION", "84")
	addStr("SERVO6_MIN", "1100")
	addStr("SERVO6_TRIM", "1100")
	addStr("SERVO6_MAX", "1900")
	addStr("SERVO7_FUNCTION", "4")
	addInt("SERVO7_MIN", 1500-ailDnPWM)
	addStr("SERVO7_TRIM", "1500")
	addInt("SERVO7_MAX", 1500+ailUpPWM)
	addStr("SERVO8_FUNCTION", "16")
	addStr("SERVO8_MIN", "1100")
	addStr("SERVO8_TRIM", "1100")
	addStr("SERVO8_MAX", "1900")

	// ArduPlane 4.2+ Roll & Pitch Rate PID/FF Controllers
	addFloat("RLL_RATE_P", rllRateP, 4)
	addFloat("RLL_RATE_I", 0.35*rllRateP, 4)
	addFloat("RLL_RATE_D", 0.015*rllRateP, 4)
	addFloat("RLL_RATE_FF", rllRateFF, 4)
	addStr("RLL_RATE_IMAX", "0.6660")
	addFloat("PTCH_RATE_P", ptchRateP, 4)
	addFloat("PTCH_RATE_I", 0.40*ptchRateP, 4)
	addFloat("PTCH_RATE_D", 0.015*ptchRateP, 4)
	addFloat("PTCH_RATE_FF", ptchRateFF, 4)
	addStr("PTCH_RATE_IMAX", "0.6660")

	// Legacy RLL2SRV/PTCH2SRV attitude-to-servo gains for backward compatibility
	addFloat("RLL2SRV_P", rllP, 4)
	addFloat("RLL2SRV_I", 0.22*rllP, 4)
	addFloat("RLL2SRV_D", 0.05*rllP, 4)
	addStr("RLL2SRV_TCONST", "0.5000")
	addStr("RLL2SRV_RMAX", "75")
	addFloat("PTCH2SRV_P", ptchP, 4)
	addFloat("PTCH2SRV_I", 0.25*ptchP, 4)
	addFloat("PTCH2SRV_D", 0.06*ptchP, 4)
	addStr("PTCH2SRV_TCONST", "0.5000")
	addStr("PTCH2SRV_RLL", "1.0500")

	// ArduPlane 4.2+ Airspeed & TECS Total Energy Control System
	addFloat("AIRSPEED_CRUISE", vTrim, 1)
	addFloat("AIRSPEED_MIN", vMin, 1)
	addFloat("AIRSPEED_MAX", vMax, 1)
	addInt("TECS_CRUISE_THR", cruiseThr)
	addFloat("TECS_CLMB_MAX", clmbMax, 2)
	addFloat("TECS_SINK_MIN", sinkMin, 2)
	addFloat("TECS_SINK_MAX", sinkMax, 2)
	addStr("TECS_TIME_CONST", "5.00")
	addStr("TECS_PTCH_DAMP", "0.30")

	// ARI, Flap-to-Elevator Pitch Compensation, and Dynamic-Pressure Q-Feel Scaling
	addFloat("KFF_RDDRMIX", clampRange(in.Mixer.ARI.KARI, 0.0, 2.0), 4)
	addFloat("KFF_FLAPMIX", clampRange(in.Mixer.FlapPitch.Evaluate(math.Max(1.0, landFlapDeg))/25.0, -1.0, 1.0), 4)
	addFloat("SCALING_SPEED", scalingSpeed, 2)
	addFloat("ARSPD_FBW_MIN", vMin, 1)
	addFloat("ARSPD_FBW_MAX", vMax, 1)
	addInt("TRIM_ARSPD_CM", int(math.Round(vTrim*100.0)))
	addFloat("PTCH_TRIM_DEG", firstCruiseAlpha(in.Phases), 2)

	// Phase Flap Schedules
	addInt("FLAP_1_PERCNT", tkFlapPct)
	addFloat("FLAP_1_SPEED", vMin*1.35, 1)
	addInt("FLAP_2_PERCNT", landFlapPct)
	addFloat("FLAP_2_SPEED", vMin*1.15, 1)
	addInt("TKOFF_FLAP_PCNT", tkFlapPct)
	addInt("LAND_FLAP_PERCNT", landFlapPct)

	switch in.Topology {
	case TopologyFlyingWing:
		addStr("ELEVON_OUTPUT", "1")
		addStr("MIXING_GAIN", "0.5000")
	case TopologyVTail:
		addStr("VTAIL_OUTPUT", "1")
		addStr("MIXING_GAIN", "0.5000")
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
	addInt("Q_ENABLE", qEnable)
	addInt("Q_TILT_MASK", qTiltMask)
	addFloat("Q_TILT_MAX", qTiltMax, 1)
	addStr("Q_TILT_TYPE", "0")
	addStr("Q_TILT_RATE_UP", "40")
	addStr("Q_TILT_RATE_DN", "25")
	addStr("Q_TRANSITION_MS", "4500")
	addFloat("Q_ASSIST_SPEED", qAssistSpeed, 2)

	return buf, nil
}

func clampRange(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		if lo > 0 {
			return lo
		}
		if hi < 0 {
			return hi
		}
		return 0
	}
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
