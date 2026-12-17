package sim6dof

import (
	"encoding/binary"
	"errors"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"sync"
)

// ControlCommand represents normalized pilot/FCS commands at one 60 Hz step.
type ControlCommand struct {
	Pitch    float64 `json:"pitch"`    // [-1..+1], +1 = nose-up pull
	Roll     float64 `json:"roll"`     // [-1..+1], +1 = roll right
	Yaw      float64 `json:"yaw"`      // [-1..+1], +1 = yaw right
	Throttle float64 `json:"throttle"` // [0..1.15], >1.0 = boost
	Flaps    float64 `json:"flaps"`    // [0..1]
	Airbrake float64 `json:"airbrake"` // [0..1]
	Gear     float64 `json:"gear"`     // [0..1]

	PitchTrim float64 `json:"pitch_trim"` // [-0.5..+0.5]
	RollTrim  float64 `json:"roll_trim"`  // [-0.5..+0.5]
	YawTrim   float64 `json:"yaw_trim"`   // [-0.5..+0.5]

	LaunchTrigger bool `json:"launch_trigger"`
}

// Sanitize clamps all control channels to finite physical ranges.
func (c ControlCommand) Sanitize() ControlCommand {
	c.PitchTrim = clamp(c.PitchTrim, -0.5, 0.5)
	c.RollTrim = clamp(c.RollTrim, -0.5, 0.5)
	c.YawTrim = clamp(c.YawTrim, -0.5, 0.5)
	c.Pitch = clamp(c.Pitch, -1.0, 1.0)
	c.Roll = clamp(c.Roll, -1.0, 1.0)
	c.Yaw = clamp(c.Yaw, -1.0, 1.0)
	c.Throttle = clamp(c.Throttle, 0.0, 1.15)
	c.Flaps = clamp(c.Flaps, 0.0, 1.0)
	c.Airbrake = clamp(c.Airbrake, 0.0, 1.0)
	c.Gear = clamp(c.Gear, 0.0, 1.0)
	return c
}

// EffectiveAxes returns trim-summed (pitch, roll, yaw) clamped to [-1, +1].
func (c ControlCommand) EffectiveAxes() (pitch, roll, yaw float64) {
	s := c.Sanitize()
	return clamp(s.Pitch+s.PitchTrim, -1.0, 1.0),
		clamp(s.Roll+s.RollTrim, -1.0, 1.0),
		clamp(s.Yaw+s.YawTrim, -1.0, 1.0)
}

// InputSource produces a normalized ControlCommand for each 60 Hz step.
type InputSource interface {
	Sample(dt float64) ControlCommand
	Name() string
}

// ApplyDeadbandAndExpo applies a smooth rescaled symmetric deadband d in [0, 0.45]
// followed by a cubic exponential curve e in [0, 1]: y = (1-e)*u + e*u^3.
func ApplyDeadbandAndExpo(raw, deadband, expo, sensitivity float64) float64 {
	if !isFinite(raw) {
		return 0
	}
	d := clamp(deadband, 0.0, 0.45)
	e := clamp(expo, 0.0, 1.0)
	sens := sensitivity
	if !isFinite(sens) || sens <= 0 {
		sens = 1.0
	}
	x := clamp(raw, -1.0, 1.0)
	ax := math.Abs(x)
	if ax <= d {
		return 0
	}
	u := math.Copysign((ax-d)/(1.0-d), x)
	shaped := (1.0-e)*u + e*u*u*u
	return clamp(shaped*sens, -1.0, 1.0)
}

// MouseYokeConfig configures virtual Mouse-Yoke flight control shaping.
type MouseYokeConfig struct {
	Deadband       float64 `json:"deadband"`
	Expo           float64 `json:"expo"`
	Sensitivity    float64 `json:"sensitivity"`
	AutoCenter     bool    `json:"auto_center"`
	AutoCenterRate float64 `json:"auto_center_rate"` // [1/s] when cursor released
	InvertPitch    bool    `json:"invert_pitch"`
}

// DefaultMouseYokeConfig returns ergonomic desktop mouse-yoke settings.
func DefaultMouseYokeConfig() MouseYokeConfig {
	return MouseYokeConfig{
		Deadband:       0.04,
		Expo:           0.30,
		Sensitivity:    1.0,
		AutoCenter:     true,
		AutoCenterRate: 2.5,
		InvertPitch:    false,
	}
}

// MouseYokeSource implements a thread-safe virtual mouse-yoke InputSource.
type MouseYokeSource struct {
	mu       sync.Mutex
	cfg      MouseYokeConfig
	rawX     float64 // [-1..+1] roll
	rawY     float64 // [-1..+1] pitch (+1 = pull back / cursor down by default)
	yaw      float64
	throttle float64
	flaps    float64
	airbrake float64
	gear     float64
	pTrim    float64
	rTrim    float64
	yTrim    float64
	held     bool
	launch   bool
}

// NewMouseYokeSource constructs a MouseYokeSource with sanitized config.
func NewMouseYokeSource(cfg MouseYokeConfig) *MouseYokeSource {
	if !isFinite(cfg.Sensitivity) || cfg.Sensitivity <= 0 {
		cfg.Sensitivity = 1.0
	}
	if !isFinite(cfg.AutoCenterRate) || cfg.AutoCenterRate < 0 {
		cfg.AutoCenterRate = 2.5
	}
	cfg.Deadband = clamp(cfg.Deadband, 0, 0.45)
	cfg.Expo = clamp(cfg.Expo, 0, 1.0)
	return &MouseYokeSource{cfg: cfg}
}

func (m *MouseYokeSource) Name() string { return "mouse-yoke" }

// SetCursorNormalized updates normalized viewport yoke coordinates in [-1, +1]
// where +x rolls right and +y pulls nose-up (unless InvertPitch is set).
func (m *MouseYokeSource) SetCursorNormalized(x, y float64, held bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rawX = clamp(x, -1.0, 1.0)
	m.rawY = clamp(y, -1.0, 1.0)
	m.held = held
}

// MoveDelta applies relative normalized cursor deltas (dx, dy) to the virtual yoke.
func (m *MouseYokeSource) MoveDelta(dx, dy float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if isFinite(dx) {
		m.rawX = clamp(m.rawX+dx, -1.0, 1.0)
	}
	if isFinite(dy) {
		m.rawY = clamp(m.rawY+dy, -1.0, 1.0)
	}
}

// SetReleased marks the mouse yoke button released so auto-centering can return axes to zero.
func (m *MouseYokeSource) SetReleased() {
	m.mu.Lock()
	m.held = false
	m.mu.Unlock()
}

// SetAux updates throttle, yaw, flaps, airbrake, gear, and launch trigger states.
func (m *MouseYokeSource) SetAux(throttle, yaw, flaps, airbrake, gear float64, launch bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.throttle = clamp(throttle, 0, 1.15)
	m.yaw = clamp(yaw, -1, 1)
	m.flaps = clamp(flaps, 0, 1)
	m.airbrake = clamp(airbrake, 0, 1)
	m.gear = clamp(gear, 0, 1)
	m.launch = launch
}

// SetTrim sets pitch, roll, and yaw trim offsets in [-0.5, +0.5].
func (m *MouseYokeSource) SetTrim(pitchTrim, rollTrim, yawTrim float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.pTrim = clamp(pitchTrim, -0.5, 0.5)
	m.rTrim = clamp(rollTrim, -0.5, 0.5)
	m.yTrim = clamp(yawTrim, -0.5, 0.5)
}

// NudgeTrim increments pitch, roll, and yaw trim offsets cleanly.
func (m *MouseYokeSource) NudgeTrim(dp, dr, dy float64) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if isFinite(dp) {
		m.pTrim = clamp(m.pTrim+dp, -0.5, 0.5)
	}
	if isFinite(dr) {
		m.rTrim = clamp(m.rTrim+dr, -0.5, 0.5)
	}
	if isFinite(dy) {
		m.yTrim = clamp(m.yTrim+dy, -0.5, 0.5)
	}
}

// Sample evaluates shaped control deflections and advances auto-centering when not held.
func (m *MouseYokeSource) Sample(dt float64) ControlCommand {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cfg.AutoCenter && !m.held && isFinite(dt) && dt > 0 && m.cfg.AutoCenterRate > 0 {
		step := m.cfg.AutoCenterRate * dt
		m.rawX = approachZero(m.rawX, step)
		m.rawY = approachZero(m.rawY, step)
	}

	rawPitch := m.rawY
	if m.cfg.InvertPitch {
		rawPitch = -rawPitch
	}
	pitch := ApplyDeadbandAndExpo(rawPitch, m.cfg.Deadband, m.cfg.Expo, m.cfg.Sensitivity)
	roll := ApplyDeadbandAndExpo(m.rawX, m.cfg.Deadband, m.cfg.Expo, m.cfg.Sensitivity)
	yaw := ApplyDeadbandAndExpo(m.yaw, m.cfg.Deadband*0.5, m.cfg.Expo, 1.0)

	return ControlCommand{
		Pitch:         clamp(pitch+m.pTrim, -1.0, 1.0),
		Roll:          clamp(roll+m.rTrim, -1.0, 1.0),
		Yaw:           clamp(yaw+m.yTrim, -1.0, 1.0),
		Throttle:      m.throttle,
		Flaps:         m.flaps,
		Airbrake:      m.airbrake,
		Gear:          m.gear,
		PitchTrim:     m.pTrim,
		RollTrim:      m.rTrim,
		YawTrim:       m.yTrim,
		LaunchTrigger: m.launch,
	}.Sanitize()
}

func approachZero(v, maxStep float64) float64 {
	if v > 0 {
		return math.Max(0, v-maxStep)
	}
	if v < 0 {
		return math.Min(0, v+maxStep)
	}
	return 0
}

// Linux /dev/input/js* event type flags (pure Go, zero CGO).
const (
	JSEventButton uint8 = 0x01
	JSEventAxis   uint8 = 0x02
	JSEventInit   uint8 = 0x80
	JSEventSize         = 8
)

// JSEvent mirrors the 8-byte Linux kernel struct js_event frame.
type JSEvent struct {
	TimeMS uint32
	Value  int16
	Type   uint8
	Number uint8
}

// BaseType strips the JSEventInit flag bit to reveal JSEventButton or JSEventAxis.
func (e JSEvent) BaseType() uint8 {
	return e.Type &^ JSEventInit
}

// ParseJSEventFrame decodes an 8-byte little-endian Linux js_event frame.
func ParseJSEventFrame(frame [JSEventSize]byte) JSEvent {
	return JSEvent{
		TimeMS: binary.LittleEndian.Uint32(frame[0:4]),
		Value:  int16(binary.LittleEndian.Uint16(frame[4:6])),
		Type:   frame[6],
		Number: frame[7],
	}
}

// EncodeJSEventFrame serializes a JSEvent into an 8-byte little-endian Linux js_event frame.
func EncodeJSEventFrame(ev JSEvent) [JSEventSize]byte {
	var out [JSEventSize]byte
	binary.LittleEndian.PutUint32(out[0:4], ev.TimeMS)
	binary.LittleEndian.PutUint16(out[4:6], uint16(ev.Value))
	out[6] = ev.Type
	out[7] = ev.Number
	return out
}

// NormalizeInt16Axis maps raw int16 [-32768..32767] onto [-1.0, +1.0] symmetrically.
func NormalizeInt16Axis(v int16) float64 {
	if v <= -32767 {
		return -1.0
	}
	return clamp(float64(v)/32767.0, -1.0, 1.0)
}

// AxisBinding maps one physical joystick/gamepad axis onto a flight channel.
type AxisBinding struct {
	Axis        uint8   `json:"axis"`
	Invert      bool    `json:"invert"`
	Deadband    float64 `json:"deadband"`
	Expo        float64 `json:"expo"`
	Sensitivity float64 `json:"sensitivity"`
}

// ButtonAction names discrete cockpit actions triggered on button press edges.
type ButtonAction string

const (
	ButtonLaunchTrigger  ButtonAction = "launch_trigger"
	ButtonFlapsCycle     ButtonAction = "flaps_cycle"
	ButtonGearToggle     ButtonAction = "gear_toggle"
	ButtonAirbrakeToggle ButtonAction = "airbrake_toggle"
	ButtonTrimNoseUp     ButtonAction = "trim_nose_up"
	ButtonTrimNoseDown   ButtonAction = "trim_nose_down"
	ButtonTrimReset      ButtonAction = "trim_reset"
	ButtonBoostHold      ButtonAction = "boost_hold"
)

// GamepadMapping defines axis & button assignments for a USB flight stick or gamepad.
type GamepadMapping struct {
	RollAxis             AxisBinding            `json:"roll_axis"`
	PitchAxis            AxisBinding            `json:"pitch_axis"`
	YawAxis              AxisBinding            `json:"yaw_axis"`
	ThrottleAxis         AxisBinding            `json:"throttle_axis"`
	ThrottleUnipolar     bool                   `json:"throttle_unipolar"` // false: [-1..+1]->[0..1]; true: [0..+1]->[0..1]
	Buttons              map[uint8]ButtonAction `json:"buttons"`
}

// DefaultGamepadMapping returns a standard 4-axis USB HOTAS / dual-stick mapping:
// Axis 0 = Roll, Axis 1 = Pitch (inverted so stick pull +int16 -> +Pitch nose-up),
// Axis 2 = Yaw/Twist, Axis 3 = Throttle slider (inverted so forward -32767 -> 1.0).
func DefaultGamepadMapping() GamepadMapping {
	return GamepadMapping{
		RollAxis:     AxisBinding{Axis: 0, Invert: false, Deadband: 0.05, Expo: 0.25, Sensitivity: 1.0},
		PitchAxis:    AxisBinding{Axis: 1, Invert: false, Deadband: 0.05, Expo: 0.25, Sensitivity: 1.0},
		YawAxis:      AxisBinding{Axis: 2, Invert: false, Deadband: 0.06, Expo: 0.20, Sensitivity: 1.0},
		ThrottleAxis: AxisBinding{Axis: 3, Invert: true, Deadband: 0.02, Expo: 0.0, Sensitivity: 1.0},
		Buttons: map[uint8]ButtonAction{
			0: ButtonLaunchTrigger,
			1: ButtonFlapsCycle,
			2: ButtonAirbrakeToggle,
			3: ButtonGearToggle,
			4: ButtonTrimNoseDown,
			5: ButtonTrimNoseUp,
			6: ButtonTrimReset,
			7: ButtonBoostHold,
		},
	}
}

// GamepadSource decodes Linux js_event streams or direct axis/button updates into ControlCommands.
type GamepadSource struct {
	mu       sync.Mutex
	name     string
	mapping  GamepadMapping
	axes     [32]int16
	buttons  [64]bool
	flaps    float64
	airbrake float64
	gear     float64
	pTrim    float64
	boost    bool
	launch   bool

	reader  io.ReadCloser
	readCh  chan JSEvent
	closeOnce sync.Once
}

// NewGamepadSource constructs a pure-Go USB joystick/gamepad input source.
func NewGamepadSource(name string, mapping GamepadMapping) *GamepadSource {
	if name == "" {
		name = "usb-gamepad"
	}
	g := &GamepadSource{
		name:    name,
		mapping: mapping,
	}
	// Initialize bipolar throttle slider at -32767 (0% throttle) before first event arrives.
	if !mapping.ThrottleUnipolar && int(mapping.ThrottleAxis.Axis) < len(g.axes) {
		if mapping.ThrottleAxis.Invert {
			g.axes[mapping.ThrottleAxis.Axis] = 32767
		} else {
			g.axes[mapping.ThrottleAxis.Axis] = -32767
		}
	}
	return g
}

// OpenLinuxJSDevice opens a /dev/input/jsN character device in pure Go and spawns
// a background frame reader so Sample(dt) never blocks the 60 Hz physics loop.
func OpenLinuxJSDevice(devicePath string, mapping GamepadMapping) (*GamepadSource, error) {
	clean := filepath.Clean(devicePath)
	base := filepath.Base(clean)
	if filepath.Dir(clean) != "/dev/input" || !strings.HasPrefix(base, "js") || len(base) < 3 {
		return nil, errors.New("sim6dof: joystick path must be /dev/input/js<N>")
	}
	for i := 2; i < len(base); i++ {
		if base[i] < '0' || base[i] > '9' {
			return nil, errors.New("sim6dof: invalid joystick device index")
		}
	}
	f, err := os.Open(clean)
	if err != nil {
		return nil, err
	}
	g := NewGamepadSource(base, mapping)
	g.AttachAsyncReader(f)
	return g, nil
}

// AttachAsyncReader consumes 8-byte js_event frames asynchronously from r without blocking Sample.
func (g *GamepadSource) AttachAsyncReader(r io.ReadCloser) {
	if r == nil {
		return
	}
	g.mu.Lock()
	g.reader = r
	ch := make(chan JSEvent, 256)
	g.readCh = ch
	g.mu.Unlock()

	go func() {
		defer close(ch)
		var buf [JSEventSize]byte
		for {
			_, err := io.ReadFull(r, buf[:])
			if err != nil {
				return
			}
			ev := ParseJSEventFrame(buf)
			select {
			case ch <- ev:
			default:
				// Drop oldest unread event if burst exceeds 256 frames.
				select {
				case <-ch:
				default:
				}
				select {
				case ch <- ev:
				default:
				}
			}
		}
	}()
}

// Close stops any attached async reader cleanly.
func (g *GamepadSource) Close() error {
	var err error
	g.closeOnce.Do(func() {
		g.mu.Lock()
		r := g.reader
		g.reader = nil
		g.mu.Unlock()
		if r != nil {
			err = r.Close()
		}
	})
	return err
}

func (g *GamepadSource) Name() string { return g.name }

// ApplyEvent updates internal axis/button state from a parsed JSEvent.
func (g *GamepadSource) ApplyEvent(ev JSEvent) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.applyEventLocked(ev)
}

func (g *GamepadSource) applyEventLocked(ev JSEvent) {
	isInit := (ev.Type & JSEventInit) != 0
	switch ev.BaseType() {
	case JSEventAxis:
		if int(ev.Number) < len(g.axes) {
			g.axes[ev.Number] = ev.Value
		}
	case JSEventButton:
		if int(ev.Number) >= len(g.buttons) {
			return
		}
		pressed := ev.Value != 0
		wasPressed := g.buttons[ev.Number]
		g.buttons[ev.Number] = pressed
		act, ok := g.mapping.Buttons[ev.Number]
		if !ok {
			return
		}
		switch act {
		case ButtonLaunchTrigger:
			g.launch = pressed
		case ButtonBoostHold:
			g.boost = pressed
		}
		// Edge-triggered actions do not fire on initial synthetic driver state dump (JSEventInit).
		if !isInit && pressed && !wasPressed {
			switch act {
			case ButtonFlapsCycle:
				switch {
				case g.flaps < 0.25:
					g.flaps = 0.5
				case g.flaps < 0.75:
					g.flaps = 1.0
				default:
					g.flaps = 0.0
				}
			case ButtonGearToggle:
				if g.gear >= 0.5 {
					g.gear = 0.0
				} else {
					g.gear = 1.0
				}
			case ButtonAirbrakeToggle:
				if g.airbrake >= 0.5 {
					g.airbrake = 0.0
				} else {
					g.airbrake = 1.0
				}
			case ButtonTrimNoseUp:
				g.pTrim = clamp(g.pTrim+0.02, -0.5, 0.5)
			case ButtonTrimNoseDown:
				g.pTrim = clamp(g.pTrim-0.02, -0.5, 0.5)
			case ButtonTrimReset:
				g.pTrim = 0
			}
		}
	}
}

// DrainFrames parses all complete 8-byte js_event frames from data and returns the count applied.
func (g *GamepadSource) DrainFrames(data []byte) int {
	g.mu.Lock()
	defer g.mu.Unlock()
	count := 0
	for len(data) >= JSEventSize {
		var frame [JSEventSize]byte
		copy(frame[:], data[:JSEventSize])
		g.applyEventLocked(ParseJSEventFrame(frame))
		data = data[JSEventSize:]
		count++
	}
	return count
}

func (g *GamepadSource) evalAxisLocked(b AxisBinding) float64 {
	if int(b.Axis) >= len(g.axes) {
		return 0
	}
	v := NormalizeInt16Axis(g.axes[b.Axis])
	if b.Invert {
		v = -v
	}
	return ApplyDeadbandAndExpo(v, b.Deadband, b.Expo, b.Sensitivity)
}

// Sample drains any pending async events and returns the shaped ControlCommand.
func (g *GamepadSource) Sample(_ float64) ControlCommand {
	g.mu.Lock()
	defer g.mu.Unlock()
	if g.readCh != nil {
	drainLoop:
		for {
			select {
			case ev, ok := <-g.readCh:
				if !ok {
					g.readCh = nil
					break drainLoop
				}
				g.applyEventLocked(ev)
			default:
				break drainLoop
			}
		}
	}

	pitch := g.evalAxisLocked(g.mapping.PitchAxis)
	roll := g.evalAxisLocked(g.mapping.RollAxis)
	yaw := g.evalAxisLocked(g.mapping.YawAxis)

	var thr float64
	if int(g.mapping.ThrottleAxis.Axis) < len(g.axes) {
		rawT := NormalizeInt16Axis(g.axes[g.mapping.ThrottleAxis.Axis])
		if g.mapping.ThrottleAxis.Invert {
			rawT = -rawT
		}
		if g.mapping.ThrottleUnipolar {
			thr = clamp(rawT, 0.0, 1.0)
		} else {
			thr = clamp(0.5*(rawT+1.0), 0.0, 1.0)
		}
		if thr <= g.mapping.ThrottleAxis.Deadband {
			thr = 0
		}
	}
	if g.boost && thr > 0.95 {
		thr = 1.15
	}

	return ControlCommand{
		Pitch:         clamp(pitch+g.pTrim, -1.0, 1.0),
		Roll:          roll,
		Yaw:           yaw,
		Throttle:      thr,
		Flaps:         g.flaps,
		Airbrake:      g.airbrake,
		Gear:          g.gear,
		PitchTrim:     g.pTrim,
		LaunchTrigger: g.launch,
	}.Sanitize()
}

// SyntheticGamepad provides a deterministic pure-Go synthetic USB joystick adapter
// that encodes every injected axis/button update through real 8-byte js_event frames.
type SyntheticGamepad struct {
	Source *GamepadSource
	clock  uint32
}

// NewSyntheticGamepad creates a deterministic synthetic joystick backed by GamepadSource.
func NewSyntheticGamepad(mapping GamepadMapping) *SyntheticGamepad {
	return &SyntheticGamepad{
		Source: NewGamepadSource("synthetic-js0", mapping),
	}
}

func (s *SyntheticGamepad) Name() string { return s.Source.Name() }

// SetAxisNormalized encodes a normalized axis value in [-1, +1] as an 8-byte js_event frame.
func (s *SyntheticGamepad) SetAxisNormalized(axis uint8, norm float64) {
	clamped := clamp(norm, -1.0, 1.0)
	raw := int16(math.Round(clamped * 32767.0))
	s.clock += 16
	frame := EncodeJSEventFrame(JSEvent{
		TimeMS: s.clock,
		Value:  raw,
		Type:   JSEventAxis,
		Number: axis,
	})
	s.Source.DrainFrames(frame[:])
}

// SetButton encodes a button press/release as an 8-byte js_event frame.
func (s *SyntheticGamepad) SetButton(button uint8, pressed bool) {
	var val int16
	if pressed {
		val = 1
	}
	s.clock += 16
	frame := EncodeJSEventFrame(JSEvent{
		TimeMS: s.clock,
		Value:  val,
		Type:   JSEventButton,
		Number: button,
	})
	s.Source.DrainFrames(frame[:])
}

// Sample delegates directly to the underlying GamepadSource.
func (s *SyntheticGamepad) Sample(dt float64) ControlCommand {
	return s.Source.Sample(dt)
}
