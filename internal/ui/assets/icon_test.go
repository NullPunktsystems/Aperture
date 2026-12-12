package assets_test

import (
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/assets"
)

func TestAppIconImage(t *testing.T) {
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			img := assets.AppIconImage()
			if img == nil {
				t.Errorf("AppIconImage returned nil")
				return
			}
			b := img.Bounds()
			if b.Dx() != 64 || b.Dy() != 64 {
				t.Errorf("expected 64x64 icon, got %dx%d", b.Dx(), b.Dy())
			}
		}()
	}
	wg.Wait()
}
