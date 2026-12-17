package staging

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

// DualDeploySpec configures apogee drogue and low-altitude main parachute sizing,
// spill-hole allowance, shock-cord opening load estimation, and wind drift simulation.
type DualDeploySpec struct {
	RecoveryMassKg              float64 `json:"recovery_mass_kg"`
	ApogeeAltAGLM               float64 `json:"apogee_alt_agl_m"`
	LaunchAltMSLM               float64 `json:"launch_alt_msl_m,omitempty"`
	MainDeployAltAGLM           float64 `json:"main_deploy_alt_agl_m"`            // e.g. 150..300 m AGL
	TargetDrogueDescentMS       float64 `json:"target_drogue_descent_ms"`         // e.g. 18..25 m/s
	TargetMainDescentMS         float64 `json:"target_main_descent_ms,omitempty"` // e.g. 4..6 m/s
	TargetLandingKineticEnergyJ float64 `json:"target_landing_kinetic_energy_j,omitempty"`
	DrogueCD                    float64 `json:"drogue_cd,omitempty"`              // Default 1.50
	MainCD                      float64 `json:"main_cd,omitempty"`                // Default 1.75
	SpillHoleRatio              float64 `json:"spill_hole_ratio,omitempty"`       // d_spill / D_canopy in [0, 0.35]
	OpeningShockCx              float64 `json:"opening_shock_cx,omitempty"`       // Canopy inflation force factor Cx (default 1.8)
	ShockCordAttenuation        float64 `json:"shock_cord_attenuation,omitempty"` // Elastic cord stretch factor in (0.2, 1.0] (default 0.75)
	DrogueDeployDelayS          float64 `json:"drogue_deploy_delay_s,omitempty"`
	HorizontalApogeeVelMS       float64 `json:"horizontal_apogee_vel_ms,omitempty"`
	WindSpeedMS                 float64 `json:"wind_speed_ms,omitempty"`
	WindShearTopDeltaMS         float64 `json:"wind_shear_top_delta_ms,omitempty"`
}

// DualDeployResult reports sized drogue & main canopy diameters, spill holes,
// simulated terminal descent velocities, landing kinetic energy, opening shock
// forces, descent phase durations, and lateral wind drift distances.
type DualDeployResult struct {
	RecoveryMassKg         float64 `json:"recovery_mass_kg"`
	DrogueDiameterM        float64 `json:"drogue_diameter_m"`
	DrogueSpillHoleDiaM    float64 `json:"drogue_spill_hole_dia_m"`
	DrogueEffectiveAreaM2  float64 `json:"drogue_effective_area_m2"`
	MainDiameterM          float64 `json:"main_diameter_m"`
	MainSpillHoleDiaM      float64 `json:"main_spill_hole_dia_m"`
	MainEffectiveAreaM2    float64 `json:"main_effective_area_m2"`
	TargetDrogueVelMS      float64 `json:"target_drogue_vel_ms"`
	TargetMainVelMS        float64 `json:"target_main_vel_ms"`
	DrogueTerminalVelMS    float64 `json:"drogue_terminal_vel_ms"`
	MainLandingVelMS       float64 `json:"main_landing_vel_ms"`
	LandingKineticEnergyJ  float64 `json:"landing_kinetic_energy_j"`
	DrogueOpeningForceN    float64 `json:"drogue_opening_force_n"`
	MainOpeningForceN      float64 `json:"main_opening_force_n"`
	MaxShockCordForceN     float64 `json:"max_shock_cord_force_n"`
	DrogueDescentTimeS     float64 `json:"drogue_descent_time_s"`
	MainDescentTimeS       float64 `json:"main_descent_time_s"`
	TotalDescentTimeS      float64 `json:"total_descent_time_s"`
	DrogueWindDriftM       float64 `json:"drogue_wind_drift_m"`
	MainWindDriftM         float64 `json:"main_wind_drift_m"`
	TotalLateralWindDriftM float64 `json:"total_lateral_wind_drift_m"`
}

// SizeDualDeployRecovery sizes drogue and main parachute canopies (accounting for
// center spill-hole area reduction), estimates apogee and main-handoff shock-cord
// opening forces, and integrates atmospheric dual-deploy descent and wind drift.
func SizeDualDeployRecovery(spec DualDeploySpec) (*DualDeployResult, error) {
	if !isFinite(spec.RecoveryMassKg) || spec.RecoveryMassKg <= 0 {
		return nil, fmt.Errorf("%w: recovery_mass_kg=%g must be > 0", ErrInvalidRecoverySpec, spec.RecoveryMassKg)
	}
	if !isFinite(spec.ApogeeAltAGLM) || spec.ApogeeAltAGLM <= 20.0 {
		return nil, fmt.Errorf("%w: apogee_alt_agl_m=%g must be > 20 m", ErrInvalidRecoverySpec, spec.ApogeeAltAGLM)
	}
	launchAlt := spec.LaunchAltMSLM
	if !isFinite(launchAlt) || launchAlt < 0 {
		launchAlt = 0
	}

	mainAlt := spec.MainDeployAltAGLM
	if !isFinite(mainAlt) || mainAlt <= 0 {
		mainAlt = math.Min(250.0, 0.45*spec.ApogeeAltAGLM)
	}
	if mainAlt >= spec.ApogeeAltAGLM {
		mainAlt = 0.5 * spec.ApogeeAltAGLM
	}

	vDrogueTarget := spec.TargetDrogueDescentMS
	if !isFinite(vDrogueTarget) || vDrogueTarget <= 0 {
		vDrogueTarget = 20.0
	}

	vMainTarget := spec.TargetMainDescentMS
	if (!isFinite(vMainTarget) || vMainTarget <= 0) && isFinite(spec.TargetLandingKineticEnergyJ) && spec.TargetLandingKineticEnergyJ > 0 {
		vMainTarget = math.Sqrt(2.0 * spec.TargetLandingKineticEnergyJ / spec.RecoveryMassKg)
	}
	if !isFinite(vMainTarget) || vMainTarget <= 0 {
		vMainTarget = 5.0
	}
	if vMainTarget >= vDrogueTarget {
		return nil, fmt.Errorf("%w: target main descent rate (%g m/s) must be < drogue descent rate (%g m/s)",
			ErrInvalidRecoverySpec, vMainTarget, vDrogueTarget)
	}

	cdDrogue := spec.DrogueCD
	if !isFinite(cdDrogue) || cdDrogue <= 0 {
		cdDrogue = 1.50
	}
	cdMain := spec.MainCD
	if !isFinite(cdMain) || cdMain <= 0 {
		cdMain = 1.75
	}

	spill := spec.SpillHoleRatio
	if !isFinite(spill) || spill < 0 || spill >= 0.50 {
		return nil, fmt.Errorf("%w: spill_hole_ratio=%g must be in [0, 0.50)", ErrInvalidRecoverySpec, spill)
	}
	areaEfficiency := 1.0 - spill*spill

	cx := spec.OpeningShockCx
	if !isFinite(cx) || cx <= 0 {
		cx = 1.80
	}
	atten := spec.ShockCordAttenuation
	if !isFinite(atten) || atten <= 0 || atten > 1.2 {
		atten = 0.75
	}

	isa := atmo.DefaultISA()
	gravAt := func(altMSLM float64) float64 {
		return atmo.G0 * math.Pow(atmo.REarth/(atmo.REarth+math.Max(altMSLM, 0)), 2)
	}

	// Size Drogue canopy so terminal descent rate right at Main handoff altitude
	// (LaunchAltMSLM + mainAlt) equals vDrogueTarget, and size Main canopy so
	// terminal landing descent rate at ground (LaunchAltMSLM) equals vMainTarget.
	handoffMSL := launchAlt + mainAlt
	rhoHandoff := isa.Sample(handoffMSL).Rho
	gHandoff := gravAt(handoffMSL)
	aEffDrogue := (2.0 * spec.RecoveryMassKg * gHandoff) / (rhoHandoff * cdDrogue * vDrogueTarget * vDrogueTarget)
	aNomDrogue := aEffDrogue / areaEfficiency
	dDrogue := math.Sqrt(4.0 * aNomDrogue / math.Pi)

	rhoGround := isa.Sample(launchAlt).Rho
	gGround := gravAt(launchAlt)
	aEffMain := (2.0 * spec.RecoveryMassKg * gGround) / (rhoGround * cdMain * vMainTarget * vMainTarget)
	aNomMain := aEffMain / areaEfficiency
	dMain := math.Sqrt(4.0 * aNomMain / math.Pi)

	// Opening shock force estimates ( Pflanz / Knacke canopy inflation load F = q_deploy * CD * A_eff * Cx * atten ).
	apogeeMSL := launchAlt + spec.ApogeeAltAGLM
	rhoApogee := isa.Sample(apogeeMSL).Rho
	delayS := spec.DrogueDeployDelayS
	if !isFinite(delayS) || delayS < 0 {
		delayS = 1.0
	}
	vHorizApogee := spec.HorizontalApogeeVelMS
	if !isFinite(vHorizApogee) || vHorizApogee <= 0 {
		vHorizApogee = 8.0
	}
	vDeployDrogue := math.Hypot(vHorizApogee, gravAt(apogeeMSL)*delayS)
	fDrogueOpen := 0.5 * rhoApogee * vDeployDrogue * vDeployDrogue * cdDrogue * aEffDrogue * cx * atten

	// Integrate 2-phase vertical descent + altitude-sheared horizontal wind drift.
	const dt = 0.02
	z := spec.ApogeeAltAGLM
	vDown := gravAt(apogeeMSL) * delayS // Positive downward speed (m/s)
	var tDrogue, tMain, driftDrogue, driftMain float64
	vAtHandoff := vDrogueTarget
	switchedToMain := false
	var fMainOpen float64

	windAtAGL := func(agl float64) float64 {
		u := clamp(agl/math.Max(spec.ApogeeAltAGLM, 1.0), 0, 1)
		return spec.WindSpeedMS + u*spec.WindShearTopDeltaMS
	}

	for z > 0 && (tDrogue+tMain) < 7200.0 {
		if !switchedToMain && z <= mainAlt {
			vAtHandoff = vDown
			fMainOpen = 0.5 * isa.Sample(launchAlt+math.Max(z, 0)).Rho * vDown * vDown * cdMain * aEffMain * cx * atten
			switchedToMain = true
		}

		curCD, curAEff := cdDrogue, aEffDrogue
		if switchedToMain {
			curCD, curAEff = cdMain, aEffMain
		}

		stepAt := func(zCur, vCur float64) float64 {
			msl := launchAlt + math.Max(zCur, 0)
			rho := isa.Sample(msl).Rho
			g := gravAt(msl)
			drag := 0.5 * rho * vCur * math.Abs(vCur) * curCD * curAEff
			return g - drag/spec.RecoveryMassKg
		}

		// RK2 step for smooth stiff parachute deceleration across main deployment.
		subSteps := 1
		if switchedToMain && tMain < 3.0 {
			subSteps = 10
		}
		h := dt / float64(subSteps)
		for range subSteps {
			a1 := stepAt(z, vDown)
			zMid := z - 0.5*h*vDown
			vMid := vDown + 0.5*h*a1
			a2 := stepAt(zMid, vMid)
			zNext := z - h*vMid
			vNext := vDown + h*a2
			w := windAtAGL(math.Max(zMid, 0))
			if zNext <= 0 {
				// Fractional final sub-step to exact ground contact z = 0.
				frac := 1.0
				if vMid > 1e-6 {
					frac = clamp(z/(h*vMid), 0, 1)
				}
				dtRem := frac * h
				if switchedToMain {
					tMain += dtRem
					driftMain += w * dtRem
				} else {
					tDrogue += dtRem
					driftDrogue += w * dtRem
				}
				vDown = vDown + dtRem*a2
				z = 0
				break
			}
			z = zNext
			vDown = vNext
			if switchedToMain {
				tMain += h
				driftMain += w * h
			} else {
				tDrogue += h
				driftDrogue += w * h
			}
		}
	}

	if fMainOpen <= 0 {
		fMainOpen = 0.5 * rhoHandoff * vAtHandoff * vAtHandoff * cdMain * aEffMain * cx * atten
	}
	landingKE := 0.5 * spec.RecoveryMassKg * vDown * vDown

	return &DualDeployResult{
		RecoveryMassKg:         spec.RecoveryMassKg,
		DrogueDiameterM:        dDrogue,
		DrogueSpillHoleDiaM:    dDrogue * spill,
		DrogueEffectiveAreaM2:  aEffDrogue,
		MainDiameterM:          dMain,
		MainSpillHoleDiaM:      dMain * spill,
		MainEffectiveAreaM2:    aEffMain,
		TargetDrogueVelMS:      vDrogueTarget,
		TargetMainVelMS:        vMainTarget,
		DrogueTerminalVelMS:    vAtHandoff,
		MainLandingVelMS:       vDown,
		LandingKineticEnergyJ:  landingKE,
		DrogueOpeningForceN:    fDrogueOpen,
		MainOpeningForceN:      fMainOpen,
		MaxShockCordForceN:     math.Max(fDrogueOpen, fMainOpen),
		DrogueDescentTimeS:     tDrogue,
		MainDescentTimeS:       tMain,
		TotalDescentTimeS:      tDrogue + tMain,
		DrogueWindDriftM:       driftDrogue,
		MainWindDriftM:         driftMain,
		TotalLateralWindDriftM: math.Abs(driftDrogue + driftMain),
	}, nil
}
