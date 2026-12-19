// Package sim6dof implements Aperture's geometry-coupled 60 Hz 6-DOF rigid-body
// flight and sounding-rocket launch simulator with post-stall departure physics,
// first-order propulsion spool lag, vertical launch-rail constraints, and
// pure-Go pilot input sources.
package sim6dof

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

const (
	// NominalHz is the fixed real-time simulation update frequency.
	NominalHz = 60.0
	// NominalDt is the canonical 60 Hz frame step (1/60 s).
	NominalDt = 1.0 / NominalHz
	// DefaultSubsteps is the RK4 sub-step count per 60 Hz tick (h = 1/240 s).
	DefaultSubsteps = 4
	// G0 is standard sea-level gravitational acceleration [m/s^2].
	G0 = atmo.G0
)

// Status flag bitmasks reported in TelemetrySnapshot.Flags.
const (
	FlagStallWarning uint32 = 1 << iota
	FlagStalled
	FlagDeparted
	FlagOnGround
	FlagOnPadRail
	FlagRailCleared
	FlagMotorBurnout
	FlagApogee
)

// FlightMode selects between fixed-wing/aircraft 6-DOF flight and vertical rocket pad launch.
type FlightMode string

const (
	ModeAircraft  FlightMode = "aircraft"
	ModeRocketPad FlightMode = "rocket_pad"
)

// MassInertia defines wet/dry mass, CG migration, battery energy, and full symmetric inertia tensor.
type MassInertia struct {
	DryMassKg  float64     `json:"dry_mass_kg"`
	FuelMassKg float64     `json:"fuel_mass_kg"`
	BatteryWh  float64     `json:"battery_wh"`
	Ixx        float64     `json:"ixx_kg_m2"`
	Iyy        float64     `json:"iyy_kg_m2"`
	Izz        float64     `json:"izz_kg_m2"`
	Ixz        float64     `json:"ixz_kg_m2"`
	CGWetCAD   math3d.Vec3 `json:"cg_wet_cad"`
	CGDryCAD   math3d.Vec3 `json:"cg_dry_cad"`
}

// Sanitize returns a MassInertia with finite positive mass and a positive-definite inertia tensor.
func (m MassInertia) Sanitize() MassInertia {
	if !isFinite(m.DryMassKg) || m.DryMassKg < 0.05 {
		m.DryMassKg = 1.0
	}
	if !isFinite(m.FuelMassKg) || m.FuelMassKg < 0 {
		m.FuelMassKg = 0
	}
	if !isFinite(m.BatteryWh) || m.BatteryWh < 0 {
		m.BatteryWh = 0
	}
	if !isFinite(m.Ixx) || m.Ixx < 1e-4 {
		m.Ixx = math.Max(0.05*m.DryMassKg, 1e-3)
	}
	if !isFinite(m.Iyy) || m.Iyy < 1e-4 {
		m.Iyy = math.Max(0.10*m.DryMassKg, 1e-3)
	}
	if !isFinite(m.Izz) || m.Izz < 1e-4 {
		m.Izz = math.Max(m.Ixx+0.8*m.Iyy, 1e-3)
	}
	if !isFinite(m.Ixz) {
		m.Ixz = 0
	}
	maxIxz := 0.85 * math.Sqrt(m.Ixx*m.Izz)
	m.Ixz = clamp(m.Ixz, -maxIxz, maxIxz)
	m.CGWetCAD = sanitizeVec3(m.CGWetCAD)
	if !isFiniteVec3(m.CGDryCAD) || (m.CGDryCAD == (math3d.Vec3{}) && m.CGWetCAD != (math3d.Vec3{})) {
		m.CGDryCAD = m.CGWetCAD
	}
	return m
}

// InertiaMatrices constructs IBody and IInvBody in FRD coordinates (I_13 = I_31 = -Ixz),
// scaled smoothly with instantaneous mass fraction relative to wet mass.
func (m MassInertia) InertiaMatrices(currentMassKg float64) (iBody, iInv math3d.Mat3) {
	ms := m.Sanitize()
	wetMass := ms.DryMassKg + ms.FuelMassKg
	scale := 1.0
	if wetMass > 1e-6 && isFinite(currentMassKg) && currentMassKg > 0 {
		scale = clamp(currentMassKg/wetMass, 0.15, 2.0)
	}
	ixx := ms.Ixx * scale
	iyy := ms.Iyy * scale
	izz := ms.Izz * scale
	ixz := ms.Ixz * scale

	gamma := ixx*izz - ixz*ixz
	if gamma < 1e-9 {
		ixz = 0
		gamma = ixx * izz
	}
	iBody = math3d.Mat3{
		ixx, 0, -ixz,
		0, iyy, 0,
		-ixz, 0, izz,
	}
	invGamma := 1.0 / gamma
	iInv = math3d.Mat3{
		izz * invGamma, 0, ixz * invGamma,
		0, 1.0 / iyy, 0,
		ixz * invGamma, 0, ixx * invGamma,
	}
	return iBody, iInv
}

// CurrentCGCAD interpolates instantaneous CG between CGDryCAD (fuel=0) and CGWetCAD (fuel=FuelMassKg).
func (m MassInertia) CurrentCGCAD(remFuelKg float64) math3d.Vec3 {
	ms := m.Sanitize()
	if ms.FuelMassKg <= 1e-9 {
		return ms.CGWetCAD
	}
	frac := clamp(remFuelKg/ms.FuelMassKg, 0, 1)
	return ms.CGDryCAD.Scale(1.0 - frac).Add(ms.CGWetCAD.Scale(frac))
}

// ThrustSample is one (TimeS, ThrustN) breakpoint on a rocket motor thrust curve.
type ThrustSample struct {
	TimeS   float64 `json:"time_s"`
	ThrustN float64 `json:"thrust_n"`
}

// MaxEngines is the fixed zero-allocation engine mount capacity for multi-engine OEI simulation.
const MaxEngines = 8

// EngineMount describes one discrete propulsor mounted at PositionBody (relative
// to aircraft CG in Body FRD coordinates) for asymmetric thrust & OEI windmilling drag.
type EngineMount struct {
	PositionBody   math3d.Vec3 `json:"position_body_m"`
	ThrustAxisBody math3d.Vec3 `json:"thrust_axis_body"`
	MaxThrustSLN   float64     `json:"max_thrust_sl_n"`
	DiskAreaM2     float64     `json:"disk_area_m2"`
	WindmillCD     float64     `json:"windmill_cd"`
	FeatheredCD    float64     `json:"feathered_cd"`
	ThrottleScale  float64     `json:"throttle_scale"`
	Failed         bool        `json:"failed"`
	Feathered      bool        `json:"feathered"`
}

// AeroCouplingConfig holds optional zero-allocation runtime aerodynamic coupling
// parameters for high-lift flaps/spoilers, installation/gear drag, and propwash slipstream.
type AeroCouplingConfig struct {
	FlapDeltaCL             float64 `json:"flap_delta_cl"`
	FlapDeltaCD0            float64 `json:"flap_delta_cd0"`
	FlapDeltaCm             float64 `json:"flap_delta_cm"`
	FlapDeltaAlphaStallRad  float64 `json:"flap_delta_alpha_stall_rad"`
	SpoilerDeltaCL          float64 `json:"spoiler_delta_cl"`
	SpoilerDeltaCD0         float64 `json:"spoiler_delta_cd0"`
	SpoilerDeltaCm          float64 `json:"spoiler_delta_cm"`
	GearDeltaCD0            float64 `json:"gear_delta_cd0"`
	InstallationCD0         float64 `json:"installation_cd0"`
	SlipstreamWingFrac      float64 `json:"slipstream_wing_frac"`
	SlipstreamTailFrac      float64 `json:"slipstream_tail_frac"`
	PropDiskAreaM2          float64 `json:"prop_disk_area_m2"`
}

// PropulsionConfig defines thrust sizing, altitude/Mach lapse, first-order spool/motor lag,
// fuel/battery burn rates, optional rocket motor thrust curve, and per-engine OEI mounts.
type PropulsionConfig struct {
	MaxThrustSLN     float64                 `json:"max_thrust_sl_n"`
	BoostMultiplier  float64                 `json:"boost_multiplier"`
	TauSpoolS        float64                 `json:"tau_spool_s"`
	DensityExponent  float64                 `json:"density_exponent"`
	MachThrustCoeff  float64                 `json:"mach_thrust_coeff"`
	TSFCKgPerNs      float64                 `json:"tsfc_kg_per_n_s"`
	ElecWattsPerN    float64                 `json:"elec_watts_per_n"`
	ThrustAxisBody   math3d.Vec3             `json:"thrust_axis_body"`
	ThrustOffsetBody math3d.Vec3             `json:"thrust_offset_body"`
	ThrustCurve      []ThrustSample          `json:"thrust_curve,omitempty"`
	AvailScale       float64                 `json:"avail_scale"`
	Flameout         bool                    `json:"flameout"`
	EngineCount      int                     `json:"engine_count,omitempty"`
	Engines          [MaxEngines]EngineMount `json:"engines,omitempty"`
}

// Sanitize normalizes defaults and guards non-finite propulsion settings.
func (p PropulsionConfig) Sanitize() PropulsionConfig {
	if !isFinite(p.MaxThrustSLN) || p.MaxThrustSLN < 0 {
		p.MaxThrustSLN = 0
	}
	if !isFinite(p.BoostMultiplier) || p.BoostMultiplier < 1.0 {
		p.BoostMultiplier = 1.0
	}
	if !isFinite(p.TauSpoolS) || p.TauSpoolS < 0.004 {
		p.TauSpoolS = 0.25
	}
	if !isFinite(p.DensityExponent) || p.DensityExponent < 0 {
		p.DensityExponent = 0.70
	}
	if !isFinite(p.MachThrustCoeff) || p.MachThrustCoeff < 0 {
		p.MachThrustCoeff = 0.12
	}
	if !isFinite(p.TSFCKgPerNs) || p.TSFCKgPerNs < 0 {
		p.TSFCKgPerNs = 0
	}
	if !isFinite(p.ElecWattsPerN) || p.ElecWattsPerN < 0 {
		p.ElecWattsPerN = 0
	}
	if !isFiniteVec3(p.ThrustAxisBody) || p.ThrustAxisBody.NormSq() < 1e-9 {
		p.ThrustAxisBody = math3d.Vec3{X: 1, Y: 0, Z: 0}
	} else {
		p.ThrustAxisBody = p.ThrustAxisBody.Normalized()
	}
	p.ThrustOffsetBody = sanitizeVec3(p.ThrustOffsetBody)
	if !isFinite(p.AvailScale) || p.AvailScale <= 0 {
		p.AvailScale = 1.0
	}
	return p
}

// StallConfig controls post-stall Kirchhoff/Viterna lift dropoff, drag surge, and wing-drop departure coupling.
type StallConfig struct {
	AlphaWarnRad       float64 `json:"alpha_warn_rad"`
	AlphaStallRad      float64 `json:"alpha_stall_rad"`
	AspectRatio        float64 `json:"aspect_ratio"`
	WingDropRollGain   float64 `json:"wing_drop_roll_gain"`
	DepartureYawGain   float64 `json:"departure_yaw_gain"`
	PostStallPitchGain float64 `json:"post_stall_pitch_gain"`
}

// Sanitize fills physical defaults from reference geometry and AeroDB stall angle.
func (sc StallConfig) Sanitize(defaultStallRad, defaultAR float64) StallConfig {
	if !isFinite(defaultStallRad) || defaultStallRad <= 0.05 {
		defaultStallRad = 15.0 * math.Pi / 180.0
	}
	if !isFinite(sc.AlphaStallRad) || sc.AlphaStallRad <= 0.05 {
		sc.AlphaStallRad = defaultStallRad
	}
	if !isFinite(sc.AlphaWarnRad) || sc.AlphaWarnRad <= 0.02 || sc.AlphaWarnRad >= sc.AlphaStallRad {
		sc.AlphaWarnRad = 0.82 * sc.AlphaStallRad
	}
	if !isFinite(sc.AspectRatio) || sc.AspectRatio < 1.0 {
		if isFinite(defaultAR) && defaultAR >= 1.0 {
			sc.AspectRatio = defaultAR
		} else {
			sc.AspectRatio = 6.5
		}
	}
	if !isFinite(sc.WingDropRollGain) || sc.WingDropRollGain < 0 {
		sc.WingDropRollGain = 0.22
	}
	if !isFinite(sc.DepartureYawGain) || sc.DepartureYawGain < 0 {
		sc.DepartureYawGain = 0.14
	}
	if !isFinite(sc.PostStallPitchGain) || sc.PostStallPitchGain < 0 {
		sc.PostStallPitchGain = 0.38
	}
	return sc
}

// RocketPadConfig configures vertical/inclined launch-rail guidance and Barrowman weathercocking.
type RocketPadConfig struct {
	Enabled        bool                      `json:"enabled"`
	RailLengthM    float64                   `json:"rail_length_m"`
	ElevationDeg   float64                   `json:"elevation_deg"`
	AzimuthDeg     float64                   `json:"azimuth_deg"`
	MinExitSpeedMS float64                   `json:"min_exit_speed_m_s"`
	PadAltM        float64                   `json:"pad_alt_m"`
	CaliberDM      float64                   `json:"caliber_d_m"`
	XCPM           float64                   `json:"x_cp_m"`
	CNAlpha        float64                   `json:"cn_alpha"`
	CD0            float64                   `json:"cd0"`
	RocketBody     *highspeed.RocketBodySpec `json:"rocket_body,omitempty"`
}

// Sanitize normalizes launch rail parameters.
func (rc RocketPadConfig) Sanitize() RocketPadConfig {
	if !isFinite(rc.RailLengthM) || rc.RailLengthM <= 0 {
		rc.RailLengthM = 12.0
	}
	if !isFinite(rc.ElevationDeg) || rc.ElevationDeg < 5.0 || rc.ElevationDeg > 90.0 {
		if rc.ElevationDeg == 0 {
			rc.ElevationDeg = 90.0
		} else {
			rc.ElevationDeg = clamp(rc.ElevationDeg, 5.0, 90.0)
		}
	}
	if !isFinite(rc.AzimuthDeg) {
		rc.AzimuthDeg = 0
	}
	if !isFinite(rc.MinExitSpeedMS) || rc.MinExitSpeedMS < 0 {
		rc.MinExitSpeedMS = 0
	}
	if !isFinite(rc.PadAltM) || rc.PadAltM < 0 {
		rc.PadAltM = 0
	}
	if !isFinite(rc.CaliberDM) || rc.CaliberDM <= 1e-3 {
		if rc.RocketBody != nil && rc.RocketBody.BodyDiaM > 1e-3 {
			rc.CaliberDM = rc.RocketBody.BodyDiaM
		} else {
			rc.CaliberDM = 0.15
		}
	}
	if !isFinite(rc.CNAlpha) || rc.CNAlpha <= 0 {
		rc.CNAlpha = 12.0
	}
	if !isFinite(rc.CD0) || rc.CD0 <= 0 {
		rc.CD0 = 0.38
	}
	if !isFinite(rc.XCPM) {
		rc.XCPM = 0
	}
	return rc
}

// Config bundles all physics inputs for Simulator construction.
type Config struct {
	Mode          FlightMode      `json:"mode"`
	Substeps      int             `json:"substeps"`
	AeroDB        *db.AeroDB      `json:"-"`
	Atmo          atmo.Atmosphere `json:"-"`
	WindNED       math3d.Vec3     `json:"wind_ned"`
	Mass          MassInertia     `json:"mass"`
	Propulsion    PropulsionConfig `json:"propulsion"`
	Stall         StallConfig     `json:"stall"`
	RocketPad     RocketPadConfig `json:"rocket_pad"`
	GroundContact bool            `json:"ground_contact"`
	FixedMass     bool            `json:"fixed_mass"`

	// Control surface authority limits [rad].
	MaxElevatorRad   float64 `json:"max_elevator_rad"`
	MaxAileronRad    float64 `json:"max_aileron_rad"`
	MaxRudderRad     float64 `json:"max_rudder_rad"`
	MaxFlapRad       float64 `json:"max_flap_rad"`
	MaxSpeedbrakeRad float64 `json:"max_speedbrake_rad"`

	// Trim pitch moment bias (e.g. horizontal stabilizer incidence decalage).
	CmTrimBias float64 `json:"cm_trim_bias"`

	// Optional nonlinear control mixer (aileron differential, flap-to-elevator
	// interconnect, ARI, Q-Feel dynamic-pressure scaling) evaluated zero-alloc.
	Mixer *fcs.MixerConfig `json:"mixer,omitempty"`

	// Optional Wave-5/6 runtime aerodynamic coupling (highlift, installation drag, slipstream).
	AeroCoupling AeroCouplingConfig `json:"aero_coupling,omitempty"`
}

// State is the integrated 6-DOF rigid-body + propulsion + pad-rail state vector.
type State struct {
	TimeS     float64     `json:"time_s"`
	PosNED    math3d.Vec3 `json:"pos_ned_m"`
	VelBody   math3d.Vec3 `json:"vel_body_m_s"`
	OmegaBody math3d.Vec3 `json:"omega_body_rad_s"`
	Quat      math3d.Quat `json:"quat_body_to_ned"`

	ThrustN    float64 `json:"thrust_n"`
	FuelMassKg float64 `json:"fuel_mass_kg"`
	BatteryWh  float64 `json:"battery_wh"`

	OnGround        bool    `json:"on_ground"`
	OnPadRail       bool    `json:"on_pad_rail"`
	RailDistM       float64 `json:"rail_dist_m"`
	RailCleared     bool    `json:"rail_cleared"`
	RailExitSpeedMS float64 `json:"rail_exit_speed_m_s"`
	RailExitTimeS   float64 `json:"rail_exit_time_s"`
	HadIgnition     bool    `json:"had_ignition"`
	Burnout         bool    `json:"burnout"`
	BurnoutTimeS    float64 `json:"burnout_time_s"`
	ApogeeReached   bool    `json:"apogee_reached"`
	ApogeeAltM      float64 `json:"apogee_alt_m"`
	ApogeeTimeS     float64 `json:"apogee_time_s"`
	MaxAltM         float64 `json:"max_alt_m"`
}

// AltM returns geometric altitude above datum (-PosNED.Z) [m].
func (s State) AltM() float64 {
	return -s.PosNED.Z
}

// TelemetrySnapshot is an immutable, thread-safe 60 Hz readout of all flight variables.
type TelemetrySnapshot struct {
	TimeS      float64
	Mode       FlightMode
	PosNED     math3d.Vec3
	AltM       float64
	VelBody    math3d.Vec3
	VelNED     math3d.Vec3
	OmegaBody  math3d.Vec3
	Quat       math3d.Quat
	RollRad    float64
	PitchRad   float64
	YawRad     float64
	TAS        float64
	CAS        float64
	Mach       float64
	AlphaRad   float64
	BetaRad    float64
	DynPressPa float64
	Nx         float64
	Ny         float64
	Nz         float64
	CL         float64
	CD         float64
	CY         float64
	Cl         float64
	Cm         float64
	Cn         float64
	ThrustN    float64
	ThrustCmdN float64
	MassKg     float64
	FuelMassKg float64
	BatteryWh  float64
	CGCAD      math3d.Vec3

	TotalEnergyJ    float64
	SpecificEnergyM float64

	StallWarning    bool
	Stalled         bool
	Departed        bool
	OnGround        bool
	OnPadRail       bool
	RailDistM       float64
	RailCleared     bool
	RailExitSpeedMS float64
	Burnout         bool
	ApogeeReached   bool
	ApogeeAltM      float64
	StaticMarginCal float64
	Flags           uint32
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func isFiniteVec3(v math3d.Vec3) bool {
	return isFinite(v.X) && isFinite(v.Y) && isFinite(v.Z)
}

func sanitizeVec3(v math3d.Vec3) math3d.Vec3 {
	if !isFiniteVec3(v) {
		return math3d.Vec3{}
	}
	return v
}

func clamp(v, lo, hi float64) float64 {
	if !isFinite(v) {
		return lo
	}
	if lo > hi {
		lo, hi = hi, lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}

func sanitizeQuat(q math3d.Quat) math3d.Quat {
	if !isFinite(q.W) || !isFinite(q.X) || !isFinite(q.Y) || !isFinite(q.Z) || q.NormSq() < 1e-12 {
		return math3d.IdentityQuat()
	}
	return q.Normalized()
}

// EulerToQuatFRD converts ZYX Euler angles (roll, pitch, yaw [rad]) into a unit Body-FRD -> NED quaternion.
func EulerToQuatFRD(roll, pitch, yaw float64) math3d.Quat {
	if !isFinite(roll) {
		roll = 0
	}
	if !isFinite(pitch) {
		pitch = 0
	}
	if !isFinite(yaw) {
		yaw = 0
	}
	sr, cr := math.Sincos(roll * 0.5)
	sp, cp := math.Sincos(pitch * 0.5)
	sy, cy := math.Sincos(yaw * 0.5)
	return sanitizeQuat(math3d.Quat{
		W: cr*cp*cy + sr*sp*sy,
		X: sr*cp*cy - cr*sp*sy,
		Y: cr*sp*cy + sr*cp*sy,
		Z: cr*cp*sy - sr*sp*cy,
	})
}

// QuatToEulerFRD extracts ZYX Euler angles (roll, pitch, yaw [rad]) from a Body-FRD -> NED quaternion.
func QuatToEulerFRD(q math3d.Quat) (roll, pitch, yaw float64) {
	q = sanitizeQuat(q)
	sinr := 2.0 * (q.W*q.X + q.Y*q.Z)
	cosr := 1.0 - 2.0*(q.X*q.X+q.Y*q.Y)
	roll = math.Atan2(sinr, cosr)

	sinp := 2.0 * (q.W*q.Y - q.Z*q.X)
	if math.Abs(sinp) >= 1.0 {
		pitch = math.Copysign(0.5*math.Pi, sinp)
	} else {
		pitch = math.Asin(sinp)
	}

	siny := 2.0 * (q.W*q.Z + q.X*q.Y)
	cosy := 1.0 - 2.0*(q.Y*q.Y+q.Z*q.Z)
	yaw = math.Atan2(siny, cosy)
	return roll, pitch, yaw
}
