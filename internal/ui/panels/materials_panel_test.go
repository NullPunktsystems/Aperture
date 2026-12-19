package panels

import (
	"image"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"

	"github.com/NullPunktsystems/Aperture/pkg/materials"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestMaterialsLibrarySectionLayoutAndImport(t *testing.T) {
	var sec MaterialsLibrarySection
	th := theme.New()
	var ops op.Ops
	gtx := layout.Context{
		Ops:         &ops,
		Constraints: layout.Exact(image.Pt(800, 620)),
	}
	for i := 0; i < 2; i++ {
		dims := sec.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Fatalf("expected non-empty layout dims, got %+v", dims)
		}
	}
	cat := materials.DefaultCatalog()
	if cat.Count() < 300 {
		t.Fatalf("expected >= 300 materials in catalog, got %d", cat.Count())
	}

	tmp := filepath.Join(t.TempDir(), "custom_mat.json")
	payload := `[{"id":"ui_panel_test_alloy","name":"UI Panel Test Alloy","category":"aluminum","density_kg_m3":2750,"youngs_modulus_gpa":72,"poisson_ratio":0.33,"yield_strength_mpa":420,"ultimate_strength_mpa":490,"max_service_temp_k":450}]`
	if err := os.WriteFile(tmp, []byte(payload), 0o600); err != nil {
		t.Fatal(err)
	}
	parsed, err := materials.ImportFile(tmp, "auto")
	if err != nil || len(parsed) != 1 {
		t.Fatalf("ImportFile: parsed=%d err=%v", len(parsed), err)
	}
	if err := cat.Register(parsed[0]); err != nil {
		t.Fatalf("Register: %v", err)
	}
	if _, ok := cat.ByID("ui_panel_test_alloy"); !ok {
		t.Fatal("expected ui_panel_test_alloy registered in catalog")
	}
	if sec.SelectedID() == "" {
		t.Fatal("expected non-empty SelectedID")
	}
}
