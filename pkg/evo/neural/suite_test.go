package neural

import (
	"errors"
	"math"
	"sync"
	"testing"
)

func makeDummySuiteModel(name string, inDim, outDim int, seed int64) *ResNetEnsemble {
	inNames := make([]string, inDim)
	for i := range inNames {
		inNames[i] = "x"
	}
	outNames := make([]string, outDim)
	for i := range outNames {
		outNames[i] = "y"
	}
	return NewResNetEnsemble(ResNetConfig{
		Name:         name,
		Version:      "1.0.0",
		InputNames:   inNames,
		OutputNames:  outNames,
		HiddenDim:    16,
		NumBlocks:    2,
		EnsembleSize: 3,
		Seed:         seed,
	})
}

func TestSuiteStatusAndTypedInferenceAndConcurrency(t *testing.T) {
	s := NewSuite()
	status := s.LoadedSuiteStatus()
	if len(status) != 7 {
		t.Fatalf("expected 7 canonical suite models, got %d", len(status))
	}

	// Embedded airfoil & fighter_wing should already be loaded.
	loadedMap := make(map[ModelID]bool, len(status))
	for _, st := range status {
		loadedMap[st.ID] = st.Loaded
	}
	if !loadedMap[ModelAirfoil] || !loadedMap[ModelFighterWing] {
		t.Fatalf("expected embedded airfoil and fighter_wing models to be loaded, status=%+v", status)
	}

	// Untrained model should return ErrNotTrained cleanly.
	if _, err := s.PredictStealthRCS(StealthRCSInput{}); !errors.Is(err, ErrNotTrained) {
		t.Fatalf("expected ErrNotTrained for unloaded stealth_rcs, got %v", err)
	}

	// Register synthetic checkpoints for all 5 new domains and verify typed APIs + ForwardWithGrad.
	if err := s.Register(ModelStealthRCS, makeDummySuiteModel("StealthRCS-v1", 12, 5, 11)); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(ModelPropulsionCycle, makeDummySuiteModel("PropulsionCycle-v1", 10, 6, 12)); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(ModelFBWAutotuner, makeDummySuiteModel("FBWAutotuner-v1", 14, 10, 13)); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(ModelStructuresFlutter, makeDummySuiteModel("StructuresFlutter-v1", 12, 5, 14)); err != nil {
		t.Fatal(err)
	}
	if err := s.Register(ModelInverseDesigner, makeDummySuiteModel("InverseDesigner-v1", 8, 12, 15)); err != nil {
		t.Fatal(err)
	}

	for _, st := range s.LoadedSuiteStatus() {
		if !st.Loaded {
			t.Fatalf("expected model %s to be loaded after registration", st.ID)
		}
	}

	rcsIn := StealthRCSInput{
		ChineAngleDeg: 30, Fineness: 9.5, LESweepDeg: 42, TESweepDeg: 18,
		VTailCantDeg: 28, SDuctOffset: 1.1, WingAreaM2: 42, SpanM: 12.5,
		FreqBandIdx: 5, RAMClassIdx: 2, BayDoorState: 0, AspectRatio: 3.7,
	}
	rcsOut, jac, gradX, err := s.PredictStealthRCSWithGrad(rcsIn, []float64{1, 0, 0, -0.5, 0})
	if err != nil {
		t.Fatalf("PredictStealthRCSWithGrad failed: %v", err)
	}
	if len(jac) != 5 || len(jac[0]) != 12 || len(gradX) != 12 {
		t.Fatalf("unexpected jacobian/gradX shape: %dx%d, len(gradX)=%d", len(jac), len(jac[0]), len(gradX))
	}
	if math.IsNaN(rcsOut.FrontalRCSDBSM) || math.IsNaN(gradX[0]) {
		t.Fatalf("non-finite stealth output or gradient")
	}

	// Verify concurrent thread-safe inference across all 5 typed APIs under -race.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.PredictStealthRCS(rcsIn); err != nil {
				t.Errorf("PredictStealthRCS: %v", err)
			}
			if _, err := s.PredictPropulsionCycle(PropulsionCycleInput{Mach: 1.4, AltKm: 11, OPR: 28, BPR: 0.4, TITK: 1750, NozzleEff: 0.98, IntakeRec: 0.95, MassFlow: 95, Throttle: 1.0}); err != nil {
				t.Errorf("PredictPropulsionCycle: %v", err)
			}
			if _, err := s.SynthesizeFBWGains(FBWAutotunerInput{MassKg: 14000, SpanM: 11, MACM: 3.5, SRefM2: 38, CGPctMAC: 0.32, LESweepDeg: 38, CLAlpha: 4.1, CmAlpha: -0.2, CnBeta: 0.12, VTailArmM: 5.5, Ixx: 15000, Iyy: 85000, Izz: 95000, Mach: 0.9}); err != nil {
				t.Errorf("SynthesizeFBWGains: %v", err)
			}
			if _, err := s.PredictStructuresFlutter(StructuresFlutterInput{SpanM: 11, RootChordM: 4.5, TipChordM: 1.2, LESweepDeg: -25, TCRoot: 0.06, TCTip: 0.04, FrontSpar: 0.15, RearSpar: 0.65, NLimitPos: 9, MaterialIdx: 3, MassKg: 12000, Mach: 1.2}); err != nil {
				t.Errorf("PredictStructuresFlutter: %v", err)
			}
			if _, err := s.GenerateInverseAirframe(InverseDesignerInput{CruiseMach: 1.5, RangeKm: 2400, TargetFrontalRCSDBSM: -25, MaxG: 9, PayloadKg: 3500, RunwayM: 1400, ConfigTypeID: 1, ServiceCeilingKm: 17}); err != nil {
				t.Errorf("GenerateInverseAirframe: %v", err)
			}
		}()
	}
	wg.Wait()
}
