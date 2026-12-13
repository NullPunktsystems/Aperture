package geombridge

import (
	"context"
	"errors"
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l0"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// StaticTrimResult holds the static longitudinal Cm(alpha, delta) = 0 trim point.
type StaticTrimResult struct {
	AlphaDeg       float64           `json:"alpha_deg"`
	ControlDeflDeg float64           `json:"control_defl_deg"`
	CLTrim         float64           `json:"cl_trim"`
	CDTrim         float64           `json:"cd_trim"`
	CmResidual     float64           `json:"cm_residual"`
	Converged      bool              `json:"converged"`
	ControlSlot    model.ControlSlot `json:"control_slot"`
	ControlName    string            `json:"control_name"`
}

// SolveStaticTrim finds the static longitudinal pitch-control deflection (elevator,
// paired elevons, or canard) such that Cm(alpha, delta) = 0 at the requested FlowCondition.
func SolveStaticTrim(ctx context.Context, m *model.AircraftModel, flow FlowCondition) (*StaticTrimResult, error) {
	if m == nil {
		return nil, errors.New("geombridge: nil AircraftModel")
	}
	wings, fuses, err := BuildEvaluatedGeometry(m)
	if err != nil {
		return nil, err
	}
	if len(wings) == 0 {
		return &StaticTrimResult{}, nil
	}
	st := atmo.DefaultISA().Sample(flow.AltitudeM)
	l0Cfg := BuildL0Config(m, wings, fuses)
	if l0Cfg.SRef <= 1e-6 {
		return &StaticTrimResult{}, nil
	}
	l0Res := l0.Compute(l0Cfg, flow.Mach, st)
	gmVLM := mesh.BuildVLMMesh(wings, mesh.VLMConfig{
		NChord:      4,
		NSpanPerSeg: 8,
		CosineChord: true,
		Controls:    EffectiveControls(m),
	})
	aeroVLM := ConvertVLMMesh(m, gmVLM)
	return SolveStaticTrimWithMesh(ctx, aeroVLM, l0Res.CD0Total, flow)
}

// SolveStaticTrimWithMesh solves Cm(alpha, delta) = 0 reusing a prebuilt aero.VLMMesh.
func SolveStaticTrimWithMesh(ctx context.Context, aeroVLM *aero.VLMMesh, cd0 float64, flow FlowCondition) (*StaticTrimResult, error) {
	if aeroVLM == nil || len(aeroVLM.Panels) == 0 {
		return &StaticTrimResult{}, nil
	}
	hasSlot := make(map[model.ControlSlot]bool)
	for _, p := range aeroVLM.Panels {
		if p.ControlSlot >= 0 && p.ControlSlot < model.NumControlSlots {
			hasSlot[model.ControlSlot(p.ControlSlot)] = true
		}
	}

	var slots []model.ControlSlot
	primarySlot := model.SlotElevator
	slotName := "None"
	switch {
	case hasSlot[model.SlotElevator]:
		slots = []model.ControlSlot{model.SlotElevator}
		primarySlot = model.SlotElevator
		slotName = "Elevator"
	case hasSlot[model.SlotLeftElevon] || hasSlot[model.SlotRightElevon]:
		if hasSlot[model.SlotLeftElevon] {
			slots = append(slots, model.SlotLeftElevon)
		}
		if hasSlot[model.SlotRightElevon] {
			slots = append(slots, model.SlotRightElevon)
		}
		primarySlot = model.SlotLeftElevon
		slotName = "Elevons"
	case hasSlot[model.SlotCanard]:
		slots = []model.ControlSlot{model.SlotCanard}
		primarySlot = model.SlotCanard
		slotName = "Canard"
	}

	alphaRad := flow.AlphaRad
	if alphaRad == 0 {
		alphaRad = 4.0 * math.Pi / 180.0
	}
	vlmMach := math.Min(0.82, math.Max(0.02, flow.Mach))

	evalAt := func(deltaRad float64) (*l2.Solution, error) {
		ctrls := flow.Controls
		for _, s := range slots {
			ctrls[s] = deltaRad
		}
		return l2.Solve(ctx, aeroVLM, l2.Config{
			Mach:          vlmMach,
			Alpha:         alphaRad,
			Beta:          flow.BetaRad,
			Controls:      ctrls,
			HeightAGL:     flow.HeightAGL,
			ComputeDerivs: false,
		})
	}

	sol0, err := evalAt(0)
	if err != nil || sol0 == nil {
		return nil, err
	}
	if len(slots) == 0 {
		return &StaticTrimResult{
			AlphaDeg:       alphaRad * 180.0 / math.Pi,
			ControlDeflDeg: 0,
			CLTrim:         sol0.CL,
			CDTrim:         cd0 + sol0.CDiTrefftz,
			CmResidual:     sol0.Cm,
			Converged:      math.Abs(sol0.Cm) < 1e-3,
			ControlSlot:    primarySlot,
			ControlName:    slotName,
		}, nil
	}

	// Linearized VLM is nearly affine in delta; 3 damped Newton steps converge to <1e-5.
	const maxDefl = 30.0 * math.Pi / 180.0
	const eps = 1.0 * math.Pi / 180.0
	solEps, err := evalAt(eps)
	if err != nil || solEps == nil {
		return nil, err
	}
	cmDelta := (solEps.Cm - sol0.Cm) / eps
	if math.Abs(cmDelta) < 1e-5 {
		return &StaticTrimResult{
			AlphaDeg:       alphaRad * 180.0 / math.Pi,
			ControlDeflDeg: 0,
			CLTrim:         sol0.CL,
			CDTrim:         cd0 + sol0.CDiTrefftz,
			CmResidual:     sol0.Cm,
			Converged:      false,
			ControlSlot:    primarySlot,
			ControlName:    slotName,
		}, nil
	}

	delta := math.Max(-maxDefl, math.Min(maxDefl, -sol0.Cm/cmDelta))
	sol := sol0
	for iter := 0; iter < 3; iter++ {
		s, err := evalAt(delta)
		if err != nil || s == nil {
			break
		}
		sol = s
		if math.Abs(sol.Cm) < 1e-4 {
			break
		}
		delta = math.Max(-maxDefl, math.Min(maxDefl, delta-sol.Cm/cmDelta))
	}

	return &StaticTrimResult{
		AlphaDeg:       alphaRad * 180.0 / math.Pi,
		ControlDeflDeg: delta * 180.0 / math.Pi,
		CLTrim:         sol.CL,
		CDTrim:         cd0 + sol.CDiTrefftz,
		CmResidual:     sol.Cm,
		Converged:      math.Abs(sol.Cm) < 5e-3,
		ControlSlot:    primarySlot,
		ControlName:    slotName,
	}, nil
}
