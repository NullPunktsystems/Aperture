// Package mass delegates Class I/II aerospace weight estimation, exact
// parallel-axis 3x3 inertia tensor composition, multi-tank fuel burn sequencing,
// landing-gear retraction & asymmetric store jettison, and automated CG Envelope
// generation to Gongjang-core/pkg/mass.
package mass

import (
	"github.com/NullPunktsystems/Aperture/pkg/model"
	coremass "github.com/NullPunktsystems/Gongjang-core/pkg/mass"
)

type (
	AircraftClass      = coremass.VehicleClass
	ClassISizingInput  = coremass.ClassISizingInput
	ClassISizingResult = coremass.ClassISizingResult
	ClassIIInput       = coremass.ClassIIInput
	ClassIIBreakdown   = coremass.ClassIIBreakdown
	MassItem           = coremass.MassItem
	FuelTank           = coremass.FuelTank
	InertiaState       = coremass.InertiaState
	MassModel          = coremass.MassModel
	CGEnvelopePoint    = coremass.CGEnvelopePoint
)

const (
	ClassFighter   = coremass.ClassFighter
	ClassTransport = coremass.ClassTransport
	ClassGA        = coremass.ClassGA
	ClassUAV       = coremass.ClassUAV
)

var (
	SolveClassI     = coremass.SolveClassI
	EstimateClassII = coremass.EstimateClassII
)

// CGEnvelopeReport summarizes forward/aft CG excursion across fuel burn & loading cases.
type CGEnvelopeReport struct {
	Points       []CGEnvelopePoint   `json:"points"`
	FwdLimitMAC  float64             `json:"fwd_limit_mac"`
	AftLimitMAC  float64             `json:"aft_limit_mac"`
	MinCGMAC     float64             `json:"min_cg_mac"`
	MaxCGMAC     float64             `json:"max_cg_mac"`
	WithinLimits bool                `json:"within_limits"`
	Provenance   model.RunProvenance `json:"provenance"`
}

// ComputeCGEnvelope sweeps fuel burn from 100% -> 0% to generate the CG travel curve.
func ComputeCGEnvelope(base *MassModel, fwdLimitMAC, aftLimitMAC float64, steps int) (CGEnvelopeReport, error) {
	rep, err := coremass.ComputeCGEnvelope(base, fwdLimitMAC, aftLimitMAC, steps)
	if err != nil {
		return CGEnvelopeReport{}, err
	}
	return CGEnvelopeReport{
		Points:       rep.Points,
		FwdLimitMAC:  rep.FwdLimitMAC,
		AftLimitMAC:  rep.AftLimitMAC,
		MinCGMAC:     rep.MinCGMAC,
		MaxCGMAC:     rep.MaxCGMAC,
		WithinLimits: rep.WithinLimits,
	}, nil
}
