//go:build internal_research

package hardware_test

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertFinite(t *testing.T, label string, v float64) {
	t.Helper()
	if math.IsNaN(v) || math.IsInf(v, 0) {
		t.Errorf("%s = %v, want finite number", label, v)
	}
}

func assertMassReportFinite(t *testing.T, label string, rep hardware.BuiltUpMassReport) {
	t.Helper()
	assertFinite(t, label+".AirframeStructKg", rep.AirframeStructKg)
	assertFinite(t, label+".HardwareDryKg", rep.HardwareDryKg)
	assertFinite(t, label+".FuelMassKg", rep.FuelMassKg)
	assertFinite(t, label+".OEWKg", rep.OEWKg)
	assertFinite(t, label+".TotalMassKg", rep.TotalMassKg)
	assertFinite(t, label+".WettedAreaM2", rep.WettedAreaM2)
	assertFinite(t, label+".CG.X", rep.CG.X)
	assertFinite(t, label+".CG.Y", rep.CG.Y)
	assertFinite(t, label+".CG.Z", rep.CG.Z)
	assertFinite(t, label+".CGShiftM", rep.CGShiftM)
	assertFinite(t, label+".Ixx", rep.Ixx)
	assertFinite(t, label+".Iyy", rep.Iyy)
	assertFinite(t, label+".Izz", rep.Izz)
	assertFinite(t, label+".Ixz", rep.Ixz)
	for i, pt := range rep.PotatoEnvelope {
		assertFinite(t, label+".Potato.TotalMassKg", pt.TotalMassKg)
		assertFinite(t, label+".Potato.CG.X", pt.CG.X)
		if i > 0 && pt.TotalMassKg+1e-6 < rep.PotatoEnvelope[i-1].TotalMassKg {
			t.Errorf("%s potato envelope mass decreased at index %d: %.2f < %.2f",
				label, i, pt.TotalMassKg, rep.PotatoEnvelope[i-1].TotalMassKg)
		}
	}
}

func assertPlumbingFinite(t *testing.T, label string, rep hardware.PropulsionPlumbingReport) {
	t.Helper()
	assertFinite(t, label+".Mach", rep.Mach)
	assertFinite(t, label+".TotalFuelCapacityKg", rep.TotalFuelCapacityKg)
	assertFinite(t, label+".InletRecoveryEta", rep.InletRecoveryEta)
	assertFinite(t, label+".InstalledThrustScale", rep.InstalledThrustScale)
	assertFinite(t, label+".TSFCFactor", rep.TSFCFactor)
	for _, at := range rep.AirTunnels {
		assertFinite(t, label+".AirTunnel.InletRecoveryEta", at.InletRecoveryEta)
		assertFinite(t, label+".AirTunnel.ThrustScale", at.ThrustScale)
		assertFinite(t, label+".AirTunnel.TSFCFactor", at.TSFCFactor)
		assertFinite(t, label+".AirTunnel.AreaRatio", at.AreaRatio)
	}
	for _, fp := range rep.FuelPipes {
		assertFinite(t, label+".FuelPipe.LengthM", fp.LengthM)
		assertFinite(t, label+".FuelPipe.PipeODmm", fp.PipeODmm)
		assertFinite(t, label+".FuelPipe.MaxFlowLMin", fp.MaxFlowLMin)
		for _, wp := range fp.Waypoints {
			assertFinite(t, label+".FuelPipe.WP.X", wp.X)
			assertFinite(t, label+".FuelPipe.WP.Y", wp.Y)
			assertFinite(t, label+".FuelPipe.WP.Z", wp.Z)
		}
	}
}

func TestEmptyAircraftAndEmptyManifest(t *testing.T) {
	t.Parallel()

	models := []struct {
		name string
		m    *model.AircraftModel
	}{
		{"nil_model", nil},
		{"empty_struct", &model.AircraftModel{}},
	}
	layouts := []struct {
		name string
		l    *hardware.HardwareLayout
	}{
		{"nil_layout", nil},
		{"empty_layout", &hardware.HardwareLayout{}},
	}

	for _, mc := range models {
		t.Run(mc.name, func(t *testing.T) {
			t.Parallel()
			def := hardware.DefaultLayoutForModel(mc.m)
			if def == nil {
				t.Fatalf("%s: DefaultLayoutForModel returned nil", mc.name)
			}
			for _, lc := range layouts {
				rep := hardware.AuditPackaging(mc.m, lc.l)
				assertFinite(t, mc.name+"/"+lc.name+".PowerMarginKW", rep.PowerMarginKW)
				assertFinite(t, mc.name+"/"+lc.name+".ThermalMarginKW", rep.ThermalMarginKW)

				mass := hardware.ComputeBuiltUpMass(mc.m, lc.l, "")
				assertMassReportFinite(t, mc.name+"/"+lc.name, mass)

				plumb := hardware.ComputePropulsionPlumbing(mc.m, lc.l, 0.85)
				assertPlumbingFinite(t, mc.name+"/"+lc.name, plumb)

				deltas := hardware.ComputeCoupledDeltas(mc.m, lc.l, 0.85)
				assertFinite(t, mc.name+"/"+lc.name+".DeltaCD0", deltas.DeltaCD0)
				assertFinite(t, mc.name+"/"+lc.name+".DeltaCDWave", deltas.DeltaCDWave)
				assertFinite(t, mc.name+"/"+lc.name+".DeltaRCSdB", deltas.DeltaRCSdB)
				assertFinite(t, mc.name+"/"+lc.name+".TotalThrustSLkN", deltas.TotalThrustSLkN)
				assertFinite(t, mc.name+"/"+lc.name+".InstalledTWR", deltas.InstalledTWR)
			}
		})
	}

	if meshes := hardware.BuildHardwareMeshes(nil, nil); len(meshes) != 0 {
		t.Errorf("BuildHardwareMeshes(nil) returned %d meshes, want 0", len(meshes))
	}
	if meshes := hardware.BuildHardwareMeshes(&hardware.HardwareLayout{}, nil); len(meshes) != 0 {
		t.Errorf("BuildHardwareMeshes(empty) returned %d meshes, want 0", len(meshes))
	}
}

func TestDisconnectedNetworksAndZeroLengthFuelPipe(t *testing.T) {
	t.Parallel()

	// 1. Internal air-breathing engine with NO intake duct and NO fuel tank.
	noIntakeNoFuel := &hardware.HardwareLayout{FuelFraction: 1.0}
	if _, err := noIntakeNoFuel.AddFromCatalog("f110_ge_129", "lone_engine", math3d.Vec3{X: 10.0, Y: 0, Z: 0}, false); err != nil {
		t.Fatalf("AddFromCatalog f110_ge_129: %v", err)
	}
	plumb := hardware.ComputePropulsionPlumbing(nil, noIntakeNoFuel, 0.85)
	assertPlumbingFinite(t, "disconnected_engine", plumb)
	if len(plumb.AirTunnels) != 1 || plumb.AirTunnels[0].Connected {
		t.Errorf("expected single disconnected air tunnel, got %+v", plumb.AirTunnels)
	}
	if plumb.FuelTankCount != 0 || len(plumb.FuelPipes) != 0 {
		t.Errorf("expected 0 tanks and 0 fuel pipes, got tanks=%d pipes=%d", plumb.FuelTankCount, len(plumb.FuelPipes))
	}
	if plumb.InstalledThrustScale >= 0.90 {
		t.Errorf("expected degraded InstalledThrustScale without intake, got %.3f", plumb.InstalledThrustScale)
	}

	// 2. Fuel tank colocated at exact same CAD center as engine (zero-length fuel pipe).
	colocated := &hardware.HardwareLayout{FuelFraction: 1.0}
	pos := math3d.Vec3{X: 8.0, Y: 0.0, Z: 0.0}
	if _, err := colocated.AddFromCatalog("f110_ge_129", "eng_zero", pos, false); err != nil {
		t.Fatalf("AddFromCatalog engine: %v", err)
	}
	if _, err := colocated.AddFromCatalog("fuselage_conformal_tank", "tank_zero", pos, false); err != nil {
		t.Fatalf("AddFromCatalog tank: %v", err)
	}
	plumbZero := hardware.ComputePropulsionPlumbing(nil, colocated, 0.85)
	assertPlumbingFinite(t, "zero_length_pipe", plumbZero)
	if len(plumbZero.FuelPipes) != 1 {
		t.Fatalf("expected 1 fuel pipe for colocated tank/engine, got %d", len(plumbZero.FuelPipes))
	}
	if plumbZero.FuelPipes[0].LengthM < 0 {
		t.Errorf("fuel pipe LengthM must be non-negative, got %v", plumbZero.FuelPipes[0].LengthM)
	}

	// 3. Disconnected electrical power & cooling bus (high-draw avionics, zero ECS/engine).
	powerOnly := &hardware.HardwareLayout{FuelFraction: 0.0}
	if _, err := powerOnly.AddFromCatalog("aesa_an_apg_77", "unpowered_radar", math3d.Vec3{X: 2.0, Y: 0, Z: 0}, false); err != nil {
		t.Fatalf("AddFromCatalog radar: %v", err)
	}
	audit := hardware.AuditPackaging(nil, powerOnly)
	assertFinite(t, "power_only.PowerMarginKW", audit.PowerMarginKW)
	assertFinite(t, "power_only.ThermalMarginKW", audit.ThermalMarginKW)
	if audit.Pass {
		t.Error("expected unpowered high-draw radar without generator/ECS to fail AuditPackaging")
	}
}

func TestExtremeFuelFractions(t *testing.T) {
	t.Parallel()

	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	base := hardware.DefaultLayoutForModel(f16)

	var reps [3]hardware.BuiltUpMassReport
	fracs := [3]float64{0.0, 0.5, 1.0}
	for i, frac := range fracs {
		l := base.Clone()
		l.FuelFraction = frac
		for j := range l.Items {
			l.Items[j].FuelFraction = frac
		}
		rep := hardware.ComputeBuiltUpMass(f16, l, "")
		assertMassReportFinite(t, "f16_fuel_frac", rep)
		if math.Abs(rep.TotalMassKg-(rep.OEWKg+rep.FuelMassKg)) > 1e-3 {
			t.Errorf("frac=%.1f mass conservation failed: Total=%.2f OEW=%.2f Fuel=%.2f",
				frac, rep.TotalMassKg, rep.OEWKg, rep.FuelMassKg)
		}
		if rep.Ixx <= 0 || rep.Iyy <= 0 || rep.Izz <= 0 || rep.Ixx*rep.Izz-rep.Ixz*rep.Ixz <= 0 {
			t.Errorf("frac=%.1f inertia tensor not positive definite: %+v", frac, rep)
		}
		reps[i] = rep
	}

	if reps[0].FuelMassKg != 0 {
		t.Errorf("expected 0 kg fuel at 0%%, got %.2f", reps[0].FuelMassKg)
	}
	if !(reps[0].TotalMassKg < reps[1].TotalMassKg && reps[1].TotalMassKg < reps[2].TotalMassKg) {
		t.Errorf("expected strictly increasing mass for 0%% < 50%% < 100%%, got %.1f, %.1f, %.1f",
			reps[0].TotalMassKg, reps[1].TotalMassKg, reps[2].TotalMassKg)
	}

	// Out-of-range and non-finite fuel fractions must remain finite and safe.
	for _, badFrac := range []float64{-0.5, 1.5, math.NaN(), math.Inf(1), math.Inf(-1)} {
		l := base.Clone()
		l.FuelFraction = badFrac
		for j := range l.Items {
			l.Items[j].FuelFraction = badFrac
		}
		rep := hardware.ComputeBuiltUpMass(f16, l, "")
		assertMassReportFinite(t, "f16_bad_fuel_frac", rep)
	}
}

func TestMeshAndOverlappingBodyGuards(t *testing.T) {
	t.Parallel()

	// 1. Mesh builder must sanitize NaN/Inf/negative dims and skip non-finite centers.
	badLayout := &hardware.HardwareLayout{
		Items: []hardware.HardwareItem{
			{
				ID:          "nan_dims",
				Name:        "NaN Dims",
				Category:    hardware.CategoryAvionics,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: 1, Y: 0, Z: 0},
				LengthM:     math.NaN(),
				WidthM:      math.Inf(1),
				HeightM:     -3.0,
			},
			{
				ID:          "nan_center",
				Name:        "NaN Center",
				Category:    hardware.CategoryEngine,
				Mount:       hardware.MountInternal,
				PositionCAD: math3d.Vec3{X: math.NaN(), Y: 0, Z: 0},
				LengthM:     1.0,
				WidthM:      1.0,
				HeightM:     1.0,
			},
		},
	}
	meshes := hardware.BuildHardwareMeshes(badLayout, nil)
	if len(meshes) != 1 || meshes[0].ItemID != "nan_dims" {
		t.Fatalf("expected only nan_dims mesh (nan_center skipped), got %+v", meshes)
	}
	vol := meshes[0].Mesh.Volume()
	assertFinite(t, "nan_dims.Volume", vol)
	if vol <= 0 || !meshes[0].Mesh.IsWatertight() {
		t.Errorf("sanitized nan_dims mesh should be watertight with positive volume, got vol=%v watertight=%v",
			vol, meshes[0].Mesh.IsWatertight())
	}

	// 2. Degenerate Arrow-X1 fuselage with zero/NaN length must not panic.
	for _, xEnd := range []float64{0.0, math.NaN()} {
		m := &model.AircraftModel{
			Meta: model.AircraftMetadata{ID: "arrow-x1", Name: "Arrow-X1"},
			Geometry: model.GeometryTree{
				Fuselages: []model.FuselageSpec{{
					ID: "fuse",
					Sections: []model.FuselageSection{
						{StationX: 0.0, Width: 1.0, Height: 1.0},
						{StationX: xEnd, Width: 1.0, Height: 1.0},
					},
				}},
			},
		}
		if l := hardware.DefaultLayoutForModel(m); l == nil {
			t.Errorf("DefaultLayoutForModel returned nil for degenerate Arrow-X1 xEnd=%v", xEnd)
		}
	}

	// 3. Reversed/NaN secondary fuselage sections must not panic or poison wetted area.
	primary := model.FuselageSpec{
		ID:   "primary",
		Role: "fuselage",
		Sections: []model.FuselageSection{
			{StationX: 0.0, Width: 0.2, Height: 0.2},
			{StationX: 10.0, Width: 2.2, Height: 1.8},
			{StationX: 14.0, Width: 0.8, Height: 0.6},
		},
	}
	reversed := model.FuselageSpec{
		ID:        "buried_rev",
		Role:      "nacelle",
		OriginCAD: math3d.Vec3{X: 2.0, Y: 0, Z: 0},
		Sections: []model.FuselageSection{
			{StationX: 7.0, Width: 0.6, Height: 0.5},
			{StationX: 1.0, Width: 0.6, Height: 0.5},
		},
	}
	nanSec := model.FuselageSpec{
		ID:   "nan_body",
		Role: "nacelle",
		Sections: []model.FuselageSection{
			{StationX: math.NaN(), Width: 0.5, Height: 0.5},
			{StationX: 5.0, Width: 0.5, Height: 0.5},
		},
	}
	mSingle := &model.AircraftModel{Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{primary}}}
	mRev := &model.AircraftModel{Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{primary, reversed}}}
	mNaN := &model.AircraftModel{Geometry: model.GeometryTree{Fuselages: []model.FuselageSpec{primary, nanSec}}}

	repSingle := hardware.ComputeBuiltUpMass(mSingle, nil, "")
	repRev := hardware.ComputeBuiltUpMass(mRev, nil, "")
	assertMassReportFinite(t, "reversed_buried", repRev)
	if math.Abs(repRev.WettedAreaM2-repSingle.WettedAreaM2) > 0.5 {
		t.Errorf("reversed buried nacelle inflated wetted area: single=%.2f rev=%.2f",
			repSingle.WettedAreaM2, repRev.WettedAreaM2)
	}
	repNaN := hardware.ComputeBuiltUpMass(mNaN, nil, "")
	assertMassReportFinite(t, "nan_secondary_body", repNaN)
}

func TestMachSweepNaNFreeCoupling(t *testing.T) {
	t.Parallel()

	f16, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}
	layout := hardware.DefaultLayoutForModel(f16)

	for _, mach := range []float64{0.0, 0.3, 0.85, 1.0, 1.2, 2.5, -1.0, math.NaN(), math.Inf(1), math.Inf(-1)} {
		plumb := hardware.ComputePropulsionPlumbing(f16, layout, mach)
		assertPlumbingFinite(t, "mach_sweep", plumb)

		d := hardware.ComputeCoupledDeltas(f16, layout, mach)
		assertFinite(t, "mach_sweep.DeltaCD0", d.DeltaCD0)
		assertFinite(t, "mach_sweep.DeltaCDWave", d.DeltaCDWave)
		assertFinite(t, "mach_sweep.DeltaRCSdB", d.DeltaRCSdB)
		assertFinite(t, "mach_sweep.DeltaCmThrust", d.DeltaCmThrust)
		assertFinite(t, "mach_sweep.TotalThrustSLkN", d.TotalThrustSLkN)
		assertFinite(t, "mach_sweep.InstalledTWR", d.InstalledTWR)
		assertFinite(t, "mach_sweep.InletRecoveryEta", d.InletRecoveryEta)
		assertFinite(t, "mach_sweep.InstalledThrustScale", d.InstalledThrustScale)
		assertFinite(t, "mach_sweep.TSFCFactor", d.TSFCFactor)
	}
}
