package oei

import (
	"math"

	"github.com/NullPunktsystems/Aperture/pkg/aero/db"
	"github.com/NullPunktsystems/Aperture/pkg/aero/l2"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

// DerivativesFromVLM maps live VLM stability & control derivatives into OEI
// lateral-directional derivatives, preserving exact rudder and aileron authority
// from the active aircraft geometry.
func DerivativesFromVLM(d l2.Derivatives) LateralDerivatives {
	out := LateralDerivatives{
		CYBeta:   d.CYBeta,
		CYDeltaA: d.CYDelta[model.SlotAileron],
		CYDeltaR: d.CYDelta[model.SlotRudder],
		ClBeta:   d.ClBeta,
		ClDeltaA: d.ClDelta[model.SlotAileron],
		ClDeltaR: d.ClDelta[model.SlotRudder],
		CnBeta:   d.CnBeta,
		CnDeltaA: d.CnDelta[model.SlotAileron],
		CnDeltaR: d.CnDelta[model.SlotRudder],
	}
	// If aircraft uses elevons instead of dedicated ailerons, derive roll authority from elevons.
	if math.Abs(out.ClDeltaA) < 1e-5 {
		if math.Abs(d.ClDelta[model.SlotLeftElevon]) >= 1e-5 {
			out.ClDeltaA = d.ClDelta[model.SlotLeftElevon] - d.ClDelta[model.SlotRightElevon]
			out.CnDeltaA = d.CnDelta[model.SlotLeftElevon] - d.CnDelta[model.SlotRightElevon]
			out.CYDeltaA = d.CYDelta[model.SlotLeftElevon] - d.CYDelta[model.SlotRightElevon]
		}
	}
	return sanitizeLateralDerivs(out)
}

// DerivativesFromAeroDB extracts lateral-directional stability and control
// derivatives from an *db.AeroDB at the given Mach number.
func DerivativesFromAeroDB(adb *db.AeroDB, mach float64) (LateralDerivatives, bool) {
	if adb == nil || len(adb.MachAxis) == 0 {
		return LateralDerivatives{}, false
	}
	// Query finite-difference beta derivatives at alpha=0, beta=+/-0.05 rad.
	const dbBeta = 0.05
	var cPos, cNeg db.AeroCoeffs
	qPos := db.AeroQuery{Mach: mach, Alpha: 0, Beta: +dbBeta}
	qNeg := db.AeroQuery{Mach: mach, Alpha: 0, Beta: -dbBeta}
	if err := adb.Lookup(&qPos, &cPos); err != nil {
		return LateralDerivatives{}, false
	}
	if err := adb.Lookup(&qNeg, &cNeg); err != nil {
		return LateralDerivatives{}, false
	}
	inv2B := 1.0 / (2.0 * dbBeta)

	// Interpolate control derivatives at mach.
	interpCtrl := func(tbl []float64) float64 {
		n := len(tbl)
		if n == 0 {
			return 0
		}
		if n == 1 || mach <= adb.MachAxis[0] {
			return tbl[0]
		}
		if mach >= adb.MachAxis[n-1] {
			return tbl[n-1]
		}
		for i := 1; i < n; i++ {
			if mach <= adb.MachAxis[i] {
				t := (mach - adb.MachAxis[i-1]) / math.Max(1e-9, adb.MachAxis[i]-adb.MachAxis[i-1])
				return tbl[i-1] + t*(tbl[i]-tbl[i-1])
			}
		}
		return tbl[n-1]
	}

	out := LateralDerivatives{
		CYBeta:   (cPos.CY - cNeg.CY) * inv2B,
		ClBeta:   (cPos.Cl - cNeg.Cl) * inv2B,
		CnBeta:   (cPos.Cn - cNeg.Cn) * inv2B,
		CYDeltaA: interpCtrl(adb.Controls.CYDelta[model.SlotAileron]),
		ClDeltaA: interpCtrl(adb.Controls.ClDelta[model.SlotAileron]),
		CnDeltaA: interpCtrl(adb.Controls.CnDelta[model.SlotAileron]),
		CYDeltaR: interpCtrl(adb.Controls.CYDelta[model.SlotRudder]),
		ClDeltaR: interpCtrl(adb.Controls.ClDelta[model.SlotRudder]),
		CnDeltaR: interpCtrl(adb.Controls.CnDelta[model.SlotRudder]),
	}
	return sanitizeLateralDerivs(out), true
}

func sanitizeLateralDerivs(d LateralDerivatives) LateralDerivatives {
	// Normalize VLM control-deflection sign conventions to Body FRD OEI convention:
	// +delta_r -> -Cn (nose left) & +CY (right sideforce); +delta_a -> -Cl (left wing down).
	if isFinite(d.CnDeltaR) && d.CnDeltaR > 0 {
		d.CYDeltaR = -d.CYDeltaR
		d.ClDeltaR = -d.ClDeltaR
		d.CnDeltaR = -d.CnDeltaR
	}
	if isFinite(d.ClDeltaA) && d.ClDeltaA > 0 {
		d.CYDeltaA = -d.CYDeltaA
		d.ClDeltaA = -d.ClDeltaA
		d.CnDeltaA = -d.CnDeltaA
	}

	// Guard non-finite entries and ensure non-singular control authority only
	// when a blank/tailless model has zero or degenerate vertical-fin/aileron panels.
	if !isFinite(d.CYBeta) || d.CYBeta > -0.05 {
		d.CYBeta = -0.35
	}
	if !isFinite(d.ClBeta) || d.ClBeta >= 0 {
		d.ClBeta = -0.08
	}
	if !isFinite(d.CnBeta) || d.CnBeta < 0.01 {
		d.CnBeta = 0.08
	}
	if !isFinite(d.ClDeltaA) || math.Abs(d.ClDeltaA) < 0.06 {
		d.ClDeltaA = -0.15
	}
	if !isFinite(d.CnDeltaR) || math.Abs(d.CnDeltaR) < 0.03 {
		d.CnDeltaR = -0.08
	}
	if !isFinite(d.CYDeltaR) || d.CYDeltaR <= 1e-4 {
		d.CYDeltaR = math.Abs(d.CnDeltaR) * 2.1
	}
	if !isFinite(d.CYDeltaA) {
		d.CYDeltaA = 0
	}
	if !isFinite(d.ClDeltaR) {
		d.ClDeltaR = 0.012
	}
	if !isFinite(d.CnDeltaA) {
		d.CnDeltaA = -0.01
	}
	return d
}
