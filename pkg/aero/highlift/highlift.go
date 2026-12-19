// Package highlift implements clean-room parametric aerodynamic increments and
// polar synthesis for trailing-edge flaps, leading-edge slats/Krueger devices,
// wing lift-dump spoilers, fuselage speedbrakes, and roll-assist spoilerons.
//
// Formulations follow classical subsonic high-lift methods (Raymer Ch. 12,
// Roskam Part VI, Young profile-drag correlations, and McCormick part-span
// vortex induced-drag increments) in SI/radian-backed internal math with
// explicit finite-value guards at every public entrypoint.
package highlift

import (
	"errors"
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const degToRad = math.Pi / 180.0

// DeviceKind identifies a trailing-edge or leading-edge high-lift mechanism.
type DeviceKind string

const (
	Plain           DeviceKind = "plain"
	Split           DeviceKind = "split"
	SingleSlotted   DeviceKind = "single_slotted"
	DoubleSlotted   DeviceKind = "double_slotted"
	Fowler          DeviceKind = "fowler"
	LeadingEdgeSlat DeviceKind = "leading_edge_slat"
	Krueger         DeviceKind = "krueger"
)

// AllDeviceKinds returns all supported high-lift device types in display order.
func AllDeviceKinds() []DeviceKind {
	return []DeviceKind{
		Plain,
		Split,
		SingleSlotted,
		DoubleSlotted,
		Fowler,
		LeadingEdgeSlat,
		Krueger,
	}
}

// Label returns a concise UI label for k.
func (k DeviceKind) Label() string {
	switch k {
	case Plain:
		return "Plain Flap"
	case Split:
		return "Split Flap"
	case SingleSlotted:
		return "Single-Slotted Flap"
	case DoubleSlotted:
		return "Double-Slotted Flap"
	case Fowler:
		return "Fowler Flap"
	case LeadingEdgeSlat:
		return "Leading-Edge Slat"
	case Krueger:
		return "Krueger Flap"
	default:
		return string(k)
	}
}

// IsLeadingEdge reports whether k is mounted at the wing leading edge.
func (k DeviceKind) IsLeadingEdge() bool {
	return k == LeadingEdgeSlat || k == Krueger
}

// IsValid reports whether k is one of the 7 supported high-lift device types.
func (k DeviceKind) IsValid() bool {
	switch k {
	case Plain, Split, SingleSlotted, DoubleSlotted, Fowler, LeadingEdgeSlat, Krueger:
		return true
	default:
		return false
	}
}

// ParseDeviceKind parses a case-insensitive device kind token or display label.
func ParseDeviceKind(s string) (DeviceKind, error) {
	norm := strings.ToLower(strings.TrimSpace(s))
	norm = strings.ReplaceAll(norm, "-", "_")
	norm = strings.ReplaceAll(norm, " ", "_")
	switch norm {
	case "plain", "plain_flap":
		return Plain, nil
	case "split", "split_flap":
		return Split, nil
	case "single_slotted", "singleslotted", "single_slotted_flap", "slotted":
		return SingleSlotted, nil
	case "double_slotted", "doubleslotted", "double_slotted_flap":
		return DoubleSlotted, nil
	case "fowler", "fowler_flap":
		return Fowler, nil
	case "leading_edge_slat", "leadingedgeslat", "slat", "le_slat":
		return LeadingEdgeSlat, nil
	case "krueger", "krueger_flap":
		return Krueger, nil
	default:
		return "", fmt.Errorf("highlift: unknown device kind %q", s)
	}
}

// WingConfig holds clean reference wing parameters required to scale 2D section
// high-lift increments to 3D aircraft coefficients.
type WingConfig struct {
	SRef                 float64 // Reference wing planform area S_ref [m^2] (> 0)
	Span                 float64 // Wingspan b [m] (> 0; optional if AspectRatio > 0)
	AspectRatio          float64 // b^2 / S_ref (> 0; derived from Span & SRef when 0)
	TaperRatio           float64 // c_tip / c_root in (0, 2] (defaults to 0.45 when 0)
	SweepQuarterChordDeg float64 // Wing c/4 sweep [deg] in (-80, 80)
	ThicknessRatio       float64 // Mean airfoil t/c in (0.02, 0.35] (defaults to 0.12 when 0)
	OswaldE              float64 // Clean Oswald span efficiency in (0.10, 1.0] (defaults to 0.82 when 0)

	CleanCL0           float64 // Clean lift coefficient at alpha = 0 deg
	CleanCLAlphaPerRad float64 // Clean 3D lift-curve slope [1/rad] (derived from AR & sweep when 0)
	CleanCLMax         float64 // Clean 3D maximum lift coefficient (defaults to 1.40 when 0)
	CleanAlphaStallDeg float64 // Clean stall angle of attack [deg] (defaults to 15.0 when 0)
	CleanCD0           float64 // Clean zero-lift parasitic drag coefficient (defaults to 0.022 when 0)
	CleanCm0           float64 // Clean zero-AoA pitching moment coefficient about 0.25 MAC
}

// DefaultWingConfig returns a representative subsonic transport/utility clean wing.
func DefaultWingConfig() WingConfig {
	return WingConfig{
		SRef:                 16.2,
		Span:                 11.0,
		AspectRatio:          11.0 * 11.0 / 16.2,
		TaperRatio:           0.45,
		SweepQuarterChordDeg: 12.0,
		ThicknessRatio:       0.12,
		OswaldE:              0.82,
		CleanCL0:             0.22,
		CleanCLMax:           1.45,
		CleanAlphaStallDeg:   15.0,
		CleanCD0:             0.024,
		CleanCm0:             -0.040,
	}
}

// WingConfigFromModel extracts primary main-wing planform parameters from an
// AircraftModel, falling back cleanly to DefaultWingConfig if m has no valid wing.
func WingConfigFromModel(m *model.AircraftModel) WingConfig {
	cfg := DefaultWingConfig()
	if m == nil {
		return cfg
	}
	if isFinite(m.Ref.SRef) && m.Ref.SRef > 0 {
		cfg.SRef = m.Ref.SRef
	}
	if isFinite(m.Ref.BRef) && m.Ref.BRef > 0 {
		cfg.Span = m.Ref.BRef
	}
	for _, ws := range m.Geometry.Wings {
		if ws.Role != "main_wing" && ws.Role != "wing" && len(m.Geometry.Wings) > 1 {
			continue
		}
		ew, err := component.EvaluateWing(ws, 25)
		if err != nil || ew == nil {
			continue
		}
		if ew.Metrics.PlanformArea > 0 {
			cfg.SRef = ew.Metrics.PlanformArea
		}
		if ew.Metrics.Span > 0 {
			cfg.Span = ew.Metrics.Span
		}
		if ew.Metrics.AspectRatio > 0 {
			cfg.AspectRatio = ew.Metrics.AspectRatio
		}
		if len(ws.Sections) >= 2 {
			cRoot := ws.Sections[0].Chord
			cTip := ws.Sections[len(ws.Sections)-1].Chord
			if cRoot > 1e-4 && cTip > 0 {
				cfg.TaperRatio = clamp(cTip/cRoot, 0.05, 1.5)
			}
			swDeg := ws.Sections[len(ws.Sections)-1].SweepRad / degToRad
			if isFinite(swDeg) && math.Abs(swDeg) < 78 {
				cfg.SweepQuarterChordDeg = swDeg
			}
		}
		break
	}
	if cfg.SRef > 0 && cfg.Span > 0 {
		cfg.AspectRatio = (cfg.Span * cfg.Span) / cfg.SRef
	}
	return cfg
}

// DeviceSpec configures one spanwise high-lift flap or slat segment.
type DeviceSpec struct {
	ID                  string
	Name                string
	Kind                DeviceKind
	EtaIn               float64 // Inboard span station fraction [0, 1)
	EtaOut              float64 // Outboard span station fraction (EtaIn, 1]
	ChordRatio          float64 // Device chord ratio cf/c in (0, 0.60]
	ChordExtensionRatio float64 // Extended chord increment Delta_c / c in [0, 0.50]
	DeflectionDeg       float64 // Deployment angle [deg] (+ TE down for flaps, + LE droop for slats)
	HingeSweepDeg       float64 // Hinge-line sweep angle Lambda_hinge [deg] in (-80, 80)
	SingleSide          bool    // False = symmetric left+right wing installation; True = single half-span
}

// DeviceResult reports 3D aerodynamic increments contributed by a single DeviceSpec.
type DeviceResult struct {
	ID                 string
	Kind               DeviceKind
	FlappedAreaRatio   float64 // S_wf / S_ref in (0, 1]
	AreaExtensionRatio float64 // Delta_S / S_ref >= 0 from chord extension
	DeltaCL0           float64 // Zero-AoA 3D lift increment
	DeltaCLMax         float64 // Maximum lift coefficient increment
	DeltaAlphaStallDeg float64 // Stall AoA shift [deg] (< 0 TE flaps, > 0 LE slats/Krueger)
	DeltaCD0           float64 // Zero-lift profile + slot parasitic drag increment
	DeltaK             float64 // Part-span vortex / induced-drag factor increment [1/CL^2]
	DeltaCm0           float64 // Pitching-moment increment about 0.25 MAC (< 0 nose-down for TE flaps)
}

// ConfigResult aggregates clean wing properties with one or more deployed
// high-lift devices (and optional spoilers).
type ConfigResult struct {
	DeltaCL0               float64
	DeltaCLMax             float64
	DeltaAlphaStallDeg     float64
	DeltaCD0               float64
	DeltaK                 float64
	DeltaCm0               float64
	EffectiveSRefRatio     float64 // 1 + sum(Delta_S / S_ref)
	EffectiveCL0           float64
	EffectiveCLAlphaPerRad float64
	EffectiveCLMax         float64
	EffectiveAlphaStallDeg float64
	EffectiveCD0           float64
	CleanK                 float64
	EffectiveK             float64
	EffectiveCm0           float64
	DeviceResults          []DeviceResult
}

// PolarPoint holds a single longitudinal aerodynamic polar sample.
type PolarPoint struct {
	AlphaDeg float64
	CL       float64
	CD       float64
	Cm       float64
	Stalled  bool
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

type resolvedWing struct {
	WingConfig
	ar       float64
	span     float64
	taper    float64
	thick    float64
	oswaldE  float64
	clAlpha  float64
	clMax    float64
	aStall   float64
	cd0      float64
	kClean   float64
	sweepRad float64
}

func resolveWingConfig(w WingConfig) (resolvedWing, error) {
	fields := []struct {
		name string
		val  float64
	}{
		{"SRef", w.SRef},
		{"Span", w.Span},
		{"AspectRatio", w.AspectRatio},
		{"TaperRatio", w.TaperRatio},
		{"SweepQuarterChordDeg", w.SweepQuarterChordDeg},
		{"ThicknessRatio", w.ThicknessRatio},
		{"OswaldE", w.OswaldE},
		{"CleanCL0", w.CleanCL0},
		{"CleanCLAlphaPerRad", w.CleanCLAlphaPerRad},
		{"CleanCLMax", w.CleanCLMax},
		{"CleanAlphaStallDeg", w.CleanAlphaStallDeg},
		{"CleanCD0", w.CleanCD0},
		{"CleanCm0", w.CleanCm0},
	}
	for _, f := range fields {
		if !isFinite(f.val) {
			return resolvedWing{}, fmt.Errorf("highlift: non-finite wing parameter %s", f.name)
		}
	}
	if w.SRef <= 0 {
		return resolvedWing{}, fmt.Errorf("highlift: wing SRef must be > 0, got %g", w.SRef)
	}
	if w.Span < 0 || w.AspectRatio < 0 {
		return resolvedWing{}, errors.New("highlift: wing Span and AspectRatio must be non-negative")
	}
	ar := w.AspectRatio
	span := w.Span
	switch {
	case span > 0 && ar <= 0:
		ar = (span * span) / w.SRef
	case ar > 0 && span <= 0:
		span = math.Sqrt(ar * w.SRef)
	case span <= 0 && ar <= 0:
		return resolvedWing{}, errors.New("highlift: either Span or AspectRatio must be > 0")
	}
	if ar < 0.5 || ar > 60.0 {
		return resolvedWing{}, fmt.Errorf("highlift: wing AspectRatio %g outside physical bounds [0.5, 60]", ar)
	}
	if math.Abs(w.SweepQuarterChordDeg) >= 80.0 {
		return resolvedWing{}, fmt.Errorf("highlift: SweepQuarterChordDeg %g must lie in (-80, 80)", w.SweepQuarterChordDeg)
	}

	taper := w.TaperRatio
	if taper == 0 {
		taper = 0.45
	}
	if taper < 0 || taper > 2.0 {
		return resolvedWing{}, fmt.Errorf("highlift: TaperRatio %g must lie in (0, 2]", taper)
	}

	thick := w.ThicknessRatio
	if thick == 0 {
		thick = 0.12
	}
	if thick < 0.02 || thick > 0.40 {
		return resolvedWing{}, fmt.Errorf("highlift: ThicknessRatio %g must lie in [0.02, 0.40]", thick)
	}

	oswald := w.OswaldE
	if oswald == 0 {
		oswald = 0.82
	}
	if oswald < 0.10 || oswald > 1.0 {
		return resolvedWing{}, fmt.Errorf("highlift: OswaldE %g must lie in [0.10, 1.0]", oswald)
	}

	swRad := w.SweepQuarterChordDeg * degToRad
	clAlpha := w.CleanCLAlphaPerRad
	if clAlpha == 0 {
		// Polhamus / Lowry-Polhamus subsonic finite-wing lift-curve slope [1/rad].
		cosSw := math.Cos(swRad)
		denom := 2.0 + math.Sqrt(4.0+(ar*ar)/(cosSw*cosSw))
		clAlpha = (2.0 * math.Pi * ar) / denom
	}
	if clAlpha <= 0.2 || clAlpha > 12.0 {
		return resolvedWing{}, fmt.Errorf("highlift: CleanCLAlphaPerRad %g outside [0.2, 12.0]", clAlpha)
	}

	clMax := w.CleanCLMax
	if clMax == 0 {
		clMax = 1.40
	}
	if clMax <= 0.1 || clMax > 4.0 {
		return resolvedWing{}, fmt.Errorf("highlift: CleanCLMax %g outside [0.1, 4.0]", clMax)
	}

	aStall := w.CleanAlphaStallDeg
	if aStall == 0 {
		aStall = 15.0
	}
	if aStall <= 2.0 || aStall > 45.0 {
		return resolvedWing{}, fmt.Errorf("highlift: CleanAlphaStallDeg %g outside [2, 45]", aStall)
	}

	cd0 := w.CleanCD0
	if cd0 == 0 {
		cd0 = 0.022
	}
	if cd0 < 0 || cd0 > 0.50 {
		return resolvedWing{}, fmt.Errorf("highlift: CleanCD0 %g outside [0, 0.50]", cd0)
	}

	kClean := 1.0 / (math.Pi * ar * oswald)
	return resolvedWing{
		WingConfig: w,
		ar:         ar,
		span:       span,
		taper:      taper,
		thick:      thick,
		oswaldE:    oswald,
		clAlpha:    clAlpha,
		clMax:      clMax,
		aStall:     aStall,
		cd0:        cd0,
		kClean:     kClean,
		sweepRad:   swRad,
	}, nil
}

func validateDeviceSpec(d DeviceSpec) error {
	if !d.Kind.IsValid() {
		return fmt.Errorf("highlift: invalid DeviceKind %q", d.Kind)
	}
	vals := []struct {
		name string
		v    float64
	}{
		{"EtaIn", d.EtaIn},
		{"EtaOut", d.EtaOut},
		{"ChordRatio", d.ChordRatio},
		{"ChordExtensionRatio", d.ChordExtensionRatio},
		{"DeflectionDeg", d.DeflectionDeg},
		{"HingeSweepDeg", d.HingeSweepDeg},
	}
	for _, x := range vals {
		if !isFinite(x.v) {
			return fmt.Errorf("highlift: device %q has non-finite %s", d.ID, x.name)
		}
	}
	if d.EtaIn < 0 || d.EtaOut > 1.0 || d.EtaOut <= d.EtaIn {
		return fmt.Errorf("highlift: device %q invalid span range [%g, %g]; want 0 <= EtaIn < EtaOut <= 1", d.ID, d.EtaIn, d.EtaOut)
	}
	if d.ChordRatio <= 0 || d.ChordRatio > 0.60 {
		return fmt.Errorf("highlift: device %q ChordRatio %g must lie in (0, 0.60]", d.ID, d.ChordRatio)
	}
	if d.ChordExtensionRatio < 0 || d.ChordExtensionRatio > 0.55 {
		return fmt.Errorf("highlift: device %q ChordExtensionRatio %g must lie in [0, 0.55]", d.ID, d.ChordExtensionRatio)
	}
	if d.DeflectionDeg < -25.0 || d.DeflectionDeg > 85.0 {
		return fmt.Errorf("highlift: device %q DeflectionDeg %g must lie in [-25, 85]", d.ID, d.DeflectionDeg)
	}
	if math.Abs(d.HingeSweepDeg) >= 80.0 {
		return fmt.Errorf("highlift: device %q HingeSweepDeg %g must lie in (-80, 80)", d.ID, d.HingeSweepDeg)
	}
	if d.Kind.IsLeadingEdge() && d.DeflectionDeg < 0 {
		return fmt.Errorf("highlift: leading-edge device %q DeflectionDeg %g cannot be negative", d.ID, d.DeflectionDeg)
	}
	return nil
}

// spanAreaFraction computes S_wf / S_ref for a straight-tapered wing over [etaIn, etaOut].
func spanAreaFraction(etaIn, etaOut, taper float64, singleSide bool) float64 {
	dEta := etaOut - etaIn
	dEta2 := etaOut*etaOut - etaIn*etaIn
	swf := (2.0 / (1.0 + taper)) * (dEta - 0.5*(1.0-taper)*dEta2)
	swf = clamp(swf, 0, 1.0)
	if singleSide {
		swf *= 0.5
	}
	return swf
}

// EvaluateDevice computes 3D aerodynamic increments for one high-lift flap or slat.
func EvaluateDevice(wing WingConfig, dev DeviceSpec) (DeviceResult, error) {
	rw, err := resolveWingConfig(wing)
	if err != nil {
		return DeviceResult{}, err
	}
	if err := validateDeviceSpec(dev); err != nil {
		return DeviceResult{}, err
	}

	swf := spanAreaFraction(dev.EtaIn, dev.EtaOut, rw.taper, dev.SingleSide)
	cosHinge := math.Cos(dev.HingeSweepDeg * degToRad)
	cf := dev.ChordRatio

	// Effective chord extension ratio Delta_c / c (only slotted/Fowler/LE devices translate).
	ext := dev.ChordExtensionRatio
	if dev.Kind == Plain || dev.Kind == Split {
		ext = 0
	}
	cPrimeRatio := 1.0 + ext
	areaExt := ext * swf

	if math.Abs(dev.DeflectionDeg) < 1e-9 && ext < 1e-9 {
		return DeviceResult{
			ID:               dev.ID,
			Kind:             dev.Kind,
			FlappedAreaRatio: swf,
		}, nil
	}

	if dev.Kind.IsLeadingEdge() {
		return evalLeadingEdgeDevice(rw, dev, swf, areaExt, cPrimeRatio, cosHinge), nil
	}
	return evalTrailingEdgeFlap(rw, dev, swf, areaExt, cf, ext, cPrimeRatio, cosHinge), nil
}

func evalTrailingEdgeFlap(
	rw resolvedWing,
	dev DeviceSpec,
	swf, areaExt, cf, ext, cPrimeRatio, cosHinge float64,
) DeviceResult {
	deflDeg := dev.DeflectionDeg
	deflRad := deflDeg * degToRad
	absDeg := math.Abs(deflDeg)
	absRad := math.Abs(deflRad)

	// Glauert thin-airfoil flap effectiveness alpha_delta = 1 - (theta_f - sin(theta_f))/pi.
	cosArg := clamp(1.0-2.0*cf, -1.0, 1.0)
	thetaF := math.Acos(cosArg)
	alphaDeltaTheory := 1.0 - (thetaF-math.Sin(thetaF))/math.Pi

	// Viscous/slot flap efficiency eta_delta(delta_f), Raymer Table 12.2 base max-lift
	// factor, stall shift coefficient, and Young profile-drag coefficient.
	var (
		eta0       float64
		kneeDeg    float64
		clMax2DRef float64
		stallShift float64
		dragCoeff  float64
		slotDrag   float64
		cpAftBase  float64
	)
	switch dev.Kind {
	case Plain:
		eta0, kneeDeg = 0.80, 26.0
		clMax2DRef = 0.90
		stallShift = -5.5
		dragCoeff = 0.145
		cpAftBase = 0.42
	case Split:
		eta0, kneeDeg = 0.84, 32.0
		clMax2DRef = 0.96
		stallShift = -6.0
		dragCoeff = 0.230
		cpAftBase = 0.44
	case SingleSlotted:
		eta0, kneeDeg = 0.91, 43.0
		clMax2DRef = 1.28 * (1.0 + 0.65*ext)
		stallShift = -4.5
		dragCoeff = 0.105
		slotDrag = 0.0025
		cpAftBase = 0.45
	case DoubleSlotted:
		eta0, kneeDeg = 0.95, 54.0
		clMax2DRef = 1.56 * cPrimeRatio
		stallShift = -4.0
		dragCoeff = 0.125
		slotDrag = 0.0045
		cpAftBase = 0.48
	case Fowler:
		eta0, kneeDeg = 0.94, 48.0
		clMax2DRef = 1.36 * cPrimeRatio
		stallShift = -3.6
		dragCoeff = 0.088
		slotDrag = 0.0020
		cpAftBase = 0.46
	}

	etaVisc := eta0 / (1.0 + math.Pow(absDeg/kneeDeg, 1.85))
	clAlpha2D := 2.0 * math.Pi * (1.0 + 0.77*rw.thick)
	slope3DRatio := clamp(rw.clAlpha/clAlpha2D, 0.35, 1.0)

	// 1. Zero-AoA lift increment DeltaCL0 (Raymer Eq. 12.23 + chord-area amplification).
	dcl02D := clAlpha2D * alphaDeltaTheory * etaVisc * deflRad * cPrimeRatio
	deltaCL0 := dcl02D*slope3DRatio*swf*cosHinge + rw.CleanCL0*areaExt*cosHinge

	// 2. Maximum lift increment DeltaCLMax (Raymer Eq. 12.21 with smooth chord & angle scaling).
	// Chord-ratio factor normalized to reference cf/c = 0.25.
	chordScale := math.Pow(cf/0.25, 0.45)
	// Smooth monotone deployment curve saturating near 60-65 deg.
	deflNorm := math.Tanh(absDeg / 32.0)
	if deflDeg < 0 {
		deflNorm = -0.55 * math.Tanh(absDeg/25.0)
	}
	dclMax2D := clMax2DRef * chordScale * deflNorm
	if deflDeg == 0 && ext > 0 {
		// Pure Fowler translation at 0 deg deflection still increases planform chord area.
		dclMax2D = rw.clMax * ext
	} else if deflDeg > 0 && ext > 0 {
		// Ensure combined Fowler extension + deflection strictly exceeds pure extension.
		dclMax2D += 0.35 * rw.clMax * ext * (1.0 - 0.3*deflNorm)
	}
	deltaCLMax := 0.90 * dclMax2D * swf * cosHinge

	// 3. Stall AoA shift [deg]: TE camber lowers stall AoA (< 0 for positive deflection).
	var deltaAlphaStall float64
	if deflDeg >= 0 {
		deltaAlphaStall = stallShift * swf * math.Tanh(absDeg/30.0) * (1.0 - 0.20*ext)
	} else {
		deltaAlphaStall = 1.5 * swf * math.Tanh(absDeg/20.0)
	}

	// 4. Parasitic + slot + chord-extension wetted-area drag increment DeltaCD0.
	sinDefl := math.Sin(absRad)
	profileDrag := dragCoeff * math.Pow(cf, 0.85) * swf * cosHinge * math.Pow(sinDefl, 1.65)
	slotTerm := 0.0
	if absDeg > 0.1 {
		slotTerm = slotDrag * swf * math.Tanh(absDeg/15.0)
	}
	extSkinDrag := 0.0085 * areaExt
	deltaCD0 := profileDrag + slotTerm + extSkinDrag

	// 5. Part-span flap vortex induced-drag factor increment DeltaK (McCormick / Roskam).
	// Part-span cutoff sheds strong flap-tip vortices proportional to (1 - 0.72*swf).
	partSpanFactor := clamp(1.0-0.72*swf, 0.12, 1.0)
	deltaK := rw.kClean * 0.38 * partSpanFactor * swf * (sinDefl*sinDefl + 0.15*ext)

	// 6. Pitching-moment increment DeltaCm0 about 0.25 MAC (Raymer Sec. 16.4 / Roskam).
	// Aft flap CP at cpAftBase*c shifts further aft by 0.65*(Delta_c/c) under Fowler extension.
	momentArm := (cpAftBase - 0.25) + 0.65*ext
	deltaCm0 := -deltaCL0 * momentArm * cosHinge
	if deflDeg == 0 && ext > 0 {
		// Pure aft chord translation shifts clean lift center aft even before camber rotation.
		cleanLiftRef := math.Max(rw.CleanCL0, 0.25)
		deltaCm0 = -cleanLiftRef * areaExt * (0.35 + 0.50*ext) * cosHinge
	}

	return DeviceResult{
		ID:                 dev.ID,
		Kind:               dev.Kind,
		FlappedAreaRatio:   swf,
		AreaExtensionRatio: areaExt,
		DeltaCL0:           deltaCL0,
		DeltaCLMax:         deltaCLMax,
		DeltaAlphaStallDeg: deltaAlphaStall,
		DeltaCD0:           deltaCD0,
		DeltaK:             deltaK,
		DeltaCm0:           deltaCm0,
	}
}

func evalLeadingEdgeDevice(
	rw resolvedWing,
	dev DeviceSpec,
	swf, areaExt, cPrimeRatio, cosHinge float64,
) DeviceResult {
	deflDeg := dev.DeflectionDeg
	deflRad := deflDeg * degToRad
	cs := dev.ChordRatio
	ext := dev.ChordExtensionRatio

	var (
		clMax2DRef  float64
		stallExtRef float64
		dragCoeff   float64
		slotDrag    float64
		optDeg      float64
	)
	switch dev.Kind {
	case LeadingEdgeSlat:
		clMax2DRef = 0.44 * cPrimeRatio
		stallExtRef = 7.5 * (1.0 + 0.4*ext)
		dragCoeff = 0.042
		slotDrag = 0.0022
		optDeg = 26.0
	case Krueger:
		clMax2DRef = 0.33 * (1.0 + 0.6*ext)
		stallExtRef = 5.2
		dragCoeff = 0.078
		slotDrag = 0.0015
		optDeg = 48.0
	}

	chordScale := math.Pow(cs/0.16, 0.45)
	deflNorm := math.Tanh(deflDeg / optDeg)

	// Slats & Krueger flaps delay leading-edge separation, extending stall AoA (> 0)
	// and boosting CL_max while keeping zero-AoA lift shift modest.
	dclMax2D := clMax2DRef * chordScale * deflNorm
	if deflDeg == 0 && ext > 0 {
		dclMax2D = 0.55 * rw.clMax * ext
	}
	deltaCLMax := 0.92 * dclMax2D * swf * cosHinge
	deltaAlphaStall := stallExtRef * chordScale * swf * cosHinge * deflNorm

	// At alpha = 0 deg, LE chord extension adds slight lift area while nose droop slightly reduces local camber.
	deltaCL0 := (rw.CleanCL0*areaExt - 0.045*swf*math.Sin(deflRad)) * cosHinge

	sinDefl := math.Sin(deflRad)
	deltaCD0 := dragCoeff*cs*swf*cosHinge*math.Pow(sinDefl, 1.5) +
		slotDrag*swf*math.Tanh(deflDeg/12.0) +
		0.0065*areaExt

	deltaK := rw.kClean * 0.08 * (1.0 - 0.65*swf) * swf * (sinDefl * sinDefl)

	// Forward LE extension acts ahead of 0.25 MAC (~0.22c forward arm), giving a mild nose-up (+Cm) shift.
	deltaCm0 := 0.14 * deltaCLMax * (0.15 + ext) * cosHinge

	return DeviceResult{
		ID:                 dev.ID,
		Kind:               dev.Kind,
		FlappedAreaRatio:   swf,
		AreaExtensionRatio: areaExt,
		DeltaCL0:           deltaCL0,
		DeltaCLMax:         deltaCLMax,
		DeltaAlphaStallDeg: deltaAlphaStall,
		DeltaCD0:           deltaCD0,
		DeltaK:             deltaK,
		DeltaCm0:           deltaCm0,
	}
}

// EvaluateConfiguration evaluates and combines an arbitrary set of leading-edge
// and trailing-edge high-lift devices on wing, checking for overlapping span stations
// on the same wing edge (LE vs TE).
func EvaluateConfiguration(wing WingConfig, devices []DeviceSpec) (ConfigResult, error) {
	rw, err := resolveWingConfig(wing)
	if err != nil {
		return ConfigResult{}, err
	}
	// Reject overlapping span intervals on the same edge (LE or TE) and side.
	for i := 0; i < len(devices); i++ {
		if err := validateDeviceSpec(devices[i]); err != nil {
			return ConfigResult{}, err
		}
		for j := i + 1; j < len(devices); j++ {
			if devices[i].Kind.IsLeadingEdge() != devices[j].Kind.IsLeadingEdge() {
				continue
			}
			if devices[i].SingleSide && devices[j].SingleSide {
				// Allow distinct single-side devices only if non-overlapping; conservative overlap check.
			}
			overlapLo := math.Max(devices[i].EtaIn, devices[j].EtaIn)
			overlapHi := math.Min(devices[i].EtaOut, devices[j].EtaOut)
			if overlapHi-overlapLo > 1e-6 {
				return ConfigResult{}, fmt.Errorf(
					"highlift: overlapping devices %q [%g,%g] and %q [%g,%g] on same wing edge",
					devices[i].ID, devices[i].EtaIn, devices[i].EtaOut,
					devices[j].ID, devices[j].EtaIn, devices[j].EtaOut,
				)
			}
		}
	}

	out := ConfigResult{
		EffectiveSRefRatio: 1.0,
		CleanK:             rw.kClean,
		DeviceResults:      make([]DeviceResult, 0, len(devices)),
	}
	for _, d := range devices {
		dr, err := EvaluateDevice(wing, d)
		if err != nil {
			return ConfigResult{}, err
		}
		out.DeviceResults = append(out.DeviceResults, dr)
		out.DeltaCL0 += dr.DeltaCL0
		out.DeltaCLMax += dr.DeltaCLMax
		out.DeltaAlphaStallDeg += dr.DeltaAlphaStallDeg
		out.DeltaCD0 += dr.DeltaCD0
		out.DeltaK += dr.DeltaK
		out.DeltaCm0 += dr.DeltaCm0
		out.EffectiveSRefRatio += dr.AreaExtensionRatio
	}

	out.EffectiveCL0 = rw.CleanCL0 + out.DeltaCL0
	out.EffectiveCLAlphaPerRad = rw.clAlpha * out.EffectiveSRefRatio
	out.EffectiveCLMax = math.Max(0.10, rw.clMax+out.DeltaCLMax)
	out.EffectiveAlphaStallDeg = clamp(rw.aStall+out.DeltaAlphaStallDeg, 3.0, 42.0)
	out.EffectiveCD0 = math.Max(0.001, rw.cd0+out.DeltaCD0)
	out.EffectiveK = math.Max(1e-4, rw.kClean+out.DeltaK)
	out.EffectiveCm0 = rw.CleanCm0 + out.DeltaCm0
	return out, nil
}

func validateConfigResult(cfg ConfigResult) error {
	vals := []float64{
		cfg.DeltaCL0, cfg.DeltaCLMax, cfg.DeltaAlphaStallDeg,
		cfg.DeltaCD0, cfg.DeltaK, cfg.DeltaCm0,
		cfg.EffectiveSRefRatio, cfg.EffectiveCLMax, cfg.EffectiveAlphaStallDeg,
		cfg.EffectiveCD0, cfg.EffectiveK, cfg.EffectiveCm0,
	}
	for _, v := range vals {
		if !isFinite(v) {
			return errors.New("highlift: ConfigResult contains non-finite value")
		}
	}
	return nil
}

// SynthesizePolar generates a shifted takeoff/landing or clean polar across alphasDeg
// with smooth quadratic-peak stall transition and post-stall drag growth.
func SynthesizePolar(wing WingConfig, cfg ConfigResult, alphasDeg []float64) ([]PolarPoint, error) {
	rw, err := resolveWingConfig(wing)
	if err != nil {
		return nil, err
	}
	if err := validateConfigResult(cfg); err != nil {
		return nil, err
	}
	if len(alphasDeg) == 0 {
		return nil, errors.New("highlift: alphasDeg must not be empty")
	}

	sRatio := cfg.EffectiveSRefRatio
	if sRatio <= 0 {
		sRatio = 1.0
	}
	cl0 := rw.CleanCL0 + cfg.DeltaCL0
	clAlphaDeg := (rw.clAlpha * sRatio) * degToRad
	clMax := math.Max(0.15, rw.clMax+cfg.DeltaCLMax)
	aStall := clamp(rw.aStall+cfg.DeltaAlphaStallDeg, 3.0, 42.0)
	cd0 := math.Max(0.001, rw.cd0+cfg.DeltaCD0)
	kEff := math.Max(1e-4, rw.kClean+cfg.DeltaK)
	cm0 := rw.CleanCm0 + cfg.DeltaCm0

	pts := make([]PolarPoint, len(alphasDeg))
	for i, aDeg := range alphasDeg {
		if !isFinite(aDeg) {
			return nil, fmt.Errorf("highlift: non-finite alpha at index %d", i)
		}
		cl, postStallExcess, stalled := evalHighLiftCL(aDeg, cl0, clAlphaDeg, clMax, aStall)
		cdSep := 0.0
		if stalled {
			exRad := postStallExcess * degToRad
			cdSep = 1.15 * exRad * exRad * (3.0 + 0.5*postStallExcess)
		}
		cd := cd0 + kEff*cl*cl + cdSep
		cm := cm0 - 0.012*aDeg
		if stalled {
			cm -= 0.018 * postStallExcess
		}
		pts[i] = PolarPoint{
			AlphaDeg: aDeg,
			CL:       cl,
			CD:       cd,
			Cm:       cm,
			Stalled:  stalled,
		}
	}
	return pts, nil
}

// ApplyToPolar transforms an existing clean longitudinal polar table into a
// high-lift configured polar while preserving the baseline clean drag/moment nuances
// in the attached regime and shifting CL_max, alpha_stall, CD_0, K, and Cm_0 honestly.
func ApplyToPolar(clean []PolarPoint, wing WingConfig, cfg ConfigResult) ([]PolarPoint, error) {
	rw, err := resolveWingConfig(wing)
	if err != nil {
		return nil, err
	}
	if err := validateConfigResult(cfg); err != nil {
		return nil, err
	}
	if len(clean) == 0 {
		return nil, errors.New("highlift: clean polar slice must not be empty")
	}
	for i, p := range clean {
		if !isFinite(p.AlphaDeg) || !isFinite(p.CL) || !isFinite(p.CD) || !isFinite(p.Cm) {
			return nil, fmt.Errorf("highlift: clean polar point %d contains non-finite value", i)
		}
		if p.CD < 0 {
			return nil, fmt.Errorf("highlift: clean polar point %d has negative CD %g", i, p.CD)
		}
	}

	sRatio := cfg.EffectiveSRefRatio
	if sRatio <= 0 {
		sRatio = 1.0
	}
	clMaxNew := math.Max(0.15, rw.clMax+cfg.DeltaCLMax)
	aStallClean := rw.aStall
	aStallNew := clamp(rw.aStall+cfg.DeltaAlphaStallDeg, 3.0, 42.0)
	clAlphaDeg := (rw.clAlpha * sRatio) * degToRad
	cl0New := rw.CleanCL0*sRatio + cfg.DeltaCL0
	kClean := rw.kClean
	kEff := math.Max(1e-4, kClean+cfg.DeltaK)

	out := make([]PolarPoint, len(clean))
	for i, pt := range clean {
		a := pt.AlphaDeg
		var clNew float64
		var stalled bool
		var excess float64

		// Below both clean stall and new stall, shift the actual clean CL sample directly.
		linearLimitClean := aStallClean - 2.0
		if a <= linearLimitClean && a <= aStallNew-2.5 && !pt.Stalled {
			clLinear := pt.CL*sRatio + cfg.DeltaCL0
			if clLinear > clMaxNew {
				clLinear = clMaxNew
			}
			clNew = clLinear
		} else {
			clNew, excess, stalled = evalHighLiftCL(a, cl0New, clAlphaDeg, clMaxNew, aStallNew)
		}

		// Reconstruct non-induced baseline drag from clean point (when clean point wasn't stalled)
		// and apply DeltaCD0 + updated induced drag K_eff * CL_new^2 + post-stall separation drag.
		baseProfileCD := pt.CD - kClean*pt.CL*pt.CL
		if pt.Stalled || a > linearLimitClean || baseProfileCD < rw.cd0*0.75 {
			baseProfileCD = rw.cd0
		}
		cdSep := 0.0
		if stalled {
			exRad := excess * degToRad
			cdSep = 1.15 * exRad * exRad * (3.0 + 0.5*excess)
		}
		cdNew := math.Max(0.001, baseProfileCD+cfg.DeltaCD0) + kEff*clNew*clNew + cdSep

		cmNew := pt.Cm + cfg.DeltaCm0
		if stalled {
			cmNew -= 0.018 * excess
		}
		out[i] = PolarPoint{
			AlphaDeg: a,
			CL:       clNew,
			CD:       cdNew,
			Cm:       cmNew,
			Stalled:  stalled,
		}
	}
	return out, nil
}

// evalHighLiftCL evaluates a C1-continuous lift curve with smooth stall rounding
// peaking at clMax at aStallDeg, followed by realistic post-stall decay.
func evalHighLiftCL(aDeg, cl0, clAlphaDeg, clMax, aStallDeg float64) (cl, postStallExcess float64, stalled bool) {
	if aDeg > aStallDeg {
		excess := aDeg - aStallDeg
		// Smooth post-stall drop toward deep-stall flat-plate regime (~0.62 * clMax).
		drop := clMax * 0.38 * (1.0 - math.Exp(-0.18*excess*excess))
		return math.Max(0.15, clMax-drop), excess, true
	}
	clLin := cl0 + clAlphaDeg*aDeg
	// Smooth rounding window over the final 3.5 deg approaching aStallDeg so peak hits clMax at aStallDeg.
	const roundWidth = 4.0
	aStart := aStallDeg - roundWidth
	if aDeg <= aStart {
		if clLin > clMax*0.98 {
			return clMax * 0.98, 0, false
		}
		return clLin, 0, false
	}
	t := clamp((aDeg-aStart)/roundWidth, 0, 1)
	clAtStart := math.Min(cl0+clAlphaDeg*aStart, clMax*0.96)
	// Hermite blend from (clAtStart, slope=clAlphaDeg) at t=0 to (clMax, slope=0) at t=1.
	h00 := 2*t*t*t - 3*t*t + 1
	h10 := t*t*t - 2*t*t + t
	h01 := -2*t*t*t + 3*t*t
	m0 := math.Min(clAlphaDeg*roundWidth, 2.0*(clMax-clAtStart))
	if m0 < 0 {
		m0 = 0
	}
	val := h00*clAtStart + h10*m0 + h01*clMax
	if val > clMax {
		val = clMax
	}
	return val, 0, false
}
