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

	// All 7 canonical Colab-trained models should be embedded and loaded automatically.
	loadedMap := make(map[ModelID]bool, len(status))
	for _, st := range status {
		loadedMap[st.ID] = st.Loaded
	}
	for _, id := range []ModelID{
		ModelAirfoil, ModelFighterWing, ModelStealthRCS, ModelPropulsionCycle,
		ModelFBWAutotuner, ModelStructuresFlutter, ModelInverseDesigner,
	} {
		if !loadedMap[id] {
			t.Fatalf("expected embedded model %s to be loaded, status=%+v", id, status)
		}
	}

	// An empty unpopulated suite should return ErrNotTrained cleanly.
	empty := &Suite{models: make(map[ModelID]*ResNetEnsemble)}
	if _, err := empty.PredictStealthRCS(StealthRCSInput{}); !errors.Is(err, ErrNotTrained) {
		t.Fatalf("expected ErrNotTrained for empty suite stealth_rcs, got %v", err)
	}

	// Verify real Colab-trained embedded inference returns finite outputs on all 5 new domains.
	if out, err := s.PredictStealthRCS(StealthRCSInput{ChineAngleDeg: 30, Fineness: 9, LESweepDeg: 40, TESweepDeg: -10, VTailCantDeg: 34, SDuctOffset: 0.4, WingAreaM2: 60, SpanM: 14, AspectRatio: 3.5}); err != nil || math.IsNaN(out.FrontalRCSDBSM) {
		t.Fatalf("embedded PredictStealthRCS failed: out=%+v err=%v", out, err)
	}
	if out, err := s.PredictPropulsionCycle(PropulsionCycleInput{Mach: 0.9, AltKm: 10, OPR: 26, BPR: 0.4, TITK: 1850, ABFAR: 0.04, NozzleEff: 0.96, IntakeRec: 0.95, MassFlow: 76, Throttle: 1.0}); err != nil || math.IsNaN(out.DryThrustKN) {
		t.Fatalf("embedded PredictPropulsionCycle failed: out=%+v err=%v", out, err)
	}
	if out, err := s.SynthesizeFBWGains(FBWAutotunerInput{MassKg: 18000, SpanM: 14.8, MACM: 4.35, SRefM2: 60.8, CGPctMAC: 0.25, LESweepDeg: -26, CLAlpha: 3.8, CmAlpha: -0.35, CnBeta: 0.05, VTailArmM: 5.5, Ixx: 36000, Iyy: 178000, Izz: 208000, Mach: 0.9}); err != nil || math.IsNaN(out.OptKpPitch) {
		t.Fatalf("embedded SynthesizeFBWGains failed: out=%+v err=%v", out, err)
	}
	if out, err := s.PredictStructuresFlutter(StructuresFlutterInput{SpanM: 14.8, RootChordM: 5.8, TipChordM: 1.4, LESweepDeg: -26, TCRoot: 0.06, TCTip: 0.04, FrontSpar: 0.18, RearSpar: 0.65, NLimitPos: 9, MaterialIdx: 3, MassKg: 18000, Mach: 1.2}); err != nil || math.IsNaN(out.WingboxMassKg) {
		t.Fatalf("embedded PredictStructuresFlutter failed: out=%+v err=%v", out, err)
	}
	if out, err := s.GenerateInverseAirframe(InverseDesignerInput{CruiseMach: 1.6, RangeKm: 2400, TargetFrontalRCSDBSM: -22, MaxG: 9, PayloadKg: 2500, RunwayM: 1400, ConfigTypeID: 1, ServiceCeilingKm: 16}); err != nil || math.IsNaN(out.SpanM) {
		t.Fatalf("embedded GenerateInverseAirframe failed: out=%+v err=%v", out, err)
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
