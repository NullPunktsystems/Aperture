package app_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestTranslatePreviewComponentInPlace(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.SetModel(&model.AircraftModel{Meta: model.AircraftMetadata{ID: "blank", Name: "Blank"}}); err != nil {
		t.Fatalf("SetModel(blank) failed: %v", err)
	}
	ctrl.AddFuselageRingPrimitive(32, true)
	ctrl.AddWingPrimitive("main_wing", "Wing Panel", 4.0, 2.0, 1.0, 0.35, 0.05, true, math3d.Vec3{})

	base := ctrl.Scene()
	if base == nil || base.Primary == nil {
		t.Fatal("expected non-nil base scene")
	}
	baseBBox := base.Primary.BBox
	basePos := append([]float32(nil), base.Primary.Positions...)

	// Translate ONLY component 1 (fuselage ring) by (+2.5, 0, +1.0)
	delta := math3d.Vec3{X: 2.5, Y: 0, Z: 1.0}
	if !ctrl.TranslatePreviewComponentInPlace(1, "", delta) {
		t.Fatal("TranslatePreviewComponentInPlace returned false")
	}
	if !ctrl.HasPreviewModel() {
		t.Fatal("expected HasPreviewModel() == true during in-place preview")
	}
	moved := ctrl.Scene()
	if moved == nil || moved.Primary == nil {
		t.Fatal("expected non-nil moved scene")
	}
	// Verify base snapshot was NOT mutated in place (race-free immutability)
	for i := range basePos {
		if base.Primary.Positions[i] != basePos[i] {
			t.Fatalf("base scene vertex %d mutated in place", i)
		}
	}
	// Verify moved BBox shifted in +Z
	if moved.Primary.BBox.Max.Z <= baseBBox.Max.Z+0.5 {
		t.Fatalf("expected moved BBox.Max.Z > %.3f, got %.3f", baseBBox.Max.Z+0.5, moved.Primary.BBox.Max.Z)
	}

	// Verify ClearPreview restores exact base scene cleanly
	ctrl.ClearPreview()
	if ctrl.HasPreviewModel() {
		t.Fatal("expected HasPreviewModel() == false after ClearPreview")
	}
	restored := ctrl.Scene()
	if math.Abs(restored.Primary.BBox.Max.Z-baseBBox.Max.Z) > 1e-5 {
		t.Fatalf("restored BBox.Max.Z = %.5f, want %.5f", restored.Primary.BBox.Max.Z, baseBBox.Max.Z)
	}
}

func TestBlankProceduralFuselageRingsAndFlyoutTools(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.SetModel(&model.AircraftModel{Meta: model.AircraftMetadata{ID: "blank", Name: "Blank"}}); err != nil {
		t.Fatalf("SetModel(blank) failed: %v", err)
	}
	ctrl.AddFuselageRingPrimitive(32, true)
	m := ctrl.Store.Snapshot()
	if len(m.Geometry.Fuselages) != 1 {
		t.Fatalf("expected 1 fuselage ring, got %d", len(m.Geometry.Fuselages))
	}
	f := m.Geometry.Fuselages[0]
	if !f.OpenNose || !f.OpenAft || len(f.Sections) != 2 {
		t.Fatalf("expected 2-loop open ring, got OpenNose=%v OpenAft=%v sections=%d", f.OpenNose, f.OpenAft, len(f.Sections))
	}
	if len(f.Sections[0].ContourYZ) != 32 || len(f.Sections[1].ContourYZ) != 32 {
		t.Fatalf("expected 32 ContourYZ vertices per loop, got %d and %d", len(f.Sections[0].ContourYZ), len(f.Sections[1].ContourYZ))
	}
	if math.Abs((f.Sections[1].StationX-f.Sections[0].StationX)-1.2) > 1e-6 {
		t.Fatalf("expected 1.2m ring length, got %.3f", f.Sections[1].StationX-f.Sections[0].StationX)
	}

	// Step rotation and center on axis
	ctrl.SelectedComp = 1
	if snap := ctrl.CycleAngleSnapDeg(); snap != 45.0 {
		t.Fatalf("expected next snap after default 15 to be 45, got %.1f", snap)
	}
	if !ctrl.StepSelectedRotation(0, 1) {
		t.Fatal("StepSelectedRotation failed")
	}
	if rotX := ctrl.Store.Snapshot().Geometry.Fuselages[0].RotationDeg.X; math.Abs(rotX-45.0) > 1e-6 {
		t.Fatalf("expected RotationDeg.X = 45, got %.2f", rotX)
	}

	// Wing split span, fuel tank, and control responses
	ctrl.AddWingPrimitive("main_wing", "Wing Panel", 4.0, 2.0, 1.0, 0.35, 0.05, true, math3d.Vec3{})
	if !ctrl.SplitWingSpan(0) {
		t.Fatal("SplitWingSpan failed")
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Wings[0].Sections); got != 3 {
		t.Fatalf("expected 3 wing sections after split, got %d", got)
	}
	ctrl.SetWingFuelTank(0, true)
	ctrl.SetWingControlResponses(0, model.WingControlResponses{TrailingEdge: true, Pitch: 0.6, Roll: 0.8})
	w := ctrl.Store.Snapshot().Geometry.Wings[0]
	if !w.FuelTank || !w.ControlResponses.TrailingEdge || math.Abs(w.ControlResponses.Roll-0.8) > 1e-6 {
		t.Fatalf("unexpected wing fuel/control state: %+v", w)
	}
}

func TestPureTubeHasZeroAutoCanopyMovingMeshes(t *testing.T) {
	assertNoCanopyMovingMeshes := func(t *testing.T, ctrl *app.Controller) {
		t.Helper()
		sc := ctrl.Scene()
		if sc == nil || sc.Primary == nil {
			t.Fatal("expected non-nil scene primary mesh")
		}
		for _, mp := range sc.MovingParts {
			switch mp.Role {
			case "canopy", "arch_frame", "interior_tub", "glare_shield", "ejection_seat":
				t.Errorf("unexpected auto-synthesized canopy moving mesh role %q on pure fuselage tube", mp.Role)
			}
		}
	}

	t.Run("blank_reference_plus_tube", func(t *testing.T) {
		ctrl, err := app.NewController(nil)
		if err != nil {
			t.Fatalf("NewController failed: %v", err)
		}
		defer ctrl.CancelBackgroundRefresh()

		if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
			t.Fatalf("LoadReferenceAircraft(blank) failed: %v", err)
		}
		ctrl.AddFuselagePrimitive()
		assertNoCanopyMovingMeshes(t, ctrl)
	})

	t.Run("custom_project_name_plus_tube", func(t *testing.T) {
		ctrl, err := app.NewController(nil)
		if err != nil {
			t.Fatalf("NewController failed: %v", err)
		}
		defer ctrl.CancelBackgroundRefresh()

		if err := ctrl.SetModel(&model.AircraftModel{
			Meta: model.AircraftMetadata{
				ID:             "new_custom_aircraft",
				Name:           "My Scratch Jet",
				Classification: "fighter",
			},
		}); err != nil {
			t.Fatalf("SetModel(custom) failed: %v", err)
		}
		ctrl.AddFuselagePrimitive()
		assertNoCanopyMovingMeshes(t, ctrl)
	})

	t.Run("cleared_f16_plus_tube", func(t *testing.T) {
		ctrl, err := app.NewController(nil)
		if err != nil {
			t.Fatalf("NewController failed: %v", err)
		}
		defer ctrl.CancelBackgroundRefresh()

		if err := ctrl.LoadReferenceAircraft("ref3_f16"); err != nil {
			t.Fatalf("LoadReferenceAircraft(ref3_f16) failed: %v", err)
		}
		cleared, err := ctrl.Store.Snapshot().Clone()
		if err != nil {
			t.Fatalf("Clone failed: %v", err)
		}
		cleared.Geometry.Fuselages = nil
		cleared.Geometry.Wings = nil
		cleared.Geometry.Nacelles = nil
		cleared.Geometry.Controls = nil
		if err := ctrl.SetModel(cleared); err != nil {
			t.Fatalf("SetModel(cleared) failed: %v", err)
		}
		ctrl.AddFuselagePrimitive()
		assertNoCanopyMovingMeshes(t, ctrl)
	})
}
