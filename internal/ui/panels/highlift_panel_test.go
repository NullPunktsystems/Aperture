package panels

import (
	"image"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestHighLiftPanel_DarkAndDaylightLayout(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	p := NewHighLiftPanel(ctrl)

	if p.ID() != "high_lift" {
		t.Fatalf("ID() = %q, want high_lift", p.ID())
	}
	if p.Title() == "" {
		t.Fatal("Title() must be non-empty")
	}

	snap := p.Snapshot()
	if snap.Aero.DeltaCLMax <= 0 || snap.Aero.DeltaCD0 <= 0 {
		t.Fatalf("expected positive default Fowler+Slat increments, got %+v", snap.Aero)
	}
	if snap.Clearance.CheckedPairs == 0 || snap.Clearance.HasCollision {
		t.Fatalf("expected clean default 3D hinge clearance across checked pairs, got %+v", snap.Clearance)
	}

	// Render in Precision Dark (default) and Technical Daylight (after ToggleTheme).
	th := theme.New()
	if !th.Dark {
		t.Fatal("expected theme.New() to start in Precision Dark mode")
	}

	var ops op.Ops
	var router input.Router
	for idx, mode := range []string{"PrecisionDark", "TechnicalDaylight"} {
		if idx == 1 {
			th.ToggleTheme()
			if th.Dark {
				t.Fatal("expected ToggleTheme() to switch to Technical Daylight")
			}
		}
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(420, 820)),
		}
		dims := p.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Errorf("%s layout returned empty dimensions %v", mode, dims.Size)
		}
	}
}

func TestHighLiftPanel_DeviceSpoilerAndClearanceClashDetection(t *testing.T) {
	p := NewHighLiftPanel(nil)

	// 1. Switching device kinds updates increments cleanly.
	p.SetDeviceKind(highlift.Plain)
	plainSnap := p.Snapshot()
	p.SetDeviceKind(highlift.Fowler)
	p.SetDeflectionAndExtension(38.0, 0.28)
	fowlerSnap := p.Snapshot()
	if !(fowlerSnap.Aero.DeltaCLMax > plainSnap.Aero.DeltaCLMax && fowlerSnap.Aero.DeltaCm0 < plainSnap.Aero.DeltaCm0) {
		t.Errorf("expected Fowler+ext to exceed Plain CLMax and nose-down Cm0: Fowler=%+v Plain=%+v",
			fowlerSnap.Aero, plainSnap.Aero)
	}

	// 2. Spoileron roll-right command produces asymmetric R > L deflections and positive roll/yaw.
	p.SetSpoilerCommands(highlift.GroundLiftDump, 0.35, 18.0)
	spSnap := p.Snapshot()
	if !(spSnap.Spoileron.RightDeflectDeg > spSnap.Spoileron.LeftDeflectDeg &&
		spSnap.Spoileron.DeltaCl > 0 && spSnap.Spoileron.DeltaCn > 0 && spSnap.Spoiler.DeltaCL < 0) {
		t.Errorf("unexpected spoiler/spoileron snapshot: spoiler=%+v mix=%+v", spSnap.Spoiler, spSnap.Spoileron)
	}

	// 3. Extending flap span into fuselage root [0.00] and outboard aileron [0.68] triggers 3D collision badge.
	p.SetSpanRange(0.00, 0.68)
	clashSnap := p.Snapshot()
	if !clashSnap.Clearance.HasCollision || clashSnap.Clearance.MinClearanceM >= 0 {
		t.Fatalf("expected 3D hinge collision when flap overlaps fuselage and outboard aileron, got %+v", clashSnap.Clearance)
	}

	// Render collision state in both themes to exercise clash badges and table cells.
	th := theme.New()
	var ops op.Ops
	var router input.Router
	for k := 0; k < 2; k++ {
		if k == 1 {
			th.ToggleTheme()
		}
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(420, 820)),
		}
		if dims := p.Layout(gtx, th); dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Errorf("collision layout theme %d empty dims %v", k, dims.Size)
		}
	}
}

func TestHighLiftPanel_ConcurrentRace(t *testing.T) {
	p := NewHighLiftPanel(nil)
	var wg sync.WaitGroup
	wg.Add(2)

	go func() {
		defer wg.Done()
		kinds := highlift.AllDeviceKinds()
		spKinds := highlift.AllSpoilerKinds()
		for i := 0; i < 16; i++ {
			p.SetDeviceKind(kinds[i%len(kinds)])
			p.SetDeflectionAndExtension(float64(10+i*2), 0.05*float64(i%5))
			p.SetSpoilerCommands(spKinds[i%len(spKinds)], 0.1*float64(i%8), float64(i-8)*2.0)
		}
	}()

	go func() {
		defer wg.Done()
		th := theme.New()
		var ops op.Ops
		var router input.Router
		for i := 0; i < 16; i++ {
			if i%4 == 0 {
				th.ToggleTheme()
			}
			ops.Reset()
			gtx := layout.Context{
				Ops:         &ops,
				Source:      router.Source(),
				Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
				Constraints: layout.Exact(image.Pt(420, 820)),
			}
			p.Layout(gtx, th)
		}
	}()

	wg.Wait()
}
