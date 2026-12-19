// Package staging implements Aperture's N-stage (1..4 stages) sounding rocket
// configurator, stage-stacking Barrowman + supersonic static stability margin
// evaluator, conical/cylindrical interstage adapter & coast-separation drag
// model, ascent trajectory/apogee integrator with safety flags, and dual-deploy
// drogue + main parachute recovery sizer.
package staging

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
)

const (
	// MinStages and MaxStages bound supported multi-stage sounding rocket configurations.
	MinStages = 1
	MaxStages = 4
)

// Sentinel errors returned by rocket staging and dual-deploy recovery validation.
var (
	ErrInvalidRocketConfig = errors.New("staging: invalid sounding rocket configuration")
	ErrInvalidStageSpec    = errors.New("staging: invalid stage specification")
	ErrInvalidRecoverySpec = errors.New("staging: invalid dual-deploy recovery specification")
)

// ThrustSample represents one point on a motor's tabulated thrust curve T(t).
type ThrustSample struct {
	TimeS   float64 `json:"time_s"`
	ThrustN float64 `json:"thrust_n"`
}

// InterstageSpec configures a cylindrical or conical interstage adapter
// connecting a lower booster stage to the upper stage above it, along with
// burnout-to-separation and separation-to-ignition coast delays.
type InterstageSpec struct {
	Kind                  string  `json:"kind"` // "cylindrical" | "conical"
	LengthM               float64 `json:"length_m"`
	ForwardDiaM           float64 `json:"forward_dia_m,omitempty"`
	AftDiaM               float64 `json:"aft_dia_m,omitempty"`
	MassKg                float64 `json:"mass_kg,omitempty"`
	RoughnessM            float64 `json:"roughness_m,omitempty"`
	ExtraDragCD           float64 `json:"extra_drag_cd,omitempty"`
	SeparationCoastDelayS float64 `json:"t_sep_delay_s"`
	IgnitionDelayS        float64 `json:"t_ignition_delay_s"`
}

// StageFinSetSpec describes N radial stabilizing fins mounted on a stage,
// measured relative to that stage's forward shoulder so upper-stage coordinates
// stay invariant when lower stages separate.
type StageFinSetSpec struct {
	Count                  int     `json:"count"`
	RootChordM             float64 `json:"root_chord_m"`
	TipChordM              float64 `json:"tip_chord_m"`
	SemiSpanM              float64 `json:"semi_span_m"`
	SweepDistM             float64 `json:"sweep_dist_m"`
	XRootLEFromStageFrontM float64 `json:"x_root_le_from_stage_front_m"`
}

// StageSpec defines one sounding rocket propulsion & airframe stage.
// In RocketConfig.Stages, Stages[0] is the Stage 1 booster (fires first, aft-most)
// and Stages[len-1] is the top sustainer stage below the nosecone.
type StageSpec struct {
	ID                    string            `json:"id"`
	Name                  string            `json:"name"`
	LengthM               float64           `json:"length_m"`
	OuterDiaM             float64           `json:"outer_dia_m"`
	DryMassKg             float64           `json:"dry_mass_kg"`
	PropellantMassKg      float64           `json:"propellant_mass_kg"`
	CGDryFromStageFrontM  float64           `json:"cg_dry_from_stage_front_m,omitempty"`
	CGPropFromStageFrontM float64           `json:"cg_prop_from_stage_front_m,omitempty"`
	IspS                  float64           `json:"isp_s"`
	BurnTimeS             float64           `json:"burn_time_s,omitempty"`
	AverageThrustN        float64           `json:"average_thrust_n,omitempty"`
	ThrustCurve           []ThrustSample    `json:"thrust_curve,omitempty"`
	Fins                  []StageFinSetSpec `json:"fins,omitempty"`
	Interstage            InterstageSpec    `json:"interstage,omitempty"`
}

// NoseSpec defines the forward aerodynamic nosecone mounted atop the top stage.
type NoseSpec struct {
	Law     string  `json:"law"` // "von_karman" | "tangent_ogive" | "secant_ogive" | "conical"
	LengthM float64 `json:"length_m"`
	MassKg  float64 `json:"mass_kg"`
}

// RocketConfig holds a complete 1..4-stage sounding rocket vehicle, launch site,
// safety envelope thresholds, and optional dual-deploy recovery parameters.
type RocketConfig struct {
	Name                 string          `json:"name"`
	RefCaliberDiaM       float64         `json:"ref_caliber_dia_m,omitempty"`
	Nose                 NoseSpec        `json:"nose"`
	PayloadMassKg        float64         `json:"payload_mass_kg,omitempty"`
	PayloadCGFromNoseM   float64         `json:"payload_cg_from_nose_m,omitempty"`
	Stages               []StageSpec     `json:"stages"`
	LaunchAngleDeg       float64         `json:"launch_angle_deg,omitempty"`
	LaunchAltMSLM        float64         `json:"launch_alt_msl_m,omitempty"`
	LaunchRailLengthM    float64         `json:"launch_rail_length_m,omitempty"`
	WindSpeedMS          float64         `json:"wind_speed_ms,omitempty"`
	TimeStepS            float64         `json:"time_step_s,omitempty"`
	MaxSimTimeS          float64         `json:"max_sim_time_s,omitempty"`
	MaxQLimitPa          float64         `json:"max_q_limit_pa,omitempty"`
	MaxAccelLimitG       float64         `json:"max_accel_limit_g,omitempty"`
	MinStabilityCalibers float64         `json:"min_stability_calibers,omitempty"`
	Recovery             *DualDeploySpec `json:"recovery,omitempty"`
}

// StackSnapshot captures instantaneous mass, inertia, CG, Barrowman CP, static
// stability margin in calibers, and interstage/total drag coefficients for the
// currently connected stage stack [ActiveStageIndex .. N-1].
type StackSnapshot struct {
	ActiveStageIndex     int     `json:"active_stage_index"`
	TotalLengthM         float64 `json:"total_length_m"`
	RefDiaM              float64 `json:"ref_dia_m"`
	RefAreaM2            float64 `json:"ref_area_m2"`
	MassKg               float64 `json:"mass_kg"`
	PitchInertiaKgM2     float64 `json:"pitch_inertia_kg_m2"`
	XCGM                 float64 `json:"x_cg_m"`
	XCPM                 float64 `json:"x_cp_m"`
	CNAlpha              float64 `json:"cn_alpha"`
	StaticMarginCalibers float64 `json:"static_margin_calibers"`
	CDBarrowman          float64 `json:"cd_barrowman"`
	CDInterstage         float64 `json:"cd_interstage"`
	CDSeparationJump     float64 `json:"cd_separation_jump"`
	CDTotal              float64 `json:"cd_total"`
}

type preparedMotor struct {
	samples      []ThrustSample
	burnTimeS    float64
	totalImpulse float64
	cumImpulse   []float64
}

func compileMotor(st StageSpec) (preparedMotor, error) {
	if !isFinite(st.DryMassKg) || st.DryMassKg <= 0 {
		return preparedMotor{}, fmt.Errorf("%w: stage %q dry_mass_kg=%g must be > 0", ErrInvalidStageSpec, st.ID, st.DryMassKg)
	}
	if !isFinite(st.PropellantMassKg) || st.PropellantMassKg < 0 {
		return preparedMotor{}, fmt.Errorf("%w: stage %q propellant_mass_kg=%g must be >= 0", ErrInvalidStageSpec, st.ID, st.PropellantMassKg)
	}
	if !isFinite(st.LengthM) || st.LengthM <= 0.05 || !isFinite(st.OuterDiaM) || st.OuterDiaM <= 0.01 {
		return preparedMotor{}, fmt.Errorf("%w: stage %q invalid length/diameter", ErrInvalidStageSpec, st.ID)
	}
	if !isFinite(st.IspS) || st.IspS < 0 {
		return preparedMotor{}, fmt.Errorf("%w: stage %q invalid isp_s=%g", ErrInvalidStageSpec, st.ID, st.IspS)
	}

	if len(st.ThrustCurve) >= 2 {
		pts := make([]ThrustSample, len(st.ThrustCurve))
		copy(pts, st.ThrustCurve)
		for i, p := range pts {
			if !isFinite(p.TimeS) || !isFinite(p.ThrustN) || p.TimeS < 0 || p.ThrustN < 0 {
				return preparedMotor{}, fmt.Errorf("%w: stage %q invalid thrust sample %d", ErrInvalidStageSpec, st.ID, i)
			}
		}
		sort.Slice(pts, func(i, j int) bool { return pts[i].TimeS < pts[j].TimeS })
		burnT := pts[len(pts)-1].TimeS - pts[0].TimeS
		if burnT <= 1e-4 {
			return preparedMotor{}, fmt.Errorf("%w: stage %q thrust curve has zero duration", ErrInvalidStageSpec, st.ID)
		}
		t0 := pts[0].TimeS
		cum := make([]float64, len(pts))
		for i := range pts {
			pts[i].TimeS -= t0
			if i > 0 {
				dt := pts[i].TimeS - pts[i-1].TimeS
				cum[i] = cum[i-1] + 0.5*(pts[i-1].ThrustN+pts[i].ThrustN)*dt
			}
		}
		if cum[len(cum)-1] <= 0 && st.PropellantMassKg > 0 {
			return preparedMotor{}, fmt.Errorf("%w: stage %q thrust curve has zero total impulse", ErrInvalidStageSpec, st.ID)
		}
		return preparedMotor{
			samples:      pts,
			burnTimeS:    burnT,
			totalImpulse: cum[len(cum)-1],
			cumImpulse:   cum,
		}, nil
	}

	if st.PropellantMassKg == 0 {
		return preparedMotor{}, nil
	}
	isp := st.IspS
	if isp <= 0 {
		isp = 215.0
	}
	impulse := st.PropellantMassKg * atmo.G0 * isp
	burnT := st.BurnTimeS
	avgT := st.AverageThrustN
	if burnT <= 0 && avgT > 0 {
		burnT = impulse / avgT
	} else if avgT <= 0 && burnT > 0 {
		avgT = impulse / burnT
	} else if burnT <= 0 && avgT <= 0 {
		burnT = 3.0
		avgT = impulse / burnT
	}
	if !isFinite(burnT) || !isFinite(avgT) || burnT <= 1e-4 || avgT <= 0 {
		return preparedMotor{}, fmt.Errorf("%w: stage %q invalid burn_time_s/average_thrust_n", ErrInvalidStageSpec, st.ID)
	}
	pts := []ThrustSample{
		{TimeS: 0, ThrustN: avgT},
		{TimeS: burnT, ThrustN: avgT},
	}
	return preparedMotor{
		samples:      pts,
		burnTimeS:    burnT,
		totalImpulse: avgT * burnT,
		cumImpulse:   []float64{0, avgT * burnT},
	}, nil
}

func (pm preparedMotor) thrustAndBurnFrac(tBurn float64) (thrustN, burnedFrac float64) {
	if pm.burnTimeS <= 0 || len(pm.samples) < 2 {
		return 0, 1.0
	}
	if tBurn <= 0 {
		return pm.samples[0].ThrustN, 0.0
	}
	if tBurn >= pm.burnTimeS {
		return 0, 1.0
	}
	lo, hi := 0, len(pm.samples)-1
	for hi-lo > 1 {
		mid := (lo + hi) / 2
		if pm.samples[mid].TimeS <= tBurn {
			lo = mid
		} else {
			hi = mid
		}
	}
	s0, s1 := pm.samples[lo], pm.samples[hi]
	dt := s1.TimeS - s0.TimeS
	u := 0.0
	if dt > 1e-12 {
		u = (tBurn - s0.TimeS) / dt
	}
	thrustN = s0.ThrustN + u*(s1.ThrustN-s0.ThrustN)
	imp := pm.cumImpulse[lo] + 0.5*(s0.ThrustN+thrustN)*(tBurn-s0.TimeS)
	if pm.totalImpulse > 1e-9 {
		burnedFrac = clamp(imp/pm.totalImpulse, 0, 1)
	} else {
		burnedFrac = clamp(tBurn/pm.burnTimeS, 0, 1)
	}
	return thrustN, burnedFrac
}

// ValidateConfig checks structural, mass, motor, and interstage validity of cfg.
func ValidateConfig(cfg RocketConfig) error {
	if len(cfg.Stages) < MinStages || len(cfg.Stages) > MaxStages {
		return fmt.Errorf("%w: stage count=%d, must be in [%d, %d]",
			ErrInvalidRocketConfig, len(cfg.Stages), MinStages, MaxStages)
	}
	if !isFinite(cfg.Nose.LengthM) || cfg.Nose.LengthM <= 0.02 || !isFinite(cfg.Nose.MassKg) || cfg.Nose.MassKg < 0 {
		return fmt.Errorf("%w: invalid nosecone length/mass", ErrInvalidRocketConfig)
	}
	if !isFinite(cfg.PayloadMassKg) || cfg.PayloadMassKg < 0 {
		return fmt.Errorf("%w: invalid payload_mass_kg", ErrInvalidRocketConfig)
	}
	for i, st := range cfg.Stages {
		if _, err := compileMotor(st); err != nil {
			return fmt.Errorf("stage %d: %w", i+1, err)
		}
		if st.Interstage.LengthM < 0 || !isFinite(st.Interstage.LengthM) ||
			st.Interstage.SeparationCoastDelayS < 0 || !isFinite(st.Interstage.SeparationCoastDelayS) ||
			st.Interstage.IgnitionDelayS < 0 || !isFinite(st.Interstage.IgnitionDelayS) ||
			st.Interstage.MassKg < 0 || !isFinite(st.Interstage.MassKg) ||
			st.Interstage.ExtraDragCD < 0 || !isFinite(st.Interstage.ExtraDragCD) {
			return fmt.Errorf("%w: stage %d invalid interstage parameters", ErrInvalidStageSpec, i+1)
		}
	}
	return nil
}

// EvaluateStackState computes the instantaneous mass, rotational pitch inertia,
// X_CG, Barrowman + supersonic X_CP, static stability caliber margin, and
// interstage/coast-separation drag breakdown for remaining stages [activeIdx .. N-1].
func EvaluateStackState(
	cfg RocketConfig,
	activeIdx int,
	burnedFracActive float64,
	powered bool,
	inSeparationCoast bool,
	mach, altMSLM float64,
) (StackSnapshot, error) {
	n := len(cfg.Stages)
	if activeIdx < 0 || activeIdx >= n {
		return StackSnapshot{}, fmt.Errorf("%w: active stage index %d out of [0, %d)", ErrInvalidRocketConfig, activeIdx, n)
	}
	burnedFracActive = clamp(burnedFracActive, 0, 1)

	topStage := cfg.Stages[n-1]
	refDia := cfg.RefCaliberDiaM
	if !isFinite(refDia) || refDia <= 0 {
		refDia = topStage.OuterDiaM
	}
	refArea := 0.25 * math.Pi * refDia * refDia

	type lumpedItem struct {
		mass   float64
		xCG    float64
		length float64
		radius float64
	}
	var items []lumpedItem

	// Assemble axial coordinates from Nose Tip (X = 0) aft down through activeIdx.
	xCursor := 0.0
	noseLen := cfg.Nose.LengthM
	if cfg.Nose.MassKg > 0 {
		items = append(items, lumpedItem{
			mass:   cfg.Nose.MassKg,
			xCG:    0.60 * noseLen,
			length: noseLen,
			radius: 0.5 * topStage.OuterDiaM,
		})
	}
	if cfg.PayloadMassKg > 0 {
		pCG := cfg.PayloadCGFromNoseM
		if pCG <= 0 {
			pCG = 0.75 * noseLen
		}
		items = append(items, lumpedItem{
			mass:   cfg.PayloadMassKg,
			xCG:    pCG,
			length: 0.4 * noseLen,
			radius: 0.4 * topStage.OuterDiaM,
		})
	}
	xCursor += noseLen

	var transitions []highspeed.RocketTransitionSpec
	var finSets []highspeed.RocketFinSetSpec
	var wetArea float64
	// Nosecone approximate wetted area (cone/ogive lateral area ~ 0.68 * pi * D * Ln).
	wetArea += 0.68 * math.Pi * topStage.OuterDiaM * noseLen

	stAtmo := atmo.DefaultISA().Sample(math.Max(altMSLM, 0))
	effMach := math.Max(mach, 0.01)
	tas := math.Max(effMach*stAtmo.SpeedOfSound, 1.0)

	var cdInterstage, cdSepJump float64
	prevDia := topStage.OuterDiaM

	for idx := n - 1; idx >= activeIdx; idx-- {
		st := cfg.Stages[idx]
		// If idx < n-1, stage idx connects to upper stage idx+1 via st.Interstage.
		if idx < n-1 {
			inter := st.Interstage
			fwdD := inter.ForwardDiaM
			if fwdD <= 0 {
				fwdD = prevDia
			}
			aftD := inter.AftDiaM
			if aftD <= 0 {
				aftD = st.OuterDiaM
			}
			interLen := inter.LengthM
			if interLen > 1e-5 {
				if math.Abs(aftD-fwdD) > 1e-5 {
					transitions = append(transitions, highspeed.RocketTransitionSpec{
						XStartM: xCursor,
						LengthM: interLen,
						Dia1M:   fwdD,
						Dia2M:   aftD,
					})
				}
				slant := math.Hypot(interLen, 0.5*(aftD-fwdD))
				aWetInter := 0.5 * math.Pi * (fwdD + aftD) * slant
				wetArea += aWetInter

				// Interstage skin-friction + conical pressure/wave drag buildup (CD_interstage).
				reInter := atmo.ReynoldsNumber(stAtmo.Rho, tas, math.Max(interLen, 0.05), stAtmo.Mu)
				rough := inter.RoughnessM
				if rough <= 0 {
					rough = 1.5e-5
				}
				cfInter, _ := l0.EckertSkinFriction(reInter, effMach, interLen, rough, 0.0)
				cdFricInter := cfInter * (aWetInter / refArea)

				var cdPressInter float64
				dr := 0.5 * (aftD - fwdD)
				sinHalf := math.Abs(dr) / math.Max(slant, 1e-6)
				areaDeltaRatio := math.Abs(0.25*math.Pi*(aftD*aftD-fwdD*fwdD)) / refArea
				if strings.EqualFold(inter.Kind, "conical") || math.Abs(dr) > 1e-5 {
					// Newtonian/conical shoulder pressure & wave drag factor increasing smoothly with Mach.
					kCone := 0.85 + 1.15*clamp(effMach, 0, 2.5)/2.5
					cdPressInter = kCone * sinHalf * sinHalf * (0.35 + areaDeltaRatio)
				} else {
					// Cylindrical interstage ring joint / flange form drag proportional to L/D.
					cdPressInter = 0.012 * (interLen / math.Max(fwdD, 1e-3))
				}
				cdInterstage += cdFricInter + cdPressInter + inter.ExtraDragCD

				if inter.MassKg > 0 {
					items = append(items, lumpedItem{
						mass:   inter.MassKg,
						xCG:    xCursor + 0.5*interLen,
						length: interLen,
						radius: 0.25 * (fwdD + aftD),
					})
				}
				xCursor += interLen
			} else if math.Abs(st.OuterDiaM-prevDia) > 1e-5 {
				// Step shoulder without explicit interstage length.
				stepArea := math.Abs(0.25*math.Pi*(st.OuterDiaM*st.OuterDiaM-prevDia*prevDia)) / refArea
				cdInterstage += 0.35*stepArea + inter.ExtraDragCD
			} else {
				cdInterstage += inter.ExtraDragCD
			}

			// Coast-phase separation drag jump on the active lower stage's interstage interface
			// during burnout -> separation coast (unpowered base wake + vented interstage gap).
			if idx == activeIdx && inSeparationCoast {
				dRatio := (st.OuterDiaM / refDia) * (st.OuterDiaM / refDia)
				cdSepJump = (0.14 + 0.06*clamp(effMach, 0, 2.0)) * dRatio
				cdInterstage += cdSepJump
			}
		}

		// Stage body & remaining propellant mass.
		stageFrontX := xCursor
		wetArea += math.Pi * st.OuterDiaM * st.LengthM

		cgDry := st.CGDryFromStageFrontM
		if cgDry <= 0 {
			cgDry = 0.55 * st.LengthM
		}
		items = append(items, lumpedItem{
			mass:   st.DryMassKg,
			xCG:    stageFrontX + cgDry,
			length: st.LengthM,
			radius: 0.5 * st.OuterDiaM,
		})

		propRem := st.PropellantMassKg
		if idx == activeIdx {
			propRem = st.PropellantMassKg * (1.0 - burnedFracActive)
		}
		if propRem > 1e-9 {
			cgProp := st.CGPropFromStageFrontM
			if cgProp <= 0 {
				cgProp = 0.50 * st.LengthM
			}
			items = append(items, lumpedItem{
				mass:   propRem,
				xCG:    stageFrontX + cgProp,
				length: 0.75 * st.LengthM,
				radius: 0.42 * st.OuterDiaM,
			})
		}

		// Stage radial fins.
		for _, f := range st.Fins {
			xRel := f.XRootLEFromStageFrontM
			if xRel <= 0 {
				xRel = math.Max(0, st.LengthM-f.RootChordM)
			}
			finSets = append(finSets, highspeed.RocketFinSetSpec{
				Count:      f.Count,
				RootChordM: f.RootChordM,
				TipChordM:  f.TipChordM,
				SemiSpanM:  f.SemiSpanM,
				SweepDistM: f.SweepDistM,
				XRootLEM:   stageFrontX + xRel,
				BodyRadM:   0.5 * st.OuterDiaM,
			})
			wetArea += float64(max(f.Count, 0)) * (f.RootChordM + f.TipChordM) * f.SemiSpanM
		}

		xCursor += st.LengthM
		prevDia = st.OuterDiaM
	}

	var totalMass, momentMass float64
	for _, it := range items {
		totalMass += it.mass
		momentMass += it.mass * it.xCG
	}
	if totalMass <= 1e-9 {
		return StackSnapshot{}, fmt.Errorf("%w: active stack has zero mass", ErrInvalidRocketConfig)
	}
	xcg := momentMass / totalMass

	// Parallel-axis rotational pitch inertia I_yy about instantaneous stack CG.
	var pitchInertia float64
	for _, it := range items {
		iLocal := it.mass * ((it.length*it.length)/12.0 + 0.25*it.radius*it.radius)
		dx := it.xCG - xcg
		pitchInertia += iLocal + it.mass*dx*dx
	}

	barrow := highspeed.EvaluateBarrowmanRocket(highspeed.RocketBodySpec{
		NoseLaw:      cfg.Nose.Law,
		NoseLengthM:  noseLen,
		BodyDiaM:     refDia,
		TotalLengthM: xCursor,
		WetAreaM2:    wetArea,
		Transitions:  transitions,
		FinSets:      finSets,
		XCGWetM:      xcg,
		XCGDryM:      xcg,
		PoweredBurn:  powered,
	}, effMach, math.Max(altMSLM, 0))

	// Scale base drag by aft-most active stage base area / refArea.
	aftDia := cfg.Stages[activeIdx].OuterDiaM
	aftAreaScale := (aftDia / refDia) * (aftDia / refDia)
	cdBarrow := barrow.CDFriction + barrow.CDWave + barrow.CDBase*aftAreaScale
	cdTot := cdBarrow + cdInterstage

	return StackSnapshot{
		ActiveStageIndex:     activeIdx,
		TotalLengthM:         xCursor,
		RefDiaM:              refDia,
		RefAreaM2:            refArea,
		MassKg:               totalMass,
		PitchInertiaKgM2:     pitchInertia,
		XCGM:                 xcg,
		XCPM:                 barrow.XCP,
		CNAlpha:              barrow.CNAlphaTotal,
		StaticMarginCalibers: (barrow.XCP - xcg) / refDia,
		CDBarrowman:          cdBarrow,
		CDInterstage:         cdInterstage,
		CDSeparationJump:     cdSepJump,
		CDTotal:              cdTot,
	}, nil
}

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func clamp(v, lo, hi float64) float64 {
	if math.IsNaN(v) {
		return lo
	}
	if v < lo {
		return lo
	}
	if v > hi {
		return hi
	}
	return v
}
