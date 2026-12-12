package kinematics

import (
	"fmt"
	"math"
	"strings"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// InputChannel identifies a cockpit axis, custom switch, or custom slider
// that can be linked to any movable part on the aircraft.
type InputChannel string

const (
	ChannelPitch    InputChannel = "pitch"
	ChannelRoll     InputChannel = "roll"
	ChannelYaw      InputChannel = "yaw"
	ChannelThrottle InputChannel = "throttle"
	ChannelFlaps    InputChannel = "flaps"
	ChannelAirbrake InputChannel = "airbrake"
	ChannelGear     InputChannel = "gear"

	ChannelSW1 InputChannel = "sw1"
	ChannelSW2 InputChannel = "sw2"
	ChannelSW3 InputChannel = "sw3"
	ChannelSW4 InputChannel = "sw4"
	ChannelSW5 InputChannel = "sw5"
	ChannelSW6 InputChannel = "sw6"
	ChannelSW7 InputChannel = "sw7"
	ChannelSW8 InputChannel = "sw8"

	ChannelSL1 InputChannel = "sl1"
	ChannelSL2 InputChannel = "sl2"
	ChannelSL3 InputChannel = "sl3"
	ChannelSL4 InputChannel = "sl4"
	ChannelSL5 InputChannel = "sl5"
	ChannelSL6 InputChannel = "sl6"
	ChannelSL7 InputChannel = "sl7"
	ChannelSL8 InputChannel = "sl8"
)

// AllStandardChannels returns the canonical cockpit axis channels in display order.
func AllStandardChannels() []InputChannel {
	return []InputChannel{
		ChannelPitch,
		ChannelRoll,
		ChannelYaw,
		ChannelThrottle,
		ChannelFlaps,
		ChannelAirbrake,
		ChannelGear,
	}
}

// Label returns a concise human-readable label for a channel.
func (ch InputChannel) Label() string {
	switch ch {
	case ChannelPitch:
		return "Pitch"
	case ChannelRoll:
		return "Roll"
	case ChannelYaw:
		return "Yaw"
	case ChannelThrottle:
		return "Throttle"
	case ChannelFlaps:
		return "Flaps"
	case ChannelAirbrake:
		return "Airbrake"
	case ChannelGear:
		return "Gear"
	default:
		return strings.ToUpper(string(ch))
	}
}

// CustomSwitch is a user-configurable cockpit toggle switch with smooth actuator slewing.
type CustomSwitch struct {
	ID         InputChannel `json:"id"`
	Name       string       `json:"name"`
	Hotkey     string       `json:"hotkey"`
	On         bool         `json:"on"`
	TargetVal  float64      `json:"target_val"`
	CurrentVal float64      `json:"current_val"`
	RatePerSec float64      `json:"rate_per_sec"`
}

// CustomSlider is a user-configurable continuous cockpit trim or auxiliary slider.
type CustomSlider struct {
	ID    InputChannel `json:"id"`
	Name  string       `json:"name"`
	Min   float64      `json:"min"`
	Max   float64      `json:"max"`
	Value float64      `json:"value"`
}

// SurfaceLink binds an InputChannel to a target MovingPart ID with gain, polarity, and degree offset.
type SurfaceLink struct {
	TargetSurfaceID string       `json:"target_surface_id"`
	Channel         InputChannel `json:"channel"`
	Gain            float64      `json:"gain"`
	Invert          bool         `json:"invert"`
	OffsetDeg       float64      `json:"offset_deg"`
}

// SurfaceLimits stores [minDeg, maxDeg] clamping bounds for a movable surface.
type SurfaceLimits struct {
	MinDeg float64 `json:"min_deg"`
	MaxDeg float64 `json:"max_deg"`
}

// ControlMixer maps cockpit axes, custom switches, and custom sliders onto
// arbitrary movable parts with multi-channel summation, gain, invert, and clamping.
type ControlMixer struct {
	Switches []CustomSwitch           `json:"switches"`
	Sliders  []CustomSlider           `json:"sliders"`
	Links    []SurfaceLink            `json:"links"`
	Limits   map[string]SurfaceLimits `json:"limits,omitempty"`
}

// NewControlMixer creates an empty ControlMixer with initialized maps.
func NewControlMixer() *ControlMixer {
	return &ControlMixer{
		Limits: make(map[string]SurfaceLimits),
	}
}

// Clone returns a deep copy of the ControlMixer.
func (m *ControlMixer) Clone() *ControlMixer {
	if m == nil {
		return NewControlMixer()
	}
	cp := &ControlMixer{
		Switches: append([]CustomSwitch(nil), m.Switches...),
		Sliders:  append([]CustomSlider(nil), m.Sliders...),
		Links:    append([]SurfaceLink(nil), m.Links...),
		Limits:   make(map[string]SurfaceLimits, len(m.Limits)),
	}
	for k, v := range m.Limits {
		cp.Limits[k] = v
	}
	return cp
}

// DefaultMixerForModel builds a ready-to-fly ControlMixer with starter custom switches,
// starter custom sliders, and automatic links for all control surfaces and articulated parts.
func DefaultMixerForModel(ac *model.AircraftModel) *ControlMixer {
	mx := NewControlMixer()

	// Starter Custom Switches (SW1..SW4)
	mx.Switches = []CustomSwitch{
		{ID: ChannelSW1, Name: "Airbrake", Hotkey: "B", RatePerSec: 2.5},
		{ID: ChannelSW2, Name: "Landing Gear", Hotkey: "G", RatePerSec: 0.65},
		{ID: ChannelSW3, Name: "Canopy Hatch", Hotkey: "C", RatePerSec: 0.8},
		{ID: ChannelSW4, Name: "Aux Bay", Hotkey: "1", RatePerSec: 1.5},
	}

	// Starter Custom Sliders (SL1..SL3)
	mx.Sliders = []CustomSlider{
		{ID: ChannelSL1, Name: "Flap / Camber Trim", Min: 0.0, Max: 1.0, Value: 0.0},
		{ID: ChannelSL2, Name: "Thrust Vector / Pitch Trim", Min: -1.0, Max: 1.0, Value: 0.0},
		{ID: ChannelSL3, Name: "Wing Sweep / Aux", Min: 0.0, Max: 1.0, Value: 0.0},
	}

	if ac == nil {
		return mx
	}

	linked := make(map[string]bool)

	// 1. Link explicit control surfaces defined in ac.Geometry.Controls.
	for _, cs := range ac.Geometry.Controls {
		if cs.ID == "" || linked[cs.ID] {
			continue
		}
		lo, hi := cs.MinDeflRad*rad2Deg, cs.MaxDeflRad*rad2Deg
		if lo == 0 && hi == 0 {
			lo, hi = defaultLimitsForType(cs.Type)
		}
		mx.Limits[cs.ID] = SurfaceLimits{MinDeg: lo, MaxDeg: hi}
		addDefaultLinksForType(mx, cs.ID, cs.Type, lo, hi, cs.AntiSym)
		linked[cs.ID] = true
	}

	// 2. Link all synthesized/articulated moving parts in the default rig.
	rig := DefaultRigForModel(ac)
	for _, p := range rig.Parts {
		if p.ID == "" {
			continue
		}
		mx.Limits[p.ID] = SurfaceLimits{MinDeg: p.MinAngleDeg, MaxDeg: p.MaxAngleDeg}
		if linked[p.ID] {
			continue
		}
		addDefaultLinksForKind(mx, p)
		linked[p.ID] = true
	}

	return mx
}

func defaultLimitsForType(csType string) (float64, float64) {
	switch strings.ToLower(strings.TrimSpace(csType)) {
	case "flap", "slat":
		return 0, 40
	case "speedbrake", "airbrake", "spoiler":
		return 0, 60
	case "gear", "landing_gear":
		return 0, 90
	case "canopy":
		return 0, 48
	case "bay_door", "weapons_bay_door":
		return 0, 95
	case "rudder":
		return -30, 30
	default:
		return -25, 25
	}
}

func addDefaultLinksForType(mx *ControlMixer, id, csType string, lo, hi float64, antiSym bool) {
	t := strings.ToLower(strings.TrimSpace(csType))
	switch {
	case strings.Contains(t, "flaperon"):
		mx.AddLink(id, ChannelRoll, 1.0, false)
		if !antiSym {
			mx.AddLink(id, ChannelFlaps, 0.5, false)
			mx.AddLink(id, ChannelSL1, 0.5, false)
		}
	case strings.Contains(t, "elevon"):
		mx.AddLink(id, ChannelPitch, 1.0, false)
		mx.AddLink(id, ChannelRoll, 0.8, false)
	case strings.Contains(t, "aileron"):
		mx.AddLink(id, ChannelRoll, 1.0, false)
	case strings.Contains(t, "elevator"), strings.Contains(t, "stabilator"), strings.Contains(t, "canard"):
		mx.AddLink(id, ChannelPitch, 1.0, false)
		mx.AddLink(id, ChannelSL2, 0.25, false)
	case strings.Contains(t, "rudder"):
		mx.AddLink(id, ChannelYaw, 1.0, false)
	case strings.Contains(t, "slat"):
		scale := hi
		if lo < 0 && hi > 0 {
			scale = math.Max(math.Abs(lo), math.Abs(hi))
		} else if span := math.Abs(hi - lo); span > 1e-6 {
			scale = span
		}
		slatGain := 0.72
		if scale > 1e-6 {
			slatGain = 18.0 / scale
		}
		mx.AddLink(id, ChannelFlaps, slatGain, false)
		mx.AddLink(id, ChannelSL1, 1.0, false)
	case strings.Contains(t, "flap"):
		mx.AddLink(id, ChannelFlaps, 1.0, false)
		mx.AddLink(id, ChannelSL1, 1.0, false)
	case strings.Contains(t, "speedbrake"), strings.Contains(t, "airbrake"), strings.Contains(t, "spoiler"):
		mx.AddLink(id, ChannelAirbrake, 1.0, false)
		mx.AddLink(id, ChannelSW1, 1.0, false)
	case strings.Contains(t, "gear"):
		mx.Links = append(mx.Links,
			SurfaceLink{TargetSurfaceID: id, Channel: ChannelGear, Gain: 1.0, Invert: true, OffsetDeg: hi},
			SurfaceLink{TargetSurfaceID: id, Channel: ChannelSW2, Gain: 1.0, Invert: true, OffsetDeg: 0},
		)
	case strings.Contains(t, "canopy"):
		mx.AddLink(id, ChannelSW3, 1.0, false)
	case strings.Contains(t, "bay"):
		mx.AddLink(id, ChannelSW4, 1.0, false)
	case strings.Contains(t, "tvc"), strings.Contains(t, "nozzle"):
		mx.AddLink(id, ChannelPitch, 0.6, false)
		mx.AddLink(id, ChannelSL2, 1.0, false)
	default:
		if lo < 0 && hi > 0 {
			mx.AddLink(id, ChannelPitch, 1.0, false)
		} else {
			mx.AddLink(id, ChannelSL3, 1.0, false)
		}
	}
}

func addDefaultLinksForKind(mx *ControlMixer, p MovingPart) {
	switch p.Kind {
	case KindAileron:
		mx.AddLink(p.ID, ChannelRoll, 1.0, false)
	case KindFlaperon:
		mx.AddLink(p.ID, ChannelRoll, 1.0, false)
		if !p.AntiSym {
			mx.AddLink(p.ID, ChannelFlaps, 0.5, false)
			mx.AddLink(p.ID, ChannelSL1, 0.5, false)
		}
	case KindElevon:
		mx.AddLink(p.ID, ChannelPitch, 1.0, false)
		mx.AddLink(p.ID, ChannelRoll, 0.8, false)
	case KindElevator:
		mx.AddLink(p.ID, ChannelPitch, 1.0, false)
		mx.AddLink(p.ID, ChannelSL2, 0.25, false)
	case KindRudder:
		mx.AddLink(p.ID, ChannelYaw, 1.0, false)
	case KindFlap:
		mx.AddLink(p.ID, ChannelFlaps, 1.0, false)
		mx.AddLink(p.ID, ChannelSL1, 1.0, false)
	case KindSlat:
		slatGain := 0.72
		if p.MaxAngleDeg > 1e-6 {
			slatGain = 18.0 / p.MaxAngleDeg
		}
		mx.AddLink(p.ID, ChannelFlaps, slatGain, false)
		mx.AddLink(p.ID, ChannelSL1, 1.0, false)
	case KindSpeedbrake:
		mx.AddLink(p.ID, ChannelAirbrake, 1.0, false)
		mx.AddLink(p.ID, ChannelSW1, 1.0, false)
	case KindLandingGear:
		// 0 deg = deployed, MaxAngleDeg (90 deg) = retracted.
		mx.Links = append(mx.Links,
			SurfaceLink{TargetSurfaceID: p.ID, Channel: ChannelGear, Gain: 1.0, Invert: true, OffsetDeg: p.MaxAngleDeg},
			SurfaceLink{TargetSurfaceID: p.ID, Channel: ChannelSW2, Gain: 1.0, Invert: true, OffsetDeg: 0},
		)
	case KindCanopy:
		mx.AddLink(p.ID, ChannelSW3, 1.0, false)
	case KindWeaponsBayDoor:
		mx.AddLink(p.ID, ChannelSW4, 1.0, false)
	case KindTVCNozzle:
		mx.AddLink(p.ID, ChannelPitch, 0.6, false)
		mx.AddLink(p.ID, ChannelSL2, 1.0, false)
	case KindSwingWing:
		mx.AddLink(p.ID, ChannelSL3, 1.0, false)
	}
}

// AddCustomSwitch appends a new custom switch (up to 8: sw1..sw8) and returns it.
func (m *ControlMixer) AddCustomSwitch(name, hotkey string) CustomSwitch {
	if m == nil {
		return CustomSwitch{}
	}
	used := make(map[InputChannel]bool, len(m.Switches))
	for _, sw := range m.Switches {
		used[sw.ID] = true
	}
	id := ChannelSW8
	for i := 1; i <= 8; i++ {
		cand := InputChannel(fmt.Sprintf("sw%d", i))
		if !used[cand] {
			id = cand
			break
		}
	}
	if len(m.Switches) >= 8 {
		return m.Switches[len(m.Switches)-1]
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("Custom Switch %d", len(m.Switches)+1)
	}
	sw := CustomSwitch{
		ID:         id,
		Name:       strings.TrimSpace(name),
		Hotkey:     strings.TrimSpace(hotkey),
		On:         false,
		TargetVal:  0,
		CurrentVal: 0,
		RatePerSec: 2.0,
	}
	m.Switches = append(m.Switches, sw)
	return sw
}

// AddCustomSlider appends a new custom slider (up to 8: sl1..sl8) and returns it.
func (m *ControlMixer) AddCustomSlider(name string, minVal, maxVal float64) CustomSlider {
	if m == nil {
		return CustomSlider{}
	}
	if math.IsNaN(minVal) || math.IsInf(minVal, 0) {
		minVal = 0
	}
	if math.IsNaN(maxVal) || math.IsInf(maxVal, 0) {
		maxVal = 1
	}
	if maxVal <= minVal {
		maxVal = minVal + 1.0
	}
	used := make(map[InputChannel]bool, len(m.Sliders))
	for _, sl := range m.Sliders {
		used[sl.ID] = true
	}
	id := ChannelSL8
	for i := 1; i <= 8; i++ {
		cand := InputChannel(fmt.Sprintf("sl%d", i))
		if !used[cand] {
			id = cand
			break
		}
	}
	if len(m.Sliders) >= 8 {
		return m.Sliders[len(m.Sliders)-1]
	}
	if strings.TrimSpace(name) == "" {
		name = fmt.Sprintf("Custom Slider %d", len(m.Sliders)+1)
	}
	initVal := 0.0
	if initVal < minVal {
		initVal = minVal
	} else if initVal > maxVal {
		initVal = maxVal
	}
	sl := CustomSlider{
		ID:    id,
		Name:  strings.TrimSpace(name),
		Min:   minVal,
		Max:   maxVal,
		Value: initVal,
	}
	m.Sliders = append(m.Sliders, sl)
	return sl
}

// SetSwitch sets a custom switch's On/TargetVal state by channel ID.
func (m *ControlMixer) SetSwitch(id InputChannel, on bool) bool {
	if m == nil {
		return false
	}
	for i := range m.Switches {
		if m.Switches[i].ID == id {
			m.Switches[i].On = on
			if on {
				m.Switches[i].TargetVal = 1.0
			} else {
				m.Switches[i].TargetVal = 0.0
			}
			return true
		}
	}
	return false
}

// ToggleSwitch flips a custom switch by channel ID and returns its new On state.
func (m *ControlMixer) ToggleSwitch(id InputChannel) (bool, bool) {
	if m == nil {
		return false, false
	}
	for i := range m.Switches {
		if m.Switches[i].ID == id {
			next := !m.Switches[i].On
			m.Switches[i].On = next
			if next {
				m.Switches[i].TargetVal = 1.0
			} else {
				m.Switches[i].TargetVal = 0.0
			}
			return next, true
		}
	}
	return false, false
}

// SetSlider updates a custom slider's value clamped to [Min, Max].
func (m *ControlMixer) SetSlider(id InputChannel, val float64) bool {
	if m == nil || math.IsNaN(val) || math.IsInf(val, 0) {
		return false
	}
	for i := range m.Sliders {
		if m.Sliders[i].ID == id {
			if val < m.Sliders[i].Min {
				val = m.Sliders[i].Min
			}
			if val > m.Sliders[i].Max {
				val = m.Sliders[i].Max
			}
			m.Sliders[i].Value = val
			return true
		}
	}
	return false
}

// AddLink adds a new SurfaceLink and returns its index in m.Links.
func (m *ControlMixer) AddLink(surfaceID string, channel InputChannel, gain float64, invert bool) int {
	if m == nil || strings.TrimSpace(surfaceID) == "" || channel == "" {
		return -1
	}
	if math.IsNaN(gain) || math.IsInf(gain, 0) {
		gain = 1.0
	}
	m.Links = append(m.Links, SurfaceLink{
		TargetSurfaceID: surfaceID,
		Channel:         channel,
		Gain:            gain,
		Invert:          invert,
	})
	return len(m.Links) - 1
}

// RemoveLink deletes the SurfaceLink at idx.
func (m *ControlMixer) RemoveLink(idx int) bool {
	if m == nil || idx < 0 || idx >= len(m.Links) {
		return false
	}
	m.Links = append(m.Links[:idx], m.Links[idx+1:]...)
	return true
}

// AvailableChannels returns all standard cockpit axes plus all active custom switches and sliders.
func (m *ControlMixer) AvailableChannels() []InputChannel {
	out := AllStandardChannels()
	if m == nil {
		return out
	}
	for _, sw := range m.Switches {
		out = append(out, sw.ID)
	}
	for _, sl := range m.Sliders {
		out = append(out, sl.ID)
	}
	return out
}

// Evaluate steps all custom switches at RatePerSec over dt seconds (snapping immediately
// when dt <= 0), combines all channel inputs via m.Links, and returns clamped per-surface
// deflection angles in degrees.
func (m *ControlMixer) Evaluate(axes map[InputChannel]float64, dt float64) map[string]float64 {
	out := make(map[string]float64)
	if m == nil {
		return out
	}

	// Build unified channel value table.
	chVal := make(map[InputChannel]float64, len(axes)+len(m.Switches)+len(m.Sliders))
	for k, v := range axes {
		if !math.IsNaN(v) && !math.IsInf(v, 0) {
			chVal[k] = v
		}
	}

	// Slew custom switches toward TargetVal at RatePerSec.
	for i := range m.Switches {
		sw := &m.Switches[i]
		target := sw.TargetVal
		if sw.On && target == 0 {
			target = 1.0
			sw.TargetVal = 1.0
		}
		if !sw.On && target != 0 {
			target = 0.0
			sw.TargetVal = 0.0
		}
		if dt <= 0 || math.IsNaN(dt) || math.IsInf(dt, 0) {
			sw.CurrentVal = target
		} else {
			rate := sw.RatePerSec
			if rate <= 0 || math.IsNaN(rate) || math.IsInf(rate, 0) {
				rate = 2.0
			}
			maxStep := rate * dt
			delta := target - sw.CurrentVal
			if math.Abs(delta) <= maxStep {
				sw.CurrentVal = target
			} else if delta > 0 {
				sw.CurrentVal += maxStep
			} else {
				sw.CurrentVal -= maxStep
			}
		}
		chVal[sw.ID] = sw.CurrentVal
	}

	// Read custom sliders.
	for i := range m.Sliders {
		sl := &m.Sliders[i]
		v := sl.Value
		if math.IsNaN(v) || math.IsInf(v, 0) {
			v = sl.Min
		}
		if v < sl.Min {
			v = sl.Min
		}
		if v > sl.Max {
			v = sl.Max
		}
		sl.Value = v
		chVal[sl.ID] = v
	}

	// Sum link contributions per target surface.
	for _, lk := range m.Links {
		if lk.TargetSurfaceID == "" {
			continue
		}
		v := chVal[lk.Channel]
		if lk.Invert {
			v = -v
		}
		gain := lk.Gain
		if math.IsNaN(gain) || math.IsInf(gain, 0) {
			gain = 0
		}
		scaleDeg := m.travelScaleDeg(lk.TargetSurfaceID)
		out[lk.TargetSurfaceID] += v*gain*scaleDeg + lk.OffsetDeg
	}

	// Clamp each surface to its mechanical travel limits.
	for id, deg := range out {
		if math.IsNaN(deg) || math.IsInf(deg, 0) {
			deg = 0
		}
		if lim, ok := m.Limits[id]; ok {
			lo, hi := lim.MinDeg, lim.MaxDeg
			if lo > hi {
				lo, hi = hi, lo
			}
			if deg < lo {
				deg = lo
			} else if deg > hi {
				deg = hi
			}
		}
		out[id] = deg
	}

	return out
}

func (m *ControlMixer) travelScaleDeg(surfaceID string) float64 {
	if lim, ok := m.Limits[surfaceID]; ok {
		if lim.MinDeg < 0 && lim.MaxDeg > 0 {
			s := math.Max(math.Abs(lim.MinDeg), math.Abs(lim.MaxDeg))
			if s > 1e-6 {
				return s
			}
		}
		span := math.Abs(lim.MaxDeg - lim.MinDeg)
		if span > 1e-6 {
			return span
		}
	}
	return 25.0
}

// ApplyToRig writes evaluated mixer deflections (in degrees) straight into a RigState,
// synchronizing both rig.Values and each part's normalized Travel01.
func (m *ControlMixer) ApplyToRig(rig *RigState, deflections map[string]float64) {
	if rig == nil || len(deflections) == 0 {
		return
	}
	for id, deg := range deflections {
		rig.SetAngleDeg(id, deg)
	}
}
