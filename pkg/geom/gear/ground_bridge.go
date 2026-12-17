package gear

import (
	"fmt"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/structures/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// AirframeGroundState provides airframe mass, CG, optional aft tail-strike datum,
// and optional airworthiness threshold overrides when bridging a 3D GearSystemConfig
// into pkg/structures/layout.EvaluateGroundHandling.
type AirframeGroundState struct {
	AirframeDryMassKg     float64     `json:"airframe_dry_mass_kg"`
	AirframeCGCAD         math3d.Vec3 `json:"airframe_cg_cad"`
	CoupleGearMassIntoCG  bool        `json:"couple_gear_mass_into_cg"`
	TailStrikePointCAD    math3d.Vec3 `json:"tail_strike_point_cad"`
	HasTailStrikePoint    bool        `json:"has_tail_strike_point"`
	UseMaxOleoCompression bool        `json:"use_max_oleo_compression"`
	MinTipbackAngleDeg    float64     `json:"min_tipback_angle_deg"`
	MaxTurnoverAngleDeg   float64     `json:"max_turnover_angle_deg"`
	MinAuxLoadPct         float64     `json:"min_aux_load_pct"`
	MaxAuxLoadPct         float64     `json:"max_aux_load_pct"`
	MinTailStrikeAngleDeg float64     `json:"min_tail_strike_angle_deg"`
}

// PropellerArcSpec specifies propeller disk hub coordinates, radius, and minimum
// ground-clearance requirement for static and oleo-compressed ground-strike checks.
type PropellerArcSpec struct {
	HubCAD            math3d.Vec3 `json:"hub_cad"`
	RadiusM           float64     `json:"radius_m"`
	MinPropClearanceM float64     `json:"min_prop_clearance_m"`
}

// GearGroundHandlingReport combines the static 1g layout.GroundHandlingReport with
// dynamic bottomed-out oleo-compression prop-strike and tail-strike clearance results.
type GearGroundHandlingReport struct {
	StaticReport             *layout.GroundHandlingReport `json:"static_report"`
	CompressedReport         *layout.GroundHandlingReport `json:"compressed_report"`
	Pass                     bool                         `json:"pass"`
	CoupledCGCAD             math3d.Vec3                  `json:"coupled_cg_cad"`
	StaticGroundZCAD         float64                      `json:"static_ground_z_cad"`
	CompressedGroundZCAD     float64                      `json:"compressed_ground_z_cad"`
	CompressedPropClearanceM float64                      `json:"compressed_prop_clearance_m"`
	CompressedTailStrikeDeg  float64                      `json:"compressed_tail_strike_deg"`
}

// ToGroundHandlingConfig projects a 3D GearSystemConfig (evaluating exact deployed
// strut rake/splay/trail and oleo-pneumatic stroke compression) into a
// layout.LandingGearConfig ready for layout.EvaluateGroundHandling.
func ToGroundHandlingConfig(
	gearCfg GearSystemConfig,
	airframe AirframeGroundState,
	propArc PropellerArcSpec,
) (layout.LandingGearConfig, error) {
	if !isFinite(airframe.AirframeDryMassKg) || airframe.AirframeDryMassKg < 0 || !isFiniteVec3(airframe.AirframeCGCAD) {
		return layout.LandingGearConfig{}, fmt.Errorf("%w: non-finite airframe mass or CG", ErrInvalidGearConfig)
	}
	if airframe.HasTailStrikePoint && !isFiniteVec3(airframe.TailStrikePointCAD) {
		return layout.LandingGearConfig{}, fmt.Errorf("%w: non-finite TailStrikePointCAD", ErrInvalidGearConfig)
	}
	if !isFinite(propArc.RadiusM) || propArc.RadiusM < 0 || (propArc.RadiusM > 0 && !isFiniteVec3(propArc.HubCAD)) {
		return layout.LandingGearConfig{}, fmt.Errorf("%w: invalid PropellerArcSpec", ErrInvalidGearConfig)
	}

	ks, err := EvaluateKinematics(gearCfg, 1.0, 1.0, airframe.UseMaxOleoCompression)
	if err != nil {
		return layout.LandingGearConfig{}, err
	}

	effCG := airframe.AirframeCGCAD
	if airframe.CoupleGearMassIntoCG && (airframe.AirframeDryMassKg+ks.TotalMassKg) > 0 {
		totM := airframe.AirframeDryMassKg + ks.TotalMassKg
		effCG = airframe.AirframeCGCAD.Scale(airframe.AirframeDryMassKg).
			Add(ks.GearCGCAD.Scale(ks.TotalMassKg)).
			Scale(1.0 / totM)
	}

	var layoutType layout.GearConfigType
	var mainContact, auxContact math3d.Vec3
	var hasMain, hasAux bool

	switch gearCfg.Arrangement {
	case ArrangementTaildragger:
		layoutType = layout.GearTaildragger
		for _, p := range ks.Poses {
			switch p.Role {
			case RoleTail:
				auxContact = p.GroundContact
				hasAux = true
			case RoleRightMain, RoleLeftMain:
				if !hasMain || p.GroundContact.Y > mainContact.Y {
					mainContact = math3d.Vec3{X: p.GroundContact.X, Y: math.Abs(p.GroundContact.Y), Z: p.GroundContact.Z}
					hasMain = true
				}
			}
		}
	case ArrangementQuadricycle:
		layoutType = layout.GearTricycle
		var fwdX, fwdZ, rearX, rearY, rearZ float64
		var nFwd, nRear int
		for _, p := range ks.Poses {
			switch p.Role {
			case RoleFwdLeft, RoleFwdRight, RoleNose:
				fwdX += p.GroundContact.X
				fwdZ += p.GroundContact.Z
				nFwd++
			default:
				rearX += p.GroundContact.X
				rearZ += p.GroundContact.Z
				if math.Abs(p.GroundContact.Y) > rearY {
					rearY = math.Abs(p.GroundContact.Y)
				}
				nRear++
			}
		}
		if nFwd > 0 {
			auxContact = math3d.Vec3{X: fwdX / float64(nFwd), Y: 0, Z: fwdZ / float64(nFwd)}
			hasAux = true
		}
		if nRear > 0 {
			mainContact = math3d.Vec3{X: rearX / float64(nRear), Y: rearY, Z: rearZ / float64(nRear)}
			hasMain = true
		}
	case ArrangementSkid:
		layoutType = layout.GearTricycle
		for _, p := range ks.Poses {
			if p.GroundContact.Y >= 0 || !hasMain {
				// Use full flat runner contact span [SkidRunnerStart.X, SkidRunnerEnd.X].
				fwdX := math.Min(p.SkidRunnerStart.X, p.SkidRunnerEnd.X)
				aftX := math.Max(p.SkidRunnerStart.X, p.SkidRunnerEnd.X)
				mainContact = math3d.Vec3{X: aftX, Y: math.Abs(p.GroundContact.Y), Z: p.GroundContact.Z}
				auxContact = math3d.Vec3{X: fwdX, Y: 0, Z: p.GroundContact.Z}
				hasMain, hasAux = true, true
			}
		}
	default: // ArrangementTricycle
		layoutType = layout.GearTricycle
		for _, p := range ks.Poses {
			switch p.Role {
			case RoleNose:
				auxContact = math3d.Vec3{X: p.GroundContact.X, Y: 0, Z: p.GroundContact.Z}
				hasAux = true
			case RoleRightMain, RoleLeftMain:
				if !hasMain || p.GroundContact.Y > mainContact.Y {
					mainContact = math3d.Vec3{X: p.GroundContact.X, Y: math.Abs(p.GroundContact.Y), Z: p.GroundContact.Z}
					hasMain = true
				}
			}
		}
	}

	if !hasMain || !hasAux {
		return layout.LandingGearConfig{}, fmt.Errorf("%w: could not resolve main and auxiliary ground contacts for %s gear", ErrInvalidGearConfig, gearCfg.Arrangement)
	}

	minAux := airframe.MinAuxLoadPct
	maxAux := airframe.MaxAuxLoadPct
	if (gearCfg.Arrangement == ArrangementQuadricycle || gearCfg.Arrangement == ArrangementSkid) && maxAux <= 0 {
		if minAux <= 0 {
			minAux = 10.0
		}
		maxAux = 60.0
	}

	return layout.LandingGearConfig{
		ConfigType:            layoutType,
		MainGearCAD:           mainContact,
		AuxGearCAD:            auxContact,
		CGCAD:                 effCG,
		TailStrikePointCAD:    airframe.TailStrikePointCAD,
		HasTailStrikePoint:    airframe.HasTailStrikePoint,
		PropellerHubCAD:       propArc.HubCAD,
		PropellerRadiusM:      propArc.RadiusM,
		MinTipbackAngleDeg:    airframe.MinTipbackAngleDeg,
		MaxTurnoverAngleDeg:   airframe.MaxTurnoverAngleDeg,
		MinAuxLoadPct:         minAux,
		MaxAuxLoadPct:         maxAux,
		MinPropClearanceM:     propArc.MinPropClearanceM,
		MinTailStrikeAngleDeg: airframe.MinTailStrikeAngleDeg,
	}, nil
}

// EvaluateGearGroundHandling bridges the 3D gear assembly directly into
// pkg/structures/layout.EvaluateGroundHandling at both 1g static oleo compression
// and full bottomed-out MaxStrokeM compression, enforcing oleo-compressed
// propeller-strike and tail-strike airworthiness margins.
func EvaluateGearGroundHandling(
	gearCfg GearSystemConfig,
	airframe AirframeGroundState,
	propArc PropellerArcSpec,
) (*GearGroundHandlingReport, error) {
	staticState := airframe
	staticState.UseMaxOleoCompression = false
	staticCfg, err := ToGroundHandlingConfig(gearCfg, staticState, propArc)
	if err != nil {
		return nil, err
	}
	staticRep, err := layout.EvaluateGroundHandling(staticCfg)
	if err != nil {
		return nil, err
	}

	compState := airframe
	compState.UseMaxOleoCompression = true
	compCfg, err := ToGroundHandlingConfig(gearCfg, compState, propArc)
	if err != nil {
		return nil, err
	}
	compRep, err := layout.EvaluateGroundHandling(compCfg)
	if err != nil {
		return nil, err
	}

	// Dynamic landing shock bottomed-out oleo check: even under full MaxStrokeM,
	// propeller tips must remain strictly above runway (> 0.02 m dynamic safety floor)
	// and tail-strike margin must remain positive.
	dynamicPass := true
	if compRep.HasPropeller && compRep.PropClearanceM < 0.02 {
		dynamicPass = false
		staticRep.Pass = false
		staticRep.ErrorCount++
		staticRep.Checks = append(staticRep.Checks, layout.GroundCheckItem{
			ID:       "GEAR-006",
			Name:     "Oleo-Compressed Prop Clearance",
			Value:    compRep.PropClearanceM * 1000.0,
			Limit:    ">= 20 mm",
			Unit:     "mm",
			Pass:     false,
			Severity: layout.SeverityError,
			Message:  fmt.Sprintf("Bottomed-out oleo propeller clearance %.0f mm risks dynamic landing prop-strike", compRep.PropClearanceM*1000.0),
		})
	}
	if airframe.HasTailStrikePoint && compCfg.ConfigType == layout.GearTricycle && compRep.TailStrikeAngleDeg < 6.0 {
		dynamicPass = false
		staticRep.Pass = false
		staticRep.ErrorCount++
		staticRep.Checks = append(staticRep.Checks, layout.GroundCheckItem{
			ID:       "GEAR-007",
			Name:     "Oleo-Compressed Tail-Strike",
			Value:    compRep.TailStrikeAngleDeg,
			Limit:    ">= 6.0 deg",
			Unit:     "deg",
			Pass:     false,
			Severity: layout.SeverityError,
			Message:  fmt.Sprintf("Bottomed-out oleo tail-strike angle %.1f deg risks dynamic touchdown tail-strike", compRep.TailStrikeAngleDeg),
		})
	}

	return &GearGroundHandlingReport{
		StaticReport:             staticRep,
		CompressedReport:         compRep,
		Pass:                     staticRep.Pass && dynamicPass,
		CoupledCGCAD:             staticCfg.CGCAD,
		StaticGroundZCAD:         staticRep.GroundZCAD,
		CompressedGroundZCAD:     compRep.GroundZCAD,
		CompressedPropClearanceM: compRep.PropClearanceM,
		CompressedTailStrikeDeg:  compRep.TailStrikeAngleDeg,
	}, nil
}
