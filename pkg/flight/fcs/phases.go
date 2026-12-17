// Package fcs implements switchable flight-phase schedules (#168) and dynamic
// control surface mixers with nonlinear laws and dynamic-pressure gain
// scheduling (#169) for Aperture's 6-DOF flight dynamics and autopilot export.
package fcs

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
)

// PhaseID uniquely identifies a canonical or user-defined flight phase.
type PhaseID string

const (
	PhaseTakeoff    PhaseID = "takeoff"
	PhaseCruise     PhaseID = "cruise"
	PhaseLanding    PhaseID = "landing"
	PhaseTransition PhaseID = "transition"
)

// CanonicalPhases lists the four standard flight phases in operational order.
var CanonicalPhases = [4]PhaseID{
	PhaseTakeoff,
	PhaseCruise,
	PhaseLanding,
	PhaseTransition,
}

// GearState represents landing-gear deployment status for a flight phase.
type GearState string

const (
	GearRetracted GearState = "retracted"
	GearDeployed  GearState = "deployed"
)

// TrimTarget holds reference longitudinal and tilt trim targets for a phase.
type TrimTarget struct {
	AlphaTrimDeg    float64 `json:"alpha_trim_deg"`
	ElevatorTrimDeg float64 `json:"elevator_trim_deg"`
	ThrottleTrim    float64 `json:"throttle_trim"`
	TiltDeg         float64 `json:"tilt_deg"`
}

// PhaseSchedule defines per-phase high-lift, gear, variable-geometry, airspeed,
// and trim settings.
type PhaseSchedule struct {
	ID                   PhaseID    `json:"id"`
	Name                 string     `json:"name"`
	Custom               bool       `json:"custom,omitempty"`
	FlapDeflectDeg       float64    `json:"flap_deflect_deg"`
	SlatDeflectDeg       float64    `json:"slat_deflect_deg"`
	ChordExtensionFrac   float64    `json:"chord_extension_frac"`
	SpoilerArmed         bool       `json:"spoiler_armed"`
	Gear                 GearState  `json:"gear"`
	GearDeployFrac       float64    `json:"gear_deploy_frac"`
	WingSweepDeg         float64    `json:"wing_sweep_deg"`
	NacelleTiltDeg       float64    `json:"nacelle_tilt_deg"`
	RefSpeedMS           float64    `json:"ref_speed_m_s"`
	RefAltitudeM         float64    `json:"ref_altitude_m"`
	RefDynamicPressurePa float64    `json:"ref_dynamic_pressure_pa"`
	Trim                 TrimTarget `json:"trim"`
}

var (
	ErrInvalidPhase = errors.New("flight/fcs: invalid phase schedule")
	ErrUnknownPhase = errors.New("flight/fcs: unknown phase ID")
	ErrNonFinite    = errors.New("flight/fcs: non-finite numeric input")
)

func isFinite(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

func checkFinite(name string, v float64) error {
	if !isFinite(v) {
		return fmt.Errorf("%w: %s=%v", ErrNonFinite, name, v)
	}
	return nil
}

// ISADensityKgM3 computes clean-room standard atmosphere density [kg/m^3] for
// geometric altitude [m] across troposphere and lower stratosphere.
func ISADensityKgM3(altM float64) float64 {
	if !isFinite(altM) {
		return 1.225
	}
	h := math.Max(-500.0, math.Min(32000.0, altM))
	const (
		t0   = 288.15
		p0   = 101325.0
		g0   = 9.80665
		rGas = 287.05287
		l0   = 0.0065
	)
	if h <= 11000.0 {
		t := t0 - l0*h
		p := p0 * math.Pow(t/t0, g0/(rGas*l0))
		return p / (rGas * t)
	}
	t11 := t0 - l0*11000.0
	p11 := p0 * math.Pow(t11/t0, g0/(rGas*l0))
	p := p11 * math.Exp(-g0*(h-11000.0)/(rGas*t11))
	return p / (rGas * t11)
}

// EffectiveGearFrac returns the continuous [0, 1] landing-gear extension
// fraction consistent with Gear and GearDeployFrac.
func (p PhaseSchedule) EffectiveGearFrac() float64 {
	if isFinite(p.GearDeployFrac) && p.GearDeployFrac > 0 {
		return math.Max(0.0, math.Min(1.0, p.GearDeployFrac))
	}
	if p.Gear == GearDeployed {
		return 1.0
	}
	return 0.0
}

// EffectiveDynamicPressurePa returns RefDynamicPressurePa if explicitly set
// (> 0), otherwise computes 0.5 * rho(RefAltitudeM) * RefSpeedMS^2.
func (p PhaseSchedule) EffectiveDynamicPressurePa() float64 {
	if isFinite(p.RefDynamicPressurePa) && p.RefDynamicPressurePa > 0 {
		return p.RefDynamicPressurePa
	}
	if !isFinite(p.RefSpeedMS) || p.RefSpeedMS <= 0 {
		return 0
	}
	rho := ISADensityKgM3(p.RefAltitudeM)
	return 0.5 * rho * p.RefSpeedMS * p.RefSpeedMS
}

// ValidatePhaseSchedule checks finite-value and physical domain invariants.
func ValidatePhaseSchedule(s PhaseSchedule) error {
	if strings.TrimSpace(string(s.ID)) == "" {
		return fmt.Errorf("%w: empty phase ID", ErrInvalidPhase)
	}
	fields := []struct {
		name string
		val  float64
	}{
		{"flap_deflect_deg", s.FlapDeflectDeg},
		{"slat_deflect_deg", s.SlatDeflectDeg},
		{"chord_extension_frac", s.ChordExtensionFrac},
		{"gear_deploy_frac", s.GearDeployFrac},
		{"wing_sweep_deg", s.WingSweepDeg},
		{"nacelle_tilt_deg", s.NacelleTiltDeg},
		{"ref_speed_m_s", s.RefSpeedMS},
		{"ref_altitude_m", s.RefAltitudeM},
		{"ref_dynamic_pressure_pa", s.RefDynamicPressurePa},
		{"alpha_trim_deg", s.Trim.AlphaTrimDeg},
		{"elevator_trim_deg", s.Trim.ElevatorTrimDeg},
		{"throttle_trim", s.Trim.ThrottleTrim},
		{"tilt_deg", s.Trim.TiltDeg},
	}
	for _, f := range fields {
		if err := checkFinite(f.name, f.val); err != nil {
			return err
		}
	}
	if s.ChordExtensionFrac < 0 || s.ChordExtensionFrac > 1.0 {
		return fmt.Errorf("%w: chord_extension_frac %.4f outside [0, 1]", ErrInvalidPhase, s.ChordExtensionFrac)
	}
	if s.RefSpeedMS < 0 {
		return fmt.Errorf("%w: negative ref_speed_m_s %.3f", ErrInvalidPhase, s.RefSpeedMS)
	}
	if s.RefDynamicPressurePa < 0 {
		return fmt.Errorf("%w: negative ref_dynamic_pressure_pa %.3f", ErrInvalidPhase, s.RefDynamicPressurePa)
	}
	if s.Trim.ThrottleTrim < 0 || s.Trim.ThrottleTrim > 1.0 {
		return fmt.Errorf("%w: throttle_trim %.4f outside [0, 1]", ErrInvalidPhase, s.Trim.ThrottleTrim)
	}
	if s.Gear != "" && s.Gear != GearRetracted && s.Gear != GearDeployed {
		return fmt.Errorf("%w: unsupported gear state %q", ErrInvalidPhase, s.Gear)
	}
	return nil
}

func lerp(a, b, t float64) float64 {
	return a + t*(b-a)
}

// BlendPhases smoothly interpolates all continuous targets and discrete flags
// between from (progress=0) and to (progress=1). Progress outside [0, 1] is
// clamped; non-finite inputs return an error wrapping ErrNonFinite.
func BlendPhases(from, to PhaseSchedule, progress float64) (PhaseSchedule, error) {
	if err := checkFinite("progress", progress); err != nil {
		return PhaseSchedule{}, err
	}
	if err := ValidatePhaseSchedule(from); err != nil {
		return PhaseSchedule{}, fmt.Errorf("from phase: %w", err)
	}
	if err := ValidatePhaseSchedule(to); err != nil {
		return PhaseSchedule{}, fmt.Errorf("to phase: %w", err)
	}
	t := math.Max(0.0, math.Min(1.0, progress))
	if t == 0.0 {
		out := from
		out.GearDeployFrac = from.EffectiveGearFrac()
		if out.Gear == "" {
			if out.GearDeployFrac >= 0.5 {
				out.Gear = GearDeployed
			} else {
				out.Gear = GearRetracted
			}
		}
		out.RefDynamicPressurePa = from.EffectiveDynamicPressurePa()
		return out, nil
	}
	if t == 1.0 {
		out := to
		out.GearDeployFrac = to.EffectiveGearFrac()
		if out.Gear == "" {
			if out.GearDeployFrac >= 0.5 {
				out.Gear = GearDeployed
			} else {
				out.Gear = GearRetracted
			}
		}
		out.RefDynamicPressurePa = to.EffectiveDynamicPressurePa()
		return out, nil
	}

	gearFrac := lerp(from.EffectiveGearFrac(), to.EffectiveGearFrac(), t)
	gearState := GearRetracted
	if gearFrac >= 0.5 {
		gearState = GearDeployed
	}
	spoilerArmed := from.SpoilerArmed
	if t >= 0.5 {
		spoilerArmed = to.SpoilerArmed
	}
	id := from.ID
	name := from.Name
	if t >= 0.5 {
		id = to.ID
		name = to.Name
	}

	qFrom := from.EffectiveDynamicPressurePa()
	qTo := to.EffectiveDynamicPressurePa()

	return PhaseSchedule{
		ID:                   id,
		Name:                 name,
		Custom:               from.Custom || to.Custom,
		FlapDeflectDeg:       lerp(from.FlapDeflectDeg, to.FlapDeflectDeg, t),
		SlatDeflectDeg:       lerp(from.SlatDeflectDeg, to.SlatDeflectDeg, t),
		ChordExtensionFrac:   lerp(from.ChordExtensionFrac, to.ChordExtensionFrac, t),
		SpoilerArmed:         spoilerArmed,
		Gear:                 gearState,
		GearDeployFrac:       gearFrac,
		WingSweepDeg:         lerp(from.WingSweepDeg, to.WingSweepDeg, t),
		NacelleTiltDeg:       lerp(from.NacelleTiltDeg, to.NacelleTiltDeg, t),
		RefSpeedMS:           lerp(from.RefSpeedMS, to.RefSpeedMS, t),
		RefAltitudeM:         lerp(from.RefAltitudeM, to.RefAltitudeM, t),
		RefDynamicPressurePa: lerp(qFrom, qTo, t),
		Trim: TrimTarget{
			AlphaTrimDeg:    lerp(from.Trim.AlphaTrimDeg, to.Trim.AlphaTrimDeg, t),
			ElevatorTrimDeg: lerp(from.Trim.ElevatorTrimDeg, to.Trim.ElevatorTrimDeg, t),
			ThrottleTrim:    lerp(from.Trim.ThrottleTrim, to.Trim.ThrottleTrim, t),
			TiltDeg:         lerp(from.Trim.TiltDeg, to.Trim.TiltDeg, t),
		},
	}, nil
}

// PhaseBook manages canonical and custom flight phases and tracks smooth
// timed transitions between active phases. All methods are safe for concurrent
// reads and mutations across UI, solver, and export goroutines.
type PhaseBook struct {
	mu              sync.RWMutex
	schedules       map[PhaseID]PhaseSchedule
	order           []PhaseID
	fromID          PhaseID
	targetID        PhaseID
	transientOrigin *PhaseSchedule
	progress        float64
	durationSec     float64
}

// Clone returns an isolated deep copy of pb with its own mutex.
func (pb *PhaseBook) Clone() *PhaseBook {
	if pb == nil {
		return nil
	}
	pb.mu.RLock()
	defer pb.mu.RUnlock()
	cp := &PhaseBook{
		schedules:   make(map[PhaseID]PhaseSchedule, len(pb.schedules)),
		order:       append([]PhaseID(nil), pb.order...),
		fromID:      pb.fromID,
		targetID:    pb.targetID,
		progress:    pb.progress,
		durationSec: pb.durationSec,
	}
	for k, v := range pb.schedules {
		cp.schedules[k] = v
	}
	if pb.transientOrigin != nil {
		orig := *pb.transientOrigin
		cp.transientOrigin = &orig
	}
	return cp
}

// DefaultPhaseBook returns a PhaseBook pre-populated with civil aerospace
// Takeoff, Cruise, Landing, and VTOL/Tilt Transition schedules.
func DefaultPhaseBook() *PhaseBook {
	pb := &PhaseBook{
		schedules: make(map[PhaseID]PhaseSchedule, 6),
		fromID:    PhaseCruise,
		targetID:  PhaseCruise,
		progress:  1.0,
	}
	defaults := []PhaseSchedule{
		{
			ID:                   PhaseTakeoff,
			Name:                 "Takeoff",
			FlapDeflectDeg:       15.0,
			SlatDeflectDeg:       10.0,
			ChordExtensionFrac:   0.12,
			SpoilerArmed:         false,
			Gear:                 GearDeployed,
			GearDeployFrac:       1.0,
			WingSweepDeg:         15.0,
			NacelleTiltDeg:       0.0,
			RefSpeedMS:           42.0,
			RefAltitudeM:         0.0,
			RefDynamicPressurePa: 0.5 * 1.225 * 42.0 * 42.0,
			Trim: TrimTarget{
				AlphaTrimDeg:    6.5,
				ElevatorTrimDeg: -3.2,
				ThrottleTrim:    0.95,
				TiltDeg:         0.0,
			},
		},
		{
			ID:                   PhaseCruise,
			Name:                 "Cruise",
			FlapDeflectDeg:       0.0,
			SlatDeflectDeg:       0.0,
			ChordExtensionFrac:   0.0,
			SpoilerArmed:         false,
			Gear:                 GearRetracted,
			GearDeployFrac:       0.0,
			WingSweepDeg:         28.0,
			NacelleTiltDeg:       0.0,
			RefSpeedMS:           95.0,
			RefAltitudeM:         3000.0,
			RefDynamicPressurePa: 0.5 * ISADensityKgM3(3000.0) * 95.0 * 95.0,
			Trim: TrimTarget{
				AlphaTrimDeg:    2.2,
				ElevatorTrimDeg: -0.8,
				ThrottleTrim:    0.62,
				TiltDeg:         0.0,
			},
		},
		{
			ID:                   PhaseLanding,
			Name:                 "Landing",
			FlapDeflectDeg:       35.0,
			SlatDeflectDeg:       20.0,
			ChordExtensionFrac:   0.24,
			SpoilerArmed:         true,
			Gear:                 GearDeployed,
			GearDeployFrac:       1.0,
			WingSweepDeg:         15.0,
			NacelleTiltDeg:       0.0,
			RefSpeedMS:           34.0,
			RefAltitudeM:         0.0,
			RefDynamicPressurePa: 0.5 * 1.225 * 34.0 * 34.0,
			Trim: TrimTarget{
				AlphaTrimDeg:    7.8,
				ElevatorTrimDeg: -5.4,
				ThrottleTrim:    0.35,
				TiltDeg:         0.0,
			},
		},
		{
			ID:                   PhaseTransition,
			Name:                 "Transition",
			FlapDeflectDeg:       10.0,
			SlatDeflectDeg:       5.0,
			ChordExtensionFrac:   0.08,
			SpoilerArmed:         false,
			Gear:                 GearDeployed,
			GearDeployFrac:       1.0,
			WingSweepDeg:         15.0,
			NacelleTiltDeg:       45.0,
			RefSpeedMS:           26.0,
			RefAltitudeM:         120.0,
			RefDynamicPressurePa: 0.5 * ISADensityKgM3(120.0) * 26.0 * 26.0,
			Trim: TrimTarget{
				AlphaTrimDeg:    4.5,
				ElevatorTrimDeg: -1.8,
				ThrottleTrim:    0.78,
				TiltDeg:         45.0,
			},
		},
	}
	for _, s := range defaults {
		pb.schedules[s.ID] = s
		pb.order = append(pb.order, s.ID)
	}
	return pb
}

// UpsertPhase registers or updates a canonical or custom PhaseSchedule.
func (pb *PhaseBook) UpsertPhase(s PhaseSchedule) error {
	if pb == nil {
		return errors.New("flight/fcs: nil PhaseBook")
	}
	if err := ValidatePhaseSchedule(s); err != nil {
		return err
	}
	if s.Name == "" {
		s.Name = string(s.ID)
	}
	if s.Gear == "" {
		if s.EffectiveGearFrac() >= 0.5 {
			s.Gear = GearDeployed
		} else {
			s.Gear = GearRetracted
		}
	}
	s.GearDeployFrac = s.EffectiveGearFrac()
	s.RefDynamicPressurePa = s.EffectiveDynamicPressurePa()
	isCanonical := false
	for _, c := range CanonicalPhases {
		if s.ID == c {
			isCanonical = true
			break
		}
	}
	if !isCanonical {
		s.Custom = true
	}
	pb.mu.Lock()
	defer pb.mu.Unlock()
	if pb.schedules == nil {
		pb.schedules = make(map[PhaseID]PhaseSchedule)
	}
	if _, exists := pb.schedules[s.ID]; !exists {
		pb.order = append(pb.order, s.ID)
	}
	pb.schedules[s.ID] = s
	if pb.targetID == "" {
		pb.fromID = s.ID
		pb.targetID = s.ID
		pb.progress = 1.0
	}
	return nil
}

// Phase looks up a PhaseSchedule by ID.
func (pb *PhaseBook) Phase(id PhaseID) (PhaseSchedule, bool) {
	if pb == nil {
		return PhaseSchedule{}, false
	}
	pb.mu.RLock()
	defer pb.mu.RUnlock()
	s, ok := pb.schedules[id]
	return s, ok
}

// LookupTrim returns the TrimTarget for id (or ErrUnknownPhase if missing).
func (pb *PhaseBook) LookupTrim(id PhaseID) (TrimTarget, error) {
	s, ok := pb.Phase(id)
	if !ok {
		return TrimTarget{}, fmt.Errorf("%w: %q", ErrUnknownPhase, id)
	}
	return s.Trim, nil
}

// ListPhases returns all registered PhaseSchedules in registration order
// (canonical phases first, followed by custom phases sorted deterministically).
func (pb *PhaseBook) ListPhases() []PhaseSchedule {
	if pb == nil {
		return nil
	}
	pb.mu.RLock()
	defer pb.mu.RUnlock()
	if len(pb.schedules) == 0 {
		return nil
	}
	out := make([]PhaseSchedule, 0, len(pb.schedules))
	seen := make(map[PhaseID]bool, len(pb.schedules))
	for _, id := range pb.order {
		if s, ok := pb.schedules[id]; ok && !seen[id] {
			out = append(out, s)
			seen[id] = true
		}
	}
	if len(out) < len(pb.schedules) {
		var extra []string
		for id := range pb.schedules {
			if !seen[id] {
				extra = append(extra, string(id))
			}
		}
		sort.Strings(extra)
		for _, idStr := range extra {
			out = append(out, pb.schedules[PhaseID(idStr)])
		}
	}
	return out
}

// ActivePhaseID returns the target PhaseID currently active or being transitioned to.
func (pb *PhaseBook) ActivePhaseID() PhaseID {
	if pb == nil {
		return PhaseCruise
	}
	pb.mu.RLock()
	defer pb.mu.RUnlock()
	return pb.targetID
}

// TransitionProgress returns the current transition blend fraction in [0, 1].
func (pb *PhaseBook) TransitionProgress() float64 {
	if pb == nil {
		return 1.0
	}
	pb.mu.RLock()
	defer pb.mu.RUnlock()
	return pb.progress
}

// SwitchTo initiates a transition from the currently active phase to targetID.
// When durationSec <= 0, the switch completes immediately (progress = 1.0).
func (pb *PhaseBook) SwitchTo(targetID PhaseID, durationSec float64) error {
	if pb == nil {
		return errors.New("flight/fcs: nil PhaseBook")
	}
	if err := checkFinite("duration_sec", durationSec); err != nil {
		return err
	}
	pb.mu.Lock()
	defer pb.mu.Unlock()
	if _, ok := pb.schedules[targetID]; !ok {
		return fmt.Errorf("%w: %q", ErrUnknownPhase, targetID)
	}
	if durationSec <= 0 || pb.targetID == "" {
		pb.fromID = targetID
		pb.targetID = targetID
		pb.transientOrigin = nil
		pb.progress = 1.0
		pb.durationSec = 0
		return nil
	}
	// Snapshot the current phase as fromID if a previous transition finished,
	// or rebase cleanly from the current blended state when retargeting mid-transition.
	if pb.progress < 1.0 {
		if cur, err := pb.currentBlendedLocked(); err == nil {
			cur.ID = pb.targetID
			pb.transientOrigin = &cur
		}
	} else {
		pb.transientOrigin = nil
		pb.fromID = pb.targetID
	}
	pb.targetID = targetID
	pb.progress = 0.0
	pb.durationSec = durationSec
	return nil
}

// SetTransitionProgress directly sets the active blend fraction in [0, 1]
// for interactive UI sliders and deterministic phase-blend sweeps.
func (pb *PhaseBook) SetTransitionProgress(fromID, toID PhaseID, progress float64) error {
	if pb == nil {
		return errors.New("flight/fcs: nil PhaseBook")
	}
	if err := checkFinite("progress", progress); err != nil {
		return err
	}
	pb.mu.Lock()
	defer pb.mu.Unlock()
	if _, ok := pb.schedules[fromID]; !ok {
		return fmt.Errorf("%w: %q", ErrUnknownPhase, fromID)
	}
	if _, ok := pb.schedules[toID]; !ok {
		return fmt.Errorf("%w: %q", ErrUnknownPhase, toID)
	}
	pb.transientOrigin = nil
	pb.fromID = fromID
	pb.targetID = toID
	pb.progress = math.Max(0.0, math.Min(1.0, progress))
	return nil
}

// StepTransition advances an active timed transition by dtSec seconds and returns
// the resulting blended PhaseSchedule.
func (pb *PhaseBook) StepTransition(dtSec float64) (PhaseSchedule, error) {
	if pb == nil {
		return PhaseSchedule{}, errors.New("flight/fcs: nil PhaseBook")
	}
	if err := checkFinite("dt_sec", dtSec); err != nil {
		return PhaseSchedule{}, err
	}
	if dtSec < 0 {
		return PhaseSchedule{}, fmt.Errorf("%w: negative dt_sec %.4f", ErrInvalidPhase, dtSec)
	}
	pb.mu.Lock()
	defer pb.mu.Unlock()
	if pb.progress < 1.0 {
		if pb.durationSec <= 0 {
			pb.progress = 1.0
		} else {
			pb.progress = math.Min(1.0, pb.progress+dtSec/pb.durationSec)
		}
		if pb.progress >= 1.0 {
			pb.transientOrigin = nil
			pb.fromID = pb.targetID
		}
	}
	return pb.currentBlendedLocked()
}

// CurrentBlended evaluates the instantaneous blended PhaseSchedule.
func (pb *PhaseBook) CurrentBlended() (PhaseSchedule, error) {
	if pb == nil {
		return PhaseSchedule{}, errors.New("flight/fcs: nil PhaseBook")
	}
	pb.mu.RLock()
	defer pb.mu.RUnlock()
	return pb.currentBlendedLocked()
}

func (pb *PhaseBook) currentBlendedLocked() (PhaseSchedule, error) {
	to, okTo := pb.schedules[pb.targetID]
	if !okTo {
		return PhaseSchedule{}, fmt.Errorf("%w: %q", ErrUnknownPhase, pb.targetID)
	}
	if pb.progress >= 1.0 {
		return BlendPhases(to, to, 1.0)
	}
	var from PhaseSchedule
	if pb.transientOrigin != nil {
		from = *pb.transientOrigin
	} else {
		var okFrom bool
		from, okFrom = pb.schedules[pb.fromID]
		if !okFrom {
			return BlendPhases(to, to, 1.0)
		}
	}
	blended, err := BlendPhases(from, to, pb.progress)
	if err != nil {
		return PhaseSchedule{}, err
	}
	blended.ID = pb.targetID
	blended.Name = to.Name
	return blended, nil
}
