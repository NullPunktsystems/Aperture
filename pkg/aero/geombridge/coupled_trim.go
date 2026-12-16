package geombridge

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highspeed"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

const standardGravity = 9.80665

// CoupledTrimRequest configures a 1g coupled longitudinal trim solve (L = W and Cm = 0 simultaneously).
type CoupledTrimRequest struct {
	MassKg       float64                        `json:"mass_kg"`
	AltitudeM    float64                        `json:"altitude_m"`
	AirspeedMS   float64                        `json:"airspeed_ms"` // If <= 0 and Mach <= 0, solved for optimal L/D trim speed
	Mach         float64                        `json:"mach"`
	LoadFactorG  float64                        `json:"load_factor_g"` // Default 1.0 if <= 0
	HeightAGL    float64                        `json:"height_agl"`
	BaseControls [model.NumControlSlots]float64 `json:"base_controls"`
	ExtraCD0     float64                        `json:"extra_cd0"`
	ExtraCDWave  float64                        `json:"extra_cd_wave"`
}

// CoupledTrimResult holds the converged 1g coupled trim state (L = W, Cm = 0).
type CoupledTrimResult struct {
	AirspeedMS        float64           `json:"airspeed_ms"`
	Mach              float64           `json:"mach"`
	DynamicPressurePa float64           `json:"dynamic_pressure_pa"`
	AlphaDeg          float64           `json:"alpha_deg"`
	ControlDeflDeg    float64           `json:"control_defl_deg"`
	CLTrim            float64           `json:"cl_trim"`
	CLTarget          float64           `json:"cl_target"`
	CDTrim            float64           `json:"cd_trim"`
	CDUntrimmed       float64           `json:"cd_untrimmed"`
	TrimDragDeltaCD   float64           `json:"trim_drag_delta_cd"`
	LiftN             float64           `json:"lift_n"`
	WeightN           float64           `json:"weight_n"`
	LiftResidualN     float64           `json:"lift_residual_n"`
	CmResidual        float64           `json:"cm_residual"`
	RequiredThrustN   float64           `json:"required_thrust_n"`
	LDTrim            float64           `json:"ld_trim"`
	ControlSlot       model.ControlSlot `json:"control_slot"`
	ControlName       string            `json:"control_name"`
	Iterations        int               `json:"iterations"`
	Converged         bool              `json:"converged"`
}

func detectPitchTrimSlots(aeroVLM *aero.VLMMesh) ([]model.ControlSlot, model.ControlSlot, string) {
	hasSlot := make(map[model.ControlSlot]bool)
	if aeroVLM != nil {
		for _, p := range aeroVLM.Panels {
			if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
				hasSlot[model.ControlSlot(p.ControlSlot)] = true
			}
		}
	}
	switch {
	case hasSlot[model.SlotElevator]:
		return []model.ControlSlot{model.SlotElevator}, model.SlotElevator, "Elevator"
	case hasSlot[model.SlotLeftElevon] || hasSlot[model.SlotRightElevon]:
		var slots []model.ControlSlot
		if hasSlot[model.SlotLeftElevon] {
			slots = append(slots, model.SlotLeftElevon)
		}
		if hasSlot[model.SlotRightElevon] {
			slots = append(slots, model.SlotRightElevon)
		}
		return slots, model.SlotLeftElevon, "Elevons"
	case hasSlot[model.SlotAux0] || hasSlot[model.SlotAux1]:
		var slots []model.ControlSlot
		if hasSlot[model.SlotAux0] {
			slots = append(slots, model.SlotAux0)
		}
		if hasSlot[model.SlotAux1] {
			slots = append(slots, model.SlotAux1)
		}
		return slots, model.SlotAux0, "Ruddervators"
	case hasSlot[model.SlotCanard]:
		return []model.ControlSlot{model.SlotCanard}, model.SlotCanard, "Canard"
	default:
		return nil, model.SlotElevator, "None"
	}
}

func finiteFloat(v float64) bool {
	return !math.IsNaN(v) && !math.IsInf(v, 0)
}

// SolveCoupled1gTrim solves L = n*W and Cm = 0 simultaneously for (alpha_trim, delta_pitch_trim)
// and computes trim drag delta (CD_trim - CD_untrimmed) and required level-flight thrust (#94).
func SolveCoupled1gTrim(ctx context.Context, m *model.AircraftModel, req CoupledTrimRequest) (*CoupledTrimResult, error) {
	if m == nil {
		return nil, errors.New("geombridge: nil AircraftModel")
	}
	for _, v := range []float64{req.MassKg, req.AltitudeM, req.AirspeedMS, req.Mach, req.LoadFactorG, req.HeightAGL, req.ExtraCD0, req.ExtraCDWave} {
		if !finiteFloat(v) {
			return nil, errors.New("geombridge: non-finite CoupledTrimRequest parameter")
		}
	}
	if req.MassKg <= 0 {
		return nil, errors.New("geombridge: CoupledTrimRequest requires positive MassKg")
	}
	wings, fuses, err := BuildEvaluatedGeometry(m)
	if err != nil {
		return nil, err
	}
	if len(wings) == 0 {
		return &CoupledTrimResult{}, nil
	}
	l0Cfg := BuildL0Config(m, wings, fuses)
	if l0Cfg.SRef <= 1e-6 {
		return &CoupledTrimResult{}, nil
	}
	gmVLM := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      4,
		NSpanPerSeg: 8,
		CosineChord: true,
		Controls:    EffectiveControls(m),
	})
	aeroVLM := ConvertVLMMesh(m, gmVLM)

	st := atmo.DefaultISA().Sample(req.AltitudeM)
	nG := req.LoadFactorG
	if nG <= 0 {
		nG = 1.0
	}
	weightN := req.MassKg * standardGravity * nG

	velMS := req.AirspeedMS
	mach := req.Mach
	if velMS > 0 {
		mach = velMS / math.Max(st.SpeedOfSound, 1e-3)
	} else if mach > 0 {
		velMS = mach * st.SpeedOfSound
	} else {
		// Solve optimal best-L/D 1g trim speed: CL_opt = sqrt(CD0 / K).
		l0Guess := l0.Compute(l0Cfg, 0.25, st)
		cd0Guess := math.Max(0.010, l0Guess.CD0Total+req.ExtraCD0)
		kGuess := math.Max(0.02, l0Guess.KInduced)
		clOpt := math.Max(0.20, math.Min(1.10, math.Sqrt(cd0Guess/kGuess)))
		velMS = math.Sqrt(2.0 * weightN / (math.Max(st.Rho, 1e-4) * l0Cfg.SRef * clOpt))
		mach = velMS / math.Max(st.SpeedOfSound, 1e-3)
	}
	if !finiteFloat(velMS) || velMS <= 0.5 {
		return nil, errors.New("geombridge: invalid trim airspeed")
	}

	l0Res := l0.Compute(l0Cfg, mach, st)
	cdBase := ComputeCapBaseDrag(fuses, l0Cfg.SRef, mach)
	cd0 := math.Max(0, l0Res.CD0Total+cdBase+req.ExtraCD0)

	mainTC := mainWingThickRatio(wings)
	isAirliner := m.Meta.Classification == "airliner"
	cdWaveExtra := math.Max(0, req.ExtraCDWave)
	if mach >= 1.02 && len(fuses) > 0 {
		if cdwSup := ComputeMultiBodyWaveDrag(fuses, l0Cfg.SRef, mach); cdwSup > 0 {
			u := math.Max(0.0, math.Min(1.0, (mach-1.02)/0.16))
			blend := u * u * (3.0 - 2.0*u)
			cdWaveExtra += blend * cdwSup
		}
	}

	return SolveCoupled1gTrimWithMesh(ctx, aeroVLM, l0Cfg, cd0, cdWaveExtra, mainTC, isAirliner, st, weightN, velMS, mach, req)
}

// SolveCoupled1gTrimWithMesh solves L = W and Cm = 0 simultaneously reusing a prebuilt VLMMesh.
func SolveCoupled1gTrimWithMesh(
	ctx context.Context,
	aeroVLM *aero.VLMMesh,
	l0Cfg l0.Config,
	cd0, cdWaveExtra, mainTC float64,
	isAirliner bool,
	st atmo.AtmoState,
	weightN, velMS, mach float64,
	req CoupledTrimRequest,
) (*CoupledTrimResult, error) {
	if aeroVLM == nil || len(aeroVLM.Panels) == 0 || aeroVLM.Ref.SRef <= 1e-6 {
		return &CoupledTrimResult{}, nil
	}
	sRef := aeroVLM.Ref.SRef
	qDyn := 0.5 * st.Rho * velMS * velMS
	if qDyn <= 1e-6 {
		return nil, errors.New("geombridge: zero dynamic pressure")
	}
	clTarget := weightN / (qDyn * sRef)
	vlmMach := math.Min(0.82, math.Max(0.02, mach))
	slots, primarySlot, slotName := detectPitchTrimSlots(aeroVLM)

	evalPair := func(alphaRad, deltaRad float64, withDerivs bool) (cl, cdi, cm, cdWave float64, sol *l2.Solution, err error) {
		ctrls := req.BaseControls
		for _, s := range slots {
			ctrls[s] = deltaRad
		}
		sol, err = l2.Solve(ctx, aeroVLM, l2.Config{
			Mach:          vlmMach,
			Alpha:         alphaRad,
			Controls:      ctrls,
			HeightAGL:     req.HeightAGL,
			ComputeDerivs: withDerivs,
		})
		if err != nil || sol == nil {
			return 0, 0, 0, 0, nil, err
		}
		cl = sol.CL
		cdi = sol.CDiTrefftz
		cm = sol.Cm
		if mach > 1.02 {
			scale := supersonicCLScale(mach, l0Cfg.AspectRatio, sol.Derivs.CLAlpha)
			cl *= scale
			cdi *= scale * scale
		}
		tr := highspeed.EvaluateTransonic(mach, cl, mainTC, l0Cfg.SweepQuarterC, isAirliner)
		if mach >= 0.65 || tr.CDWave > 0 {
			cdWave = math.Max(tr.CDWave, cdWaveExtra)
			cm += tr.DeltaCmTuck
		} else {
			cdWave = cdWaveExtra
		}
		return cl, cdi, cm, cdWave, sol, nil
	}

	const (
		maxAlpha = 20.0 * math.Pi / 180.0
		minAlpha = -15.0 * math.Pi / 180.0
		maxDefl  = 30.0 * math.Pi / 180.0
		eps      = 1.0 * math.Pi / 180.0
	)

	alpha := 3.0 * math.Pi / 180.0
	delta := 0.0

	// Initial linear Jacobian estimate at (alpha, 0).
	cl0, _, cm0, _, sol0, err := evalPair(alpha, delta, true)
	if err != nil {
		return nil, err
	}
	clA := sol0.Derivs.CLAlpha
	cmA := sol0.Derivs.CmAlpha
	if math.Abs(clA) < 0.2 {
		clA = 4.0
	}
	var clD, cmD float64
	if len(slots) > 0 {
		for _, s := range slots {
			clD += sol0.Derivs.CLDelta[s]
			cmD += sol0.Derivs.CmDelta[s]
		}
	}

	// Solve untrimmed alpha for CL = clTarget at delta = 0 (for trim-drag baseline).
	alphaUntrim := math.Max(minAlpha, math.Min(maxAlpha, alpha+(clTarget-cl0)/clA))
	clU, cdiU, _, cdwU, _, err := evalPair(alphaUntrim, 0, false)
	if err == nil && math.Abs(clU-clTarget) > 1e-3 {
		alphaUntrim = math.Max(minAlpha, math.Min(maxAlpha, alphaUntrim+(clTarget-clU)/clA))
		_, cdiU, _, cdwU, _, _ = evalPair(alphaUntrim, 0, false)
	}
	cdUntrimmed := cd0 + cdiU + cdwU

	// 2x2 coupled Newton-Raphson for F1 = CL - clTarget = 0, F2 = Cm = 0.
	clCur, cdiCur, cmCur, cdwCur := cl0, sol0.CDiTrefftz, cm0, 0.0
	iters := 0
	converged := false
	for iter := 1; iter <= 8; iter++ {
		iters = iter
		f1 := clCur - clTarget
		f2 := cmCur
		if math.Abs(f1) < 1e-4 && (len(slots) == 0 || math.Abs(f2) < 5e-4) {
			converged = true
			break
		}
		if len(slots) == 0 || math.Abs(cmD) < 1e-5 {
			dAlpha := -f1 / clA
			alpha = math.Max(minAlpha, math.Min(maxAlpha, alpha+dAlpha))
		} else {
			det := clA*cmD - clD*cmA
			if math.Abs(det) < 1e-9 {
				// Recompute finite-difference Jacobian if initial derivatives were degenerate.
				clPA, _, cmPA, _, _, e1 := evalPair(alpha+eps, delta, false)
				clPD, _, cmPD, _, _, e2 := evalPair(alpha, delta+eps, false)
				if e1 == nil && e2 == nil {
					clA = (clPA - clCur) / eps
					cmA = (cmPA - cmCur) / eps
					clD = (clPD - clCur) / eps
					cmD = (cmPD - cmCur) / eps
					det = clA*cmD - clD*cmA
				}
			}
			if math.Abs(det) < 1e-9 {
				break
			}
			dAlpha := (-f1*cmD + f2*clD) / det
			dDelta := (-clA*f2 + cmA*f1) / det
			// Damp large steps to stay in linear neighborhood.
			const maxStep = 8.0 * math.Pi / 180.0
			if math.Abs(dAlpha) > maxStep {
				s := maxStep / math.Abs(dAlpha)
				dAlpha *= s
				dDelta *= s
			}
			if math.Abs(dDelta) > maxStep {
				s := maxStep / math.Abs(dDelta)
				dAlpha *= s
				dDelta *= s
			}
			alpha = math.Max(minAlpha, math.Min(maxAlpha, alpha+dAlpha))
			delta = math.Max(-maxDefl, math.Min(maxDefl, delta+dDelta))
		}
		var e error
		clCur, cdiCur, cmCur, cdwCur, _, e = evalPair(alpha, delta, false)
		if e != nil {
			return nil, e
		}
	}
	if math.Abs(clCur-clTarget) < 2e-3 && (len(slots) == 0 || math.Abs(cmCur) < 5e-3) {
		converged = true
	}

	cdTrim := cd0 + cdiCur + cdwCur
	liftN := qDyn * sRef * clCur
	dragN := qDyn * sRef * cdTrim
	ldTrim := 0.0
	if cdTrim > 1e-6 {
		ldTrim = clCur / cdTrim
	}

	return &CoupledTrimResult{
		AirspeedMS:        velMS,
		Mach:              mach,
		DynamicPressurePa: qDyn,
		AlphaDeg:          alpha * 180.0 / math.Pi,
		ControlDeflDeg:    delta * 180.0 / math.Pi,
		CLTrim:            clCur,
		CLTarget:          clTarget,
		CDTrim:            cdTrim,
		CDUntrimmed:       cdUntrimmed,
		TrimDragDeltaCD:   cdTrim - cdUntrimmed,
		LiftN:             liftN,
		WeightN:           weightN,
		LiftResidualN:     liftN - weightN,
		CmResidual:        cmCur,
		RequiredThrustN:   dragN,
		LDTrim:            ldTrim,
		ControlSlot:       primarySlot,
		ControlName:       slotName,
		Iterations:        iters,
		Converged:         converged,
	}, nil
}
