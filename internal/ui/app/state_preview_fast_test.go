package app

import (
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestMoveDragFastPathZeroFullRebuildsAndCoalescing(t *testing.T) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.Close()
	ctrl.RebuildScene()

	cur := ctrl.Store.Snapshot()
	if cur == nil || len(cur.Geometry.Wings) == 0 {
		t.Fatal("expected default aircraft with wing")
	}
	wingCID := uint32(len(cur.Geometry.Fuselages) + 1)

	rebuildsBefore := ctrl.FullRebuildCount()
	physGenBefore := ctrl.physicsGen.Load()
	_, cgBefore := ctrl.LiveHWMassCG()

	// Run 50 Move-Drag ticks with concurrent scene/CG readers to verify race freedom.
	var wg sync.WaitGroup
	stop := make(chan struct{})
	wg.Add(1)
	go func() {
		defer wg.Done()
		for {
			select {
			case <-stop:
				return
			default:
				if sc := ctrl.Scene(); sc != nil && sc.Primary != nil && len(sc.Primary.Positions) >= 3 {
					_ = sc.Primary.Positions[0]
				}
				_, _ = ctrl.LiveHWMassCG()
			}
		}
	}()

	for i := 1; i <= 50; i++ {
		delta := math3d.Vec3{X: float64(i) * 0.05, Y: 0.0, Z: float64(i) * 0.01}
		if !ctrl.TranslatePreviewMultiInPlace([]uint32{wingCID}, nil, delta) {
			close(stop)
			wg.Wait()
			t.Fatalf("tick %d: TranslatePreviewMultiInPlace returned false", i)
		}
	}

	// Duplicate/coalesced delta must be a zero-bump no-op.
	gvBeforeDup := ctrl.GeomVersion()
	svBeforeDup := ctrl.SceneVersion()
	lastDelta := math3d.Vec3{X: 2.5, Y: 0.0, Z: 0.5}
	if !ctrl.TranslatePreviewMultiInPlace([]uint32{wingCID}, nil, lastDelta) {
		close(stop)
		wg.Wait()
		t.Fatal("duplicate delta returned false")
	}
	if ctrl.GeomVersion() != gvBeforeDup || ctrl.SceneVersion() != svBeforeDup {
		close(stop)
		wg.Wait()
		t.Fatalf("duplicate delta bumped versions: geom %d->%d, scene %d->%d",
			gvBeforeDup, ctrl.GeomVersion(), svBeforeDup, ctrl.SceneVersion())
	}

	_, cgDuring := ctrl.LiveHWMassCG()
	if math.Abs(cgDuring.X-cgBefore.X) < 1e-4 {
		close(stop)
		wg.Wait()
		t.Fatalf("expected LiveHWMassCG.X to shift during fast move drag: before=%v during=%v", cgBefore.X, cgDuring.X)
	}

	// Zero full OML re-lofts across all 50 drag ticks.
	if got := ctrl.FullRebuildCount(); got != rebuildsBefore {
		close(stop)
		wg.Wait()
		t.Fatalf("Move-Drag triggered %d full OML rebuilds, want 0", got-rebuildsBefore)
	}

	ctrl.ClearPreview()
	close(stop)
	wg.Wait()

	_, cgAfter := ctrl.LiveHWMassCG()
	if math.Abs(cgAfter.X-cgBefore.X) > 1e-5 || math.Abs(cgAfter.Z-cgBefore.Z) > 1e-5 {
		t.Fatalf("ClearPreview did not restore CG: before=%v after=%v", cgBefore, cgAfter)
	}
	if ctrl.physicsGen.Load() != physGenBefore {
		t.Fatalf("Move-Drag + ClearPreview bumped physicsGen from %d to %d", physGenBefore, ctrl.physicsGen.Load())
	}
	if got := ctrl.FullRebuildCount(); got != rebuildsBefore {
		t.Fatalf("ClearPreview triggered full OML rebuild (%d -> %d), want 0", rebuildsBefore, got)
	}
}
