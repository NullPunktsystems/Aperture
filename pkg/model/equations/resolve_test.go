package equations

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestUnifiedParameterPathsAndAliases(t *testing.T) {
	m := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: 16.0, BRef: 10.0, CRef: 1.6},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:        "custom_uav_wing",
					Role:      "main_wing",
					Symmetric: true,
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.30},
						{SpanY: 1.0, Chord: 0.20},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID:   "uav_pod",
					Role: "fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.1, Height: 0.1},
						{StationX: 1.2, Width: 0.12, Height: 0.12},
					},
				},
			},
		},
	}

	// Dynamic alias resolution: wings.main.span_m and wings.custom_uav_wing.span_m
	gotSpan, err := ResolveTarget(m, "wings.main.span_m")
	if err != nil || math.Abs(gotSpan-2.0) > 1e-6 {
		t.Fatalf("ResolveTarget(wings.main.span_m) = %v, %v; want 2.0", gotSpan, err)
	}
	if err := ApplyTarget(m, "wings.main.span_m", 3.0); err != nil {
		t.Fatalf("ApplyTarget(wings.main.span_m): %v", err)
	}
	gotSpan2, err := ResolveTarget(m, "wings.custom_uav_wing.span_m")
	if err != nil || math.Abs(gotSpan2-3.0) > 1e-6 {
		t.Fatalf("ResolveTarget(wings.custom_uav_wing.span_m) = %v, %v; want 3.0", gotSpan2, err)
	}

	// Fuselage length_m scaling via alias and exact ID
	gotLen, err := ResolveTarget(m, "fuselages.main.length_m")
	if err != nil || math.Abs(gotLen-1.2) > 1e-6 {
		t.Fatalf("ResolveTarget(fuselages.main.length_m) = %v, %v; want 1.2", gotLen, err)
	}
	if err := ApplyTarget(m, "fuselages.uav_pod.length_m", 1.8); err != nil {
		t.Fatalf("ApplyTarget(fuselages.uav_pod.length_m): %v", err)
	}
	gotLen2, err := ResolveTarget(m, "fuselages.main.length_m")
	if err != nil || math.Abs(gotLen2-1.8) > 1e-6 {
		t.Fatalf("ResolveTarget(fuselages.main.length_m) after scale = %v, %v; want 1.8", gotLen2, err)
	}

	presets := DefaultBindingTargets(m)
	if presets[0].Target != "wings.custom_uav_wing.span_m" {
		t.Fatalf("expected dynamic wing preset, got %q", presets[0].Target)
	}
	if presets[2].Target != "fuselages.uav_pod.length_m" {
		t.Fatalf("expected dynamic fuselage preset, got %q", presets[2].Target)
	}
}
