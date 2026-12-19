package tanks

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestTanksFiniteGuards(t *testing.T) {
	if _, err := ResolveDensityKgM3(MediumJetA1, math.NaN(), 0); err == nil {
		t.Fatal("expected error for NaN densityKgL")
	}
	if _, err := FreeSurfaceUpVectorCAD(AttitudeDeg{PitchDeg: math.NaN()}); err == nil {
		t.Fatal("expected error for NaN pitch")
	}
}

func benchWingSpec() model.WingSpec {
	return model.WingSpec{
		ID:        "main_wing",
		Name:      "Main Wing",
		Role:      "main_wing",
		Symmetric: true,
		OriginCAD: math3d.Vec3{X: 3.0, Y: 0.0, Z: 0.5},
		Sections: []model.WingSection{
			{SpanY: 0.0, Chord: 2.0, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			{SpanY: 5.0, Chord: 1.2, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
		},
	}
}

func BenchmarkBuildWingboxTank(b *testing.B) {
	wing := benchWingSpec()
	cfg := WingboxTankSpec{
		ID:            "main_wing_tank",
		Name:          "Main Wingbox",
		Medium:        MediumJetA1,
		EtaIn:         0.12,
		EtaOut:        0.72,
		FrontSparFrac: 0.18,
		RearSparFrac:  0.68,
		UsableFactor:  0.96,
	}
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		tk, err := BuildWingboxTank(wing, cfg)
		if err != nil || tk == nil {
			b.Fatalf("BuildWingboxTank: %v", err)
		}
	}
}

func BenchmarkEvaluateBurnCurve(b *testing.B) {
	wing := benchWingSpec()
	l, r, err := BuildSymmetricWingboxTanks(wing, WingboxTankSpec{
		ID:            "wing_tank",
		Medium:        MediumJetA1,
		EtaIn:         0.12,
		EtaOut:        0.70,
		FrontSparFrac: 0.18,
		RearSparFrac:  0.68,
		UsableFactor:  0.96,
	})
	if err != nil {
		b.Fatalf("BuildSymmetricWingboxTanks: %v", err)
	}
	list := []*VolumetricTank{l, r}
	opts := BurnSequenceOptions{
		DryMassKg: 1200,
		DryCGCAD:  math3d.Vec3{X: 3.5, Y: 0, Z: 0.2},
		Steps:     20,
	}
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := EvaluateBurnCurve(list, opts)
		if err != nil || len(res.Steps) == 0 {
			b.Fatalf("EvaluateBurnCurve: %v", err)
		}
	}
}
