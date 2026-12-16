package app

import (
	"context"
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/model"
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
	params     AeroSweepParams
	lastSweep  *geombridge.AeroPolarSweepResult
	lastTrim   *geombridge.CoupledTrimResult
	lastWingAF *geombridge.WingAirfoilLabResult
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
	aeroSweepMu.Unlock()
	return res, nil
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
	aeroSweepMu.Unlock()
	return res, nil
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
