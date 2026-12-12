// Package cert implements airworthiness certification physics and governance
// per Aperture Roadmap Phase 11 (AERO-1102): FAR/CS 25.571 bird strike momentum
// and skin penetration screening, FAR 25 App C icing aerodynamic degradation &
// anti-ice thermal load, FAR 25 Subpart H / AMC 20-21 EWIS zonal separation,
// NASA-STD-7009B CbA calibration-domain extrapolation blocking, and deterministic
// RTCA DO-330 TQL-5 Tool Qualification Kits.
package cert

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"math"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

// BirdStrikeInput defines a FAR/CS 25.571 bird strike screening case.
type BirdStrikeInput struct {
	BirdMassKg       float64 `json:"bird_mass_kg"`        // 1.81 kg (4 lb) wing/windshield or 3.63 kg (8 lb) empennage
	ImpactSpeedMS    float64 `json:"impact_speed_m_s"`    // V_c at sea level (m/s)
	SkinThicknessMM  float64 `json:"skin_thickness_mm"`   // Leading-edge skin thickness (mm)
	SkinUltimateMPa  float64 `json:"skin_ultimate_mpa"`   // e.g. 510 MPa (7075-T6) or 900 MPa (Ti-6Al-4V)
	SweepAngleDeg    float64 `json:"sweep_angle_deg"`     // Leading-edge sweep reduces normal velocity component
	FastenerShearKN  float64 `json:"fastener_shear_kn"`   // Combined rib-to-spar attachment shear capacity (kN)
}

// BirdStrikeResult reports Hugoniot/stagnation impact loads and penetration/shear margins.
type BirdStrikeResult struct {
	NormalVelocityMS   float64 `json:"normal_velocity_m_s"`
	HugoniotPeakMPa    float64 `json:"hugoniot_peak_mpa"`
	StagnationMPa      float64 `json:"stagnation_mpa"`
	PeakImpactForceKN  float64 `json:"peak_impact_force_kn"`
	RequiredSkinMM     float64 `json:"required_skin_mm"`
	SkinPenetrationMoS float64 `json:"skin_penetration_mos"`
	FastenerShearMoS   float64 `json:"fastener_shear_mos"`
	Pass               bool    `json:"pass"`
}

// EvaluateBirdStrike computes Wilbeck porous-bird hydrodynamic impact loads and
// leading-edge penetration / attachment shear margins per FAR/CS 25.571.
func EvaluateBirdStrike(in BirdStrikeInput) (BirdStrikeResult, error) {
	if in.BirdMassKg <= 0 || in.ImpactSpeedMS <= 0 || in.SkinThicknessMM <= 0 || in.SkinUltimateMPa <= 0 {
		return BirdStrikeResult{}, errors.New("cert: bird strike inputs must be strictly positive")
	}
	const (
		rhoBird = 950.0  // kg/m^3 porous bird tissue density (Wilbeck)
		cShock  = 1480.0 // m/s approximate acoustic shock speed in tissue
	)
	cosSweep := math.Cos(math.Max(0, math.Min(75, in.SweepAngleDeg)) * math.Pi / 180.0)
	vNorm := in.ImpactSpeedMS * cosSweep

	pHugoniotPa := rhoBird * cShock * vNorm
	pStagPa := 0.5 * rhoBird * vNorm * vNorm

	// Equivalent cylindrical bird radius (L/D = 2.0 per Wilbeck).
	vol := in.BirdMassKg / rhoBird
	rad := math.Cbrt(vol / (4.0 * math.Pi))
	projArea := math.Pi * rad * rad
	peakForceN := pStagPa * projArea * 1.45 // steady flow + shock transition factor

	// Empirical leading-edge membrane shear/penetration thickness requirement.
	sigmaU := in.SkinUltimateMPa * 1e6
	reqThickM := (peakForceN) / (2.0 * math.Pi * rad * 0.58 * sigmaU)
	reqThickMM := reqThickM * 1e3

	skinMoS := (in.SkinThicknessMM / math.Max(reqThickMM, 1e-6)) - 1.0
	fastCapKN := in.FastenerShearKN
	if fastCapKN <= 0 {
		fastCapKN = 120.0
	}
	fastMoS := (fastCapKN / math.Max(peakForceN*1e-3, 1e-6)) - 1.0

	return BirdStrikeResult{
		NormalVelocityMS:   vNorm,
		HugoniotPeakMPa:    pHugoniotPa * 1e-6,
		StagnationMPa:      pStagPa * 1e-6,
		PeakImpactForceKN:  peakForceN * 1e-3,
		RequiredSkinMM:     reqThickMM,
		SkinPenetrationMoS: skinMoS,
		FastenerShearMoS:   fastMoS,
		Pass:               skinMoS >= 0 && fastMoS >= 0,
	}, nil
}

// IcingInput defines a FAR 25 Appendix C glaze/rime ice accretion case.
type IcingInput struct {
	WingAreaM2       float64 `json:"wing_area_m2"`
	WingSpanM        float64 `json:"wing_span_m"`
	CleanCLMax       float64 `json:"clean_cl_max"`
	CleanCD0         float64 `json:"clean_cd0"`
	CleanStallMS     float64 `json:"clean_stall_m_s"`
	LiquidWaterGM3   float64 `json:"liquid_water_g_m3"`   // Typical App C: 0.3..1.2 g/m^3
	ExposureMinutes  float64 `json:"exposure_minutes"`    // 45-min holding icing
	StaticTempC      float64 `json:"static_temp_c"`       // -20..-2 C
	AntiIceAvailKW   float64 `json:"anti_ice_avail_kw"`
}

// IcingResult reports degraded aerodynamic limits and anti-ice thermal demand.
type IcingResult struct {
	IceHornHeightMM   float64 `json:"ice_horn_height_mm"`
	IcedCLMax         float64 `json:"iced_cl_max"`
	IcedCD0           float64 `json:"iced_cd0"`
	IcedStallMS       float64 `json:"iced_stall_m_s"`
	AntiIceRequiredKW float64 `json:"anti_ice_required_kw"`
	AntiIceMarginKW   float64 `json:"anti_ice_margin_kw"`
	Pass              bool    `json:"pass"`
}

// EvaluateIcingDegradation computes FAR 25 Appendix C ice accretion horn growth,
// CLmax/CD0/stall speed penalties, and leading-edge anti-ice thermal demand.
func EvaluateIcingDegradation(in IcingInput) (IcingResult, error) {
	if in.WingAreaM2 <= 0 || in.WingSpanM <= 0 || in.CleanCLMax <= 0 || in.CleanCD0 <= 0 {
		return IcingResult{}, errors.New("cert: icing wing/aero inputs must be positive")
	}
	lwc := math.Max(0.05, in.LiquidWaterGM3)
	expMin := math.Max(1.0, in.ExposureMinutes)
	// Accretion horn severity peaks in glaze regime (-10..-2 C).
	glazeFactor := 1.0
	if in.StaticTempC > -12.0 && in.StaticTempC < -1.0 {
		glazeFactor = 1.25
	}
	hornMM := math.Min(65.0, 0.85*lwc*expMin*glazeFactor)
	clLossFrac := math.Min(0.32, 0.0045*hornMM)
	cdPenalty := 0.00035 * hornMM

	icedCL := in.CleanCLMax * (1.0 - clLossFrac)
	icedCD0 := in.CleanCD0 + cdPenalty
	icedStall := in.CleanStallMS * math.Sqrt(in.CleanCLMax/math.Max(icedCL, 0.1))

	// Heated leading edge covers ~12% wetted span chord band, ~18 kW/m^2 evaporative flux.
	heatedAreaM2 := in.WingSpanM * 0.22
	reqKW := heatedAreaM2 * 18.0 * glazeFactor
	marginKW := in.AntiIceAvailKW - reqKW

	return IcingResult{
		IceHornHeightMM:   hornMM,
		IcedCLMax:         icedCL,
		IcedCD0:           icedCD0,
		IcedStallMS:       icedStall,
		AntiIceRequiredKW: reqKW,
		AntiIceMarginKW:   marginKW,
		Pass:              marginKW >= 0,
	}, nil
}

// EWISRoute represents a 3D electrical wire harness or fluid/bleed routing zone.
type EWISRoute struct {
	ID         string      `json:"id"`
	Kind       string      `json:"kind"` // "primary_fbw", "redundant_fbw", "power_270v", "fuel_line", "hot_bleed"
	CenterCAD  math3d.Vec3 `json:"center_cad"`
	Shielded   bool        `json:"shielded"`
}

// EWISViolation flags a FAR 25 Subpart H / AMC 20-21 zonal separation hazard.
type EWISViolation struct {
	RouteA        string  `json:"route_a"`
	RouteB        string  `json:"route_b"`
	ClearanceMM   float64 `json:"clearance_mm"`
	MinRequiredMM float64 `json:"min_required_mm"`
	Reason        string  `json:"reason"`
}

// AuditEWISZonalSeparation checks physical separation between redundant channels,
// high-voltage harnesses, fuel lines, and hot bleed ducts.
func AuditEWISZonalSeparation(routes []EWISRoute) []EWISViolation {
	var out []EWISViolation
	for i := 0; i < len(routes); i++ {
		for j := i + 1; j < len(routes); j++ {
			a, b := routes[i], routes[j]
			minMM := requiredSeparationMM(a, b)
			if minMM <= 0 {
				continue
			}
			distMM := a.CenterCAD.Sub(b.CenterCAD).Norm() * 1e3
			if distMM < minMM {
				out = append(out, EWISViolation{
					RouteA:        a.ID,
					RouteB:        b.ID,
					ClearanceMM:   distMM,
					MinRequiredMM: minMM,
					Reason:        fmt.Sprintf("AMC 20-21 zonal separation < %.0f mm between %s and %s", minMM, a.Kind, b.Kind),
				})
			}
		}
	}
	return out
}

func requiredSeparationMM(a, b EWISRoute) float64 {
	if a.Shielded && b.Shielded {
		return 15.0
	}
	pair := a.Kind + "|" + b.Kind
	switch {
	case (a.Kind == "primary_fbw" && b.Kind == "redundant_fbw") || (b.Kind == "primary_fbw" && a.Kind == "redundant_fbw"):
		return 50.0
	case (a.Kind == "power_270v" && (b.Kind == "fuel_line" || b.Kind == "hot_bleed")) ||
		(b.Kind == "power_270v" && (a.Kind == "fuel_line" || a.Kind == "hot_bleed")):
		return 75.0
	case pair == "primary_fbw|hot_bleed" || pair == "hot_bleed|primary_fbw":
		return 50.0
	default:
		return 0
	}
}

// CalibrationDomain defines validated wind-tunnel / flight-test bounds for
// NASA-STD-7009B Certification by Analysis (CbA).
type CalibrationDomain struct {
	MachMin, MachMax     float64
	AoAMinDeg, AoAMaxDeg float64
	MaxCorrelationErrPct float64
}

// CbAQuery is a proposed certification analysis point.
type CbAQuery struct {
	Mach               float64 `json:"mach"`
	AoADeg             float64 `json:"aoa_deg"`
	CorrelationErrPct  float64 `json:"correlation_err_pct"`
}

// CbAVerdict reports whether Certification by Analysis credit is authorized.
type CbAVerdict struct {
	CreditAuthorized bool     `json:"credit_authorized"`
	Extrapolated     bool     `json:"extrapolated"`
	Reasons          []string `json:"reasons,omitempty"`
}

// EvaluateCbACredit enforces NASA-STD-7009B calibration-domain boundaries and
// blocks certification credit whenever a query extrapolates out of domain.
func EvaluateCbACredit(dom CalibrationDomain, q CbAQuery) CbAVerdict {
	var reasons []string
	extrap := false
	if q.Mach < dom.MachMin || q.Mach > dom.MachMax {
		extrap = true
		reasons = append(reasons, fmt.Sprintf("Mach %.3f outside calibrated domain [%.2f, %.2f]", q.Mach, dom.MachMin, dom.MachMax))
	}
	if q.AoADeg < dom.AoAMinDeg || q.AoADeg > dom.AoAMaxDeg {
		extrap = true
		reasons = append(reasons, fmt.Sprintf("AoA %.2f deg outside calibrated domain [%.1f, %.1f]", q.AoADeg, dom.AoAMinDeg, dom.AoAMaxDeg))
	}
	if q.CorrelationErrPct > dom.MaxCorrelationErrPct {
		reasons = append(reasons, fmt.Sprintf("VVUQ correlation error %.2f%% exceeds limit %.2f%%", q.CorrelationErrPct, dom.MaxCorrelationErrPct))
	}
	return CbAVerdict{
		CreditAuthorized: !extrap && len(reasons) == 0,
		Extrapolated:     extrap,
		Reasons:          reasons,
	}
}

// DO330QualKit captures a deterministic RTCA DO-330 / ED-215 TQL-5 Tool
// Qualification Support Pack with reproducible SHA-256 evidence digest.
type DO330QualKit struct {
	ToolName       string            `json:"tool_name"`
	ToolVersion    string            `json:"tool_version"`
	TQL            string            `json:"tql"` // "TQL-5"
	Requirements   []string          `json:"tool_operational_requirements"`
	TestResults    map[string]string `json:"verification_results"`
	EvidenceSHA256 string            `json:"evidence_sha256"`
}

// GenerateDO330QualKit builds a deterministic RTCA DO-330 TQL-5 qualification pack.
func GenerateDO330QualKit(toolName, toolVersion string, results map[string]string) DO330QualKit {
	kit := DO330QualKit{
		ToolName:    toolName,
		ToolVersion: toolVersion,
		TQL:         "TQL-5",
		Requirements: []string{
			"TOR-001: Deterministic SI-unit solver execution with zero NaN/Inf propagation",
			"TOR-002: Bit-exact C99 firmware wire-protocol parity with hardware codecs",
			"TOR-003: Calibration-domain extrapolation guard blocks unverified CbA credit",
			"TOR-004: Content-addressed RevisionID and SHA-256 provenance digest",
		},
		TestResults: results,
	}
	raw, _ := json.Marshal(kit)
	sum := sha256.Sum256(raw)
	kit.EvidenceSHA256 = hex.EncodeToString(sum[:])
	return kit
}
