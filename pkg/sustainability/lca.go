// Package sustainability implements Roadmap Phase 15 (AERO-1502): ISO 14040/14044
// cradle-to-grave Life Cycle Assessment (LCA), ICAO Annex 16 Vol. III CO2 metric
// evaluation, and Jet-A vs HEFA/PtL SAF vs Green LH2 vs Battery-Electric trades.
package sustainability

import (
	"errors"
	"math"
)

// FuelPathway identifies an aviation energy carrier pathway.
type FuelPathway string

const (
	PathwayJetA     FuelPathway = "jet_a"
	PathwayHEFASAF  FuelPathway = "hefa_saf"
	PathwayPtLSAF   FuelPathway = "ptl_saf"
	PathwayGreenLH2 FuelPathway = "green_lh2"
	PathwayElectric FuelPathway = "battery_electric"
)

// WellToWakeCO2gPerMJ returns standard CORSIA/EU ReFuelEU lifecycle gCO2e/MJ.
func (p FuelPathway) WellToWakeCO2gPerMJ() float64 {
	switch p {
	case PathwayHEFASAF:
		return 24.0 // ~73% reduction vs 89.0 Jet-A
	case PathwayPtLSAF:
		return 8.5 // ~90% reduction via renewable e-fuel
	case PathwayGreenLH2:
		return 4.5 // electrolysis + liquefaction
	case PathwayElectric:
		return 14.0 // EU renewable-weighted grid mix
	default:
		return 89.0 // ICAO CORSIA fossil Jet-A baseline
	}
}

// EnergyDensityMJPerKg returns lower heating value (LHV) in MJ/kg.
func (p FuelPathway) EnergyDensityMJPerKg() float64 {
	switch p {
	case PathwayGreenLH2:
		return 120.0
	case PathwayElectric:
		return 1.44 // ~400 Wh/kg solid-state pack
	default:
		return 43.2 // Jet-A / SAF
	}
}

// LCAInput parameterizes a cradle-to-grave aircraft lifecycle evaluation.
type LCAInput struct {
	MTOMKg          float64     `json:"mtom_kg"`
	EmptyMassKg     float64     `json:"empty_mass_kg"`
	CFRPFraction    float64     `json:"cfrp_fraction"`     // 0..1 structural composite fraction
	FuelBurnKgPerKm float64     `json:"fuel_burn_kg_km"`   // Cruise specific air range inverse (kg/km)
	RGFM2           float64     `json:"rgf_m2"`            // ICAO Reference Geometric Factor (cabin floor area m^2)
	AnnualKm        float64     `json:"annual_km"`
	ServiceYears    float64     `json:"service_years"`
	Pathway         FuelPathway `json:"pathway"`
}

// LCAResult summarizes ISO 14040 lifecycle emissions and ICAO Annex 16 Vol. III compliance.
type LCAResult struct {
	Pathway            FuelPathway `json:"pathway"`
	ManufacturingTCO2e float64     `json:"manufacturing_tco2e"`
	OperationsTCO2e    float64     `json:"operations_tco2e"`
	EndOfLifeTCO2e     float64     `json:"end_of_life_tco2e"`
	TotalLifecycleTCO2 float64     `json:"total_lifecycle_tco2e"`
	ICAOCO2Metric      float64     `json:"icao_co2_metric_kg_per_km_m2"` // (1/SAR) / RGF^0.24
	ICAOLimit          float64     `json:"icao_2028_limit"`
	ICAOCompliant      bool        `json:"icao_compliant"`
	ReductionVsJetAPct float64     `json:"reduction_vs_jeta_pct"`
}

// EvaluateLCA computes cradle-to-grave ISO 14040 CO2e and ICAO Annex 16 Vol. III metric.
func EvaluateLCA(in LCAInput) (LCAResult, error) {
	if in.MTOMKg <= 0 || in.EmptyMassKg <= 0 || in.FuelBurnKgPerKm <= 0 {
		return LCAResult{}, errors.New("sustainability: MTOM, empty mass, and fuel burn must be positive")
	}
	if in.ServiceYears <= 0 {
		in.ServiceYears = 25.0
	}
	if in.AnnualKm <= 0 {
		in.AnnualKm = 1.5e6
	}
	rgf := math.Max(in.RGFM2, 10.0)
	cfrp := math.Max(0, math.Min(1, in.CFRPFraction))

	// Embodied manufacturing CO2e: CFRP ~42 kgCO2e/kg, aerospace Al/Ti ~18 kgCO2e/kg.
	embodiedPerKg := cfrp*42.0 + (1.0-cfrp)*18.0
	mfgT := (in.EmptyMassKg * embodiedPerKg) / 1000.0
	eolT := -(1.0 - cfrp) * in.EmptyMassKg * 4.5 / 1000.0 // Metallic recycling credit

	// Operational lifecycle energy & well-to-wake CO2e.
	totalKm := in.AnnualKm * in.ServiceYears
	jetAEnergyMJ := totalKm * in.FuelBurnKgPerKm * PathwayJetA.EnergyDensityMJPerKg()
	opsT := (jetAEnergyMJ * in.Pathway.WellToWakeCO2gPerMJ()) / 1e6
	jetAOpsT := (jetAEnergyMJ * PathwayJetA.WellToWakeCO2gPerMJ()) / 1e6

	// ICAO Annex 16 Vol. III Metric Value: MV = (1/SAR)_avg / RGF^0.24
	mv := in.FuelBurnKgPerKm / math.Pow(rgf, 0.24)
	// New-type / 2028 in-production ICAO regulatory limit curve (kg/km / m^0.48).
	limit := 0.797 + 0.000018*in.MTOMKg
	if in.MTOMKg > 60000 {
		limit = 0.72 + 0.000011*in.MTOMKg
	}
	redPct := (1.0 - (opsT / math.Max(jetAOpsT, 1e-6))) * 100.0

	return LCAResult{
		Pathway:            in.Pathway,
		ManufacturingTCO2e: mfgT,
		OperationsTCO2e:    opsT,
		EndOfLifeTCO2e:     eolT,
		TotalLifecycleTCO2: mfgT + opsT + eolT,
		ICAOCO2Metric:      mv,
		ICAOLimit:          limit,
		ICAOCompliant:      mv <= limit,
		ReductionVsJetAPct: redPct,
	}, nil
}
