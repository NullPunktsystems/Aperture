package panels

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"gioui.org/layout"
	"gioui.org/op"

	"github.com/NullPunktsystems/Aperture/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestMaterialsLibrarySectionLayoutAndImport(t *testing.T) {
	th := theme.New()
	var sec MaterialsLibrarySection

	for _, sz := range []image.Point{{X: 380, Y: 520}, {X: 1100, Y: 720}} {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Constraints: layout.Exact(sz),
		}
		dims := sec.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("expected non-zero layout dimensions at %v, got %v", sz, dims.Size)
		}
	}

	if len(sec.cachedHits) < 300 {
		t.Fatalf("expected >= 300 materials cached in panel, got %d", len(sec.cachedHits))
	}

	// Verify file import through the UI section handler.
	tmp := filepath.Join(t.TempDir(), "ui_test_mat.json")
	payload := `{"id":"ui_panel_test_alloy","name":"UI Panel Test Alloy","category":"titanium","density_kg_m3":4430,"youngs_modulus_gpa":114,"poisson_ratio":0.34,"yield_strength_mpa":890,"ultimate_strength_mpa":960,"max_service_temp_k":680}`
	if err := os.WriteFile(tmp, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	sec.importPathEd.SetText(tmp)
	sec.runImport(materials.DefaultCatalog())
	if sec.importIsErr {
		t.Fatalf("unexpected import error: %s", sec.importMsg)
	}
	if sec.selectedID != "ui_panel_test_alloy" {
		t.Fatalf("expected selectedID ui_panel_test_alloy, got %q", sec.selectedID)
	}
}
