package app

import (
	"context"
	"math"
	"sync"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/app/async"
)

const (
	asyncTaskAeroSweep   = "aperture.aero.sweep"
	asyncTaskCoupledTrim = "aperture.aero.coupled_trim"
	asyncTaskRocketSweep = "aperture.aero.rocket_sweep"
)

// AeroSweepParams holds user-editable interactive aerodynamic sweep inputs (#98).
type AeroSweepParams struct {
	Mach            float64                        `json:"mach"`
	AltitudeM       float64                        `json:"altitude_m"`
	BetaDeg         float64                        `json:"beta_deg"`
	HeightAGL       float64                        `json:"height_agl"`
	AlphaMinDeg     float64                        `json:"alpha_min_deg"`
	AlphaMaxDeg     float64                        `json:"alpha_max_deg"`
	AlphaStepDeg    float64                        `json:"alpha_step_deg"`
	FlapDeflDeg     float64                        `json:"flap_defl_deg"`
	ElevatorDeflDeg float64                        `json:"elevator_defl_deg"`
	AileronDeflDeg  float64                        `json:"aileron_defl_deg"`
	RudderDeflDeg   float64                        `json:"rudder_defl_deg"`
	CrowFrac        float64                        `json:"crow_frac"`
	IncludeWaveDrag bool                           `json:"include_wave_drag"`
	SolverOverride  string                         `json:"solver_override"` // "auto", "vlm", "barrowman"
	VneMS           float64                        `json:"vne_ms"`
	Controls        [model.NumControlSlots]float64 `json:"controls"`
}

// DefaultAeroSweepParams returns sensible default interactive sweep parameters.
func DefaultAeroSweepParams() AeroSweepParams {
	return AeroSweepParams{
		Mach:            0.25,
		AltitudeM:       1500.0,
		BetaDeg:         0.0,
		HeightAGL:       0.0,
		AlphaMinDeg:     -4.0,
		AlphaMaxDeg:     16.0,
		AlphaStepDeg:    2.0,
		IncludeWaveDrag: true,
		SolverOverride:  "auto",
	}
}

type aeroSweepSession struct {
	params          AeroSweepParams
	lastSweep       *geombridge.AeroPolarSweepResult
	lastTrim        *geombridge.CoupledTrimResult
	lastWingAF      *geombridge.WingAirfoilLabResult
	lastRocketSweep *geombridge.RocketPolarSweep
	lastSweepErr    string
	lastTrimErr     string
	lastRocketErr   string
}

var (
	aeroSweepMu       sync.RWMutex
	aeroSweepSessions = make(map[*Controller]*aeroSweepSession)
)

func getAeroSweepSession(c *Controller) *aeroSweepSession {
	aeroSweepMu.Lock()
	defer aeroSweepMu.Unlock()
	sess, ok := aeroSweepSessions[c]
	if !ok {
		sess = &aeroSweepSession{params: DefaultAeroSweepParams()}
		aeroSweepSessions[c] = sess
	}
	return sess
}

// AeroSweepParamsSnapshot returns the current interactive aero sweep parameters (#98).
func (c *Controller) AeroSweepParamsSnapshot() AeroSweepParams {
	if c == nil {
		return DefaultAeroSweepParams()
	}
	aeroSweepMu.RLock()
	sess, ok := aeroSweepSessions[c]
	aeroSweepMu.RUnlock()
	if !ok {
		return DefaultAeroSweepParams()
	}
	aeroSweepMu.RLock()
	p := sess.params
	aeroSweepMu.RUnlock()
	return p
}

// SetAeroSweepParams updates interactive aero sweep parameters safely (#98).
func (c *Controller) SetAeroSweepParams(p AeroSweepParams) {
	if c == nil {
		return
	}
	if math.IsNaN(p.Mach) || math.IsInf(p.Mach, 0) || p.Mach <= 0 {
		p.Mach = 0.25
	}
	if math.IsNaN(p.AltitudeM) || math.IsInf(p.AltitudeM, 0) || p.AltitudeM < 0 {
		p.AltitudeM = 0
	}
	if math.IsNaN(p.AlphaStepDeg) || math.IsInf(p.AlphaStepDeg, 0) || p.AlphaStepDeg <= 0.25 {
		p.AlphaStepDeg = 2.0
	}
	if math.IsNaN(p.AlphaMinDeg) || math.IsInf(p.AlphaMinDeg, 0) {
		p.AlphaMinDeg = -4.0
	}
	if math.IsNaN(p.AlphaMaxDeg) || math.IsInf(p.AlphaMaxDeg, 0) || p.AlphaMaxDeg <= p.AlphaMinDeg {
		p.AlphaMaxDeg = p.AlphaMinDeg + 16.0
	}
	if math.IsNaN(p.HeightAGL) || math.IsInf(p.HeightAGL, 0) || p.HeightAGL < 0 {
		p.HeightAGL = 0
	}
	if math.IsNaN(p.CrowFrac) || math.IsInf(p.CrowFrac, 0) {
		p.CrowFrac = 0
	}
	if p.CrowFrac < 0 {
		p.CrowFrac = 0
	} else if p.CrowFrac > 1 {
		p.CrowFrac = 1
	}
	if p.SolverOverride == "" {
		p.SolverOverride = "auto"
	}

	sess := getAeroSweepSession(c)
	aeroSweepMu.Lock()
	sess.params = p
	aeroSweepMu.Unlock()
}

func buildAlphaGrid(minDeg, maxDeg, stepDeg float64) []float64 {
	if stepDeg < 0.25 {
		stepDeg = 2.0
	}
	if maxDeg <= minDeg {
		return []float64{-4, 0, 4, 8, 12}
	}
	n := int(math.Floor((maxDeg-minDeg)/stepDeg)) + 1
	if n > 41 {
		n = 41
		stepDeg = (maxDeg - minDeg) / float64(n-1)
	}
	out := make([]float64, 0, n)
	for i := 0; i < n; i++ {
		out = append(out, minDeg+float64(i)*stepDeg)
	}
	return out
}

// RunAeroSweep runs geombridge.RunAeroPolarSweep on the active aircraft model using
// the controller's interactive AeroSweepParams (#95-#99, #101, #114).
func (c *Controller) RunAeroSweep(ctx context.Context) (*geombridge.AeroPolarSweepResult, error) {
	if c == nil || c.Store == nil {
		return nil, nil
	}
	m, _ := c.ActiveAircraftForPhysics()
	if m == nil {
		return nil, nil
	}
	p := c.AeroSweepParamsSnapshot()
	deg := math.Pi / 180.0
	includeWave := p.IncludeWaveDrag
	mixCmd := &l2.ControlMixCommand{
		PitchRad: p.ElevatorDeflDeg * deg,
		RollRad:  p.AileronDeflDeg * deg,
		YawRad:   p.RudderDeflDeg * deg,
		FlapRad:  p.FlapDeflDeg * deg,
		CrowFrac: p.CrowFrac,
	}
	res, err := geombridge.RunAeroPolarSweep(ctx, m, geombridge.AeroSweepConfig{
		Mach:            p.Mach,
		AltitudeM:       p.AltitudeM,
		AlphasDeg:       buildAlphaGrid(p.AlphaMinDeg, p.AlphaMaxDeg, p.AlphaStepDeg),
		BetaDeg:         p.BetaDeg,
		HeightAGL:       p.HeightAGL,
		Controls:        p.Controls,
		MixCommand:      mixCmd,
		IncludeWaveDrag: &includeWave,
		SolverOverride:  p.SolverOverride,
		VneMS:           p.VneMS,
	})
	if err != nil {
		return nil, err
	}
	sess := getAeroSweepSession(c)
	aeroSweepMu.Lock()
	sess.lastSweep = res
	sess.lastSweepErr = ""
	if res != nil && res.RocketSweep != nil {
		sess.lastRocketSweep = res.RocketSweep
		sess.lastRocketErr = ""
	}
	aeroSweepMu.Unlock()
	return res, nil
}

// StartAeroSweepAsync dispatches RunAeroSweep on the background async runner
// so the UI thread never blocks on multi-alpha VLM/Barrowman sweeps (#98).
func (c *Controller) StartAeroSweepAsync() {
	if c == nil {
		return
	}
	c.asyncRunner().Submit(async.TaskSpec{
		ID:       asyncTaskAeroSweep,
		Label:    "Interactive Aero Polar Sweep",
		Debounce: 40 * time.Millisecond,
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			_, err := c.RunAeroSweep(ctx)
			if err != nil {
				sess := getAeroSweepSession(c)
				aeroSweepMu.Lock()
				sess.lastSweepErr = err.Error()
				aeroSweepMu.Unlock()
			}
			return err
		},
		OnDone: func(_ async.TaskProgress, _ error) {
			c.MarkDirty(DirtyLayout | DirtyCharts)
		},
	})
}

// IsAeroSweepRunning reports whether an asynchronous aero polar sweep is active.
func (c *Controller) IsAeroSweepRunning() bool {
	if c == nil {
		return false
	}
	return c.asyncRunner().IsRunning(asyncTaskAeroSweep)
}

// LastAeroSweepError returns the last error string from an async aero sweep, if any.
func (c *Controller) LastAeroSweepError() string {
	if c == nil {
		return ""
	}
	aeroSweepMu.RLock()
	defer aeroSweepMu.RUnlock()
	if sess, ok := aeroSweepSessions[c]; ok {
		return sess.lastSweepErr
	}
	return ""
}

// LastAeroSweepSnapshot returns the most recent RunAeroSweep result for UI/export consumers.
func (c *Controller) LastAeroSweepSnapshot() *geombridge.AeroPolarSweepResult {
	if c == nil {
		return nil
	}
	aeroSweepMu.RLock()
	defer aeroSweepMu.RUnlock()
	if sess, ok := aeroSweepSessions[c]; ok {
		return sess.lastSweep
	}
	return nil
}

// LastCoupledTrimSnapshot returns the most recent RunCoupled1gTrim result for UI/export consumers.
func (c *Controller) LastCoupledTrimSnapshot() *geombridge.CoupledTrimResult {
	if c == nil {
		return nil
	}
	aeroSweepMu.RLock()
	defer aeroSweepMu.RUnlock()
	if sess, ok := aeroSweepSessions[c]; ok {
		return sess.lastTrim
	}
	return nil
}

// RunCoupled1gTrim solves L = W and Cm = 0 simultaneously on the active aircraft model (#94).
func (c *Controller) RunCoupled1gTrim(ctx context.Context, massKg, airspeedMS float64) (*geombridge.CoupledTrimResult, error) {
	if c == nil || c.Store == nil {
		return nil, nil
	}
	m, _ := c.ActiveAircraftForPhysics()
	if m == nil {
		return nil, nil
	}
	p := c.AeroSweepParamsSnapshot()
	if massKg <= 0 {
		for _, it := range m.MassItems {
			if it.MassKg > 0 {
				massKg += it.MassKg
			}
			if it.FuelMassKg > 0 {
				massKg += it.FuelMassKg
			}
		}
		if massKg <= 0 {
			for _, ps := range m.Propulsion {
				cnt := ps.Count
				if cnt <= 0 {
					cnt = 1
				}
				if ps.PropMassKg > 0 {
					massKg += ps.PropMassKg * float64(cnt)
				}
			}
		}
		if massKg <= 0 && m.Ref.SRef > 0 {
			massKg = m.Ref.SRef * 45.0 // fallback wing-loading estimate only when model has zero mass items
		}
	}
	res, err := geombridge.SolveCoupled1gTrim(ctx, m, geombridge.CoupledTrimRequest{
		MassKg:      massKg,
		AltitudeM:   p.AltitudeM,
		AirspeedMS:  airspeedMS,
		Mach:        p.Mach,
		LoadFactorG: 1.0,
		HeightAGL:   p.HeightAGL,
	})
	if err != nil {
		return nil, err
	}
	sess := getAeroSweepSession(c)
	aeroSweepMu.Lock()
	sess.lastTrim = res
	sess.lastTrimErr = ""
	aeroSweepMu.Unlock()
	return res, nil
}

// StartCoupled1gTrimAsync dispatches RunCoupled1gTrim on the background async
// runner so solving L = W and Cm = 0 never blocks the UI thread (#94).
func (c *Controller) StartCoupled1gTrimAsync(massKg, airspeedMS float64) {
	if c == nil {
		return
	}
	c.asyncRunner().Submit(async.TaskSpec{
		ID:       asyncTaskCoupledTrim,
		Label:    "Coupled 1g Trim (L=W, Cm=0)",
		Debounce: 40 * time.Millisecond,
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			_, err := c.RunCoupled1gTrim(ctx, massKg, airspeedMS)
			if err != nil {
				sess := getAeroSweepSession(c)
				aeroSweepMu.Lock()
				sess.lastTrimErr = err.Error()
				aeroSweepMu.Unlock()
			}
			return err
		},
		OnDone: func(_ async.TaskProgress, _ error) {
			c.MarkDirty(DirtyLayout | DirtyCharts)
		},
	})
}

// IsCoupledTrimRunning reports whether an asynchronous coupled 1g trim solve is active.
func (c *Controller) IsCoupledTrimRunning() bool {
	if c == nil {
		return false
	}
	return c.asyncRunner().IsRunning(asyncTaskCoupledTrim)
}

// LastCoupledTrimError returns the last error string from coupled 1g trim, if any.
func (c *Controller) LastCoupledTrimError() string {
	if c == nil {
		return ""
	}
	aeroSweepMu.RLock()
	defer aeroSweepMu.RUnlock()
	if sess, ok := aeroSweepSessions[c]; ok {
		return sess.lastTrimErr
	}
	return ""
}

// RunRocketPolarSweep computes Rocket CN(alpha), CD(M), and X_CP(M) curves
// on the active aircraft model (#99).
func (c *Controller) RunRocketPolarSweep(ctx context.Context) (*geombridge.RocketPolarSweep, error) {
	if c == nil || c.Store == nil {
		return nil, nil
	}
	if ctx != nil && ctx.Err() != nil {
		return nil, ctx.Err()
	}
	m, _ := c.ActiveAircraftForPhysics()
	if m == nil {
		return nil, nil
	}
	p := c.AeroSweepParamsSnapshot()
	alphas := buildAlphaGrid(p.AlphaMinDeg, p.AlphaMaxDeg, p.AlphaStepDeg)
	res, ok := geombridge.EvaluateRocketPolarSweep(m, p.AltitudeM, alphas, nil)
	if !ok || res == nil {
		return nil, nil
	}
	sess := getAeroSweepSession(c)
	aeroSweepMu.Lock()
	sess.lastRocketSweep = res
	sess.lastRocketErr = ""
	aeroSweepMu.Unlock()
	return res, nil
}

// StartRocketPolarSweepAsync dispatches RunRocketPolarSweep off the UI thread (#99).
func (c *Controller) StartRocketPolarSweepAsync() {
	if c == nil {
		return
	}
	c.asyncRunner().Submit(async.TaskSpec{
		ID:       asyncTaskRocketSweep,
		Label:    "Rocket CN(alpha) / CD(M) / X_CP(M) Sweep",
		Debounce: 40 * time.Millisecond,
		Run: func(ctx context.Context, _ async.ProgressReporter) error {
			_, err := c.RunRocketPolarSweep(ctx)
			if err != nil {
				sess := getAeroSweepSession(c)
				aeroSweepMu.Lock()
				sess.lastRocketErr = err.Error()
				aeroSweepMu.Unlock()
			}
			return err
		},
		OnDone: func(_ async.TaskProgress, _ error) {
			c.MarkDirty(DirtyLayout | DirtyCharts)
		},
	})
}

// LastRocketSweepSnapshot returns the latest RocketPolarSweep result (#99).
func (c *Controller) LastRocketSweepSnapshot() *geombridge.RocketPolarSweep {
	if c == nil {
		return nil
	}
	aeroSweepMu.RLock()
	defer aeroSweepMu.RUnlock()
	if sess, ok := aeroSweepSessions[c]; ok {
		if sess.lastRocketSweep != nil {
			return sess.lastRocketSweep
		}
		if sess.lastSweep != nil && sess.lastSweep.RocketSweep != nil {
			return sess.lastSweep.RocketSweep
		}
	}
	return nil
}

// IsRocketSweepRunning reports whether an asynchronous rocket sweep is active.
func (c *Controller) IsRocketSweepRunning() bool {
	if c == nil {
		return false
	}
	return c.asyncRunner().IsRunning(asyncTaskRocketSweep)
}

// RunActiveWingAirfoilLab runs l1.SolvePolar on the active wing's root and tip airfoils (#100).
func (c *Controller) RunActiveWingAirfoilLab(ctx context.Context, wingIdx int) (*geombridge.WingAirfoilLabResult, error) {
	if c == nil || c.Store == nil {
		return nil, nil
	}
	m, _ := c.ActiveAircraftForPhysics()
	if m == nil {
		return nil, nil
	}
	p := c.AeroSweepParamsSnapshot()
	st := atmo.DefaultISA().Sample(p.AltitudeM)
	velMS := math.Max(1.0, p.Mach*st.SpeedOfSound)
	cRef := math.Max(0.1, m.Ref.CRef)
	re := math.Max(5e4, st.Rho*velMS*cRef/math.Max(st.Mu, 1e-9))

	res, err := geombridge.RunActiveWingAirfoilLab(ctx, m, wingIdx, math.Min(0.82, p.Mach), re, buildAlphaGrid(p.AlphaMinDeg, p.AlphaMaxDeg, p.AlphaStepDeg))
	if err != nil {
		return nil, err
	}
	sess := getAeroSweepSession(c)
	aeroSweepMu.Lock()
	sess.lastWingAF = res
	aeroSweepMu.Unlock()
	return res, nil
}
