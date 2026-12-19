package gear

import (
	"testing"
)

func TestComputeSingleAssemblyBBoxMatchesMesh(t *testing.T) {
	configs := []struct {
		name string
		cfg  GearSystemConfig
	}{
		{"tricycle", DefaultTricycleConfig()},
		{"taildragger_pants", DefaultTaildraggerConfig(true)},
		{"skid", DefaultSkidConfig()},
	}
	for _, tc := range configs {
		for _, deploy := range []float64{0.0, 0.5, 1.0} {
			ks, err := EvaluateKinematics(tc.cfg, deploy, 0.25, false)
			if err != nil {
				t.Fatalf("%s deploy=%v: EvaluateKinematics: %v", tc.name, deploy, err)
			}
			for i, a := range tc.cfg.Assemblies {
				got := computeSingleAssemblyBBox(a, ks.Poses[i])
				want := buildSingleAssemblyMesh(tc.cfg.ComponentID, a, ks.Poses[i], false).ComputeBBox()
				if got.Min != want.Min || got.Max != want.Max {
					t.Fatalf("%s[%d] deploy=%v: bbox mismatch:\n got  min=%+v max=%+v\n want min=%+v max=%+v",
						tc.name, i, deploy, got.Min, got.Max, want.Min, want.Max)
				}
			}
		}
	}
}

func BenchmarkGearEvaluateBayStowage(b *testing.B) {
	cfg := DefaultTricycleConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		rep, err := EvaluateBayStowage(cfg)
		if err != nil || rep == nil {
			b.Fatalf("EvaluateBayStowage: %v", err)
		}
	}
}

func BenchmarkGearBuildMesh(b *testing.B) {
	cfg := DefaultTricycleConfig()
	b.ReportAllocs()
	for i := 0; i < b.N; i++ {
		m, err := BuildGearMesh(cfg, float64(i%11)/10.0)
		if err != nil || len(m.Faces) == 0 {
			b.Fatalf("BuildGearMesh: %v", err)
		}
	}
}
