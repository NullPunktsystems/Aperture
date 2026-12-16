package mass

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func TestBuildUnifiedMassRollup_EmptyZeroFallback(t *testing.T) {
	t.Parallel()

	empty := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "blank", Name: "Blank", Classification: "uav"},
	}
	rollup := BuildUnifiedMassRollup(empty, nil, RollupOptions{FuelFraction: -1})
	if rollup.HasMass {
		t.Fatalf("expected HasMass=false on empty model, got true (mass=%.2f)", rollup.Inertia.MassKg)
	}
	if rollup.Inertia.MassKg != 0 {
		t.Fatalf("expected 0 kg on empty model (zero 1000 kg fallback), got %.2f", rollup.Inertia.MassKg)
	}
	if len(rollup.SAWE.Rows) != 0 {
		t.Fatalf("expected 0 SAWE rows on empty model, got %d", len(rollup.SAWE.Rows))
	}
}

func TestEstimateOMLMass_ArealDensityAndWallThickness(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "uav_oml", Name: "OML Test UAV", Classification: "uav"},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "pod", Name: "Center Pod", Role: "fuselage",
					SkinThicknessMM: 1.0, // 1.0 mm * 1600 kg/m^3 = 1600 g/m^2
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.20, Height: 0.20},
						{StationX: 1.0, Width: 0.20, Height: 0.20},
					},
				},
				{
					ID: "boom", Name: "Twin Boom", Role: "boom",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.4, Y: 0.5, Z: 0.0},
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.04, Height: 0.04},
						{StationX: 1.0, Width: 0.04, Height: 0.04},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID: "main_wing", Name: "Main Wing", Role: "main_wing",
					Symmetric: true,
					OriginCAD: math3d.Vec3{X: 0.3, Y: 0.0, Z: 0.05},
					Sections: []model.WingSection{
						{SpanY: 0.0, Chord: 0.30},
						{SpanY: 1.0, Chord: 0.30},
					},
				},
			},
		},
	}

	parts := EstimateOMLMass(m, OMLMassOptions{
		DensityKgM3:             1600.0, // CFRP
		DefaultFuselageArealGm2: 800.0,  // applies to boom (which has no SkinThicknessMM)
		DefaultWingArealGm2:     600.0,  // applies to main_wing
	})
	if len(parts) != 3 {
		t.Fatalf("expected 3 OML parts (pod, boom, main_wing), got %d: %+v", len(parts), parts)
	}

	// Pod: cylinder of diameter 0.20 m, length 1.0 m -> wetArea = pi * 0.20 * 1.0 = 0.6283185 m^2.
	// Mass = 0.6283185 * (1.0 mm / 1000) * 1600 = 1.00531 kg.
	pod := parts[0]
	wantPodWet := math.Pi * 0.20 * 1.0
	wantPodMass := wantPodWet * 1.6
	if math.Abs(pod.WetAreaM2-wantPodWet) > 1e-3 {
		t.Errorf("pod WetAreaM2 = %.5f, want %.5f", pod.WetAreaM2, wantPodWet)
	}
	if math.Abs(pod.ArealDensityGm2-1600.0) > 1e-6 {
		t.Errorf("pod ArealDensityGm2 = %.2f, want 1600.0", pod.ArealDensityGm2)
	}
	if math.Abs(pod.MassKg-wantPodMass) > 1e-3 {
		t.Errorf("pod MassKg = %.5f, want %.5f", pod.MassKg, wantPodMass)
	}

	// Symmetric twin boom: doubled wetArea, CG.Y == 0, positive parallel-axis Ixx.
	boom := parts[1]
	wantBoomWet := 2.0 * math.Pi * 0.04 * 1.0
	wantBoomMass := wantBoomWet * 0.8
	if math.Abs(boom.MassKg-wantBoomMass) > 1e-3 {
		t.Errorf("boom MassKg = %.5f, want %.5f", boom.MassKg, wantBoomMass)
	}
	if math.Abs(boom.CGCAD.Y) > 1e-9 {
		t.Errorf("symmetric twin boom CG.Y = %.6f, want 0", boom.CGCAD.Y)
	}
	if boom.LocalI.At(0, 0) <= boom.MassKg*0.25*0.9 {
		t.Errorf("expected twin boom parallel-axis Ixx >= m*y^2, got %.5f", boom.LocalI.At(0, 0))
	}

	// Main wing: planArea = 2 * 1.0 * 0.30 = 0.60 m^2, wetArea = 2.04 * 0.60 = 1.224 m^2.
	wing := parts[2]
	wantWingMass := 2.04 * 0.60 * 0.6
	if math.Abs(wing.MassKg-wantWingMass) > 1e-3 {
		t.Errorf("wing MassKg = %.5f, want %.5f", wing.MassKg, wantWingMass)
	}
}

func TestBuildUnifiedMassRollup_AdditiveUAVAndRocketSAWEAndCGEnvelope(t *testing.T) {
	t.Parallel()

	// Build a rocket-boosted UAV combining ALL 5 mass sources:
	// OML shell + 3D store + Hardware (dry + fuel) + Discrete MassItem + Rocket Motor (dry + propellant).
	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "rocket_uav", Name: "Rocket-Boosted UAV", Classification: "uav"},
		Ref:  model.ReferenceGeom{SRef: 0.60, BRef: 2.0, CRef: 0.30, MRCCAD: math3d.Vec3{X: 0.50, Y: 0, Z: 0}},
		Geometry: model.GeometryTree{
			Fuselages: []model.FuselageSpec{
				{
					ID: "body", Name: "Airframe Tube", Role: "fuselage",
					SkinThicknessMM: 1.0,
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 0.10, Height: 0.10},
						{StationX: 1.2, Width: 0.10, Height: 0.10},
					},
				},
			},
			Wings: []model.WingSpec{
				{
					ID: "fins", Name: "Radial Fins", Role: "vstab",
					RadialCount: 4, SkinThicknessMM: 1.0,
					OriginCAD: math3d.Vec3{X: 0.95, Y: 0, Z: 0},
					Sections: []model.WingSection{
						{SpanY: 0.05, Chord: 0.15},
						{SpanY: 0.18, Chord: 0.08},
					},
				},
			},
			Stores: []model.StoreSpec{
				{
					ID: "sensor_pod", Name: "Underwing Sensor",
					MountCAD: math3d.Vec3{X: 0.35, Y: 0.25, Z: -0.05},
					Length: 0.25, Diameter: 0.08, MassKg: 0.40, Symmetric: true,
				},
			},
		},
		MassItems: []model.MassItem{
			{ID: "avionics", Name: "Avionics Bay", Category: "systems", MassKg: 0.80, CGCAD: math3d.Vec3{X: 0.25, Y: 0, Z: 0}},
			{ID: "payload_cam", Name: "Nose Camera", Category: "payload", MassKg: 0.50, CGCAD: math3d.Vec3{X: 0.15, Y: 0, Z: 0}},
		},
		Propulsion: []model.PropulsionSpec{
			{
				ID: "srm_1", Name: "Solid Booster", Type: "rocket", Count: 1,
				ThrustPointCAD: math3d.Vec3{X: 1.05, Y: 0, Z: 0},
				MaxThrustN: 1200, IspS: 230, BurnTimeS: 4.0, PropMassKg: 2.0, IsSolid: true,
			},
		},
	}

	hw := &hardware.HardwareLayout{
		FuelFraction: 1.0,
		Items: []hardware.HardwareItem{
			{
				ID: "hw_battery", Name: "Telemetry Battery", Category: hardware.CategoryAvionics,
				PositionCAD: math3d.Vec3{X: 0.40, Y: 0, Z: 0},
				LengthM: 0.15, WidthM: 0.06, HeightM: 0.05, DryMassKg: 0.60,
			},
			{
				ID: "hw_aux_tank", Name: "Aux Fuel Tank", Category: hardware.CategoryFuel,
				PositionCAD: math3d.Vec3{X: 0.70, Y: 0, Z: 0},
				LengthM: 0.20, WidthM: 0.08, HeightM: 0.08, DryMassKg: 0.15, FuelCapacityKg: 0.50, FuelFraction: 1.0,
			},
		},
	}

	rollup := BuildUnifiedMassRollup(m, hw, RollupOptions{
		OML:           OMLMassOptions{DensityKgM3: 1600.0},
		FuelFraction:  -1,
		FwdLimitMAC:   -50.0,
		AftLimitMAC:   250.0,
		EnvelopeSteps: 8,
	})

	if !rollup.HasMass {
		t.Fatal("expected HasMass=true")
	}

	// Verify all 5 sources are present in SAWE breakdown (zero silent hardware drop!).
	sources := map[string]bool{}
	var sumRowMass, sumPct, sumIxx, sumIyy, sumIzz float64
	for _, r := range rollup.SAWE.Rows {
		sources[r.Source] = true
		sumRowMass += r.MassKg
		sumPct += r.PctMTOW
		sumIxx += r.IxxKgM2
		sumIyy += r.IyyKgM2
		sumIzz += r.IzzKgM2
	}
	for _, wantSrc := range []string{"oml_shell", "store_3d", "hardware", "mass_item", "propulsion"} {
		if !sources[wantSrc] {
			t.Errorf("missing expected source %q in SAWE rows: %+v", wantSrc, rollup.SAWE.Rows)
		}
	}

	// Check conservation: sum(rows) == TotalMassKg, sum(PctMTOW) == 100%, rocket motor DryMassKg included.
	if math.Abs(sumRowMass-rollup.SAWE.TotalMassKg) > 1e-6 {
		t.Errorf("sum(SAWE.Rows.MassKg)=%.6f != TotalMassKg=%.6f", sumRowMass, rollup.SAWE.TotalMassKg)
	}
	if math.Abs(sumPct-100.0) > 1e-6 {
		t.Errorf("sum(SAWE.Rows.PctMTOW)=%.6f, want 100.0", sumPct)
	}
	wantRocketDry := RocketMotorDryMassKg(m.Propulsion[0], 0)
	if math.Abs(wantRocketDry-0.36) > 1e-6 {
		t.Errorf("RocketMotorDryMassKg = %.4f, want 0.36", wantRocketDry)
	}
	// Fuel + propellant = 2.0 (rocket) + 0.50 (hw aux tank) = 2.50 kg.
	if math.Abs(rollup.SAWE.FuelMassKg-2.50) > 1e-6 {
		t.Errorf("FuelMassKg = %.4f, want 2.50", rollup.SAWE.FuelMassKg)
	}
	// Parallel-axis inertia must be positive and finite.
	if rollup.SAWE.IxxKgM2 <= 0 || rollup.SAWE.IyyKgM2 <= 0 || rollup.SAWE.IzzKgM2 <= 0 {
		t.Errorf("expected positive SAWE inertia tensor, got Ixx=%.4f Iyy=%.4f Izz=%.4f",
			rollup.SAWE.IxxKgM2, rollup.SAWE.IyyKgM2, rollup.SAWE.IzzKgM2)
	}
	if math.Abs(sumIyy-rollup.SAWE.IyyKgM2) > 1e-3 {
		t.Errorf("sum(row.Iyy)=%.4f != SAWE.Iyy=%.4f", sumIyy, rollup.SAWE.IyyKgM2)
	}

	// CG-burn envelope: 9 burn steps (0..8) + 1 BOW zero-payload point = 10 points.
	if len(rollup.CGEnvelope.Points) != 10 {
		t.Fatalf("expected 10 CGEnvelope points (9 burn + 1 BOW), got %d", len(rollup.CGEnvelope.Points))
	}
	// Burning aft rocket propellant (at X=1.05 m) must shift CG forward (DryCGCAD.X < CGCAD.X).
	if rollup.SAWE.DryCGCAD.X >= rollup.SAWE.CGCAD.X {
		t.Errorf("expected burning aft propellant to shift CG forward: wet=%.4f dry=%.4f",
			rollup.SAWE.CGCAD.X, rollup.SAWE.DryCGCAD.X)
	}
	firstPt := rollup.CGEnvelope.Points[0]
	burnoutPt := rollup.CGEnvelope.Points[8]
	if burnoutPt.CGXCAD >= firstPt.CGXCAD {
		t.Errorf("expected CGEnvelope burnout CG.X (%.4f) < wet CG.X (%.4f)", burnoutPt.CGXCAD, firstPt.CGXCAD)
	}
	if burnoutPt.MassKg >= firstPt.MassKg {
		t.Errorf("expected CGEnvelope burnout mass (%.3f) < wet mass (%.3f)", burnoutPt.MassKg, firstPt.MassKg)
	}
}

func TestBuildUnifiedMassRollup_NonFiniteGuards(t *testing.T) {
	t.Parallel()

	m := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "nan_guard", Name: "NaN Guard"},
		MassItems: []model.MassItem{
			{ID: "bad_mass", Category: "structure", MassKg: math.NaN(), CGCAD: math3d.Vec3{X: 1}},
			{ID: "bad_cg", Category: "structure", MassKg: 10, CGCAD: math3d.Vec3{X: math.Inf(1)}},
			{ID: "good", Category: "structure", MassKg: 5.0, CGCAD: math3d.Vec3{X: 2.0}},
		},
	}
	r := BuildUnifiedMassRollup(m, nil, RollupOptions{FuelFraction: -1})
	if !r.HasMass || math.Abs(r.Inertia.MassKg-5.0) > 1e-9 || !r.Inertia.CGCAD.IsFinite() {
		t.Fatalf("expected finite 5.0 kg rollup ignoring NaN/Inf items, got %+v", r.Inertia)
	}
}
