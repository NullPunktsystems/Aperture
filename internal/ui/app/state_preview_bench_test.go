package app

import (
	"testing"

	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func BenchmarkTranslatePreviewMoveDrag(b *testing.B) {
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{AsyncEvoInit: false})
	if err != nil {
		b.Fatalf("NewControllerWithOptions: %v", err)
	}
	defer ctrl.Close()
	ctrl.RebuildScene()

	cur := ctrl.Store.Snapshot()
	if cur == nil || len(cur.Geometry.Fuselages) == 0 || len(cur.Geometry.Wings) == 0 {
		b.Fatalf("expected default aircraft with fuselage and wing")
	}
	fusCID := uint32(1)
	wingCID := uint32(len(cur.Geometry.Fuselages) + 1)
	var hwID string
	if hw := ctrl.ActiveHardwareSnapshot(); hw != nil && len(hw.Items) > 0 {
		hwID = hw.Items[0].ID
	}

	b.Run("SingleWing", func(b *testing.B) {
		b.ReportAllocs()
		ctrl.ClearPreview()
		// Warm drag session start (PointerPress -> first tick).
		ctrl.TranslatePreviewComponentInPlace(wingCID, "", math3d.Vec3{X: 0.01})
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			dx := 0.01 * float64((i%100)+1)
			if !ctrl.TranslatePreviewComponentInPlace(wingCID, "", math3d.Vec3{X: dx}) {
				b.Fatal("TranslatePreviewComponentInPlace returned false")
			}
		}
		b.StopTimer()
		ctrl.ClearPreview()
	})

	b.Run("MultiAirframe", func(b *testing.B) {
		b.ReportAllocs()
		ctrl.ClearPreview()
		comps := []uint32{fusCID, wingCID}
		ctrl.TranslatePreviewMultiInPlace(comps, nil, math3d.Vec3{X: 0.01})
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			dx := 0.01 * float64((i%100)+1)
			if !ctrl.TranslatePreviewMultiInPlace(comps, nil, math3d.Vec3{X: dx}) {
				b.Fatal("TranslatePreviewMultiInPlace returned false")
			}
		}
		b.StopTimer()
		ctrl.ClearPreview()
	})

	if hwID != "" {
		b.Run("SingleHardware", func(b *testing.B) {
			b.ReportAllocs()
			ctrl.ClearPreview()
			ctrl.TranslatePreviewMultiInPlace(nil, []string{hwID}, math3d.Vec3{X: 0.01})
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				dx := 0.01 * float64((i%100)+1)
				if !ctrl.TranslatePreviewMultiInPlace(nil, []string{hwID}, math3d.Vec3{X: dx}) {
					b.Fatal("TranslatePreviewMultiInPlace(hw) returned false")
				}
			}
			b.StopTimer()
			ctrl.ClearPreview()
		})
	}
}
