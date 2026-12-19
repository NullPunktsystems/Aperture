package panels

import (
	"image"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evo"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestEvoStudioPanelBoundsAndConstrainedStartEvo(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	defer ctrl.ResetEvo()

	ctrl.SetEvoPart(evo.PartWingPlanform)
	ctrl.SetEvoBackend(evo.BackendCPU)
	ctrl.SetEvoUseMAPElites(false)
	ctrl.SetEvoUseSurrogate(false)
	ctrl.SetEvoGenerations(5)
	ctrl.SetEvoPopSize(8)

	panel := &EvoStudioPanel{ctrl: ctrl}
	cs := panel.Constraints()
	if cs == nil || len(cs.Variables) < 2 {
		t.Fatalf("expected initialized ConstraintStudioState with >=2 variables")
	}

	cs.SetVariableLocked(0, true)
	origMin, origMax := cs.Variables[1].Min, cs.Variables[1].Max
	newLo := origMin + 0.2*(origMax-origMin)
	newHi := origMin + 0.6*(origMax-origMin)
	cs.SetVariableBounds(1, newLo, newHi)
	cs.MaxStallSpeedMS = 32.0
	cs.MinFuelVolumeM3 = 0.15

	// Render panel at both wide and narrow widths to verify bounds UI lays out cleanly.
	th := theme.New()
	for _, w := range []int{960, 480} {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(w, 800)),
		}
		dims := panel.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("expected non-empty layout dims at width %d, got %v", w, dims.Size)
		}
	}

	// Verify StartEvo(panel.BuildConstrainedConfig) executes without deadlocking Controller.mu.
	if !ctrl.StartEvo(panel.BuildConstrainedConfig) {
		t.Fatalf("StartEvo(panel.BuildConstrainedConfig) returned false")
	}
	deadline := time.Now().Add(30 * time.Second)
	for time.Now().Before(deadline) {
		snap := ctrl.EvoSnapshot()
		if !snap.Running && snap.Result != nil {
			if len(snap.Result.Best.Genome) >= 2 {
				if g := snap.Result.Best.Genome[1]; g < newLo-1e-6 || g > newHi+1e-6 {
					t.Fatalf("best gene[1]=%.6f outside UI bounds [%.6f, %.6f]", g, newLo, newHi)
				}
			}
			return
		}
		time.Sleep(15 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for StartEvo(panel.BuildConstrainedConfig)")
}
