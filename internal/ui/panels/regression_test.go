package panels

import (
	"image"
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func testGTX(w, h int) layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops:         &ops,
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(w, h)),
	}
}

func TestFeatureTreeFocusReset_FuselageAnchorOrigin_AndFuelMass(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	th := theme.New()
	ft := NewFeatureTreePanel(ctrl)

	// 1. Nil model safety on buildRows.
	if rows := ft.buildRows(nil); rows != nil {
		t.Fatalf("expected nil rows for nil model, got %d", len(rows))
	}

	// 2. Fuselage with non-zero OriginCAD.X and wet fuel tank hardware item.
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID:        "pod_1",
				Name:      "Avionics Pod",
				OriginCAD: math3d.Vec3{X: 4.0, Y: 1.0, Z: -0.5},
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.5, Height: 0.5},
					{StationX: 2.0, Width: 0.5, Height: 0.5},
				},
			}},
		},
	}
	_ = m.Finalize()
	ctrl.LiveHardware = &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{{
			ID:             "tank_main",
			Name:           "Main Fuel Cell",
			Category:       hardware.CategoryFuel,
			DryMassKg:      60.0,
			FuelCapacityKg: 1000.0,
			FuelFraction:   0.75,
		}},
	}
	rows := ft.buildRows(m)
	var fusAnchorX, tankMassKg float64
	for _, r := range rows {
		if r.key == "fus:0" {
			fusAnchorX = r.anchor.X
		}
		if r.key == "hw:tank_main" {
			tankMassKg = r.massKg
		}
	}
	// OriginCAD.X (4.0) + midpoint(0.0, 2.0) = 5.0 m.
	if math.Abs(fusAnchorX-5.0) > 1e-6 {
		t.Fatalf("expected fuselage anchor.X = 5.0m (OriginCAD.X + midpoint), got %.4f", fusAnchorX)
	}
	// Dry (60) + 0.75 * 1000 = 810 kg.
	if math.Abs(tankMassKg-810.0) > 1e-6 {
		t.Fatalf("expected wet fuel tank mass = 810.0 kg, got %.4f", tankMassKg)
	}

	// 3. Per-frame focus tracker: focusing searchEd sets AnyTextInputFocused() /
	// ctrl.IsTextInputFocused() to true, and unmounting restores it to false.
	var router input.Router
	frame := func(mount bool) {
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Constraints: layout.Exact(image.Pt(320, 480)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		components.ResetTextInputFocus()
		if mount {
			_ = ft.Layout(gtx, th)
		}
		router.Frame(&ops)
	}
	frame(true)
	if components.AnyTextInputFocused() || ctrl.IsTextInputFocused() {
		t.Fatalf("expected unfocused searchEd to report false")
	}
	// Focus ft.searchEd on frame 1 (Execute schedules focus for next frame),
	// then render frame 2 where gtx.Focused(&ft.searchEd) is true.
	{
		var ops op.Ops
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Constraints: layout.Exact(image.Pt(320, 480)),
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		}
		components.ResetTextInputFocus()
		gtx.Execute(key.FocusCmd{Tag: &ft.searchEd})
		_ = ft.Layout(gtx, th)
		router.Frame(&ops)
	}
	frame(true)
	if !components.AnyTextInputFocused() || !ctrl.IsTextInputFocused() {
		t.Fatalf("expected focused searchEd to report AnyTextInputFocused() == true")
	}
	// Unmount the panel on the next frame: per-frame reset must restore focus to false.
	frame(false)
	if components.AnyTextInputFocused() || ctrl.IsTextInputFocused() {
		t.Fatalf("expected unmounting focused editor to restore AnyTextInputFocused() to false")
	}
}

func TestLoopEditorStationSyncAndBottomDrawerConcurrency(t *testing.T) {
	ctrl, err := app.NewControllerWithOptions(nil, app.ControllerOptions{
		SkipDefaultBuild: true,
		AsyncEvoInit:     false,
	})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	th := theme.New()
	ctrl.SetLoopEditorOpen(true)

	le := NewLoopEditorPanel(ctrl)
	_ = le.Layout(testGTX(360, 540), th)

	ctrl.SetActiveStation(1)
	sc := ctrl.Scene()
	if sc == nil || len(sc.ActiveLoop) == 0 {
		t.Fatalf("expected SetActiveStation(1) to rebuild scene with non-empty 3D ActiveLoop")
	}

	// Concurrent BottomDrawer Layout / RefreshNow + Controller background mutations under -race.
	drawer := NewBottomDrawer(ctrl)
	ctrl.SetBottomDrawerExpanded(true)
	var wg sync.WaitGroup
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 25; i++ {
			ctrl.LogConsole("SOLVER", "step %d", i)
			ctrl.RebuildScene()
		}
	}()
	for i := 0; i < 15; i++ {
		_ = drawer.Layout(testGTX(960, 260), th)
	}
	wg.Wait()
}
