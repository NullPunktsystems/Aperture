package sawe_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/mass/sawe"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestSAWELedgerEnvelopeAndWeighingReconciliation(t *testing.T) {
	t.Parallel()

	f16, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	hw := hardware.DefaultLayoutForModel(f16)
	ledger, err := sawe.BuildFromAircraft(f16, hw)
	if err != nil {
		t.Fatalf("BuildFromAircraft: %v", err)
	}
	if ledger.BOWKg <= 0 || ledger.TotalMassKg <= 0 || ledger.TotalSigmaKg <= 0 {
		t.Fatalf("invalid ledger totals: %+v", ledger)
	}
	if ledger.IxxKgM2 <= 0 || ledger.IyyKgM2 <= 0 || ledger.IzzKgM2 <= 0 {
		t.Fatalf("expected positive parallel-axis inertia tensor, got Ixx=%.1f Iyy=%.1f Izz=%.1f",
			ledger.IxxKgM2, ledger.IyyKgM2, ledger.IzzKgM2)
	}
	if len(ledger.Groups) < 4 {
		t.Fatalf("expected >=4 SAWE RP8 groups, got %d", len(ledger.Groups))
	}

	env, err := sawe.ComputeOperationalEnvelope(
		ledger,
		3200.0,
		1800.0,
		math3d.Vec3{X: 7.4, Y: 0, Z: 0},
		math3d.Vec3{X: 8.1, Y: 0, Z: -0.3},
		6.2,
		3.45,
	)
	if err != nil {
		t.Fatalf("ComputeOperationalEnvelope: %v", err)
	}
	if env.MTOW.MassKg <= env.ZFW.MassKg || env.ZFW.MassKg <= env.BOW.MassKg {
		t.Fatalf("expected MTOW > ZFW > BOW, got %+v", env)
	}
	if len(env.FuelBurnPath) != 6 {
		t.Fatalf("expected 6 fuel-burn trajectory points, got %d", len(env.FuelBurnPath))
	}

	// SAWE RP A-13 3-point scale weighing reconciliation within 2% tolerance.
	noseX, mainX := 3.5, 8.6
	noseFrac := (mainX - ledger.CGCAD.X) / (mainX - noseX)
	if noseFrac < 0.05 || noseFrac > 0.45 {
		noseFrac = 0.18
	}
	measTotal := ledger.BOWKg * 1.008 // +0.8% as-built variance
	noseKg := measTotal * noseFrac
	mainEach := 0.5 * (measTotal - noseKg)
	rec, err := sawe.ReconcileWeighing(ledger, noseKg, mainEach, mainEach, noseX, mainX, 1.2, 2.0)
	if err != nil {
		t.Fatalf("ReconcileWeighing: %v", err)
	}
	if !rec.WithinTolerance || math.Abs(rec.DeltaMassPct-0.8) > 0.05 {
		t.Fatalf("unexpected SAWE A-13 reconciliation: %+v", rec)
	}
}
