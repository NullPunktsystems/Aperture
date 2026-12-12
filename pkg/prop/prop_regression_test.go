package prop

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestPropNilGuardsNaNInvarianceAndThermoContinuity(t *testing.T) {
	// 1. Thermo 1000 K band switch C0 continuity with precomputed constants.
	for _, f := range []float64{0, 0.025, 0.068} {
		hLo := GasEnthalpy(999.999999, f, FuelJetA)
		hHi := GasEnthalpy(1000.000001, f, FuelJetA)
		if math.Abs(hHi-hLo) > 0.05 || math.IsNaN(hHi) {
			t.Fatalf("f=%g enthalpy jump across 1000 K: %g vs %g", f, hLo, hHi)
		}
		sLo := GasEntropy0(999.999999, f, FuelJetA)
		sHi := GasEntropy0(1000.000001, f, FuelJetA)
		if math.Abs(sHi-sLo) > 1e-3 || math.IsNaN(sHi) {
			t.Fatalf("f=%g entropy jump across 1000 K: %g vs %g", f, sLo, sHi)
		}
	}

	// Corrupt FuelSpec fields must not produce NaN gas properties.
	badFuel := FuelSpec{FSt: math.NaN(), RProd: math.NaN(), LHV: math.NaN()}
	if math.IsNaN(GasEnthalpy(1200, 0.03, badFuel)) || math.IsNaN(GasEntropy0(1200, 0.03, badFuel)) {
		t.Fatal("corrupt FuelSpec leaked NaN from GasEnthalpy/GasEntropy0")
	}

	// 2. GenerateEngineDeck with nil context + Reset/Clone nil guards.
	cfg := CycleConfig{
		Name:              "Test-TF",
		Arch:              ArchMixedTurbofanAB,
		DesignMassFlowKgS: 80.0,
		BPR:               0.4,
		FPR:               3.5,
		OPR:               25.0,
		Tt4MaxK:           1800.0,
		EtaFan:            math.NaN(), // Exercises defaultIfZero NaN guard
		Fuel:              badFuel,
	}
	grid := DeckGrid{
		Machs: []float64{0.0, 0.8},
		AltsM: []float64{0.0, 6000.0},
		PLAs:  []float64{0.2, 1.0},
	}
	// Passing nil context intentionally via typed variable to verify zero nil-channel panic.
	deck, err := GenerateEngineDeck(nil, cfg, grid) //nolint:staticcheck
	if err != nil {
		t.Fatalf("GenerateEngineDeck(nil ctx): %v", err)
	}
	if err := deck.Reset(nil); err == nil {
		t.Fatal("expected Reset(nil) to return error")
	}
	if err := deck.Reset(&PropQuery{PLA: math.NaN()}); err == nil {
		t.Fatal("expected Reset(NaN PLA) to return error")
	}
	var nilDeck *EngineDeck
	if nilDeck.Clone() != nil {
		t.Fatal("expected (*EngineDeck)(nil).Clone() == nil")
	}

	badGrid := DeckGrid{Machs: []float64{0, math.NaN()}, AltsM: []float64{0, 1000}, PLAs: []float64{0, 1}}
	if _, err := GenerateEngineDeck(nil, cfg, badGrid); err == nil { //nolint:staticcheck
		t.Fatal("expected GenerateEngineDeck to reject NaN grid axis")
	}

	// Verify 0 allocs/op on EngineDeck.Evaluate hot path.
	pq := PropQuery{Mach: 0.5, AltGeom: 3000, PLA: 0.8, Dt: 0.01, Atmo: AtmoSample{T: 268, P: 70000, Rho: 0.9, SpeedOfSound: 328}}
	var ps PropState
	allocs := testing.AllocsPerRun(500, func() {
		_ = deck.Evaluate(&pq, &ps)
	})
	if allocs != 0 {
		t.Fatalf("EngineDeck.Evaluate allocated %.1f times/op, want 0", allocs)
	}

	// 3. MIL5008BRecovery and ComputeThrustVectorForceMoment NaN/negative-limit guards.
	if r := MIL5008BRecovery(math.NaN()); r != 1.0 {
		t.Fatalf("MIL5008BRecovery(NaN) = %v, want 1.0", r)
	}
	if r := MIL5008BRecovery(math.Inf(1)); r != 0.0 {
		t.Fatalf("MIL5008BRecovery(+Inf) = %v, want 0.0", r)
	}
	fb, mb := ComputeThrustVectorForceMoment(
		NozzleSpec{TVCPitchMaxRad: -0.3, TVCYawMaxRad: math.NaN(), TVCEfficiency: math.NaN()},
		50000.0, 0.2, 0.1,
		math3d.Vec3{X: math.NaN()}, math3d.Vec3{Y: math.NaN()}, math.NaN(),
	)
	if math.IsNaN(fb.X) || math.IsNaN(mb.Y) || fb.X <= 0 {
		t.Fatalf("ComputeThrustVectorForceMoment produced invalid vectors: F=%+v M=%+v", fb, mb)
	}

	// 4. BatteryPack2RC.Step NaN power must not corrupt pack SoC/TempK.
	bat := &BatteryPack2RC{CapacityAh: 50, CellsSeries: 100, SoC: 0.8, TempK: 295}
	wDeliv, vTerm, curA := bat.Step(math.NaN(), math.NaN(), 1.0)
	if wDeliv != 0 || curA != 0 || math.IsNaN(vTerm) || math.IsNaN(bat.SoC) || bat.SoC != 0.8 {
		t.Fatalf("BatteryPack2RC.Step(NaN) corrupted state: SoC=%v vTerm=%v", bat.SoC, vTerm)
	}

	// 5. SolveBEMT with NaN station radius must return clean zero BEMTResult.
	bemt := SolveBEMT(BEMTPropSpec{
		NumBlades: 3, RadiusM: 1.0, HubRadius: 0.15,
		Stations: []BladeStation{{RadiusM: 0.5, ChordM: 0.12}, {RadiusM: math.NaN(), ChordM: 0.10}},
	}, 40, 1.225, 220, 0)
	if math.IsNaN(bemt.ThrustN) || bemt.ThrustN != 0 {
		t.Fatalf("expected zero BEMTResult on NaN station, got %+v", bemt)
	}
}
