package montecarlo

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/refdata"
)

func TestAircraftEvalApogeeDimensionalConsistency(t *testing.T) {
	c172, err := refdata.Ref1C172()
	if err != nil {
		t.Fatalf("Ref1C172: %v", err)
	}

	// Run identical nominal condition for tFlight = 30 s vs tFlight = 60 s with zero wind.
	// Climb altitude gain (apogee - CruiseAltM) must scale linearly with tFlight via
	// specific excess power Ps = (T - D)*V/(m*g) [m/s] * tFlight [s] = [m].
	eval30, err := NewAircraftDispersionEvaluator(context.Background(), c172, AircraftEvalConfig{
		CruiseAltM:  1000.0,
		CruiseTAS:   55.0,
		FlightTimeS: 30.0,
	})
	if err != nil {
		t.Fatalf("NewAircraftDispersionEvaluator(30s): %v", err)
	}
	eval60, err := NewAircraftDispersionEvaluator(context.Background(), c172, AircraftEvalConfig{
		CruiseAltM:  1000.0,
		CruiseTAS:   55.0,
		FlightTimeS: 60.0,
	})
	if err != nil {
		t.Fatalf("NewAircraftDispersionEvaluator(60s): %v", err)
	}

	nom := map[string]float64{
		ParamWindGustUpMPS: 0.0,
	}
	out30, err := eval30(context.Background(), 0, nom)
	if err != nil {
		t.Fatalf("eval30: %v", err)
	}
	out60, err := eval60(context.Background(), 1, nom)
	if err != nil {
		t.Fatalf("eval60: %v", err)
	}

	dh30 := out30.Metrics["apogee_alt_m"] - 1000.0
	dh60 := out60.Metrics["apogee_alt_m"] - 1000.0
	if dh30 <= 20.0 {
		t.Fatalf("expected realistic climb gain over 30s (> 20 m), got %.2f m", dh30)
	}
	if math.Abs(dh60-2.0*dh30)/dh60 > 1e-6 {
		t.Fatalf("apogee climb gain not dimensionally linear in tFlight: dh(30s)=%.3f m, dh(60s)=%.3f m", dh30, dh60)
	}

	// Verify exact specific-excess-power relation:
	// with +2.0 m/s updraft over 30 s, apogee increases by exactly 60.0 m.
	nomUp := map[string]float64{
		ParamWindGustUpMPS: 2.0,
	}
	out30Up, err := eval30(context.Background(), 2, nomUp)
	if err != nil {
		t.Fatalf("eval30Up: %v", err)
	}
	if diff := (out30Up.Metrics["apogee_alt_m"] - out30.Metrics["apogee_alt_m"]) - 60.0; math.Abs(diff) > 1e-6 {
		t.Fatalf("expected +2 m/s updraft over 30 s to add 60.0 m, got delta=%.4f m", diff+60.0)
	}
}
