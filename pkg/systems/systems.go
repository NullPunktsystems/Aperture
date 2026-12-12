// Package systems implements aircraft flight control actuators (2nd-order lag,
// rate/position limits, aerodynamic hinge-moment blowdown, fault injection),
// hydraulic/electrical/fuel/ECS power & bleed load budgets, and multi-strut
// oleo-pneumatic landing gear with wheel spin-up, runway friction, antiskid,
// and nosewheel steering.
package systems

import (
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/coord"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// ActuatorFaultType selects injected actuator failure modes.
type ActuatorFaultType uint8

const (
	FaultNone ActuatorFaultType = iota
	FaultJam
	FaultFloat
	FaultHardoverPos
	FaultHardoverNeg
	FaultDegradedRate
)

// ActuatorSpec configures a 2nd-order rate/position-limited control surface actuator.
type ActuatorSpec struct {
	Slot           model.ControlSlot `json:"slot"`
	OmegaNRadS     float64           `json:"omega_n_rad_s"`      // Natural frequency (e.g. 25-60 rad/s)
	Zeta           float64           `json:"zeta"`               // Damping ratio (e.g. 0.7)
	MinPosRad      float64           `json:"min_pos_rad"`
	MaxPosRad      float64           `json:"max_pos_rad"`
	MaxRateRadS    float64           `json:"max_rate_rad_s"`
	MaxHingeMomNm  float64           `json:"max_hinge_moment_nm"` // Hydraulic stall hinge moment at 100% pressure
	SurfaceAreaM2  float64           `json:"surface_area_m2"`     // S_c for hinge moment q*S_c*c_c*Ch
	SurfaceChordM  float64           `json:"surface_chord_m"`     // c_c
	HydraulicBusID int               `json:"hydraulic_bus_id"`
}

// ActuatorState holds the runtime state of one actuator (zero allocations in Step).
type ActuatorState struct {
	Spec          ActuatorSpec
	Pos           float64
	Rate          float64
	Fault         ActuatorFaultType
	FaultParam    float64 // Jam angle or degraded rate scale
	BlowdownFlag  bool
}

// Step advances the actuator over dt [s] given command cmd, dynamic pressure qbar,
// aerodynamic hinge-moment coeff ch, and hydraulic bus pressure fraction hydFrac in [0,1].
func (a *ActuatorState) Step(cmd, qbar, ch, hydFrac, dt float64) float64 {
	if hydFrac < 0 {
		hydFrac = 0
	}
	switch a.Fault {
	case FaultJam:
		a.Rate = 0
		a.Pos = a.FaultParam
		return a.Pos
	case FaultFloat:
		// Surface floats toward zero-hinge-moment equilibrium.
		a.Rate = -5.0 * a.Pos
		a.Pos += a.Rate * dt
		return a.Pos
	case FaultHardoverPos:
		cmd = a.Spec.MaxPosRad
	case FaultHardoverNeg:
		cmd = a.Spec.MinPosRad
	}

	if cmd < a.Spec.MinPosRad {
		cmd = a.Spec.MinPosRad
	} else if cmd > a.Spec.MaxPosRad {
		cmd = a.Spec.MaxPosRad
	}

	// Aerodynamic hinge-moment blowdown check.
	a.BlowdownFlag = false
	if a.Spec.MaxHingeMomNm > 0 && a.Spec.SurfaceAreaM2 > 0 && a.Spec.SurfaceChordM > 0 {
		hAero := math.Abs(qbar * a.Spec.SurfaceAreaM2 * a.Spec.SurfaceChordM * ch)
		hAvail := a.Spec.MaxHingeMomNm * math.Max(hydFrac, 0.05)
		if hAero > hAvail {
			a.BlowdownFlag = true
			// Blow back toward neutral proportionally to excess hinge moment.
			scale := hAvail / hAero
			cmd *= scale
		}
	}

	if dt <= 0 {
		a.Pos = cmd
		a.Rate = 0
		return a.Pos
	}

	wn := a.Spec.OmegaNRadS
	if wn <= 0 {
		wn = 35.0
	}
	zeta := a.Spec.Zeta
	if zeta <= 0 {
		zeta = 0.7
	}
	rateLim := a.Spec.MaxRateRadS * math.Max(hydFrac, 0.1)
	if rateLim <= 0 {
		rateLim = 1.5
	}
	if a.Fault == FaultDegradedRate && a.FaultParam > 0 {
		rateLim *= a.FaultParam
	}

	// Semi-implicit integration of 2nd-order actuator with rate & position saturation.
	accel := wn*wn*(cmd-a.Pos) - 2.0*zeta*wn*a.Rate
	a.Rate += accel * dt
	if a.Rate > rateLim {
		a.Rate = rateLim
	} else if a.Rate < -rateLim {
		a.Rate = -rateLim
	}
	a.Pos += a.Rate * dt
	if a.Pos > a.Spec.MaxPosRad {
		a.Pos = a.Spec.MaxPosRad
		if a.Rate > 0 {
			a.Rate = 0
		}
	} else if a.Pos < a.Spec.MinPosRad {
		a.Pos = a.Spec.MinPosRad
		if a.Rate < 0 {
			a.Rate = 0
		}
	}
	return a.Pos
}

// UtilityBuses tracks aircraft hydraulic, electrical, and ECS bleed load budgets.
type UtilityBuses struct {
	HydPressureFrac [3]float64 // Normalized [0..1] pressure on Hyd A, B, C
	ElecLoadW       float64    // Avionics + radar + EMA steady electrical load [W]
	HydLoadW        float64    // Hydraulic pump shaft power draw [W]
	ECSBleedKgS     float64    // Environmental control & anti-ice engine bleed [kg/s]
	EngineRunning   [4]bool
	NumEngines      int
}

// EvaluateBudgets updates bus pressures from engine status and returns total engine extraction.
func (u *UtilityBuses) EvaluateBudgets() (totalShaftW, totalBleedKgS float64) {
	running := 0
	for i := 0; i < u.NumEngines && i < 4; i++ {
		if u.EngineRunning[i] {
			running++
		}
	}
	if u.NumEngines <= 0 || running == u.NumEngines {
		u.HydPressureFrac = [3]float64{1.0, 1.0, 1.0}
	} else if running == 0 {
		// RAT / emergency battery backup provides degraded hydraulic pressure.
		u.HydPressureFrac = [3]float64{0.35, 0.35, 0.0}
	} else {
		u.HydPressureFrac = [3]float64{1.0, 0.85, 0.5}
	}
	return u.ElecLoadW + u.HydLoadW, u.ECSBleedKgS
}

// RunwaySurface selects Burckhardt/Pacejka tire-runway friction parameters.
type RunwaySurface uint8

const (
	SurfaceDryAsphalt RunwaySurface = iota
	SurfaceWetAsphalt
	SurfaceCompactSnow
	SurfaceIce
)

// RunwayFriction returns tire friction coefficient mu(slipRatio, surface).
func RunwayFriction(slip float64, surf RunwaySurface) float64 {
	s := math.Abs(slip)
	var muPeak, c1, c2, c3 float64
	switch surf {
	case SurfaceWetAsphalt:
		muPeak, c1, c2, c3 = 0.48, 0.857, 33.822, 0.347
	case SurfaceCompactSnow:
		muPeak, c1, c2, c3 = 0.20, 0.195, 94.129, 0.065
	case SurfaceIce:
		muPeak, c1, c2, c3 = 0.08, 0.050, 306.39, 0.001
	default: // SurfaceDryAsphalt
		muPeak, c1, c2, c3 = 0.82, 1.280, 23.99, 0.52
	}
	mu := c1*(1.0-math.Exp(-c2*s)) - c3*s
	if mu < 0 {
		mu = 0
	}
	if mu > muPeak {
		mu = muPeak
	}
	return mu
}

// GearStrutSpec defines one oleo-pneumatic landing gear strut in CAD coordinates.
type GearStrutSpec struct {
	ID            string      `json:"id"` // "nose", "main_left", "main_right"
	AttachCAD     math3d.Vec3 `json:"attach_cad"`
	UnloadedLenM  float64     `json:"unloaded_len_m"`
	MaxStrokeM    float64     `json:"max_stroke_m"`
	PreloadN      float64     `json:"preload_n"`      // P0 * A_p static gas preload
	GasGamma      float64     `json:"gas_gamma"`      // Polytropic exponent (~1.1-1.35)
	DampComp      float64     `json:"damp_comp"`      // Quadratic orifice damping [N/(m/s)^2]
	DampRebound   float64     `json:"damp_rebound"`
	TireRadiusM   float64     `json:"tire_radius_m"`
	WheelInertia  float64     `json:"wheel_inertia_kgm2"`
	MaxBrakeNm    float64     `json:"max_brake_nm"`
	Steerable     bool        `json:"steerable"`
	MaxSteerRad   float64     `json:"max_steer_rad"`
	HasBrakes     bool        `json:"has_brakes"`
}

// GearStrutState holds runtime wheel spin & compression state for one strut.
type GearStrutState struct {
	Spec       GearStrutSpec
	StrokeM    float64
	StrokeRate float64
	WheelOmega float64 // [rad/s]
	WOW        bool    // Weight-on-wheels flag
	NormalN    float64
}

// EvaluateGearContact computes Body FRD force and moment for a single oleo-pneumatic strut
// given aircraft height AGL (CG above runway), attitude q_nb (Body->NED), Body velocity/omega,
// CG in CAD, brake command [0..1], steer command [-1..1], runway surface, and timestep dt.
func (g *GearStrutState) EvaluateGearContact(
	cgAltAGL float64,
	qNB math3d.Quat,
	velBody, omegaBody, cgCAD math3d.Vec3,
	brakeCmd, steerCmd float64,
	surf RunwaySurface,
	dt float64,
) (forceBody, momentBody math3d.Vec3) {
	// Strut contact tip in Body FRD (unloaded strut extends downward +Z).
	rAttachB := coord.CADToBodyPoint(g.Spec.AttachCAD, cgCAD)
	rTipB := rAttachB.Add(math3d.Vec3{Z: g.Spec.UnloadedLenM})

	// Height of unloaded tip above runway (NED +D is downward).
	rTipNED := qNB.RotateVec(rTipB)
	tipAltAGL := cgAltAGL - rTipNED.Z
	if tipAltAGL >= 0 {
		g.WOW = false
		g.StrokeM = 0
		g.StrokeRate = 0
		g.NormalN = 0
		// Spin down wheel slowly in air.
		if dt > 0 {
			g.WheelOmega *= math.Exp(-0.5 * dt)
		}
		return math3d.Vec3{}, math3d.Vec3{}
	}

	g.WOW = true
	stroke := -tipAltAGL
	if stroke > g.Spec.MaxStrokeM*0.95 {
		stroke = g.Spec.MaxStrokeM * 0.95
	}
	vTipB := velBody.Add(omegaBody.Cross(rTipB))
	vTipNED := qNB.RotateVec(vTipB)
	strokeRate := vTipNED.Z // Positive downward into runway = compressing

	// Oleo-pneumatic gas spring + quadratic hydraulic orifice damping.
	gamma := g.Spec.GasGamma
	if gamma <= 0 {
		gamma = 1.25
	}
	ratio := 1.0 - stroke/math.Max(g.Spec.MaxStrokeM, 0.05)
	if ratio < 0.05 {
		ratio = 0.05
	}
	fGas := g.Spec.PreloadN * math.Pow(ratio, -gamma)
	cDamp := g.Spec.DampComp
	if strokeRate < 0 {
		cDamp = g.Spec.DampRebound
	}
	fOil := cDamp * strokeRate * math.Abs(strokeRate)
	fNormal := math.Max(0, fGas+fOil)

	// Wheel spin-up, antiskid braking, and lateral cornering in runway plane (approx Body X/Y).
	rW := math.Max(g.Spec.TireRadiusM, 0.15)
	vGroundX := vTipB.X
	vGroundY := vTipB.Y

	// Ground-speed scheduled nosewheel steering.
	steerRad := 0.0
	if g.Spec.Steerable {
		spdScale := 1.0 / (1.0 + 0.04*math.Abs(vGroundX))
		steerRad = math.Max(-g.Spec.MaxSteerRad, math.Min(g.Spec.MaxSteerRad, steerCmd*g.Spec.MaxSteerRad*spdScale))
	}
	cs, ss := math.Cos(steerRad), math.Sin(steerRad)
	vWheelLon := vGroundX*cs + vGroundY*ss
	vWheelLat := -vGroundX*ss + vGroundY*cs

	// Longitudinal slip ratio & antiskid brake torque modulation.
	slip := (vWheelLon - g.WheelOmega*rW) / math.Max(math.Abs(vWheelLon), 0.5)
	muLon := RunwayFriction(slip, surf)
	if slip < 0 {
		muLon = -muLon
	}
	// Rolling resistance + braking force.
	const muRoll = 0.02
	fTireLon := -muLon * fNormal
	if math.Abs(vWheelLon) > 0.05 {
		signV := 1.0
		if vWheelLon < 0 {
			signV = -1.0
		}
		fTireLon -= signV * muRoll * fNormal
	}

	// Update wheel spin with antiskid limiter (caps brake torque when slip > 0.15).
	if dt > 0 && g.Spec.WheelInertia > 0 {
		brakeT := 0.0
		if g.Spec.HasBrakes && brakeCmd > 0 {
			antiskid := 1.0
			if math.Abs(slip) > 0.15 {
				antiskid = math.Max(0.1, 1.0-4.0*(math.Abs(slip)-0.15))
			}
			brakeT = brakeCmd * g.Spec.MaxBrakeNm * antiskid
		}
		// Friction torque spins wheel up toward vWheelLon/rW; brake opposes spin.
		tFriction := (-fTireLon) * rW
		if g.WheelOmega > 0 {
			tFriction -= brakeT
		} else if g.WheelOmega < 0 {
			tFriction += brakeT
		}
		g.WheelOmega += (tFriction / g.Spec.WheelInertia) * dt
		if math.Abs(vWheelLon) < 0.1 && brakeCmd > 0.1 {
			g.WheelOmega = 0
		}
	}

	// Lateral cornering force (linearized slip-angle stiffness capped by runway mu).
	slipAngle := math.Atan2(vWheelLat, math.Max(math.Abs(vWheelLon), 1.0))
	muLatMax := RunwayFriction(0.15, surf)
	fTireLat := -math.Max(-muLatMax, math.Min(muLatMax, 4.5*slipAngle)) * fNormal

	// Rotate tire forces back from steered wheel frame to Body X/Y, and vertical normal to Body -Z.
	fBodyX := fTireLon*cs - fTireLat*ss
	fBodyY := fTireLon*ss + fTireLat*cs
	fUpNED := math3d.Vec3{Z: -fNormal}
	fUpBody := qNB.InverseRotateVec(fUpNED)

	forceBody = math3d.Vec3{
		X: fUpBody.X + fBodyX,
		Y: fUpBody.Y + fBodyY,
		Z: fUpBody.Z,
	}
	rContactB := rAttachB.Add(math3d.Vec3{Z: g.Spec.UnloadedLenM - stroke})
	momentBody = rContactB.Cross(forceBody)

	g.StrokeM = stroke
	g.StrokeRate = strokeRate
	g.NormalN = fNormal
	return forceBody, momentBody
}
