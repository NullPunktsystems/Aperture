package panels

import (
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestTradeStudyPanelAndConstraintStudioState(t *testing.T) {
	ac, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	// 1. TradeStudyPanel async sweep
	tp := NewTradeStudyPanel(nil)
	defer tp.Close()
	cfg := tp.BuildConfig()
	if cfg.AxisY == nil {
		t.Fatalf("expected default 2D trade study config")
	}
	tp.RunAsync(ac)
	deadline := time.Now().Add(4 * time.Second)
	for time.Now().Before(deadline) {
		if tp.Result() != nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	res := tp.Result()
	if res == nil || !res.Is2D || len(res.Points) == 0 {
		t.Fatalf("expected completed 2D trade study result, got %+v", res)
	}

	// 2. ConstraintStudioState builds locked/bounded config
	cs := NewConstraintStudioState(ac, evo.EvolutionConfig{
		Part:       evo.PartWingPlanform,
		FlightMach: 0.20,
	})
	if len(cs.Variables) != 5 {
		t.Fatalf("expected 5 variables, got %d", len(cs.Variables))
	}
	cs.SetVariableLocked(0, true)
	cs.SetVariableBounds(2, 0.40, 0.70)
	cs.MaxStallSpeedMS = 30.0
	cs.MinFuelVolumeM3 = 0.20
	outCfg := cs.BuildConfig(evo.EvolutionConfig{Part: evo.PartWingPlanform, FlightMach: 0.20})
	if !outCfg.VariableConstraints[0].Locked {
		t.Fatalf("expected variable 0 locked")
	}
	if outCfg.VariableConstraints[2].Min != 0.40 || outCfg.VariableConstraints[2].Max != 0.70 {
		t.Fatalf("unexpected variable 2 bounds: [%.2f, %.2f]", outCfg.VariableConstraints[2].Min, outCfg.VariableConstraints[2].Max)
	}
	if !outCfg.PreserveSubsonicAirfoil {
		t.Fatalf("expected subsonic airfoil preservation enabled for Mach 0.20")
	}
	if outCfg.TargetWingID == "" {
		t.Fatalf("expected TargetWingID populated")
	}
}
