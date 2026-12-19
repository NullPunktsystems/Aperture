package panels

import (
	"image"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	structlayout "github.com/NullPunktsystems/Aperture/pkg/structures/layout"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestPackagingCheckPanel_LayoutAndAsyncEval(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	p := NewPackagingCheckPanel(ctrl)
	defer p.Cancel()

	if p.ID() != "packaging_check" {
		t.Fatalf("ID() = %q, want packaging_check", p.ID())
	}
	if p.Title() == "" {
		t.Fatal("Title() must be non-empty")
	}

	p.SetReferenceEnvelopes([]structlayout.ReferenceEnvelope{
		{
			Name:      "Payload Bay",
			Kind:      structlayout.EnvelopeKeepIn,
			BoundsMin: math3d.Vec3{X: 0.5, Y: -0.5, Z: -0.5},
			BoundsMax: math3d.Vec3{X: 4.0, Y: 0.5, Z: 0.5},
		},
	})

	// Wait briefly for the asynchronous solver goroutine to finish.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		snap := p.Snapshot()
		if !snap.Computing && snap.Structure != nil && snap.DXFPlan != nil && snap.Packaging != nil && snap.Ground != nil {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	snap := p.Snapshot()
	if snap.Structure == nil || snap.DXFPlan == nil || snap.Packaging == nil || snap.Ground == nil {
		t.Fatalf("expected async snapshot to populate all reports, got %+v", snap)
	}

	th := theme.New()
	var ops op.Ops
	var router input.Router
	for tab := 0; tab < 3; tab++ {
		p.activeTab = tab
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(420, 720)),
		}
		dims := p.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Errorf("tab %d returned empty dimensions %v", tab, dims.Size)
		}
	}
}

func TestPackagingCheckPanel_ConcurrentEnvelopesAndLayoutRace(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	p := NewPackagingCheckPanel(ctrl)
	defer p.Cancel()

	var wg sync.WaitGroup
	wg.Add(2)
	go func() {
		defer wg.Done()
		for i := 0; i < 15; i++ {
			p.SetReferenceEnvelopes([]structlayout.ReferenceEnvelope{
				{
					Name:      "KeepOut",
					Kind:      structlayout.EnvelopeKeepOut,
					BoundsMin: math3d.Vec3{X: 1.0 + float64(i)*0.01, Y: -0.2, Z: -0.2},
					BoundsMax: math3d.Vec3{X: 1.5 + float64(i)*0.01, Y: 0.2, Z: 0.2},
				},
			})
			p.deriveGearFromModel()
		}
	}()
	go func() {
		defer wg.Done()
		th := theme.New()
		var ops op.Ops
		var router input.Router
		for i := 0; i < 15; i++ {
			p.activeTab = i % 3
			ops.Reset()
			gtx := layout.Context{
				Ops:         &ops,
				Source:      router.Source(),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(420, 720)),
			}
			p.Layout(gtx, th)
		}
	}()
	wg.Wait()
}
