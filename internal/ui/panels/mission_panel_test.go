package panels

import (
	"context"
	"image"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestMissionPanelAsyncLayoutAndMotorImport(t *testing.T) {
	evalgate.Reset()
	t.Cleanup(evalgate.Reset)

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	panel := NewMissionPanel(ctrl)
	if panel.ID() != "mission_perf" || panel.Title() == "" {
		t.Fatalf("unexpected panel metadata: id=%q title=%q", panel.ID(), panel.Title())
	}
	if !panel.WaitIdle(5 * time.Second) {
		t.Fatal("MissionPanel initial async recompute timed out")
	}

	snap := panel.Snapshot()
	if !snap.MissionValid || !snap.RocketValid || !snap.EnvelopeValid {
		t.Fatalf("expected all 3 solver outputs valid, got mission=%v rocket=%v env=%v err=%q",
			snap.MissionValid, snap.RocketValid, snap.EnvelopeValid, snap.LastError)
	}

	// Import custom RASP motor and verify async update.
	const rasp = `; Test H128
H128W 29.0 190.0 P 0.105 0.195 AeroTech
  0.00 0.0
  0.05 180.0
  0.50 155.0
  1.10 110.0
  1.30 0.0
`
	if err := panel.LoadMotorBytes("h128w.eng", []byte(rasp)); err != nil {
		t.Fatalf("LoadMotorBytes: %v", err)
	}
	if !panel.WaitIdle(5 * time.Second) {
		t.Fatal("MissionPanel post-import recompute timed out")
	}
	snap2 := panel.Snapshot()
	if snap2.Motor == nil || snap2.Motor.Name != "H128W" {
		t.Fatalf("expected H128W motor loaded, got %+v", snap2.Motor)
	}

	// Render all 4 sub-tabs in both Precision Dark and TechnicalDaylight themes.
	thDark := theme.New()
	thLight := theme.New()
	thLight.Pal = theme.TechnicalDaylight()

	for _, th := range []*theme.Theme{thDark, thLight} {
		for tab := 0; tab < 4; tab++ {
			panel.SetTab(tab)
			var ops op.Ops
			gtx := layout.Context{
				Ops:         &ops,
				Constraints: layout.Exact(image.Pt(1000, 640)),
			}
			dims := panel.Layout(gtx, th)
			if dims.Size.X == 0 || dims.Size.Y == 0 {
				t.Fatalf("MissionPanel tab %d returned zero dims: %v", tab, dims.Size)
			}
		}
	}
}

func TestMissionPanel_ConcurrentRecomputeAndRefreshLivePhysicsRace(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	panel := NewMissionPanel(ctrl)

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 4; i++ {
			ctrl.RefreshLivePhysics(context.Background())
		}
	}()
	go func() {
		defer wg.Done()
		for i := 0; i < 12; i++ {
			panel.syncFromControllerLocked(true)
			panel.TriggerRecompute()
			_ = panel.Snapshot()
		}
	}()
	wg.Wait()
	panel.WaitIdle(5 * time.Second)
}
