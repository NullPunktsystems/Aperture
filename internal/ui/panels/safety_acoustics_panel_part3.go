package panels

import (
	"context"
	"fmt"
	"math"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/atmo"
	"github.com/NullPunktsystems/Aperture/pkg/flight"
	"github.com/NullPunktsystems/Aperture/pkg/flight/oei"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

var (
	hqClassLabels = []string{"Class I", "Class II", "Class III", "Class IV"}
	hqPhaseLabels = []string{"Cat A", "Cat B", "Cat C"}
)

// SetHQParams updates the MIL-STD-1797A / CS-23 Aircraft Class and Flight Phase
// Category selector and schedules an async recompute.
func (p *SafetyAcousticsPanel) SetHQParams(class flight.HQAircraftClass, phase flight.HQFlightPhase) {
	if class < flight.ClassI || class > flight.ClassIV {
		class = flight.ClassI
	}
	if phase < flight.PhaseCatA || phase > flight.PhaseCatC {
		phase = flight.PhaseCatB
	}
	p.mu.Lock()
	p.params.HQClass = class
	p.params.HQPhase = phase
	p.mu.Unlock()
	p.TriggerRecomputeAsync()
}

// deriveLiveVLMLateralDerivs computes live VLM lateral-directional stability and
// rudder/aileron control derivatives for the active aircraft, replacing generic
// hardcoded GA assumptions.
func deriveLiveVLMLateralDerivs(
	ctx context.Context,
	m *model.AircraftModel,
	vlm *aero.VLMMesh,
	ctrl *app.Controller,
	mach float64,
) (oei.LateralDerivatives, *l2.Solution) {
	if vlm != nil && len(vlm.Panels) > 0 {
		sol, err := l2.Solve(ctx, vlm, l2.Config{
			Mach:          clampPanelFloat(mach, 0.05, 0.78),
			Alpha:         2.0 * math.Pi / 180.0,
			Beta:          0,
			ComputeDerivs: true,
		})
		if err == nil && sol != nil {
			d := oei.DerivativesFromVLM(sol.Derivs)
			// Prefer live controller CnBeta/ClBeta when VLM had no vertical fin.
			if ctrl != nil {
				if isFiniteF64(ctrl.LiveAero.CnBeta) && ctrl.LiveAero.CnBeta > 0.01 && math.Abs(sol.Derivs.CnBeta) < 1e-4 {
					d.CnBeta = ctrl.LiveAero.CnBeta
				}
				if isFiniteF64(ctrl.LiveAero.ClBeta) && ctrl.LiveAero.ClBeta < -0.005 && math.Abs(sol.Derivs.ClBeta) < 1e-4 {
					d.ClBeta = ctrl.LiveAero.ClBeta
				}
			}
			return d, sol
		}
	}
	return deriveLateralDerivs(ctrl), nil
}

// evaluateLiveHQReport constructs a linearized 4x4 longitudinal + 4x4 lateral
// state-space model from the active aircraft's VLM derivatives and evaluates
// full MIL-STD-1797A / CS-23 flying qualities (CAP, Dutch Roll zeta*wn, pb/2V).
func evaluateLiveHQReport(
	m *model.AircraftModel,
	vlmSol *l2.Solution,
	massKg, sRef, bRef float64,
	params SafetyAcousticsParams,
) *flight.HQReport {
	if massKg <= 0.1 || sRef <= 0.01 || bRef <= 0.1 {
		return nil
	}
	cRef := sRef / math.Max(0.2, bRef)
	if m != nil && m.Ref.CRef > 0.05 {
		cRef = m.Ref.CRef
	}
	vTrim := clampPanelFloat(params.FlightSpeedMPS, 12.0, 260.0)
	rho := atmo.Rho0
	q := 0.5 * rho * vTrim * vTrim
	qS := q * sRef
	g := atmo.G0

	// Extract live VLM stability & control derivatives with physical fallbacks.
	clAlpha := 4.8
	cmAlpha := -0.65
	cmq := -12.0
	cyBeta := -0.38
	clBeta := -0.08
	cnBeta := 0.09
	clp := -0.45
	clr := 0.12
	cnp := -0.04
	cnr := -0.15
	clDeltaA := -0.16
	cnDeltaR := -0.08

	if vlmSol != nil {
		d := vlmSol.Derivs
		if isFiniteF64(d.CLAlpha) && d.CLAlpha > 0.8 {
			clAlpha = d.CLAlpha
		}
		if isFiniteF64(d.CmAlpha) && math.Abs(d.CmAlpha) > 0.01 {
			cmAlpha = d.CmAlpha
		}
		if isFiniteF64(d.Cmq) && d.Cmq < -0.5 {
			cmq = d.Cmq
		}
		if isFiniteF64(d.CYBeta) && math.Abs(d.CYBeta) > 0.01 {
			cyBeta = d.CYBeta
		}
		if isFiniteF64(d.ClBeta) && math.Abs(d.ClBeta) > 0.005 {
			clBeta = d.ClBeta
		}
		if isFiniteF64(d.CnBeta) && d.CnBeta > 0.005 {
			cnBeta = d.CnBeta
		}
		if isFiniteF64(d.Clp) && d.Clp < -0.05 {
			clp = d.Clp
		}
		if isFiniteF64(d.Clr) {
			clr = d.Clr
		}
		if isFiniteF64(d.Cnp) {
			cnp = d.Cnp
		}
		if isFiniteF64(d.Cnr) && d.Cnr < -0.01 {
			cnr = d.Cnr
		}
		if isFiniteF64(d.ClDelta[model.SlotAileron]) && math.Abs(d.ClDelta[model.SlotAileron]) > 1e-4 {
			clDeltaA = d.ClDelta[model.SlotAileron]
		}
		if isFiniteF64(d.CnDelta[model.SlotRudder]) && math.Abs(d.CnDelta[model.SlotRudder]) > 1e-4 {
			cnDeltaR = d.CnDelta[model.SlotRudder]
		}
	}

	// Estimate principal inertias from aircraft scale (gyration radii ~ 0.18*b, 0.22*L, 0.28*b).
	ixx := math.Max(0.1, massKg*math.Pow(0.18*bRef, 2))
	iyy := math.Max(0.1, massKg*math.Pow(0.24*math.Max(cRef*2.5, 0.5*bRef), 2))
	izz := math.Max(0.2, ixx+0.85*iyy)

	// Longitudinal dimensional stability derivatives [u, w, q, theta].
	clTrim := math.Min(1.6, massKg*g/math.Max(1.0, qS))
	cdTrim := 0.030 + clTrim*clTrim/(math.Pi*math.Max(3.0, bRef*bRef/sRef)*0.80)
	xu := -2.0 * qS * cdTrim / (massKg * vTrim)
	xw := qS * (clTrim - 0.15*clAlpha) / (massKg * vTrim)
	zu := -2.0 * qS * clTrim / (massKg * vTrim)
	zw := -qS * (clAlpha + cdTrim) / (massKg * vTrim)
	mw := qS * cRef * cmAlpha / (iyy * vTrim)
	mq := qS * cRef * cRef * cmq / (2.0 * iyy * vTrim)
	mwDot := 0.25 * mq / vTrim

	aLon := math3d.NewDenseMat(4, 4)
	aLon.Set(0, 0, xu)
	aLon.Set(0, 1, xw)
	aLon.Set(0, 3, -g)
	aLon.Set(1, 0, zu)
	aLon.Set(1, 1, zw)
	aLon.Set(1, 2, vTrim)
	aLon.Set(2, 0, mwDot*zu)
	aLon.Set(2, 1, mw+mwDot*zw)
	aLon.Set(2, 2, mq+mwDot*vTrim)
	aLon.Set(3, 2, 1.0)

	// Lateral-directional dimensional derivatives [v, p, r, phi].
	yv := qS * cyBeta / (massKg * vTrim)
	lv := qS * bRef * clBeta / (ixx * vTrim)
	lp := qS * bRef * bRef * clp / (2.0 * ixx * vTrim)
	lr := qS * bRef * bRef * clr / (2.0 * ixx * vTrim)
	nv := qS * bRef * cnBeta / (izz * vTrim)
	np := qS * bRef * bRef * cnp / (2.0 * izz * vTrim)
	nr := qS * bRef * bRef * cnr / (2.0 * izz * vTrim)

	aLat := math3d.NewDenseMat(4, 4)
	aLat.Set(0, 0, yv)
	aLat.Set(0, 2, -vTrim)
	aLat.Set(0, 3, g)
	aLat.Set(1, 0, lv)
	aLat.Set(1, 1, lp)
	aLat.Set(1, 2, lr)
	aLat.Set(2, 0, nv)
	aLat.Set(2, 1, np)
	aLat.Set(2, 2, nr)
	aLat.Set(3, 1, 1.0)

	bLat := math3d.NewDenseMat(4, 2)
	bLat.Set(1, 0, qS*bRef*clDeltaA/ixx)
	bLat.Set(2, 1, qS*bRef*cnDeltaR/izz)

	lm := &flight.LinearModel{ALon: aLon, ALat: aLat, BLat: bLat}
	nOverAlpha := qS * clAlpha / math.Max(1.0, massKg*g)

	rep, err := flight.EvaluateFlyingQualitiesWithOptions(lm, nOverAlpha, flight.HQEvalOptions{
		Class:         params.HQClass,
		Phase:         params.HQPhase,
		AirspeedMS:    vTrim,
		SpanB:         bRef,
		MaxAileronRad: 20.0 * math.Pi / 180.0,
	})
	if err != nil {
		return nil
	}
	return rep
}

func (p *SafetyAcousticsPanel) buildHQRows(th *theme.Theme, params SafetyAcousticsParams, snap SafetyAcousticsSnapshot) []layout.Widget {
	classIdx := int(params.HQClass) - 1
	if classIdx < 0 || classIdx >= len(hqClassLabels) {
		classIdx = 0
	}
	phaseIdx := int(params.HQPhase) - 1
	if phaseIdx < 0 || phaseIdx >= len(hqPhaseLabels) {
		phaseIdx = 1
	}

	rows := []layout.Widget{
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "MIL-STD-1797A / CS-23 Classification", true, nil)
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(4), Bottom: unit.Dp(4), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(
					gtx, th,
					hqClassLabels,
					classIdx,
					p.hqClassClicks[:],
					components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(26)},
					func(idx int) {
						p.SetHQParams(flight.HQAircraftClass(idx+1), params.HQPhase)
					},
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return layout.Inset{Top: unit.Dp(2), Bottom: unit.Dp(6), Left: unit.Dp(8), Right: unit.Dp(8)}.Layout(gtx, func(gtx layout.Context) layout.Dimensions {
				return components.SegmentedControl(
					gtx, th,
					hqPhaseLabels,
					phaseIdx,
					p.hqPhaseClicks[:],
					components.SegmentedOpts{FullWidth: true, HeightDp: unit.Dp(26)},
					func(idx int) {
						p.SetHQParams(params.HQClass, flight.HQFlightPhase(idx+1))
					},
				)
			})
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Flying Qualities Grades", true, nil)
		},
	}

	rep := snap.HQReport
	if rep == nil {
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			return layoutSafetyInfoLine(gtx, th, "Run Solve to evaluate MIL-STD-1797A / CS-23 flying qualities.")
		})
		return rows
	}

	levelLabel := func(lv int) string {
		return fmt.Sprintf("Level %d", lv)
	}
	rows = append(rows,
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Overall Grade", fmt.Sprintf("%s (CH %d) | %s / %s",
				levelLabel(rep.OverallLevel), rep.CooperHarperEst, rep.Class.String(), rep.Phase.String()), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "CAP (wn^2 / n/a)", fmt.Sprintf("%.3f  [%s]", rep.CAP, levelLabel(rep.CAPLevel)), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Roll Power (pb/2V)", fmt.Sprintf("%.4f rad  [%s]", rep.PB2V, levelLabel(rep.RollPowerLevel)), false)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropRowText(gtx, th, "Dutch Roll z*wn", fmt.Sprintf("%.3f rad/s  [%s]", rep.DutchRollZetaOmega, levelLabel(rep.DutchRollLevel)), true)
		},
		func(gtx layout.Context) layout.Dimensions {
			return components.PropCategoryHeader(gtx, th, nil, "Dynamic Eigenmodes", true, nil)
		},
	)

	for idx, mode := range rep.Modes {
		mCopy := mode
		alt := idx%2 == 1
		rows = append(rows, func(gtx layout.Context) layout.Dimensions {
			val := fmt.Sprintf("wn=%.2f  z=%.3f  [%s]", mCopy.OmegaN, mCopy.Zeta, levelLabel(mCopy.Level))
			if mCopy.Name == "RollSubsidence" && mCopy.Real < -1e-6 {
				val = fmt.Sprintf("tau=%.2fs  [%s]", -1.0/mCopy.Real, levelLabel(mCopy.Level))
			} else if mCopy.Name == "Spiral" {
				if mCopy.TimeDoubleS > 0 {
					val = fmt.Sprintf("T2=%.1fs  [%s]", mCopy.TimeDoubleS, levelLabel(mCopy.Level))
				} else {
					val = fmt.Sprintf("T1/2=%.1fs  [%s]", mCopy.TimeHalfS, levelLabel(mCopy.Level))
				}
			}
			return components.PropRowText(gtx, th, mCopy.Name, val, alt)
		})
	}
	return rows
}
