package app

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestLiveMass_UnifiedAdditiveSAWEAndCGPreservation(t *testing.T) {
	m := kinematics.NewBlankAircraft("Wave2-A1-UAV", "uav")
	m.Geometry.Fuselages = []model.FuselageSpec{
		{
			ID: "pod", Name: "Pod", Role: "fuselage",
			Sections: []model.FuselageSection{
				{StationX: 0.0, Width: 0.16, Height: 0.14},
				{StationX: 1.0, Width: 0.16, Height: 0.14},
			},
		},
	}
	m.Geometry.Wings = []model.WingSpec{
		{
			ID: "wing", Name: "Main Wing", Role: "main_wing", Symmetric: true,
			OriginCAD: math3d.Vec3{X: 0.35, Y: 0, Z: 0.04},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 0.30, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
				{SpanY: 1.0, Chord: 0.24, Airfoil: model.AirfoilSpec{Type: "naca4", Code: "2412"}},
			},
		},
	}
	m.MassItems = []model.MassItem{
		{ID: "batt", Name: "Battery", Category: "systems", MassKg: 1.5, CGCAD: math3d.Vec3{X: 0.30, Y: 0, Z: 0}},
		{ID: "pay", Name: "Payload", Category: "payload", MassKg: 0.8, CGCAD: math3d.Vec3{X: 0.20, Y: 0, Z: 0}},
	}
	m.Propulsion = []model.PropulsionSpec{
		{
			ID: "booster", Name: "Booster", Type: "rocket", Count: 1,
			ThrustPointCAD: math3d.Vec3{X: 0.90, Y: 0, Z: 0},
			MaxThrustN: 500, IspS: 210, BurnTimeS: 3.0, PropMassKg: 1.0, IsSolid: true,
		},
	}
	RecomputeReferenceGeom(m)
	m.Ref.MRCCAD = math3d.Vec3{X: 0.42, Y: 0, Z: 0.01}

	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	// Install hardware alongside existing MassItems -> must NOT be silently dropped!
	ctrl.SetHardwareLayout(&hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{
			{
				ID: "imu", Name: "IMU", Category: hardware.CategoryAvionics,
				PositionCAD: math3d.Vec3{X: 0.35, Y: 0, Z: 0.02},
				LengthM: 0.08, WidthM: 0.06, HeightM: 0.04, DryMassKg: 0.50,
			},
		},
	})
	ctrl.CancelBackgroundRefresh()
	ctrl.RefreshLivePhysics(context.Background())

	snap := ctrl.SnapshotLivePhysics()
	// 1.5 (batt) + 0.8 (pay) + 0.5 (hw imu) + 1.0 (rocket prop) + 0.18 (rocket dry) = 3.98 kg.
	if math.Abs(snap.LiveMass.MassKg-3.98) > 0.02 {
		t.Fatalf("expected additive mass 3.98 kg (zero hardware drop), got %.3f", snap.LiveMass.MassKg)
	}
	if len(snap.LiveSAWE.Rows) < 5 {
		t.Fatalf("expected >=5 SAWE rows in LivePhysicsSnapshot, got %d", len(snap.LiveSAWE.Rows))
	}
	if len(snap.LiveCGEnvelope.Points) < 10 {
		t.Fatalf("expected >=10 CGEnvelope points in LivePhysicsSnapshot, got %d", len(snap.LiveCGEnvelope.Points))
	}

	// Enable OML areal density -> mass must increase measurably.
	baseMass := snap.LiveMass.MassKg
	ctrl.SetOMLArealDensity(800.0, 600.0)
	ctrl.CancelBackgroundRefresh()
	ctrl.RefreshLivePhysics(context.Background())
	afterOML := ctrl.LiveSAWEBreakdown()
	if afterOML.TotalMassKg <= baseMass+0.3 {
		t.Fatalf("expected OML areal density to add >0.3 kg, got %.3f -> %.3f", baseMass, afterOML.TotalMassKg)
	}

	// Geometry edit must preserve established MRCCAD (no RecomputeReferenceGeom CG reset).
	beforeMRC := ctrl.Store.Snapshot().Ref.MRCCAD
	if !ctrl.SetFuselageAxisDimension(0, 0, 1.25) {
		t.Fatalf("SetFuselageAxisDimension returned false")
	}
	afterMRC := ctrl.Store.Snapshot().Ref.MRCCAD
	if math.Abs(afterMRC.X-beforeMRC.X) > 1e-6 {
		t.Fatalf("SetFuselageAxisDimension reset MRCCAD.X from %.4f to %.4f", beforeMRC.X, afterMRC.X)
	}
}

func TestLiveMass_AddHardwareFromCatalogOnRef1C172IncreasesRollupMass(t *testing.T) {
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(ref1_c172): %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	beforeMass := ctrl.LiveMassRollup().Inertia.MassKg
	if beforeMass <= 0 {
		t.Fatalf("expected positive ref1_c172 baseline rollup mass, got %.3f", beforeMass)
	}

	added, err := ctrl.AddHardwareFromCatalog("payload_pod_standard")
	if err != nil || added == nil {
		t.Fatalf("AddHardwareFromCatalog(payload_pod_standard) failed: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	ctrl.RefreshLivePhysics(context.Background())

	afterMass := ctrl.LiveMassRollup().Inertia.MassKg
	if afterMass <= beforeMass {
		t.Fatalf("expected AddHardwareFromCatalog on ref1_c172 to increase LiveMassRollup().Inertia.MassKg: before=%.3f after=%.3f",
			beforeMass, afterMass)
	}
}
