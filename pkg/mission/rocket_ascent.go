package mission

import (
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

// RocketAscentConfig configures a vertical or rail-guided sounding rocket ascent simulation.
type RocketAscentConfig struct {
	DryAirframeMassKg float64                  `json:"dry_airframe_mass_kg"` // Airframe + payload mass excluding motor
	Motor             *RocketMotor             `json:"motor"`
	RocketAero        highspeed.RocketBodySpec `json:"rocket_aero"`
	LaunchAltM        float64                  `json:"launch_alt_m"`     // Launch pad elevation ASL (m)
	RailLengthM       float64                  `json:"rail_length_m"`    // Launch rail length (m, default 3.0)
	LaunchAngleDeg    float64                  `json:"launch_angle_deg"` // Elevation from horizontal (deg, default 90.0)
	DtS               float64                  `json:"dt_s"`             // RK4 integration timestep (s, default 0.01)
	MaxTimeS          float64                  `json:"max_time_s"`       // Safety cap (s, default 300.0)
}

// RocketAscentPoint stores one time-history sample of a sounding rocket ascent.
type RocketAscentPoint struct {
	TimeS           float64 `json:"time_s"`
	AltM            float64 `json:"alt_m"`
	DownrangeM      float64 `json:"downrange_m"`
	VelMS           float64 `json:"vel_m_s"`
	VelZMS          float64 `json:"vel_z_m_s"`
	AccelMS2        float64 `json:"accel_m_s2"`
	Mach            float64 `json:"mach"`
	DynamicPressPa  float64 `json:"dynamic_press_pa"`
	ThrustN         float64 `json:"thrust_n"`
	DragN           float64 `json:"drag_n"`
	MassKg          float64 `json:"mass_kg"`
	CD              float64 `json:"cd"`
	StaticMarginCal float64 `json:"static_margin_cal"`
	OnRail          bool    `json:"on_rail"`
	Powered         bool    `json:"powered"`
}

// RocketAscentResult summarizes rail exit, burnout, Max-Q, Max-Mach, and apogee metrics.
type RocketAscentResult struct {
	LiftoffMassKg      float64             `json:"liftoff_mass_kg"`
	BurnoutMassKg      float64             `json:"burnout_mass_kg"`
	LiftoffTWR         float64             `json:"liftoff_twr"`
	RailExitTimeS      float64             `json:"rail_exit_time_s"`
	RailExitVelMS      float64             `json:"rail_exit_vel_m_s"`
	RailExitAccelG     float64             `json:"rail_exit_accel_g"`
	BurnoutTimeS       float64             `json:"burnout_time_s"`
	BurnoutAltM        float64             `json:"burnout_alt_m"`
	BurnoutVelMS       float64             `json:"burnout_vel_m_s"`
	BurnoutMach        float64             `json:"burnout_mach"`
	MaxQPa             float64             `json:"max_q_pa"`
	MaxQTimeS          float64             `json:"max_q_time_s"`
	MaxQAltM           float64             `json:"max_q_alt_m"`
	MaxQMach           float64             `json:"max_q_mach"`
	MaxMach            float64             `json:"max_mach"`
	MaxMachTimeS       float64             `json:"max_mach_time_s"`
	MaxMachAltM        float64             `json:"max_mach_alt_m"`
	MaxAccelG          float64             `json:"max_accel_g"`
	MaxAccelTimeS      float64             `json:"max_accel_time_s"`
	ApogeeAltM         float64             `json:"apogee_alt_m"`
	ApogeeAGLM         float64             `json:"apogee_agl_m"`
	ApogeeTimeS        float64             `json:"apogee_time_s"`
	ApogeeDownrangeM   float64             `json:"apogee_downrange_m"`
	MinStaticMarginCal float64             `json:"min_static_margin_cal"`
	Samples            []RocketAscentPoint `json:"samples"`
}

type rocketState struct {
	x, z   float64
	vx, vz float64
}

// SimulateRocketAscent integrates sounding rocket vertical/rail-guided ascent from
// ignition through rail exit, motor burnout, Max-Q, Max-Mach, and apogee using RK4.
func SimulateRocketAscent(cfg RocketAscentConfig) (RocketAscentResult, error) {
	if cfg.Motor == nil {
		return RocketAscentResult{}, errors.New("mission: rocket ascent requires a non-nil RocketMotor")
	}
	if !isFinite(cfg.DryAirframeMassKg) || cfg.DryAirframeMassKg <= 0 {
		return RocketAscentResult{}, errors.New("mission: dry airframe mass must be finite and > 0")
	}
	if !isFinite(cfg.LaunchAltM) || cfg.LaunchAltM < -500 || cfg.LaunchAltM > 15000 {
		return RocketAscentResult{}, errors.New("mission: launch altitude out of range")
	}
	railLen := cfg.RailLengthM
	if !isFinite(railLen) || railLen < 0 {
		railLen = 3.0
	}
	angleDeg := cfg.LaunchAngleDeg
	if !isFinite(angleDeg) || angleDeg == 0 {
		angleDeg = 90.0
	}
	if angleDeg < 45.0 || angleDeg > 90.0 {
		return RocketAscentResult{}, fmt.Errorf("mission: launch angle %.1f deg must be in [45, 90]", angleDeg)
	}
	dt := cfg.DtS
	if !isFinite(dt) || dt <= 0 {
		dt = 0.01
	}
	if dt < 0.001 {
		dt = 0.001
	} else if dt > 0.1 {
		dt = 0.1
	}
	maxTime := cfg.MaxTimeS
	if !isFinite(maxTime) || maxTime <= 0 {
		maxTime = 300.0
	}

	aeroSpec := cfg.RocketAero
	if aeroSpec.BodyDiaM <= 0 {
		aeroSpec.BodyDiaM = math.Max(cfg.Motor.DiameterM*1.15, 0.05)
	}
	if aeroSpec.TotalLengthM <= 0 {
		aeroSpec.TotalLengthM = math.Max(cfg.Motor.LengthM*3.5, 1.0)
	}
	if aeroSpec.NoseLengthM <= 0 {
		aeroSpec.NoseLengthM = aeroSpec.BodyDiaM * 3.5
	}
	aRef := highspeed.RocketRefAreaM2(aeroSpec)

	const g0 = atmo.G0
	liftoffMass := cfg.DryAirframeMassKg + cfg.Motor.TotalMassKg
	burnoutMass := cfg.DryAirframeMassKg + cfg.Motor.DryMassKg
	twr := cfg.Motor.PeakThrustN / (liftoffMass * g0)

	res := RocketAscentResult{
		LiftoffMassKg:      liftoffMass,
		BurnoutMassKg:      burnoutMass,
		LiftoffTWR:         twr,
		ApogeeAltM:         cfg.LaunchAltM,
		MinStaticMarginCal: math.Inf(1),
	}
	if twr <= 1.0 {
		return res, fmt.Errorf("mission: insufficient liftoff TWR (%.2f <= 1.0)", twr)
	}

	angRad := angleDeg * math.Pi / 180.0
	ux, uz := math.Cos(angRad), math.Sin(angRad)
	isa := atmo.DefaultISA()

	gravityAt := func(altM float64) float64 {
		r := atmo.REarth / (atmo.REarth + math.Max(altM, 0))
		return g0 * r * r
	}

	evalForces := func(t float64, st rocketState, onRail bool) (ax, az, thrust, drag, mass, qPa, mach, cd, smCal float64) {
		alt := math.Max(cfg.LaunchAltM, st.z)
		atm := isa.Sample(alt)
		g := gravityAt(alt)
		mass = cfg.DryAirframeMassKg + cfg.Motor.MassAt(t)
		thrust = cfg.Motor.ThrustAt(t)
		powered := t <= cfg.Motor.BurnTimeS && thrust > 0
		speed := math.Hypot(st.vx, st.vz)
		mach = speed / math.Max(atm.SpeedOfSound, 1.0)
		qPa = 0.5 * atm.Rho * speed * speed
		burnFrac := cfg.Motor.BurnFractionAt(t)
		aeroRes := highspeed.EvaluateBarrowmanAtBurn(aeroSpec, math.Max(mach, 0.01), alt, burnFrac, powered)
		cd = aeroRes.CDTotal
		smCal = aeroRes.StaticMarginWetCal
		drag = qPa * aRef * cd

		if onRail {
			vRail := st.vx*ux + st.vz*uz
			fNet := thrust - drag - mass*g*uz
			if vRail <= 0 && fNet < 0 {
				fNet = 0 // Launch pad support prevents sliding downward
			}
			aRail := fNet / mass
			ax = aRail * ux
			az = aRail * uz
			return ax, az, thrust, drag, mass, qPa, mach, cd, smCal
		}

		// Free flight: thrust & drag aligned with velocity vector (gravity-turn / zero-AoA ascent).
		var dirX, dirZ float64
		if speed > 1e-4 {
			dirX, dirZ = st.vx/speed, st.vz/speed
		} else {
			dirX, dirZ = ux, uz
		}
		ax = ((thrust - drag) * dirX) / mass
		az = ((thrust-drag)*dirZ)/mass - g
		return ax, az, thrust, drag, mass, qPa, mach, cd, smCal
	}

	deriv := func(t float64, st rocketState, onRail bool) rocketState {
		ax, az, _, _, _, _, _, _, _ := evalForces(t, st, onRail)
		return rocketState{x: st.vx, z: st.vz, vx: ax, vz: az}
	}

	st := rocketState{x: 0, z: cfg.LaunchAltM}
	t := 0.0
	onRail := railLen > 0
	railExited := !onRail
	burnoutRecorded := false
	hasLiftedOff := false
	sampleStride := int(math.Max(1, math.Round(0.05/dt)))
	stepIdx := 0

	recordSample := func(tNow float64, s rocketState, rail bool) RocketAscentPoint {
		ax, az, thr, drg, mass, qPa, mach, cd, smCal := evalForces(tNow, s, rail)
		vel := math.Hypot(s.vx, s.vz)
		acc := math.Hypot(ax, az)
		if az < 0 && rail {
			acc = -acc
		}
		pt := RocketAscentPoint{
			TimeS:           tNow,
			AltM:            s.z,
			DownrangeM:      s.x,
			VelMS:           vel,
			VelZMS:          s.vz,
			AccelMS2:        acc,
			Mach:            mach,
			DynamicPressPa:  qPa,
			ThrustN:         thr,
			DragN:           drg,
			MassKg:          mass,
			CD:              cd,
			StaticMarginCal: smCal,
			OnRail:          rail,
			Powered:         tNow <= cfg.Motor.BurnTimeS && thr > 0,
		}
		if qPa > res.MaxQPa {
			res.MaxQPa = qPa
			res.MaxQTimeS = tNow
			res.MaxQAltM = s.z
			res.MaxQMach = mach
		}
		if mach > res.MaxMach {
			res.MaxMach = mach
			res.MaxMachTimeS = tNow
			res.MaxMachAltM = s.z
		}
		if acc/g0 > res.MaxAccelG {
			res.MaxAccelG = acc / g0
			res.MaxAccelTimeS = tNow
		}
		if isFinite(smCal) && smCal < res.MinStaticMarginCal {
			res.MinStaticMarginCal = smCal
		}
		return pt
	}

	res.Samples = make([]RocketAscentPoint, 0, 512)
	res.Samples = append(res.Samples, recordSample(0, st, onRail))

	for t < maxTime {
		prevSt := st
		prevT := t
		prevRailDist := math.Hypot(prevSt.x, prevSt.z-cfg.LaunchAltM)

		// RK4 step
		k1 := deriv(t, st, onRail)
		s2 := rocketState{
			x: st.x + 0.5*dt*k1.x, z: st.z + 0.5*dt*k1.z,
			vx: st.vx + 0.5*dt*k1.vx, vz: st.vz + 0.5*dt*k1.vz,
		}
		k2 := deriv(t+0.5*dt, s2, onRail)
		s3 := rocketState{
			x: st.x + 0.5*dt*k2.x, z: st.z + 0.5*dt*k2.z,
			vx: st.vx + 0.5*dt*k2.vx, vz: st.vz + 0.5*dt*k2.vz,
		}
		k3 := deriv(t+0.5*dt, s3, onRail)
		s4 := rocketState{
			x: st.x + dt*k3.x, z: st.z + dt*k3.z,
			vx: st.vx + dt*k3.vx, vz: st.vz + dt*k3.vz,
		}
		k4 := deriv(t+dt, s4, onRail)

		st.x += (dt / 6.0) * (k1.x + 2*k2.x + 2*k3.x + k4.x)
		st.z += (dt / 6.0) * (k1.z + 2*k2.z + 2*k3.z + k4.z)
		st.vx += (dt / 6.0) * (k1.vx + 2*k2.vx + 2*k3.vx + k4.vx)
		st.vz += (dt / 6.0) * (k1.vz + 2*k2.vz + 2*k3.vz + k4.vz)
		if st.z < cfg.LaunchAltM && onRail {
			st.z = cfg.LaunchAltM
			st.x = 0
			st.vx = 0
			st.vz = 0
		}
		t += dt
		stepIdx++

		if st.vz > 0.1 {
			hasLiftedOff = true
		}

		// Check rail exit transition.
		if onRail {
			railDist := math.Hypot(st.x, st.z-cfg.LaunchAltM)
			if railDist >= railLen {
				frac := 1.0
				if railDist > prevRailDist+1e-9 {
					frac = math.Max(0, math.Min(1, (railLen-prevRailDist)/(railDist-prevRailDist)))
				}
				tExit := prevT + frac*dt
				exitSt := rocketState{
					x:  prevSt.x + frac*(st.x-prevSt.x),
					z:  prevSt.z + frac*(st.z-prevSt.z),
					vx: prevSt.vx + frac*(st.vx-prevSt.vx),
					vz: prevSt.vz + frac*(st.vz-prevSt.vz),
				}
				exitPt := recordSample(tExit, exitSt, true)
				res.RailExitTimeS = tExit
				res.RailExitVelMS = exitPt.VelMS
				res.RailExitAccelG = exitPt.AccelMS2 / g0
				onRail = false
				railExited = true
				res.Samples = append(res.Samples, exitPt)
			}
		}

		// Record burnout metrics.
		if !burnoutRecorded && t >= cfg.Motor.BurnTimeS {
			burnoutRecorded = true
			boPt := recordSample(t, st, onRail)
			res.BurnoutTimeS = cfg.Motor.BurnTimeS
			res.BurnoutAltM = boPt.AltM
			res.BurnoutVelMS = boPt.VelMS
			res.BurnoutMach = boPt.Mach
			res.Samples = append(res.Samples, boPt)
		}

		// Check apogee (vz crosses zero downward after liftoff & burnout).
		if hasLiftedOff && t > cfg.Motor.BurnTimeS*0.2 && prevSt.vz >= 0 && st.vz <= 0 {
			frac := 1.0
			if prevSt.vz-st.vz > 1e-9 {
				frac = math.Max(0, math.Min(1, prevSt.vz/(prevSt.vz-st.vz)))
			}
			tApo := prevT + frac*dt
			apoSt := rocketState{
				x:  prevSt.x + frac*(st.x-prevSt.x),
				z:  prevSt.z + frac*(st.z-prevSt.z),
				vx: prevSt.vx + frac*(st.vx-prevSt.vx),
				vz: 0,
			}
			apoPt := recordSample(tApo, apoSt, false)
			res.ApogeeTimeS = tApo
			res.ApogeeAltM = apoPt.AltM
			res.ApogeeAGLM = math.Max(0, apoPt.AltM-cfg.LaunchAltM)
			res.ApogeeDownrangeM = apoPt.DownrangeM
			res.Samples = append(res.Samples, apoPt)
			break
		}

		pt := recordSample(t, st, onRail)
		if stepIdx%sampleStride == 0 {
			res.Samples = append(res.Samples, pt)
		}
	}

	if !railExited {
		return res, errors.New("mission: rocket never cleared launch rail")
	}
	if math.IsInf(res.MinStaticMarginCal, 0) {
		res.MinStaticMarginCal = 0
	}
	return res, nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}
