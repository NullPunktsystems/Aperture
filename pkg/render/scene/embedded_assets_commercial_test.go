//go:build !internal_research

package scene_test

import (
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/render/scene"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestCommercialEmbeddedAssetsCatalogAndHardwareResolution(t *testing.T) {
	names := scene.ListEmbeddedAssets()
	if len(names) < 16 {
		t.Fatalf("expected >= 16 commercial embedded assets, got %d: %v", len(names), names)
	}
	for _, name := range names {
		parts, err := scene.LoadEmbeddedAssetParts(name, math3d.Vec3{X: 1, Y: 1, Z: 1}, math3d.Vec3{}, math3d.Vec3{}, 1, false)
		if err != nil || len(parts) == 0 {
			t.Fatalf("LoadEmbeddedAssetParts(%q) failed: parts=%d err=%v", name, len(parts), err)
		}
	}

	for _, entry := range hardware.Catalog() {
		asset := scene.ResolveEmbeddedAssetForHardware(entry.ID, string(entry.Category), string(entry.NozzleStyle))
		if asset == "" {
			t.Errorf("commercial catalog entry %q (cat=%s) resolved to empty asset", entry.ID, entry.Category)
			continue
		}
		if !scene.HasEmbeddedAsset(asset) {
			t.Errorf("commercial catalog entry %q resolved to missing asset %q", entry.ID, asset)
		}
	}
}
