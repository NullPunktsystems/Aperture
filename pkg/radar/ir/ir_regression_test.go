package ir_test

import (
	"math"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/aesa"
	"github.com/NullPunktsystems/Aperture/pkg/radar/engagement"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestIRSTHoistedExtinctionParityAndThreatLibraryIsolation(t *testing.T) {
	t.Parallel()

	sensor := ir.DefaultFighterIRST(ir.BandMWIR)
	rDet := ir.SolveIRSTDetectionRange(450.0, 8000.0, 0.45, sensor)
	if rDet <= 1000 || rDet >= 500e3 {
		t.Fatalf("unexpected IRST detection range: %g m", rDet)
	}
	tau := ir.AtmosphericTransmittance(sensor.Band, rDet, 8000.0, 0.45)
	irrad := 450.0 * tau / (rDet * rDet)
	thresh := sensor.NEI * sensor.SNRMin
	if relErr := math.Abs(irrad-thresh) / thresh; relErr > 1e-9 {
		t.Fatalf("SolveIRSTDetectionRange residual mismatch: irrad=%g thresh=%g relErr=%g", irrad, thresh, relErr)
	}

	cfg := ir.TargetConfig{AltM: 9000, Mach: 0.9, RelHumidity: 0.3, WetAreaM2: 110, NozzleType: ir.NozzleStealth2D}
	sig := ir.EvaluateSignature(cfg, sensor)
	if len(sig.PolarSamples) != 13 || sig.Beam != sig.PolarSamples[6] || sig.Beam.AzDeg != 90.0 {
		t.Fatalf("EvaluateSignature 90-deg beam mismatch: beam=%+v sample6=%+v", sig.Beam, sig.PolarSamples[6])
	}

	// AESA FitNoseAperture must include finite FuselageSpec.OriginCAD.X in BulkheadStationX.
	m := &model.AircraftModel{
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{{
				OriginCAD: math3d.Vec3{X: 5.0},
				Sections: []model.FuselageSection{
					{StationX: 0.0, Width: 0.2, Height: 0.2},
					{StationX: 10.0, Width: 1.6, Height: 1.4},
				},
			}},
		},
	}
	fit := aesa.FitNoseAperture(m, 0.10, 0.08)
	if math.Abs(fit.BulkheadStationX-6.0) > 1e-9 {
		t.Fatalf("FitNoseAperture BulkheadStationX = %g, want 6.0 (OriginCAD.X=5 + 1.0)", fit.BulkheadStationX)
	}

	// Concurrent callers mutating DefaultThreatLibrary() must be race-free and isolated.
	var wg sync.WaitGroup
	for g := 0; g < 8; g++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for i := 0; i < 25; i++ {
				threats := engagement.DefaultThreatLibrary()
				if len(threats) == 0 {
					t.Errorf("empty DefaultThreatLibrary")
					return
				}
				threats[0].ID = "mutated"
				threats[0].FrontalRCSM2 = float64(id + i)
			}
		}(g)
	}
	wg.Wait()
	if threats := engagement.DefaultThreatLibrary(); len(threats) == 0 || threats[0].ID == "mutated" {
		t.Fatalf("cached DefaultThreatLibrary leaked caller mutation: %+v", threats)
	}
}
