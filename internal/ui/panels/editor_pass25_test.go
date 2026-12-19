package panels

import (
	"image"
	"testing"

	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestEditorPass25_ScaleClampPreventsStationInversion(t *testing.T) {
	fus := model.FuselageSpec{
		ID:   "fus-scale-test",
		Name: "Test Fuselage",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 1.2, Height: 1.2, ContourYZ: [][2]float64{{0.6, 0}, {0, 0.6}, {-0.6, 0}, {0, -0.6}}},
			{StationX: 2.0, Width: 1.2, Height: 1.2, ContourYZ: [][2]float64{{0.6, 0}, {0, 0.6}, {-0.6, 0}, {0, -0.6}}},
			{StationX: 4.0, Width: 1.2, Height: 1.2, ContourYZ: [][2]float64{{0.6, 0}, {0, 0.6}, {-0.6, 0}, {0, -0.6}}},
		},
	}

	// Extreme negative scale drag across +X, -X, +Y, -Y, +Z, -Z (symmetric & one-sided)
	// must NEVER invert StationX, collapse below scale >= 0.05, or produce non-positive dimensions.
	for _, axis := range []int{gizmoHitAxisX, gizmoHitAxisNegX, gizmoHitAxisY, gizmoHitAxisNegY, gizmoHitAxisZ, gizmoHitAxisNegZ} {
		for _, sym := range []bool{false, true} {
			scaled, ok := applyFuselageGizmoTransformOpts(fus, 0, "scale", axis, -50.0, sym)
			if !ok {
				t.Fatalf("axis=%d sym=%v returned ok=false", axis, sym)
			}
			for i := 1; i < len(scaled.Sections); i++ {
				if scaled.Sections[i].StationX <= scaled.Sections[i-1].StationX {
					t.Fatalf("axis=%d sym=%v inverted stations: [%d]=%.5f <= [%d]=%.5f",
						axis, sym, i, scaled.Sections[i].StationX, i-1, scaled.Sections[i-1].StationX)
				}
			}
			totLen := scaled.Sections[len(scaled.Sections)-1].StationX - scaled.Sections[0].StationX
			if totLen < 4.0*app.MinScaleFactor-1e-6 {
				t.Fatalf("axis=%d sym=%v length %.4f dropped below 0.05*origLen (%.4f)", axis, sym, totLen, 4.0*app.MinScaleFactor)
			}
			for i, s := range scaled.Sections {
				if s.Width < 0.08-1e-6 || s.Height < 0.08-1e-6 {
					t.Fatalf("axis=%d sym=%v section %d collapsed: W=%.4f H=%.4f", axis, sym, i, s.Width, s.Height)
				}
			}
		}
	}

	// Wing extreme negative scale drag must preserve positive chord & strictly monotonic SpanY.
	wing := model.WingSpec{
		ID:        "wing-scale-test",
		OriginCAD: math3d.Vec3{X: 2.0, Y: 0.0, Z: 0.0},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 2.0, Chord: 1.5, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
			{SpanY: 4.0, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
		},
	}
	for _, axis := range []int{gizmoHitAxisX, gizmoHitAxisNegX, gizmoHitAxisY, gizmoHitAxisNegY} {
		scaledW, ok := applyWingGizmoTransform(wing, "scale", axis, -50.0)
		if !ok {
			t.Fatalf("wing scale axis=%d returned ok=false", axis)
		}
		for i, s := range scaledW.Sections {
			if s.Chord < 0.05-1e-6 {
				t.Fatalf("wing axis=%d section %d chord collapsed: %.4f", axis, i, s.Chord)
			}
			if i > 0 && s.SpanY <= scaledW.Sections[i-1].SpanY {
				t.Fatalf("wing axis=%d inverted SpanY: [%d]=%.4f <= [%d]=%.4f", axis, i, s.SpanY, i-1, scaledW.Sections[i-1].SpanY)
			}
		}
	}

	// Hardware extreme negative scale drag must clamp >= max(0.05, 0.05*orig).
	hw := hardware.HardwareItem{ID: "hw-1", LengthM: 2.0, WidthM: 1.0, HeightM: 1.0}
	for _, axis := range []int{gizmoHitAxisX, gizmoHitAxisNegX, gizmoHitAxisY, gizmoHitAxisNegY, gizmoHitAxisZ, gizmoHitAxisNegZ} {
		scaledHW, ok := applyHardwareGizmoTransform(hw, "scale", axis, -50.0)
		if !ok {
			t.Fatalf("hw scale axis=%d returned ok=false", axis)
		}
		if scaledHW.LengthM < 0.1-1e-6 || scaledHW.WidthM < 0.05-1e-6 || scaledHW.HeightM < 0.05-1e-6 {
			t.Fatalf("hw axis=%d collapsed below 0.05 scale floor: L=%.4f W=%.4f H=%.4f", axis, scaledHW.LengthM, scaledHW.WidthM, scaledHW.HeightM)
		}
	}

	// SanitizePreviewModel must repair inverted stations during preview.
	badModel := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				ID: "bad",
				Sections: []model.FuselageSection{
					{StationX: 2.0, Width: -1.0, Height: 0.0},
					{StationX: 1.0, Width: 0.0, Height: -0.5},
				},
			}},
		},
	}
	app.SanitizePreviewModel(badModel)
	secs := badModel.Geometry.Fuselages[0].Sections
	if secs[1].StationX <= secs[0].StationX {
		t.Fatalf("SanitizePreviewModel failed to restore monotonic StationX: %.4f -> %.4f", secs[0].StationX, secs[1].StationX)
	}
	if secs[0].Width < 0.05 || secs[0].Height < 0.05 || secs[1].Width < 0.05 || secs[1].Height < 0.05 {
		t.Fatalf("SanitizePreviewModel left non-positive section dims: %+v", secs)
	}
}

func TestEditorPass25_FlightHUDLayoutNoOverlaps(t *testing.T) {
	cases := []struct {
		name    string
		sz      image.Point
		pxPerDp float32
		liveFly bool
	}{
		{"1024x700_1x_live", image.Pt(1024, 700), 1.0, true},
		{"1440x900_1x_live", image.Pt(1440, 900), 1.0, true},
		{"1440x900_1.5x_live", image.Pt(1440, 900), 1.5, true},
		{"1024x700_1x_static", image.Pt(1024, 700), 1.0, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			r := ComputeFlightHUDLayout(tc.sz, tc.liveFly, tc.pxPerDp)
			boxes := []struct {
				name string
				rect image.Rectangle
			}{
				{"Heading", r.Heading},
				{"Airspeed", r.Airspeed},
				{"Altitude", r.Altitude},
				{"BottomLeft", r.BottomLeft},
				{"BottomRight", r.BottomRight},
			}
			for i := 0; i < len(boxes); i++ {
				if boxes[i].rect.Empty() {
					t.Fatalf("%s box is empty: %v", boxes[i].name, boxes[i].rect)
				}
				for j := i + 1; j < len(boxes); j++ {
					if boxes[i].rect.Overlaps(boxes[j].rect) {
						t.Fatalf("%s %v overlaps %s %v", boxes[i].name, boxes[i].rect, boxes[j].name, boxes[j].rect)
					}
				}
			}
		})
	}

	// Render live HUD overlay headlessly on an unpowered cylinder to verify zero panics.
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	_ = ctrl.LoadReferenceAircraft("blank")
	ctrl.AddFuselageRingPrimitive(32, false)
	ctrl.StartLiveFlight()
	defer ctrl.StopLiveFlight()

	th := theme.New()
	var ops op.Ops
	var router input.Router
	gtx := layout.Context{
		Ops:         &ops,
		Source:      router.Source(),
		Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
		Constraints: layout.Exact(image.Pt(1280, 760)),
	}
	dims := LayoutFlyViewportOverlay(gtx, th, ctrl)
	if dims.Size.X != 1280 || dims.Size.Y != 760 {
		t.Fatalf("unexpected HUD overlay dims: %v", dims.Size)
	}
}
