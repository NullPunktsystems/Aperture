package thermal

import (
	"math"
	"testing"
)

func TestMach22At15kmMaterialScreening(t *testing.T) {
	// Concorde / F-15 M=2.2 @ 15 km cruise:
	// T_inf = 216.65 K, T0 = 426.4 K, turbulent recovery T_r ~ 404.6 K.
	// Radiative equilibrium skin temp ~ 390..425 K depending on zone.
	// Al 7075-T6 (limit 420 K) must flag CAUTION or FAIL, while Ti-6Al-4V (750 K) passes cleanly!
	fc := FlightCondition{Mach: 2.2, AltitudeM: 15000.0}
	zones := DefaultAirframeZones(MatAl7075T6)

	for _, z := range zones {
		res, err := SolveEquilibrium(z, fc)
		if err != nil {
			t.Fatalf("SolveEquilibrium(%s) failed: %v", z.Name, err)
		}
		if res.TEquilibriumK < 360.0 || res.TEquilibriumK > 435.0 {
			t.Errorf("%s: expected T_eq in [360, 435] K at M=2.2/15km, got %.2f K", z.Name, res.TEquilibriumK)
		}
		// Verify radiative-convective energy balance residual is negligible.
		eps := z.Material.Emissivity
		qConv := res.ConvectiveHC * (res.TRecoveryK - res.TEquilibriumK)
		qRad := eps * StefanBoltzmann * (math.Pow(res.TEquilibriumK, 4) - math.Pow(res.TInfK, 4))
		if math.Abs(qConv-qRad) > 1.0 {
			t.Errorf("%s: energy balance mismatch: qConv=%.2f vs qRad=%.2f W/m^2", z.Name, qConv, qRad)
		}

		// Find Al 7075-T6 and Ti-6Al-4V in catalog.
		var alAssess, tiAssess MaterialAssessment
		for _, m := range res.MaterialCatalog {
			switch m.MaterialName {
			case MatAl7075T6.Name:
				alAssess = m
			case MatTi6Al4V.Name:
				tiAssess = m
			}
		}
		if alAssess.Status == StatusPass {
			t.Errorf("%s: expected Al 7075-T6 to flag CAUTION or FAIL at T_eq=%.1f K, got PASS (margin=%.1f K, MoS=%.2f)",
				z.Name, res.TEquilibriumK, alAssess.TempMarginK, alAssess.MoSTemp)
		}
		if tiAssess.Status != StatusPass {
			t.Errorf("%s: expected Ti-6Al-4V to PASS at T_eq=%.1f K, got %s", z.Name, res.TEquilibriumK, tiAssess.Status)
		}
	}
}

func TestHighMachMaterialLadder(t *testing.T) {
	// Mach 3.2 @ 20 km (SR-71 regime): T0 ~ 660 K, wing skin ~ 570-610 K ->
	// Al 7075-T6 & CFRP FAIL, Ti-6Al-4V & Inconel 718 & C/SiC CMC PASS.
	fc := FlightCondition{Mach: 3.2, AltitudeM: 20000.0}
	wing := ZoneSpec{
		Kind: ZoneWingSkin, Name: "Mach 3.2 Wing Skin",
		CharLengthM: 2.0, SkinThickM: 0.0025, Regime: RegimeTurbulent, RestraintFrac: 0.4,
		Material: MatTi6Al4V,
	}
	res, err := SolveEquilibrium(wing, fc)
	if err != nil {
		t.Fatalf("SolveEquilibrium failed: %v", err)
	}
	if res.TEquilibriumK < 520.0 || res.TEquilibriumK > 660.0 {
		t.Errorf("expected SR-71 wing skin T_eq in [520, 660] K, got %.1f K", res.TEquilibriumK)
	}
	byName := make(map[string]MaterialAssessment)
	for _, m := range res.MaterialCatalog {
		byName[m.MaterialName] = m
	}
	if byName[MatAl7075T6.Name].Status != StatusFail {
		t.Errorf("expected Al 7075-T6 FAIL at Mach 3.2, got %s", byName[MatAl7075T6.Name].Status)
	}
	if byName[MatCFRPIM7.Name].Status != StatusFail {
		t.Errorf("expected CFRP IM7/8552 FAIL at Mach 3.2, got %s", byName[MatCFRPIM7.Name].Status)
	}
	if byName[MatTi6Al4V.Name].Status != StatusPass {
		t.Errorf("expected Ti-6Al-4V PASS at Mach 3.2, got %s", byName[MatTi6Al4V.Name].Status)
	}
	if byName[MatInconel718.Name].Status != StatusPass {
		t.Errorf("expected Inconel 718 PASS at Mach 3.2, got %s", byName[MatInconel718.Name].Status)
	}
	if byName[MatCSiCCMC.Name].Status != StatusPass {
		t.Errorf("expected C/SiC CMC PASS at Mach 3.2, got %s", byName[MatCSiCCMC.Name].Status)
	}
}

func TestTransientSoakConvergesToEquilibrium(t *testing.T) {
	wing := ZoneSpec{
		Kind: ZoneWingSkin, Name: "Ti Wing Skin",
		CharLengthM: 1.5, SkinThickM: 0.002, Regime: RegimeTurbulent, RestraintFrac: 0.5,
		Material: MatTi6Al4V,
	}
	fc := FlightCondition{Mach: 2.2, AltitudeM: 15000.0}
	eq, err := SolveEquilibrium(wing, fc)
	if err != nil {
		t.Fatalf("SolveEquilibrium failed: %v", err)
	}

	// Hold M=2.2 @ 15 km for 600 s so skin soaks to steady equilibrium, then decelerate to M=0.8.
	profile := []MissionPoint{
		{TimeSec: 0, Mach: 0.8, AltitudeM: 15000},
		{TimeSec: 60, Mach: 2.2, AltitudeM: 15000},
		{TimeSec: 660, Mach: 2.2, AltitudeM: 15000},
		{TimeSec: 720, Mach: 0.8, AltitudeM: 15000},
		{TimeSec: 900, Mach: 0.8, AltitudeM: 15000},
	}
	tr, err := SolveTransientSoak(wing, profile, 230.0, 2.0)
	if err != nil {
		t.Fatalf("SolveTransientSoak failed: %v", err)
	}
	// Peak temperature after 600s soak should closely approach radiative equilibrium T_eq.
	if math.Abs(tr.PeakSkinTempK-eq.TEquilibriumK) > 3.0 {
		t.Errorf("transient soak peak %.2f K did not converge to steady T_eq %.2f K", tr.PeakSkinTempK, eq.TEquilibriumK)
	}
	// After decelerating to M=0.8, skin must cool below peak.
	finalT := tr.Samples[len(tr.Samples)-1].SkinTempK
	if finalT >= tr.PeakSkinTempK-20.0 {
		t.Errorf("expected skin cooling during deceleration: final=%.1f K vs peak=%.1f K", finalT, tr.PeakSkinTempK)
	}
	// Verify thermal stress formula sigma_th = k_r * E * alpha * |dT|.
	expectedStress := 0.5 * MatTi6Al4V.EModPa * MatTi6Al4V.AlphaCTE * math.Abs(tr.PeakSkinTempK-RefAmbientK)
	if math.Abs(tr.PeakStressPa-expectedStress) > 1e3 {
		t.Errorf("thermal stress mismatch: got %.1f Pa vs expected %.1f Pa", tr.PeakStressPa, expectedStress)
	}
}
