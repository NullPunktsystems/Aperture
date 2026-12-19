package compgeom

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func makeSweptWingBodyModel() *model.AircraftModel {
	return &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID:   "fus",
					Name: "Fuselage",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.4, Height: 0.4, Shape: "ellipse"},
						{StationX: 2.0, Width: 0.6, Height: 0.6, Shape: "ellipse"},
						{StationX: 5.0, Width: 0.4, Height: 0.4, Shape: "ellipse"},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID:        "wing",
					Name:      "Swept Wing",
					Role:      "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 1.5, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 1.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
						{SpanY: 2.5, Chord: 0.5, SweepRad: math.Pi / 4, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "0012"}},
					},
				},
			},
		},
	}
}

func TestTrimWingMetricsPreserveMACAndProjectedSpanAndClearStaleNURBS(t *testing.T) {
	m := makeSweptWingBodyModel()
	ew, err := component.EvaluateWing(m.Geometry.Wings[0], 31)
	if err != nil {
		t.Fatalf("EvaluateWing: %v", err)
	}
	res := TrimWingAgainstFuselages(m, ew)
	if !res.Trimmed || res.TrimmedWing == nil {
		t.Fatalf("expected swept wing root to be trimmed")
	}
	tw := res.TrimmedWing
	if tw.SurfaceR != nil || tw.SurfaceL != nil {
		t.Fatalf("expected stale untrimmed SurfaceR/SurfaceL to be cleared on TrimmedWing")
	}
	if tw.Metrics.MAC <= 0.4 || tw.Metrics.MAC >= 1.1 {
		t.Fatalf("expected finite non-zero MAC in (0.4, 1.1), got %v", tw.Metrics.MAC)
	}
	// Full untrimmed projected span is 5.0 m (2 * 2.5 m). Trimmed projected span MUST be < 5.0 m
	// (previously 3D swept chord-line length inflated Span to > 6 m!).
	if tw.Metrics.Span >= 5.0 || tw.Metrics.Span <= 3.0 {
		t.Fatalf("trimmed projected Span = %v, expected in (3.0, 5.0)", tw.Metrics.Span)
	}
}

func TestBuildKarmanFairingDirectCapsStationAndProfileCounts(t *testing.T) {
	m := makeSweptWingBodyModel()
	spec := DefaultFairingSpec(m.Geometry.Wings[0], m.Geometry.Fuselages[0])
	spec.AxialStations = 1_000_000
	spec.ProfilePoints = 1_000_000

	res, err := BuildKarmanFairingDirect(m.Geometry.Wings[0], m.Geometry.Fuselages[0], spec)
	if err != nil {
		t.Fatalf("BuildKarmanFairingDirect: %v", err)
	}
	if len(res.Rings) > 256 {
		t.Fatalf("expected AxialStations to be capped <= 256, got %d", len(res.Rings))
	}
	if len(res.Rings) > 0 && len(res.Rings[0]) > 128 {
		t.Fatalf("expected ProfilePoints to be capped <= 128, got %d", len(res.Rings[0]))
	}
	spec.BlendPower = math.NaN()
	if _, err := BuildKarmanFairingDirect(m.Geometry.Wings[0], m.Geometry.Fuselages[0], spec); err == nil {
		t.Fatalf("expected error for NaN BlendPower")
	}
}

func BenchmarkTrimWingAgainstFuselages(b *testing.B) {
	m := makeSweptWingBodyModel()
	ew, err := component.EvaluateWing(m.Geometry.Wings[0], 41)
	if err != nil {
		b.Fatal(err)
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = TrimWingAgainstFuselages(m, ew)
	}
}

func BenchmarkBuildKarmanFairingDirect(b *testing.B) {
	m := makeSweptWingBodyModel()
	spec := DefaultFairingSpec(m.Geometry.Wings[0], m.Geometry.Fuselages[0])
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if _, err := BuildKarmanFairingDirect(m.Geometry.Wings[0], m.Geometry.Fuselages[0], spec); err != nil {
			b.Fatal(err)
		}
	}
}
