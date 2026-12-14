package component

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func mustRefModel(t *testing.T, fn func() (*model.AircraftModel, error)) *model.AircraftModel {
	t.Helper()
	m, err := fn()
	if err != nil {
		t.Fatalf("refdata load failed: %v", err)
	}
	return m
}

func TestEvaluateAircraftComponentsParallelDeterminism(t *testing.T) {
	models := []struct {
		name string
		m    *model.AircraftModel
	}{
		{name: "c172", m: mustRefModel(t, refdata.Ref1C172)},
		{name: "b747", m: mustRefModel(t, refdata.Ref2B747)},
		{name: "hale", m: mustRefModel(t, refdata.Ref4HALE)},
	}

	for _, tc := range models {
		t.Run(tc.name, func(t *testing.T) {
			seq, err := EvaluateAircraftComponents(tc.m, 32, 33, 1)
			if err != nil {
				t.Fatalf("sequential EvaluateAircraftComponents failed: %v", err)
			}
			par, err := EvaluateAircraftComponents(tc.m, 32, 33, 0)
			if err != nil {
				t.Fatalf("parallel EvaluateAircraftComponents failed: %v", err)
			}

			if len(par.Fuselages) != len(seq.Fuselages) {
				t.Fatalf("fuselage count got %d want %d", len(par.Fuselages), len(seq.Fuselages))
			}
			for i := range seq.Fuselages {
				gf, wf := par.Fuselages[i], seq.Fuselages[i]
				if gf.Spec.ID != wf.Spec.ID || len(gf.Rings) != len(wf.Rings) ||
					math.Float64bits(gf.WetArea) != math.Float64bits(wf.WetArea) ||
					math.Float64bits(gf.Volume) != math.Float64bits(wf.Volume) {
					t.Fatalf("fuselage[%d] mismatch", i)
				}
				for s := range wf.Rings {
					if len(gf.Rings[s].Ring3D) != len(wf.Rings[s].Ring3D) {
						t.Fatalf("fuselage[%d] ring[%d] len mismatch", i, s)
					}
					for k := range wf.Rings[s].Ring3D {
						if gf.Rings[s].Ring3D[k] != wf.Rings[s].Ring3D[k] {
							t.Fatalf("fuselage[%d] ring[%d] pt[%d] mismatch", i, s, k)
						}
					}
				}
			}

			if len(par.Wings) != len(seq.Wings) {
				t.Fatalf("wing count got %d want %d", len(par.Wings), len(seq.Wings))
			}
			for i := range seq.Wings {
				gw, ww := par.Wings[i], seq.Wings[i]
				if gw.Spec.ID != ww.Spec.ID || len(gw.Stations) != len(ww.Stations) ||
					math.Float64bits(gw.Metrics.PlanformArea) != math.Float64bits(ww.Metrics.PlanformArea) ||
					math.Float64bits(gw.Metrics.Span) != math.Float64bits(ww.Metrics.Span) ||
					math.Float64bits(gw.Metrics.MAC) != math.Float64bits(ww.Metrics.MAC) {
					t.Fatalf("wing[%d] mismatch", i)
				}
				for s := range ww.Stations {
					if len(gw.Stations[s].Ring3D) != len(ww.Stations[s].Ring3D) {
						t.Fatalf("wing[%d] station[%d] len mismatch", i, s)
					}
					for k := range ww.Stations[s].Ring3D {
						if gw.Stations[s].Ring3D[k] != ww.Stations[s].Ring3D[k] {
							t.Fatalf("wing[%d] station[%d] pt[%d] mismatch", i, s, k)
						}
					}
				}
			}
		})
	}
}

func TestEvaluateParallelErrorDeterminism(t *testing.T) {
	badSpecs := []model.FuselageSpec{
		{ID: "bad_0"},
		{ID: "bad_1"},
	}
	_, errSeq := EvaluateFuselagesParallel(badSpecs, 16, 1)
	_, errPar := EvaluateFuselagesParallel(badSpecs, 16, 4)
	if errSeq == nil || errPar == nil || errSeq.Error() != errPar.Error() {
		t.Fatalf("error mismatch: seq=%v par=%v", errSeq, errPar)
	}
}
