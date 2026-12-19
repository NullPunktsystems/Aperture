package panels

import (
	"image"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestTutorialsPanel_ConcurrentApplyAsyncAndLayoutRace(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	p := NewTutorialsPanel(ctrl)
	p.SelectScenario(WalkthroughUAV2M)

	th := theme.New()
	done := make(chan struct{})

	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		var ops op.Ops
		for {
			select {
			case <-done:
				return
			default:
				ops.Reset()
				gtx := layout.Context{
					Ops: &ops,
					Constraints: layout.Constraints{
						Max: image.Pt(1200, 120),
					},
				}
				_ = p.SyncFromController()
				_ = p.Layout(gtx, th)
				_ = p.ExportPreferences()
			}
		}
	}()

	for i := 0; i < 3; i++ {
		if p.ApplyCurrentStepAsync() {
			for p.IsApplyingAsync() {
				time.Sleep(time.Millisecond)
			}
		}
	}
	close(done)
	wg.Wait()
}
