package layout

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// GearConfigType identifies the landing-gear tricycle or taildragger layout.
type GearConfigType string

const (
	GearTricycle    GearConfigType = "tricycle"
	GearTaildragger GearConfigType = "taildragger"
)

// LandingGearConfig specifies landing-gear contact geometry, CG envelope,
// tail-strike point, optional propeller geometry, and airworthiness thresholds
// in canonical CAD coordinates (+X aft, +Y right, +Z up, SI meters).
type LandingGearConfig struct {
	ConfigType               GearConfigType `json:"config_type"`
	MainGearCAD              math3d.Vec3    `json:"main_gear_cad"`                 // Starboard (+Y) main wheel ground contact (m)
	AuxGearCAD               math3d.Vec3    `json:"aux_gear_cad"`                  // Nose gear (tricycle) or tailwheel (taildragger) ground contact (m)
	CGCAD                    math3d.Vec3    `json:"cg_cad"`                        // Aircraft CG in CAD meters
	TailStrikePointCAD       math3d.Vec3    `json:"tail_strike_point_cad"`         // Aft lower fuselage/tail bumper point (m)
	HasTailStrikePoint       bool           `json:"has_tail_strike_point"`
	PropellerHubCAD          math3d.Vec3    `json:"propeller_hub_cad"`             // Propeller hub center in CAD meters
	PropellerRadiusM         float64        `json:"propeller_radius_m"`            // Propeller radius (m); <=0 disables prop check
	MinTipbackAngleDeg       float64        `json:"min_tipback_angle_deg"`         // Default 15 deg (tricycle) / 16 deg nose-over (taildragger)
	MaxTurnoverAngleDeg      float64        `json:"max_turnover_angle_deg"`        // Default 63 deg (Raymer/Roskam)
	MinAuxLoadPct            float64        `json:"min_aux_load_pct"`              // Default 8% (tricycle) / 5% (taildragger)
	MaxAuxLoadPct            float64        `json:"max_aux_load_pct"`              // Default 20% (tricycle) / 15% (taildragger)
	MinPropClearanceM        float64        `json:"min_prop_clearance_m"`          // Default 0.18 m (tricycle) / 0.23 m (taildragger)
	MinTailStrikeAngleDeg    float64        `json:"min_tail_strike_angle_deg"`     // Default 12 deg
}

// GroundCheckItem records one individual landing-gear / ground-handling metric.
type GroundCheckItem struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Value    float64  `json:"value"`
	Limit    string   `json:"limit"`
	Unit     string   `json:"unit"`
	Pass     bool     `json:"pass"`
	Severity Severity `json:"severity"`
	Message  string   `json:"message"`
}

// GroundHandlingReport summarizes tricycle or taildragger ground-handling
// geometry checks: tipback/nose-over angle, lateral turnover angle, static
// nose/tailwheel load fraction, tail-strike margin, and propeller clearance.
type GroundHandlingReport struct {
	ConfigType         GearConfigType    `json:"config_type"`
	Pass               bool              `json:"pass"`
	ErrorCount         int               `json:"error_count"`
	WarningCount       int               `json:"warning_count"`
	WheelbaseM         float64           `json:"wheelbase_m"`
	TrackWidthM        float64           `json:"track_width_m"`
	GroundZCAD         float64           `json:"ground_z_cad"`
	CGHeightM          float64           `json:"cg_height_m"`
	TipbackAngleDeg    float64           `json:"tipback_angle_deg"`     // Tricycle: tipback angle; Taildragger: nose-over angle
	TailStrikeAngleDeg float64           `json:"tail_strike_angle_deg"` // Rotation angle to tail-strike (tricycle)
	TurnoverAngleDeg   float64           `json:"turnover_angle_deg"`    // Lateral turnover angle (deg, <= 63 deg)
	AuxGearLoadPct     float64           `json:"aux_gear_load_pct"`     // Static nose-gear or tailwheel load (%)
	MainGearLoadPct    float64           `json:"main_gear_load_pct"`    // Static combined main-gear load (%)
	HasPropeller       bool              `json:"has_propeller"`
	PropClearanceM     float64           `json:"prop_clearance_m"`
	Checks             []GroundCheckItem `json:"checks"`
}

// DeriveLandingGearConfig infers a realistic starting LandingGearConfig from
// an AircraftModel, optional HardwareLayout, and current aircraft CG.
func DeriveLandingGearConfig(m *model.AircraftModel, hw *hardware.HardwareLayout, cgCAD math3d.Vec3) LandingGearConfig {
	cfg := LandingGearConfig{
		ConfigType:            GearTricycle,
		MinTipbackAngleDeg:    15.0,
		MaxTurnoverAngleDeg:   63.0,
		MinAuxLoadPct:         8.0,
		MaxAuxLoadPct:         20.0,
		MinPropClearanceM:     0.18,
		MinTailStrikeAngleDeg: 12.0,
	}
	if !isFiniteVec3(cgCAD) {
		cgCAD = math3d.Vec3{}
	}
	cfg.CGCAD = cgCAD

	if m == nil {
		cfg.MainGearCAD = math3d.Vec3{X: cgCAD.X + 0.35, Y: 1.0, Z: cgCAD.Z - 1.0}
		cfg.AuxGearCAD = math3d.Vec3{X: cgCAD.X - 2.0, Y: 0, Z: cgCAD.Z - 1.0}
		return cfg
	}

	// Estimate fuselage length, lowest belly Z, and aft tail-strike point.
	xMin, xMax := math.Inf(1), math.Inf(-1)
	zMin := math.Inf(1)
	maxWidth := 0.8
	var tailPt math3d.Vec3
	hasTail := false
	for _, f := range m.Geometry.Fuselages {
		ox := finiteOr(f.OriginCAD.X, 0)
		oz := finiteOr(f.OriginCAD.Z, 0)
		for _, s := range f.Sections {
			sx := ox + finiteOr(s.StationX, 0)
			szBot := oz + finiteOr(s.CenterZ, 0) - 0.5*math.Max(finiteOr(s.Height, 0), 0)
			w := math.Max(finiteOr(s.Width, 0), 0)
			if sx < xMin {
				xMin = sx
			}
			if sx > xMax {
				xMax = sx
				tailPt = math3d.Vec3{X: sx, Y: 0, Z: szBot}
				hasTail = true
			}
			if szBot < zMin {
				zMin = szBot
			}
			if w > maxWidth {
				maxWidth = w
			}
		}
	}
	if math.IsInf(xMin, 1) || math.IsInf(xMax, -1) || xMax <= xMin+0.1 {
		xMin = cgCAD.X - 2.0
		xMax = cgCAD.X + 4.0
		zMin = cgCAD.Z - 0.5
	}
	fusLen := xMax - xMin
	if cgCAD.X == 0 && cgCAD.Y == 0 && cgCAD.Z == 0 {
		cfg.CGCAD = math3d.Vec3{X: xMin + 0.38*fusLen, Y: 0, Z: zMin + 0.45*maxWidth}
	}

	// Ground contact Z sits below lowest fuselage belly.
	strutDrop := math.Max(0.35, 0.08*fusLen)
	groundZ := zMin - strutDrop
	halfTrack := math.Max(0.45, 0.14*math.Max(m.Ref.BRef, fusLen*0.8))

	cfg.MainGearCAD = math3d.Vec3{
		X: cfg.CGCAD.X + 0.07*fusLen,
		Y: halfTrack,
		Z: groundZ,
	}
	cfg.AuxGearCAD = math3d.Vec3{
		X: xMin + 0.14*fusLen,
		Y: 0,
		Z: groundZ,
	}
	if hasTail {
		cfg.TailStrikePointCAD = tailPt
		cfg.HasTailStrikePoint = true
	}

	// Override gear positions from placed landing-gear hardware items if present.
	if hw != nil {
		var mainFound, auxFound bool
		for _, it := range hw.Items {
			if it.Category != hardware.CategoryGear {
				continue
			}
			if !isFiniteVec3(it.PositionCAD) {
				continue
			}
			footZ := it.PositionCAD.Z - 0.5*math.Abs(finiteOr(it.HeightM, 0.4))
			if it.Symmetric || math.Abs(it.PositionCAD.Y) > 0.12 {
				cfg.MainGearCAD = math3d.Vec3{
					X: it.PositionCAD.X,
					Y: math.Abs(it.PositionCAD.Y),
					Z: footZ,
				}
				mainFound = true
			} else {
				cfg.AuxGearCAD = math3d.Vec3{
					X: it.PositionCAD.X,
					Y: 0,
					Z: footZ,
				}
				auxFound = true
			}
		}
		if mainFound && auxFound && cfg.AuxGearCAD.X > cfg.MainGearCAD.X {
			cfg.ConfigType = GearTaildragger
			cfg.MinTipbackAngleDeg = 16.0
			cfg.MinAuxLoadPct = 5.0
			cfg.MaxAuxLoadPct = 15.0
			cfg.MinPropClearanceM = 0.23
		}
	}

	// Detect propeller from PropulsionSpec.
	for _, p := range m.Propulsion {
		if isFinite(p.PropDiamM) && p.PropDiamM > 0.05 && isFiniteVec3(p.ThrustPointCAD) {
			cfg.PropellerHubCAD = p.ThrustPointCAD
			cfg.PropellerRadiusM = 0.5 * p.PropDiamM
			break
		}
	}
	return cfg
}

// EvaluateGroundHandling evaluates tricycle or taildragger landing-gear geometry:
// tipback/nose-over angle, lateral turnover angle, static nose/tailwheel load %,
// tail-strike clearance, and propeller ground clearance.
func EvaluateGroundHandling(cfg LandingGearConfig) (*GroundHandlingReport, error) {
	if !isFiniteVec3(cfg.MainGearCAD) || !isFiniteVec3(cfg.AuxGearCAD) || !isFiniteVec3(cfg.CGCAD) {
		return nil, errors.New("layout: non-finite gear or CG coordinates")
	}
	if cfg.ConfigType == "" {
		cfg.ConfigType = GearTricycle
	}
	if cfg.ConfigType != GearTricycle && cfg.ConfigType != GearTaildragger {
		return nil, fmt.Errorf("layout: unsupported gear config type %q", cfg.ConfigType)
	}

	cfg = normalizeGearThresholds(cfg)

	halfTrack := math.Abs(cfg.MainGearCAD.Y)
	if halfTrack < 1e-4 {
		return nil, errors.New("layout: main gear half-track (|MainGearCAD.Y|) must be > 0")
	}
	wheelbase := math.Abs(cfg.MainGearCAD.X - cfg.AuxGearCAD.X)
	if wheelbase < 1e-4 {
		return nil, errors.New("layout: wheelbase (|MainGearCAD.X - AuxGearCAD.X|) must be > 0")
	}

	groundZ := math.Min(cfg.MainGearCAD.Z, cfg.AuxGearCAD.Z)
	cgHeight := cfg.CGCAD.Z - groundZ
	if cgHeight <= 1e-4 {
		return nil, fmt.Errorf("layout: CG height above ground (%.3f m) must be > 0", cgHeight)
	}

	rep := &GroundHandlingReport{
		ConfigType:  cfg.ConfigType,
		Pass:        true,
		WheelbaseM:  wheelbase,
		TrackWidthM: 2.0 * halfTrack,
		GroundZCAD:  groundZ,
		CGHeightM:   cgHeight,
	}

	// 1. Tipback (tricycle) or Nose-Over (taildragger) angle & Static Load %.
	var dxMainToCG float64
	var auxFrac float64
	var tipbackLabel string
	var auxLabel string

	if cfg.ConfigType == GearTricycle {
		// Tricycle: aux (nose) gear forward of CG, main gear aft of CG (+X aft).
		dxMainToCG = cfg.MainGearCAD.X - cfg.CGCAD.X
		auxFrac = dxMainToCG / (cfg.MainGearCAD.X - cfg.AuxGearCAD.X)
		tipbackLabel = "Tipback Angle"
		auxLabel = "Nose-Gear Static Load"
	} else {
		// Taildragger: main gear forward of CG, aux (tailwheel) aft of CG (+X aft).
		dxMainToCG = cfg.CGCAD.X - cfg.MainGearCAD.X
		auxFrac = dxMainToCG / (cfg.AuxGearCAD.X - cfg.MainGearCAD.X)
		tipbackLabel = "Nose-Over Angle"
		auxLabel = "Tailwheel Static Load"
	}

	tipbackDeg := math.Atan2(dxMainToCG, cgHeight) * 180.0 / math.Pi
	auxPct := auxFrac * 100.0
	mainPct := (1.0 - auxFrac) * 100.0

	rep.TipbackAngleDeg = tipbackDeg
	rep.AuxGearLoadPct = auxPct
	rep.MainGearLoadPct = mainPct

	// Check 1: Tipback / Nose-Over angle.
	tipPass := tipbackDeg >= cfg.MinTipbackAngleDeg
	tipSev := SeverityPass
	tipMsg := fmt.Sprintf("%s %.1f deg meets minimum %.1f deg", tipbackLabel, tipbackDeg, cfg.MinTipbackAngleDeg)
	if !tipPass {
		tipSev = SeverityError
		tipMsg = fmt.Sprintf("%s %.1f deg is below %.1f deg limit (risk of static tipback/nose-over)", tipbackLabel, tipbackDeg, cfg.MinTipbackAngleDeg)
	}
	rep.addCheck(GroundCheckItem{
		ID:       "GEAR-001",
		Name:     tipbackLabel,
		Value:    tipbackDeg,
		Limit:    fmt.Sprintf(">= %.1f deg", cfg.MinTipbackAngleDeg),
		Unit:     "deg",
		Pass:     tipPass,
		Severity: tipSev,
		Message:  tipMsg,
	})

	// 2. Lateral Turnover Angle (Raymer/Roskam 3D ground triangle).
	// Distance from CG ground projection (X_cg, Y_cg) to line from AuxGear (X_aux, 0)
	// to starboard MainGear (X_main, +halfTrack).
	dPerp := pointToLineDist2D(
		cfg.CGCAD.X, math.Abs(cfg.CGCAD.Y),
		cfg.AuxGearCAD.X, 0,
		cfg.MainGearCAD.X, halfTrack,
	)
	turnoverDeg := 90.0
	if dPerp > 1e-6 {
		turnoverDeg = math.Atan2(cgHeight, dPerp) * 180.0 / math.Pi
	}
	rep.TurnoverAngleDeg = turnoverDeg

	turnPass := turnoverDeg <= cfg.MaxTurnoverAngleDeg
	turnSev := SeverityPass
	turnMsg := fmt.Sprintf("Lateral turnover angle %.1f deg within <= %.1f deg limit", turnoverDeg, cfg.MaxTurnoverAngleDeg)
	if !turnPass {
		turnSev = SeverityError
		turnMsg = fmt.Sprintf("Lateral turnover angle %.1f deg exceeds %.1f deg limit (widen track or lower CG)", turnoverDeg, cfg.MaxTurnoverAngleDeg)
	}
	rep.addCheck(GroundCheckItem{
		ID:       "GEAR-002",
		Name:     "Turnover Angle",
		Value:    turnoverDeg,
		Limit:    fmt.Sprintf("<= %.1f deg", cfg.MaxTurnoverAngleDeg),
		Unit:     "deg",
		Pass:     turnPass,
		Severity: turnSev,
		Message:  turnMsg,
	})

	// 3. Static Auxiliary Gear Load %.
	auxPass := auxPct >= cfg.MinAuxLoadPct && auxPct <= cfg.MaxAuxLoadPct
	auxSev := SeverityPass
	auxMsg := fmt.Sprintf("%s %.1f%% within [%.0f%%, %.0f%%] target band", auxLabel, auxPct, cfg.MinAuxLoadPct, cfg.MaxAuxLoadPct)
	if auxPct <= 0 || auxPct >= 100 {
		auxSev = SeverityError
		auxMsg = fmt.Sprintf("%s %.1f%% is unstable (CG lies outside gear wheelbase)", auxLabel, auxPct)
	} else if !auxPass {
		auxSev = SeverityWarning
		if auxPct < cfg.MinAuxLoadPct {
			auxMsg = fmt.Sprintf("%s %.1f%% is below %.0f%% (insufficient steering authority)", auxLabel, auxPct, cfg.MinAuxLoadPct)
		} else {
			auxMsg = fmt.Sprintf("%s %.1f%% exceeds %.0f%% (heavy rotation / shimmy risk)", auxLabel, auxPct, cfg.MaxAuxLoadPct)
		}
	}
	rep.addCheck(GroundCheckItem{
		ID:       "GEAR-003",
		Name:     auxLabel,
		Value:    auxPct,
		Limit:    fmt.Sprintf("%.0f-%.0f%%", cfg.MinAuxLoadPct, cfg.MaxAuxLoadPct),
		Unit:     "%",
		Pass:     auxPass,
		Severity: auxSev,
		Message:  auxMsg,
	})

	// 4. Tail-Strike Angle (Tricycle when TailStrikePointCAD is supplied).
	if cfg.ConfigType == GearTricycle && cfg.HasTailStrikePoint && isFiniteVec3(cfg.TailStrikePointCAD) {
		dxTail := cfg.TailStrikePointCAD.X - cfg.MainGearCAD.X
		dzTail := cfg.TailStrikePointCAD.Z - groundZ
		if dxTail > 1e-4 {
			tailDeg := math.Atan2(math.Max(dzTail, 0), dxTail) * 180.0 / math.Pi
			rep.TailStrikeAngleDeg = tailDeg
			tsPass := tailDeg >= cfg.MinTailStrikeAngleDeg && tipbackDeg >= tailDeg
			tsSev := SeverityPass
			tsMsg := fmt.Sprintf("Tail-strike angle %.1f deg (>= %.1f deg and <= tipback %.1f deg)", tailDeg, cfg.MinTailStrikeAngleDeg, tipbackDeg)
			if tailDeg < cfg.MinTailStrikeAngleDeg {
				tsSev = SeverityWarning
				tsMsg = fmt.Sprintf("Tail-strike angle %.1f deg is below %.1f deg rotation margin", tailDeg, cfg.MinTailStrikeAngleDeg)
			} else if tipbackDeg < tailDeg {
				tsSev = SeverityError
				tsMsg = fmt.Sprintf("Tipback angle %.1f deg < tail-strike angle %.1f deg (aircraft tips onto tail on rotation)", tipbackDeg, tailDeg)
			}
			rep.addCheck(GroundCheckItem{
				ID:       "GEAR-004",
				Name:     "Tail-Strike Clearance",
				Value:    tailDeg,
				Limit:    fmt.Sprintf(">= %.1f deg", cfg.MinTailStrikeAngleDeg),
				Unit:     "deg",
				Pass:     tsPass,
				Severity: tsSev,
				Message:  tsMsg,
			})
		}
	}

	// 5. Propeller Ground Clearance.
	if isFinite(cfg.PropellerRadiusM) && cfg.PropellerRadiusM > 0.01 && isFiniteVec3(cfg.PropellerHubCAD) {
		rep.HasPropeller = true
		clearanceM := (cfg.PropellerHubCAD.Z - cfg.PropellerRadiusM) - groundZ
		rep.PropClearanceM = clearanceM
		propPass := clearanceM >= cfg.MinPropClearanceM
		propSev := SeverityPass
		propMsg := fmt.Sprintf("Propeller tip clearance %.0f mm meets >= %.0f mm limit", clearanceM*1000.0, cfg.MinPropClearanceM*1000.0)
		if clearanceM < 0 {
			propSev = SeverityError
			propMsg = fmt.Sprintf("Propeller strikes ground by %.0f mm", -clearanceM*1000.0)
		} else if !propPass {
			propSev = SeverityError
			propMsg = fmt.Sprintf("Propeller tip clearance %.0f mm is below %.0f mm airworthiness minimum", clearanceM*1000.0, cfg.MinPropClearanceM*1000.0)
		}
		rep.addCheck(GroundCheckItem{
			ID:       "GEAR-005",
			Name:     "Propeller Clearance",
			Value:    clearanceM * 1000.0,
			Limit:    fmt.Sprintf(">= %.0f mm", cfg.MinPropClearanceM*1000.0),
			Unit:     "mm",
			Pass:     propPass,
			Severity: propSev,
			Message:  propMsg,
		})
	}

	return rep, nil
}

func (r *GroundHandlingReport) addCheck(c GroundCheckItem) {
	if c.Severity == SeverityError {
		r.ErrorCount++
		r.Pass = false
	} else if c.Severity == SeverityWarning {
		r.WarningCount++
	}
	r.Checks = append(r.Checks, c)
}

func normalizeGearThresholds(cfg LandingGearConfig) LandingGearConfig {
	isTail := strings.EqualFold(string(cfg.ConfigType), string(GearTaildragger))
	if !isFinite(cfg.MinTipbackAngleDeg) || cfg.MinTipbackAngleDeg <= 0 {
		if isTail {
			cfg.MinTipbackAngleDeg = 16.0
		} else {
			cfg.MinTipbackAngleDeg = 15.0
		}
	}
	if !isFinite(cfg.MaxTurnoverAngleDeg) || cfg.MaxTurnoverAngleDeg <= 0 {
		cfg.MaxTurnoverAngleDeg = 63.0
	}
	if !isFinite(cfg.MinAuxLoadPct) || cfg.MinAuxLoadPct <= 0 {
		if isTail {
			cfg.MinAuxLoadPct = 5.0
		} else {
			cfg.MinAuxLoadPct = 8.0
		}
	}
	if !isFinite(cfg.MaxAuxLoadPct) || cfg.MaxAuxLoadPct <= cfg.MinAuxLoadPct {
		if isTail {
			cfg.MaxAuxLoadPct = 15.0
		} else {
			cfg.MaxAuxLoadPct = 20.0
		}
	}
	if !isFinite(cfg.MinPropClearanceM) || cfg.MinPropClearanceM <= 0 {
		if isTail {
			cfg.MinPropClearanceM = 0.23
		} else {
			cfg.MinPropClearanceM = 0.18
		}
	}
	if !isFinite(cfg.MinTailStrikeAngleDeg) || cfg.MinTailStrikeAngleDeg <= 0 {
		cfg.MinTailStrikeAngleDeg = 12.0
	}
	return cfg
}

func pointToLineDist2D(px, py, ax, ay, bx, by float64) float64 {
	dx := bx - ax
	dy := by - ay
	denom := math.Hypot(dx, dy)
	if denom < 1e-9 {
		return math.Hypot(px-ax, py-ay)
	}
	return math.Abs(dy*px-dx*py+bx*ay-by*ax) / denom
}
