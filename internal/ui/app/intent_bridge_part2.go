package app

import (
	"context"
	"errors"
	"math"
	"sync"

	"github.com/NullPunktsystems/Aperture/pkg/aero/geombridge"
	flightbridge "github.com/NullPunktsystems/Aperture/pkg/flight/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/mass"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/codemode"
	"github.com/NullPunktsystems/Gongjang-core/pkg/license"
)

func evaluateIntentModelState(ctx context.Context, m *model.AircraftModel, mach, altM, alphaDeg float64, evalStructures bool) [intentStateDim]float64 {
	var st [intentStateDim]float64
	if m == nil {
		return st
	}
	hasGeom := len(m.Geometry.Wings) > 0 || len(m.Geometry.Fuselages) > 0
	if !hasGeom && len(m.MassItems) == 0 && len(m.Propulsion) == 0 {
		return st
	}

	if math.IsNaN(mach) || math.IsInf(mach, 0) || mach <= 0 {
		if m.Ref.SRef > 0 && m.Ref.SRef < 2.0 {
			mach = 0.08
		} else {
			mach = 0.25
		}
	}
	if math.IsNaN(altM) || math.IsInf(altM, 0) || altM <= 0 {
		if m.Ref.SRef > 0 && m.Ref.SRef < 2.0 {
			altM = 300.0
		} else {
			altM = 1500.0
		}
	}
	alphaDeg = clampFinite(alphaDeg, -12.0, 18.0, 2.0)

	// 1. Unified additive mass & CG rollup (zero 1200 kg fallback).
	rollup := mass.BuildUnifiedMassRollup(m, nil, mass.RollupOptions{})
	massKg := intentFiniteOr(rollup.SAWE.TotalMassKg, 0.0)
	cgX := intentFiniteOr(rollup.SAWE.CGCAD.X, 0.0)
	st[intentStateCGOffsetM] = intentFiniteOr(cgX-m.Ref.MRCCAD.X, 0.0)

	// 2. Real VLM + parasitic/induced aerodynamics & longitudinal static margin.
	if len(m.Geometry.Wings) > 0 {
		rep, err := geombridge.EvaluateAircraftAero(ctx, m, geombridge.FlowCondition{
			Mach:      mach,
			AltitudeM: altM,
			AlphaRad:  alphaDeg * math.Pi / 180.0,
		})
		if err == nil && rep != nil {
			st[intentStateCLCruise] = intentFiniteOr(rep.CL, 0.0)
			st[intentStateCDTotal] = intentFiniteOr(rep.CD, 0.0)
			if rep.CD > 1e-6 {
				st[intentStateLDRatio] = intentFiniteOr(rep.CL/rep.CD, 0.0)
			}
			if rep.L2 != nil && math.Abs(rep.L2.Derivs.CLAlpha) > 1e-4 {
				smPct := (-rep.L2.Derivs.CmAlpha / rep.L2.Derivs.CLAlpha) * 100.0
				st[intentStateStaticMarginPct] = intentFiniteOr(smPct, 0.0)
			}
		}
	}

	// 3. Real propulsion cycle thrust & TSFC (zero fake thrust floor).
	lp := computeLiveProp(m, "", nil, mach, altM, 1.0)
	st[intentStateTSFCDry] = intentFiniteOr(lp.TSFCgPerKNs/1000.0, 0.0)
	thrustN := lp.NetThrustKN * 1000.0
	if thrustN <= 0 && len(m.Propulsion) > 0 {
		for _, p := range m.Propulsion {
			if p.MaxThrustN > 0 {
				thrustN += p.MaxThrustN * float64(max(p.Count, 1))
			}
		}
	}
	if massKg > 1e-6 && thrustN > 0 {
		st[intentStateThrustToWeight] = intentFiniteOr(thrustN/(massKg*9.80665), 0.0)
	}

	// 4. Real structural sizing & flutter evaluation when requested.
	if m.Structure.SafetyFactor > 0 {
		st[intentStateSparMarginSF] = intentFiniteOr(m.Structure.SafetyFactor, 0.0)
	}
	if evalStructures && len(m.Geometry.Wings) > 0 {
		if adb, err := flightbridge.BuildAeroDBForModel(m); err == nil && adb != nil {
			if ls, _ := computeLiveStructures(ctx, m, adb, err); ls != nil {
				if !math.IsNaN(ls.Flutter.MarginPct) && !math.IsInf(ls.Flutter.MarginPct, 0) {
					st[intentStateFlutterMargin] = clampFinite(ls.Flutter.MarginPct, 0.0, 100.0, 0.0)
				}
				if !math.IsNaN(ls.Sizing.MinOverallMoS) && !math.IsInf(ls.Sizing.MinOverallMoS, 0) {
					effSF := math.Max(0.0, (1.0+ls.Sizing.MinOverallMoS)*math.Max(1.0, m.Structure.SafetyFactor))
					st[intentStateSparMarginSF] = intentFiniteOr(effSF, st[intentStateSparMarginSF])
				}
			}
		}
	}

	return st
}

type intentSandbox struct {
	mu          sync.Mutex
	model       *model.AircraftModel
	beforeModel *model.AircraftModel
	state       []float64
	beforeState [intentStateDim]float64
	mach        float64
	altM        float64
	alphaDeg    float64
}

type sandboxSnapshot struct {
	model    *model.AircraftModel
	state    [intentStateDim]float64
	mach     float64
	altM     float64
	alphaDeg float64
}

func newIntentSandbox(m *model.AircraftModel, baseState []float64) *intentSandbox {
	st := make([]float64, intentStateDim)
	copy(st, baseState)
	sb := &intentSandbox{model: m, state: st, alphaDeg: 2.0}
	copy(sb.beforeState[:], baseState)
	return sb
}

func (s *intentSandbox) reset(work, before *model.AircraftModel, baseState []float64, mach, altM float64) {
	s.mu.Lock()
	s.model = work
	s.beforeModel = before
	s.mach = mach
	s.altM = altM
	s.alphaDeg = 2.0
	if len(s.state) != intentStateDim {
		s.state = make([]float64, intentStateDim)
	}
	copy(s.state, baseState)
	copy(s.beforeState[:], baseState)
	s.mu.Unlock()
}

func (s *intentSandbox) detachModel() *model.AircraftModel {
	s.mu.Lock()
	m := s.model
	s.model = nil
	s.beforeModel = nil
	s.mu.Unlock()
	return m
}

func (s *intentSandbox) activeModelLocked() *model.AircraftModel {
	if s.model != nil {
		return s.model
	}
	return s.beforeModel
}

func (s *intentSandbox) ensureWorkModelLocked() (*model.AircraftModel, error) {
	if s.model != nil {
		return s.model, nil
	}
	if s.beforeModel == nil {
		return nil, nil
	}
	cp, err := s.beforeModel.Clone()
	if err != nil {
		return nil, err
	}
	s.model = cp
	return cp, nil
}

func (s *intentSandbox) recomputeStateLocked(ctx context.Context, evalStructures bool) {
	active := s.activeModelLocked()
	if s.model != nil {
		_ = s.model.Finalize()
	}
	st := evaluateIntentModelState(ctx, active, s.mach, s.altM, s.alphaDeg, evalStructures)
	if len(s.state) != intentStateDim {
		s.state = make([]float64, intentStateDim)
	}
	copy(s.state, st[:])
}

func (s *intentSandbox) observe(_ context.Context, _ *codemode.Registry, _ codemode.CallOptions) ([]float64, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]float64, len(s.state))
	copy(out, s.state)
	return out, nil
}

func (s *intentSandbox) Capture(_ context.Context) (any, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.beforeModel != nil {
		return sandboxSnapshot{model: s.beforeModel, state: s.beforeState, mach: s.mach, altM: s.altM, alphaDeg: s.alphaDeg}, nil
	}
	if s.model == nil {
		var st [intentStateDim]float64
		copy(st[:], s.state)
		return sandboxSnapshot{model: nil, state: st, mach: s.mach, altM: s.altM, alphaDeg: s.alphaDeg}, nil
	}
	cp, err := s.model.Clone()
	if err != nil {
		return nil, err
	}
	var st [intentStateDim]float64
	copy(st[:], s.state)
	return sandboxSnapshot{model: cp, state: st, mach: s.mach, altM: s.altM, alphaDeg: s.alphaDeg}, nil
}

func (s *intentSandbox) Restore(_ context.Context, raw any) error {
	snap, ok := raw.(sandboxSnapshot)
	if !ok {
		return errors.New("intent sandbox: invalid snapshot type")
	}
	var cp *model.AircraftModel
	if snap.model != nil {
		var err error
		cp, err = snap.model.Clone()
		if err != nil {
			return err
		}
	}
	s.mu.Lock()
	s.model = cp
	s.mach = snap.mach
	s.altM = snap.altM
	s.alphaDeg = snap.alphaDeg
	if len(s.state) != intentStateDim {
		s.state = make([]float64, intentStateDim)
	}
	copy(s.state, snap.state[:])
	s.mu.Unlock()
	return nil
}

func (s *intentSandbox) buildRegistry() (*codemode.Registry, error) {
	reg := codemode.NewRegistry()

	type emptyIn struct{}
	type vlmIn struct {
		Mach     float64 `json:"mach"`
		AlphaDeg float64 `json:"alpha_deg"`
	}
	type wingPlanformIn struct {
		AspectRatioDelta float64 `json:"aspect_ratio_delta"`
		SweepDeltaDeg    float64 `json:"sweep_delta_deg"`
		TaperDelta       float64 `json:"taper_delta"`
	}
	type tailStabIn struct {
		CGShiftM        float64 `json:"cg_shift_m"`
		TailVolumeDelta float64 `json:"tail_volume_delta"`
	}
	type propSizeIn struct {
		BypassRatioDelta float64 `json:"bypass_ratio_delta"`
		OPRDelta         float64 `json:"opr_delta"`
		ThrottleTrim     float64 `json:"throttle_trim"`
	}
	type sparResizeIn struct {
		SparCapDeltaMM  float64 `json:"spar_cap_delta_mm"`
		RibPitchDeltaMM float64 `json:"rib_pitch_delta_mm"`
	}
	type bayRepackIn struct {
		AvionicsShiftM      float64 `json:"avionics_shift_m"`
		CoolingFlowDeltaPct float64 `json:"cooling_flow_delta_pct"`
	}
	type okOut struct {
		OK bool `json:"ok"`
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "aircraft.inspect", Category: "aperture", Summary: "Inspect aircraft telemetry", ReadOnly: true,
	}, func(ctx context.Context, _ emptyIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.recomputeStateLocked(ctx, false)
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "aero.vlm_run", Category: "aperture", Summary: "Evaluate VLM aerodynamics", ReadOnly: true,
	}, func(ctx context.Context, in vlmIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if in.Mach > 0 && !math.IsNaN(in.Mach) && !math.IsInf(in.Mach, 0) {
			s.mach = clampFinite(in.Mach, 0.02, 3.0, s.mach)
		}
		s.alphaDeg = clampFinite(in.AlphaDeg, -6, 14, 2.0)
		s.recomputeStateLocked(ctx, false)
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "wing.adjust_planform", Category: "aperture", Summary: "Adjust main wing planform", GateFeature: string(license.FeatureNeural),
	}, func(ctx context.Context, in wingPlanformIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		m, err := s.ensureWorkModelLocked()
		if err != nil {
			return okOut{OK: false}, err
		}
		if m == nil {
			return okOut{OK: false}, nil
		}
		arDelta := clampFinite(in.AspectRatioDelta, -2.5, 2.5, 0)
		sweepDelta := clampFinite(in.SweepDeltaDeg, -12, 12, 0)
		taperDelta := clampFinite(in.TaperDelta, -0.25, 0.25, 0)

		scaleSpan := 1.0 + 0.06*arDelta
		for i := range s.model.Geometry.Wings {
			w := &s.model.Geometry.Wings[i]
			if w.Role != "main_wing" && i != 0 {
				continue
			}
			for j := range w.Sections {
				if j > 0 {
					w.Sections[j].SpanY = clampFinite(w.Sections[j].SpanY*scaleSpan, 0.1, 60.0, w.Sections[j].SpanY)
				}
				w.Sections[j].SweepRad = clampFinite(w.Sections[j].SweepRad+sweepDelta*math.Pi/180.0, -0.5, 1.15, w.Sections[j].SweepRad)
				if j == len(w.Sections)-1 && len(w.Sections) > 1 {
					w.Sections[j].Chord = clampFinite(w.Sections[j].Chord*(1.0+taperDelta), 0.05, 20.0, w.Sections[j].Chord)
				}
			}
			break
		}
		if s.model.Ref.BRef > 0 {
			s.model.Ref.BRef = clampFinite(s.model.Ref.BRef*scaleSpan, 0.2, 120.0, s.model.Ref.BRef)
		}
		s.recomputeStateLocked(ctx, false)
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "tail.adjust_stability", Category: "aperture", Summary: "Adjust tail volume and CG stability margin", GateFeature: string(license.FeatureNeural),
	}, func(ctx context.Context, in tailStabIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		m, err := s.ensureWorkModelLocked()
		if err != nil {
			return okOut{OK: false}, err
		}
		if m == nil {
			return okOut{OK: false}, nil
		}
		cgShift := clampFinite(in.CGShiftM, -0.6, 0.6, 0)
		tvDelta := clampFinite(in.TailVolumeDelta, -0.25, 0.25, 0)
		s.model.Ref.MRCCAD.X += cgShift
		for i := range s.model.Geometry.Wings {
			w := &s.model.Geometry.Wings[i]
			if w.Role == "hstab" || w.Role == "vtail" {
				for j := range w.Sections {
					w.Sections[j].Chord = clampFinite(w.Sections[j].Chord*(1.0+0.35*tvDelta), 0.04, 10.0, w.Sections[j].Chord)
				}
			}
		}
		s.recomputeStateLocked(ctx, false)
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "propulsion.size_engine", Category: "aperture", Summary: "Size propulsion cycle parameters", GateFeature: string(license.FeatureNeural),
	}, func(ctx context.Context, in propSizeIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		m, err := s.ensureWorkModelLocked()
		if err != nil {
			return okOut{OK: false}, err
		}
		if m == nil {
			return okOut{OK: false}, nil
		}
		bprDelta := clampFinite(in.BypassRatioDelta, -1.5, 2.0, 0)
		oprDelta := clampFinite(in.OPRDelta, -6.0, 8.0, 0)
		thrTrim := clampFinite(in.ThrottleTrim, -0.2, 0.25, 0)
		for i := range s.model.Propulsion {
			p := &s.model.Propulsion[i]
			p.BypassRatio = clampFinite(p.BypassRatio+bprDelta, 0.0, 14.0, p.BypassRatio)
			p.OPR = clampFinite(p.OPR+oprDelta, 1.5, 60.0, p.OPR)
			if p.MaxThrustN > 0 {
				p.MaxThrustN = clampFinite(p.MaxThrustN*(1.0+thrTrim), 0.1, 2e6, p.MaxThrustN)
			}
		}
		s.recomputeStateLocked(ctx, false)
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "structures.resize_spar", Category: "aperture", Summary: "Resize wing spar cap and safety factor", GateFeature: string(license.FeatureNeural),
	}, func(ctx context.Context, in sparResizeIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		m, err := s.ensureWorkModelLocked()
		if err != nil {
			return okOut{OK: false}, err
		}
		if m == nil {
			return okOut{OK: false}, nil
		}
		capDelta := clampFinite(in.SparCapDeltaMM, -2.0, 4.0, 0)
		for i := range s.model.Geometry.Wings {
			w := &s.model.Geometry.Wings[i]
			if w.Role == "main_wing" || i == 0 {
				cur := w.EffectiveSkinThicknessMM()
				if cur <= 0 {
					cur = 2.0
				}
				w.SetSkinThicknessMM(clampFinite(cur+0.25*capDelta, 0.4, 18.0, cur))
				break
			}
		}
		if s.model.Structure.SafetyFactor <= 0 {
			s.model.Structure.SafetyFactor = 1.5
		}
		s.model.Structure.SafetyFactor = clampFinite(s.model.Structure.SafetyFactor+0.08*capDelta, 1.15, 3.0, 1.5)
		s.recomputeStateLocked(ctx, true)
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	if err := codemode.RegisterTyped(reg, codemode.ToolMeta{
		Name: "bay.repack_cg", Category: "aperture", Summary: "Repack avionics bay CG", GateFeature: string(license.FeatureNeural),
	}, func(ctx context.Context, in bayRepackIn) (okOut, error) {
		s.mu.Lock()
		defer s.mu.Unlock()
		m, err := s.ensureWorkModelLocked()
		if err != nil {
			return okOut{OK: false}, err
		}
		if m == nil {
			return okOut{OK: false}, nil
		}
		shift := clampFinite(in.AvionicsShiftM, -0.5, 0.5, 0)
		if len(s.model.MassItems) > 0 {
			s.model.MassItems[0].CGCAD.X += shift
		}
		s.recomputeStateLocked(ctx, false)
		return okOut{OK: true}, nil
	}); err != nil {
		return nil, err
	}

	return reg, nil
}
