package sustainability

import "testing"

func TestSustainabilityDelegationSmoke(t *testing.T) {
	res, err := EvaluateLCA(LCAInput{
		MTOMKg:          79000,
		EmptyMassKg:     42000,
		CFRPFraction:    0.5,
		FuelBurnKgPerKm: 2.8,
		RGFM2:           120,
		Pathway:         PathwayPtLSAF,
	})
	if err != nil {
		t.Fatalf("EvaluateLCA: %v", err)
	}
	if res.ReductionVsJetAPct < 80 {
		t.Fatalf("expected >80%% reduction for PtL SAF, got %.1f%%", res.ReductionVsJetAPct)
	}
}
