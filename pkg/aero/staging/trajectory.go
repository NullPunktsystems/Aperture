package staging

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

// StagingEvent records mass/inertia shedding, CG/CP jump, stability calibers
// immediately before and after stage separation, and coast-phase drag jump.
type StagingEvent struct {
	FromStageIndex     int     `json:"from_stage_index"`
	ToStageIndex       int     `json:"to_stage_index"`
	FromStageID        string  `json:"from_stage_id"`
	ToStageID          string  `json:"to_stage_id"`
	BurnoutTimeS       float64 `json:"burnout_time_s"`
	SeparationTimeS    float64 `json:"separation_time_s"`
	NextIgnitionTimeS  float64 `json:"next_ignition_time_s"`
	AltitudeAGLM       float64 `json:"altitude_agl_m"`
	VelocityMS         float64 `json:"velocity_ms"`
	Mach               float64 `json:"mach"`
	PreSepMassKg       float64 `json:"pre_sep_mass_kg"`
	PostSepMassKg      float64 `json:"post_sep_mass_kg"`
	PreSepInertiaKgM2  float64 `json:"pre_sep_inertia_kg_m2"`
	PostSepInertiaKgM2 float64 `json:"post_sep_inertia_kg_m2"`
	PreSepXCGM         float64 `json:"pre_sep_x_cg_m"`
	PostSepXCGM        float64 `json:"post_sep_x_cg_m"`
	PreSepXCPM         float64 `json:"pre_sep_x_cp_m"`
	PostSepXCPM        float64 `json:"post_sep_x_cp_m"`
	PreSepCalibers     float64 `json:"pre_sep_calibers"`
	PostSepCalibers    float64 `json:"post_sep_calibers"`
	CoastSepDragJumpCD float64 `json:"coast_sep_drag_jump_cd"`
}

// StageBurnSummary reports performance and peak loads over one stage's flight phase.
type StageBurnSummary struct {
	StageIndex     int     `json:"stage_index"`
	StageID        string  `json:"stage_id"`
	IgnitionTimeS  float64 `json:"ignition_time_s"`
	BurnoutTimeS   float64 `json:"burnout_time_s"`
	BurnoutAltAGLM float64 `json:"burnout_alt_agl_m"`
	BurnoutVelMS   float64 `json:"burnout_vel_ms"`
	BurnoutMach    float64 `json:"burnout_mach"`
	MinCalibers    float64 `json:"min_calibers"`
	PeakAccelG     float64 `json:"peak_accel_g"`
	PeakQPa        float64 `json:"peak_q_pa"`
}

// SafetyFlags summarizes peak aerodynamic/inertial loads and stability-margin gates.
type SafetyFlags struct {
	MaxQPa               float64 `json:"max_q_pa"`
	MaxQTimeS            float64 `json:"max_q_time_s"`
	MaxQAltAGLM          float64 `json:"max_q_alt_agl_m"`
	MaxQExceeded         bool    `json:"max_q_exceeded"`
	MaxAccelG            float64 `json:"max_accel_g"`
	MaxAccelTimeS        float64 `json:"max_accel_time_s"`
	MaxAccelExceeded     bool    `json:"max_accel_exceeded"`
	MinStabilityCalibers float64 `json:"min_stability_calibers"`
	MinStabilityTimeS    float64 `json:"min_stability_time_s"`
	MinStabilityStage    int     `json:"min_stability_stage"`
	MinStabilityViolated bool    `json:"min_stability_violated"`
	AllSafe              bool    `json:"all_safe"`
}

// TrajectorySample records one decimated time-history frame along ascent to apogee.
type TrajectorySample struct {
	TimeS             float64 `json:"time_s"`
	AltAGLM           float64 `json:"alt_agl_m"`
	DownrangeM        float64 `json:"downrange_m"`
	VelMS             float64 `json:"vel_ms"`
	VxMS              float64 `json:"vx_ms"`
	VzMS              float64 `json:"vz_ms"`
	Mach              float64 `json:"mach"`
	DynamicPressurePa float64 `json:"dynamic_pressure_pa"`
	AccelG            float64 `json:"accel_g"`
	MassKg            float64 `json:"mass_kg"`
	ThrustN           float64 `json:"thrust_n"`
	DragN             float64 `json:"drag_n"`
	CDTotal           float64 `json:"cd_total"`
	CDInterstage      float64 `json:"cd_interstage"`
	XCGM              float64 `json:"x_cg_m"`
	XCPM              float64 `json:"x_cp_m"`
	StabilityCalibers float64 `json:"stability_calibers"`
	ActiveStage       int     `json:"active_stage"`
	Phase             string  `json:"phase"`
}

// SimulationResult bundles complete ascent trajectory, staging separation audits,
// safety flags, apogee metrics, and optional dual-deploy recovery sizing.
type SimulationResult struct {
	ApogeeAltAGLM    float64            `json:"apogee_alt_agl_m"`
	ApogeeAltMSLM    float64            `json:"apogee_alt_msl_m"`
	ApogeeTimeS      float64            `json:"apogee_time_s"`
	ApogeeDownrangeM float64            `json:"apogee_downrange_m"`
	MaxVelocityMS    float64            `json:"max_velocity_ms"`
	MaxMach          float64            `json:"max_mach"`
	StageSummaries   []StageBurnSummary `json:"stage_summaries"`
	StagingEvents    []StagingEvent     `json:"staging_events,omitempty"`
	Safety           SafetyFlags        `json:"safety"`
	Samples          []TrajectorySample `json:"samples"`
	Recovery         *DualDeployResult  `json:"recovery,omitempty"`
}

type flightPhase uint8

const (
	phaseMotorBurn flightPhase = iota
	phaseSepCoast
	phaseIgnCoast
	phaseApogeeCoast
)

func (p flightPhase) label() string {
	switch p {
	case phaseMotorBurn:
		return "MOTOR_BURN"
	case phaseSepCoast:
		return "SEPARATION_COAST"
	case phaseIgnCoast:
		return "IGNITION_COAST"
	default:
		return "APOGEE_COAST"
	}
}

// SimulateStaging runs a deterministic multi-stage ascent simulation from launch
// rail ignition through all stage burns, coast delays, stage separations, and
// coast to apogee, evaluating Barrowman stability margins and optional dual-deploy recovery.
func SimulateStaging(cfg RocketConfig) (*SimulationResult, error) {
	if err := ValidateConfig(cfg); err != nil {
		return nil, err
	}
	nStages := len(cfg.Stages)
	motors := make([]preparedMotor, nStages)
	for i, st := range cfg.Stages {
		pm, err := compileMotor(st)
		if err != nil {
			return nil, err
		}
		motors[i] = pm
	}

	launchDeg := cfg.LaunchAngleDeg
	if !isFinite(launchDeg) || launchDeg <= 0 {
		launchDeg = 90.0
	}
	if launchDeg < 15.0 || launchDeg > 90.0 {
		return nil, fmt.Errorf("%w: launch_angle_deg=%g must be in [15, 90]", ErrInvalidRocketConfig, launchDeg)
	}
	launchRad := launchDeg * math.Pi / 180.0
	railDirX, railDirZ := math.Cos(launchRad), math.Sin(launchRad)

	railLen := cfg.LaunchRailLengthM
	if !isFinite(railLen) || railLen < 0 {
		railLen = 5.0
	}
	launchAlt := cfg.LaunchAltMSLM
	if !isFinite(launchAlt) || launchAlt < 0 {
		launchAlt = 0
	}
	dt := cfg.TimeStepS
	if !isFinite(dt) || dt <= 0 {
		dt = 0.01
	}
	dt = clamp(dt, 0.001, 0.05)
	maxSimT := cfg.MaxSimTimeS
	if !isFinite(maxSimT) || maxSimT <= 0 {
		maxSimT = 600.0
	}

	maxQLim := cfg.MaxQLimitPa
	if !isFinite(maxQLim) || maxQLim <= 0 {
		maxQLim = 120000.0
	}
	maxAccelLim := cfg.MaxAccelLimitG
	if !isFinite(maxAccelLim) || maxAccelLim <= 0 {
		maxAccelLim = 25.0
	}
	minCalLim := cfg.MinStabilityCalibers
	if !isFinite(minCalLim) || minCalLim <= 0 {
		minCalLim = 1.0
	}

	isa := atmo.DefaultISA()
	summaries := make([]StageBurnSummary, nStages)
	for i := range nStages {
		id := cfg.Stages[i].ID
		if id == "" {
			id = fmt.Sprintf("STAGE_%d", i+1)
		}
		summaries[i] = StageBurnSummary{
			StageIndex:  i,
			StageID:     id,
			MinCalibers: math.Inf(1),
		}
	}

	var events []StagingEvent
	var samples []TrajectorySample
	safety := SafetyFlags{MinStabilityCalibers: math.Inf(1)}

	activeIdx := 0
	phase := phaseMotorBurn
	phaseElapsed := 0.0
	summaries[0].IgnitionTimeS = 0

	var t, x, z, vx, vz float64
	var maxVel, maxMach float64
	var burnoutTimeCur float64
	var pendingEvent StagingEvent

	sampleStride := max(1, int(math.Round(0.10/dt)))
	stepCount := 0

	recordStability := func(cal float64, stageIdx int, curT float64) {
		if cal < summaries[stageIdx].MinCalibers {
			summaries[stageIdx].MinCalibers = cal
		}
		if cal < safety.MinStabilityCalibers {
			safety.MinStabilityCalibers = cal
			safety.MinStabilityTimeS = curT
			safety.MinStabilityStage = stageIdx
		}
	}

	for t <= maxSimT {
		altMSL := launchAlt + math.Max(z, 0)
		atm := isa.Sample(altMSL)
		aSound := math.Max(atm.SpeedOfSound, 200.0)

		// Relative air velocity vector (wind blows horizontally in +X).
		vRelX := vx - cfg.WindSpeedMS
		vRelZ := vz
		speed := math.Hypot(vx, vz)
		airSpeed := math.Hypot(vRelX, vRelZ)
		mach := airSpeed / aSound

		var thrustN, burnedFrac float64
		powered := false
		inSepCoast := false
		switch phase {
		case phaseMotorBurn:
			thrustN, burnedFrac = motors[activeIdx].thrustAndBurnFrac(phaseElapsed)
			powered = thrustN > 1e-3 && phaseElapsed < motors[activeIdx].burnTimeS
		case phaseSepCoast:
			burnedFrac = 1.0
			inSepCoast = true
		case phaseIgnCoast:
			burnedFrac = 0.0
		case phaseApogeeCoast:
			burnedFrac = 1.0
		}

		snap, err := EvaluateStackState(cfg, activeIdx, burnedFrac, powered, inSepCoast, mach, altMSL)
		if err != nil {
			return nil, err
		}
		recordStability(snap.StaticMarginCalibers, activeIdx, t)

		qDyn := 0.5 * atm.Rho * airSpeed * airSpeed
		dragN := qDyn * snap.RefAreaM2 * snap.CDTotal
		grav := atmo.G0 * math.Pow(atmo.REarth/(atmo.REarth+math.Max(altMSL, 0)), 2)

		// Resolve thrust & drag directions: locked along launch rail until rail exit,
		// then aligned with flight-path / weathercocked relative airflow for a stably finned rocket.
		distFromPad := math.Hypot(x, z)
		onRail := distFromPad < railLen

		var dirTX, dirTZ, dirDX, dirDZ float64
		if onRail || speed < 1.5 {
			dirTX, dirTZ = railDirX, railDirZ
		} else {
			dirTX, dirTZ = vx/speed, vz/speed
		}
		if onRail {
			projV := vx*railDirX + vz*railDirZ
			if projV >= 0 {
				dirDX, dirDZ = -railDirX, -railDirZ
			} else {
				dirDX, dirDZ = railDirX, railDirZ
			}
		} else if airSpeed > 1e-4 {
			dirDX, dirDZ = -vRelX/airSpeed, -vRelZ/airSpeed
		}

		fx := thrustN*dirTX + dragN*dirDX
		fz := thrustN*dirTZ + dragN*dirDZ - snap.MassKg*grav
		if onRail {
			// Normal rail reaction cancels component perpendicular to rail and prevents sinking backward.
			along := fx*railDirX + fz*railDirZ
			if along < 0 && speed <= 1e-6 {
				along = 0
			}
			fx = along * railDirX
			fz = along * railDirZ
		}

		ax := fx / snap.MassKg
		az := fz / snap.MassKg
		// Felt proper acceleration magnitude in g (thrust + drag specific force).
		properAccelG := math.Hypot(thrustN*dirTX+dragN*dirDX, thrustN*dirTZ+dragN*dirDZ) / (snap.MassKg * atmo.G0)

		if qDyn > safety.MaxQPa {
			safety.MaxQPa = qDyn
			safety.MaxQTimeS = t
			safety.MaxQAltAGLM = z
		}
		if qDyn > summaries[activeIdx].PeakQPa {
			summaries[activeIdx].PeakQPa = qDyn
		}
		if properAccelG > safety.MaxAccelG {
			safety.MaxAccelG = properAccelG
			safety.MaxAccelTimeS = t
		}
		if properAccelG > summaries[activeIdx].PeakAccelG {
			summaries[activeIdx].PeakAccelG = properAccelG
		}
		if speed > maxVel {
			maxVel = speed
		}
		if mach > maxMach {
			maxMach = mach
		}

		if stepCount%sampleStride == 0 {
			samples = append(samples, TrajectorySample{
				TimeS:             t,
				AltAGLM:           z,
				DownrangeM:        x,
				VelMS:             speed,
				VxMS:              vx,
				VzMS:              vz,
				Mach:              mach,
				DynamicPressurePa: qDyn,
				AccelG:            properAccelG,
				MassKg:            snap.MassKg,
				ThrustN:           thrustN,
				DragN:             dragN,
				CDTotal:           snap.CDTotal,
				CDInterstage:      snap.CDInterstage,
				XCGM:              snap.XCGM,
				XCPM:              snap.XCPM,
				StabilityCalibers: snap.StaticMarginCalibers,
				ActiveStage:       activeIdx,
				Phase:             phase.label(),
			})
		}

		// Apogee detection once past initial launch rail liftoff.
		if t > 0.25 && !onRail && vz <= 0 && (phase == phaseApogeeCoast || activeIdx == nStages-1 && phaseElapsed >= motors[activeIdx].burnTimeS) {
			break
		}
		if t > 0.5 && z < 0 && vz < 0 {
			z = 0
			break
		}

		// Midpoint RK2 velocity-position integration step.
		vxMid := vx + 0.5*dt*ax
		vzMid := vz + 0.5*dt*az
		x += dt * vxMid
		z += dt * vzMid
		if z < 0 && onRail {
			z = 0
		}
		vx += dt * ax
		vz += dt * az
		t += dt
		phaseElapsed += dt
		stepCount++

		// Stage state-machine transitions (burnout -> t_sep_delay -> separation -> t_ignition_delay -> next burn).
		switch phase {
		case phaseMotorBurn:
			if phaseElapsed >= motors[activeIdx].burnTimeS-1e-9 {
				burnoutTimeCur = t
				summaries[activeIdx].BurnoutTimeS = t
				summaries[activeIdx].BurnoutAltAGLM = z
				summaries[activeIdx].BurnoutVelMS = math.Hypot(vx, vz)
				summaries[activeIdx].BurnoutMach = summaries[activeIdx].BurnoutVelMS / aSound

				if activeIdx < nStages-1 {
					sepDelay := cfg.Stages[activeIdx].Interstage.SeparationCoastDelayS
					if sepDelay > 1e-6 {
						phase = phaseSepCoast
						phaseElapsed = 0
					} else {
						ev, err := executeStageSeparation(cfg, activeIdx, burnoutTimeCur, t, z, vx, vz, altMSL, aSound)
						if err != nil {
							return nil, err
						}
						recordStability(ev.PreSepCalibers, activeIdx, t)
						activeIdx++
						recordStability(ev.PostSepCalibers, activeIdx, t)
						ignDelay := cfg.Stages[activeIdx-1].Interstage.IgnitionDelayS
						if ignDelay > 1e-6 {
							pendingEvent = ev
							phase = phaseIgnCoast
							phaseElapsed = 0
						} else {
							ev.NextIgnitionTimeS = t
							events = append(events, ev)
							summaries[activeIdx].IgnitionTimeS = t
							phase = phaseMotorBurn
							phaseElapsed = 0
						}
					}
				} else {
					phase = phaseApogeeCoast
					phaseElapsed = 0
				}
			}

		case phaseSepCoast:
			if phaseElapsed >= cfg.Stages[activeIdx].Interstage.SeparationCoastDelayS-1e-9 {
				ev, err := executeStageSeparation(cfg, activeIdx, burnoutTimeCur, t, z, vx, vz, altMSL, aSound)
				if err != nil {
					return nil, err
				}
				recordStability(ev.PreSepCalibers, activeIdx, t)
				activeIdx++
				recordStability(ev.PostSepCalibers, activeIdx, t)
				ignDelay := cfg.Stages[activeIdx-1].Interstage.IgnitionDelayS
				if ignDelay > 1e-6 {
					pendingEvent = ev
					phase = phaseIgnCoast
					phaseElapsed = 0
				} else {
					ev.NextIgnitionTimeS = t
					events = append(events, ev)
					summaries[activeIdx].IgnitionTimeS = t
					phase = phaseMotorBurn
					phaseElapsed = 0
				}
			}

		case phaseIgnCoast:
			if phaseElapsed >= cfg.Stages[activeIdx-1].Interstage.IgnitionDelayS-1e-9 {
				pendingEvent.NextIgnitionTimeS = t
				events = append(events, pendingEvent)
				summaries[activeIdx].IgnitionTimeS = t
				phase = phaseMotorBurn
				phaseElapsed = 0
			}
		}
	}

	// Ensure final apogee point is captured in Samples.
	apogeeAGL := math.Max(z, 0)
	if len(samples) == 0 || math.Abs(samples[len(samples)-1].TimeS-t) > 1e-6 {
		altMSL := launchAlt + apogeeAGL
		snap, err := EvaluateStackState(cfg, activeIdx, 1.0, false, false, 0.01, altMSL)
		if err == nil {
			samples = append(samples, TrajectorySample{
				TimeS:             t,
				AltAGLM:           apogeeAGL,
				DownrangeM:        x,
				VelMS:             math.Hypot(vx, vz),
				VxMS:              vx,
				VzMS:              vz,
				MassKg:            snap.MassKg,
				CDTotal:           snap.CDTotal,
				CDInterstage:      snap.CDInterstage,
				XCGM:              snap.XCGM,
				XCPM:              snap.XCPM,
				StabilityCalibers: snap.StaticMarginCalibers,
				ActiveStage:       activeIdx,
				Phase:             "APOGEE",
			})
		}
	}

	safety.MaxQExceeded = safety.MaxQPa > maxQLim
	safety.MaxAccelExceeded = safety.MaxAccelG > maxAccelLim
	safety.MinStabilityViolated = safety.MinStabilityCalibers < minCalLim
	safety.AllSafe = !safety.MaxQExceeded && !safety.MaxAccelExceeded && !safety.MinStabilityViolated

	res := &SimulationResult{
		ApogeeAltAGLM:    apogeeAGL,
		ApogeeAltMSLM:    launchAlt + apogeeAGL,
		ApogeeTimeS:      t,
		ApogeeDownrangeM: x,
		MaxVelocityMS:    maxVel,
		MaxMach:          maxMach,
		StageSummaries:   summaries,
		StagingEvents:    events,
		Safety:           safety,
		Samples:          samples,
	}

	if cfg.Recovery != nil {
		rspec := *cfg.Recovery
		if rspec.ApogeeAltAGLM <= 0 {
			rspec.ApogeeAltAGLM = apogeeAGL
		}
		if rspec.LaunchAltMSLM <= 0 {
			rspec.LaunchAltMSLM = launchAlt
		}
		if rspec.RecoveryMassKg <= 0 {
			top := cfg.Stages[nStages-1]
			rspec.RecoveryMassKg = top.DryMassKg + cfg.Nose.MassKg + cfg.PayloadMassKg
		}
		if rspec.WindSpeedMS == 0 && cfg.WindSpeedMS != 0 {
			rspec.WindSpeedMS = cfg.WindSpeedMS
		}
		if rspec.HorizontalApogeeVelMS <= 0 {
			rspec.HorizontalApogeeVelMS = math.Max(math.Abs(vx), 1.0)
		}
		recRes, err := SizeDualDeployRecovery(rspec)
		if err != nil {
			return nil, err
		}
		res.Recovery = recRes
	}
	return res, nil
}

func executeStageSeparation(
	cfg RocketConfig,
	lowerIdx int,
	burnoutT, sepT, z, vx, vz, altMSL, aSound float64,
) (StagingEvent, error) {
	vel := math.Hypot(vx, vz)
	mach := vel / math.Max(aSound, 200.0)
	preSnap, err := EvaluateStackState(cfg, lowerIdx, 1.0, false, true, mach, altMSL)
	if err != nil {
		return StagingEvent{}, err
	}
	postSnap, err := EvaluateStackState(cfg, lowerIdx+1, 0.0, false, false, mach, altMSL)
	if err != nil {
		return StagingEvent{}, err
	}
	fromID := cfg.Stages[lowerIdx].ID
	if fromID == "" {
		fromID = fmt.Sprintf("STAGE_%d", lowerIdx+1)
	}
	toID := cfg.Stages[lowerIdx+1].ID
	if toID == "" {
		toID = fmt.Sprintf("STAGE_%d", lowerIdx+2)
	}
	return StagingEvent{
		FromStageIndex:     lowerIdx,
		ToStageIndex:       lowerIdx + 1,
		FromStageID:        fromID,
		ToStageID:          toID,
		BurnoutTimeS:       burnoutT,
		SeparationTimeS:    sepT,
		AltitudeAGLM:       z,
		VelocityMS:         vel,
		Mach:               mach,
		PreSepMassKg:       preSnap.MassKg,
		PostSepMassKg:      postSnap.MassKg,
		PreSepInertiaKgM2:  preSnap.PitchInertiaKgM2,
		PostSepInertiaKgM2: postSnap.PitchInertiaKgM2,
		PreSepXCGM:         preSnap.XCGM,
		PostSepXCGM:        postSnap.XCGM,
		PreSepXCPM:         preSnap.XCPM,
		PostSepXCPM:        postSnap.XCPM,
		PreSepCalibers:     preSnap.StaticMarginCalibers,
		PostSepCalibers:    postSnap.StaticMarginCalibers,
		CoastSepDragJumpCD: preSnap.CDSeparationJump,
	}, nil
}
