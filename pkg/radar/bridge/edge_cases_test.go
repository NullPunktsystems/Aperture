package bridge

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/radar/aesa"
	"github.com/NullPunktsystems/Aperture/pkg/radar/engagement"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Aperture/pkg/radar/iwb"
	"github.com/NullPunktsystems/Aperture/pkg/radar/lidar"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func assertFinite(t *testing.T, label string, v float64) {
	t.Helper()
	if math.IsNaN(v) || math.IsInf(v, 0) {
		t.Errorf("%s = %v, want finite", label, v)
	}
}

func assertFiniteVec3(t *testing.T, label string, v math3d.Vec3) {
	t.Helper()
	assertFinite(t, label+".X", v.X)
	assertFinite(t, label+".Y", v.Y)
	assertFinite(t, label+".Z", v.Z)
}

func assertFiniteReport(t *testing.T, label string, rep *FighterEvalReport) {
	t.Helper()
	if rep == nil {
		t.Fatalf("%s: nil report", label)
	}
	assertFinite(t, label+".ExhaustTempK", rep.ExhaustTempK)
	if rep.RCS != nil {
		assertFinite(t, label+".RCS.Frontal.MedianM2", rep.RCS.Frontal.MedianM2)
		assertFinite(t, label+".RCS.Frontal.MedianDBSM", rep.RCS.Frontal.MedianDBSM)
		assertFinite(t, label+".RCS.Frontal.MeanDBSM", rep.RCS.Frontal.MeanDBSM)
		assertFinite(t, label+".RCS.Frontal.PeakDBSM", rep.RCS.Frontal.PeakDBSM)
		for i, s := range rep.RCS.Samples {
			assertFinite(t, label+".RCS.Sample.TotalM2", s.TotalM2)
			assertFinite(t, label+".RCS.Sample.TotalDBSM", s.TotalDBSM)
			if i > 20 {
				break
			}
		}
	}
	assertFinite(t, label+".StealthAudit.PlanformAlignmentScore", rep.StealthAudit.PlanformAlignmentScore)
	assertFinite(t, label+".StealthAudit.IWBDoorClosedDBSM", rep.StealthAudit.IWBDoorClosedDBSM)
	assertFinite(t, label+".StealthAudit.IWBDoorOpenDBSM", rep.StealthAudit.IWBDoorOpenDBSM)
	assertFinite(t, label+".StealthAudit.IWBDoorSpikeDeltaDB", rep.StealthAudit.IWBDoorSpikeDeltaDB)
	for _, tc := range rep.StealthAudit.TailCantChecks {
		assertFinite(t, label+".TailCant.CantAngleDeg", tc.CantAngleDeg)
	}
	for _, ic := range rep.StealthAudit.IntakeLOSChecks {
		assertFinite(t, label+".IntakeLOS.ObscuredFraction", ic.ObscuredFraction)
		assertFinite(t, label+".IntakeLOS.EstCavityDBSM", ic.EstCavityDBSM)
	}
	for _, irRep := range []ir.SignatureReport{rep.IRMWIR, rep.IRLWIR} {
		assertFinite(t, label+".IR.SkinTempK", irRep.SkinTempK)
		for _, asp := range []ir.AspectSignature{irRep.NoseOn, irRep.Beam, irRep.TailOn} {
			assertFinite(t, label+".IR.TotalIntWsr", asp.TotalIntWsr)
			assertFinite(t, label+".IR.IRSTDetectRangeM", asp.IRSTDetectRangeM)
		}
	}
	assertFinite(t, label+".RadomeFit.EquivDiaM", rep.RadomeFit.EquivDiaM)
	assertFinite(t, label+".RadomeFit.PhysicalAreaM2", rep.RadomeFit.PhysicalAreaM2)
	assertFinite(t, label+".RadarMetrics.WavelengthM", rep.RadarMetrics.WavelengthM)
	assertFinite(t, label+".RadarMetrics.GainTxDB", rep.RadarMetrics.GainTxDB)
	assertFinite(t, label+".RadarMetrics.GainRxDB", rep.RadarMetrics.GainRxDB)
	assertFinite(t, label+".RadarMetrics.SystemNoiseTempK", rep.RadarMetrics.SystemNoiseTempK)
	if rep.IWBReport != nil {
		assertFinite(t, label+".IWB.TotalOrdnanceMassKg", rep.IWBReport.TotalOrdnanceMassKg)
		assertFinite(t, label+".IWB.PackingFillFraction", rep.IWBReport.PackingFillFraction)
		assertFinite(t, label+".IWB.ExternalDeltaCD0", rep.IWBReport.ExternalDeltaCD0)
		assertFinite(t, label+".IWB.ExternalRCSPenaltyDB", rep.IWBReport.ExternalRCSPenaltyDB)
		assertFiniteVec3(t, label+".IWB.ReleaseCGShiftCAD", rep.IWBReport.ReleaseCGShiftCAD)
	}
	for _, d := range rep.Engagements {
		assertFinite(t, label+".Duel.OwnDetectThreatKm", d.OwnDetectThreatKm)
		assertFinite(t, label+".Duel.ThreatDetectOwnKm", d.ThreatDetectOwnKm)
		assertFinite(t, label+".Duel.ThreatIRSTOwnKm", d.ThreatIRSTOwnKm)
		assertFinite(t, label+".Duel.FirstLookDeltaKm", d.FirstLookDeltaKm)
		assertFinite(t, label+".Duel.AdvantageRatio", d.AdvantageRatio)
		assertFinite(t, label+".Duel.ECMBurnThroughKm", d.ECMBurnThroughKm)
		assertFinite(t, label+".Duel.OwnRWRInterceptedKm", d.OwnRWRInterceptedKm)
	}
}

func TestEdgeCasesNilAndBlankAircraft(t *testing.T) {
	ctx := context.Background()

	// 1. Nil AircraftModel across all entry points
	if _, err := BuildAircraftPanelMesh(nil); err == nil {
		t.Errorf("BuildAircraftPanelMesh(nil) expected error")
	}
	if _, err := EvaluateFighterRadarStealth(ctx, nil, DefaultStealthEvalConfig()); err == nil {
		t.Errorf("EvaluateFighterRadarStealth(nil) expected error")
	}
	if _, err := lidar.BuildAircraftLiDARMesh(nil, ""); err == nil {
		t.Errorf("BuildAircraftLiDARMesh(nil) expected error")
	}
	if _, err := lidar.ComputeAircraftLiDARStealth(nil, "", lidar.DetectionConfig{}); err == nil {
		t.Errorf("ComputeAircraftLiDARStealth(nil) expected error")
	}

	auditNil := rcs.AuditStealth(nil, nil, rcs.AuditConfig{
		FreqHz:            math.NaN(),
		IWBApertureAreaM2: math.Inf(1),
		FrontalBaseDBSM:   math.Inf(-1),
	})
	assertFinite(t, "auditNil.IWBDoorClosedDBSM", auditNil.IWBDoorClosedDBSM)
	assertFinite(t, "auditNil.IWBDoorOpenDBSM", auditNil.IWBDoorOpenDBSM)
	assertFinite(t, "auditNil.IWBDoorSpikeDeltaDB", auditNil.IWBDoorSpikeDeltaDB)

	fitNil := aesa.FitNoseAperture(nil, math.NaN(), math.Inf(1))
	assertFinite(t, "fitNil.EquivDiaM", fitNil.EquivDiaM)
	assertFinite(t, "fitNil.PhysicalAreaM2", fitNil.PhysicalAreaM2)

	iwbNil := iwb.ValidateLoadout(nil, iwb.BaySpec{}, nil, math.NaN())
	assertFinite(t, "iwbNil.ExternalRCSPenaltyDB", iwbNil.ExternalRCSPenaltyDB)
	assertFinite(t, "iwbNil.PackingFillFraction", iwbNil.PackingFillFraction)

	// 2. Blank / empty AircraftModel (zero wings, zero fuselages, zero nacelles, zero mass, zero propulsion)
	blank := &model.AircraftModel{
		Meta: model.AircraftMetadata{ID: "blank_ac", Name: "Blank Aircraft"},
	}
	pm, err := BuildAircraftPanelMesh(blank)
	if err != nil {
		t.Fatalf("BuildAircraftPanelMesh(blank): %v", err)
	}
	if len(pm.Faces) != 0 {
		t.Fatalf("expected 0 faces for blank aircraft, got %d", len(pm.Faces))
	}

	rep, err := EvaluateFighterRadarStealth(nil, blank, FighterEvalConfig{
		FreqHz:        math.NaN(),
		AltM:          math.Inf(1),
		Mach:          math.NaN(),
		PLA:           math.Inf(-1),
		SweepStepDeg:  math.NaN(),
		EdgeRAMFactor: math.NaN(),
		IWB:           &iwb.BaySpec{ID: "empty_bay"},
		Loadout:       nil,
		Threats:       nil,
	})
	if err != nil {
		t.Fatalf("EvaluateFighterRadarStealth(blank): %v", err)
	}
	assertFiniteReport(t, "blank_aircraft", rep)

	if _, err := lidar.BuildAircraftLiDARMesh(blank, "lo_dark_matte"); err == nil {
		t.Errorf("BuildAircraftLiDARMesh(blank) expected error for zero facets")
	}
}

func TestEdgeCasesZeroTriangleAndCorruptMeshes(t *testing.T) {
	ctx := context.Background()
	nan := math.NaN()
	inf := math.Inf(1)

	meshes := map[string]*mesh.PanelMesh{
		"nil_mesh":   nil,
		"empty_mesh": {},
		"oob_indices": {
			Vertices: []math3d.Vec3{{X: 0, Y: 0, Z: 0}},
			Faces:    [][4]uint32{{0, 1, 2, 3}},
		},
		"nan_vertices": {
			Vertices:    []math3d.Vec3{{X: nan, Y: 0, Z: 0}, {X: 1, Y: inf, Z: 0}, {X: 0, Y: 1, Z: 0}},
			Faces:       [][4]uint32{{0, 1, 2, 0}},
			FaceIsTri:   []bool{true},
			Normals:     []math3d.Vec3{{X: 0, Y: 0, Z: nan}},
			ComponentID: []uint32{1},
			SurfaceID:   []uint32{1},
		},
	}

	for name, pm := range meshes {
		bvh := rcs.BuildBVH(pm)
		if bvh == nil {
			t.Fatalf("%s: BuildBVH returned nil", name)
		}
		cfg := rcs.DefaultConfig()
		cfg.FreqHz = -5e9
		cfg.EdgeRAMFactor = nan
		cfg.SBRGridN = -4
		solver := rcs.NewSolver(pm, cfg)
		sw, err := solver.Sweep360(ctx, 0.0, 45.0)
		if err != nil {
			t.Fatalf("%s: Sweep360 error: %v", name, err)
		}
		assertFinite(t, name+".Frontal.MedianM2", sw.Frontal.MedianM2)
		assertFinite(t, name+".Frontal.MedianDBSM", sw.Frontal.MedianDBSM)

		lm := lidar.BuildLiDARMeshFromPanelMesh(pm, name, "lo_dark_matte")
		if lm == nil {
			t.Fatalf("%s: BuildLiDARMeshFromPanelMesh returned nil", name)
		}
		if len(lm.Facets) != 0 {
			t.Errorf("%s: expected 0 valid LiDAR facets, got %d", name, len(lm.Facets))
		}
	}
}

func TestEdgeCasesExtremeFrequenciesAndRF(t *testing.T) {
	nan := math.NaN()
	inf := math.Inf(1)
	ninf := math.Inf(-1)

	// RAM frequency helpers
	for _, f := range []float64{0, -10e9, nan, inf, ninf, 0.1e9, 10e9, 100e9} {
		assertFinite(t, "ram.Wavelength", ram.Wavelength(f))
		assertFinite(t, "ram.WaveNumber", ram.WaveNumber(f))
		_ = ram.BandForFreq(f)
	}

	// AESA Derive, AtmosphericLoss, DetectionRange, RWRInterceptRange across extreme & degenerate inputs
	badRadar := aesa.RadarSpec{
		Name:              "ExtremeBadRadar",
		FreqHz:            nan,
		ApertureWidthM:    nan,
		ApertureHeightM:   ninf,
		TRPeakPowerW:      inf,
		DutyCycle:         nan,
		MaxScanDeg:        270.0, // sin(270) = -1 previously caused div-by-zero!
		TriangularLattice: true,
		TaylorSidelobeDB:  nan,
		NoiseFigureDB:     inf,
		SystemLossDB:      nan,
		CoherentIntTimeS:  ninf,
		SNRMinDB:          inf,
		LPIMode:           true,
		LPIProcessGainDB:  nan,
	}
	dm := badRadar.Derive()
	assertFinite(t, "badRadar.WavelengthM", dm.WavelengthM)
	assertFinite(t, "badRadar.LatticeSpacingM", dm.LatticeSpacingM)
	assertFinite(t, "badRadar.PeakPowerW", dm.PeakPowerW)
	assertFinite(t, "badRadar.AvgPowerW", dm.AvgPowerW)
	assertFinite(t, "badRadar.GainTxDB", dm.GainTxDB)
	assertFinite(t, "badRadar.GainRxDB", dm.GainRxDB)
	assertFinite(t, "badRadar.SystemNoiseTempK", dm.SystemNoiseTempK)

	for _, f := range []float64{0, -1e9, nan, inf, 0.1e9, 10e9, 100e9} {
		r := aesa.Default5thGenAESA(aesa.FitNoseAperture(nil, 0.14, 0.08))
		r.FreqHz = f
		d := r.Derive()
		assertFinite(t, "aesa.Derive.GainTxDB", d.GainTxDB)
		assertFinite(t, "aesa.Derive.BeamwidthAzDeg", d.BeamwidthAzDeg)

		assertFinite(t, "aesa.AtmoLoss", aesa.AtmosphericLossDBPerKm(f, nan, inf))

		res := r.DetectionRange(aesa.RangeCondition{
			TargetRCSM2:  1.0,
			ScanAngleDeg: nan,
			Mode:         aesa.ModeSearch,
			Swerling:     aesa.Swerling1,
			AltM:         inf,
			RainRateMmHr: nan,
			LookDown:     true,
		})
		assertFinite(t, "aesa.DetectionRangeM", res.DetectionRangeM)
		assertFinite(t, "aesa.FreeSpaceRangeM", res.FreeSpaceRangeM)
		assertFinite(t, "aesa.ScanLossDB", res.ScanLossDB)
		assertFinite(t, "aesa.AtmoLossTwoWayDB", res.AtmoLossTwoWayDB)

		assertFinite(t, "aesa.RWRIntercept", r.RWRInterceptRangeM(nan, inf))
	}

	assertFinite(t, "aesa.FreeSpaceRangeM.NaN", aesa.FreeSpaceRangeM(nan, inf, 1, 1, 1, 1, 1, 1, 1))
}

func TestEdgeCasesIRAndEngagementAndIWB(t *testing.T) {
	nan := math.NaN()
	inf := math.Inf(1)
	ninf := math.Inf(-1)

	// IR extreme / NaN / Inf temperatures, wavelengths, angles, altitudes, humidity
	assertFinite(t, "ir.Planck.NaN", ir.PlanckSpectralRadiance(nan, nan))
	assertFinite(t, "ir.Planck.Inf", ir.PlanckSpectralRadiance(inf, inf))
	assertFinite(t, "ir.Planck.Neg", ir.PlanckSpectralRadiance(-3e-6, -500))
	assertFinite(t, "ir.BandRad.NaN", ir.BandRadiance(nan, 3e-6, 5e-6))
	assertFinite(t, "ir.BandRad.Inf", ir.BandRadiance(inf, 3e-6, 5e-6))
	assertFinite(t, "ir.Eckert.NaN", ir.EckertSkinTempK(nan, inf, nan))
	assertFinite(t, "ir.Eckert.Neg", ir.EckertSkinTempK(-100, -5, -1))
	assertFinite(t, "ir.AtmoTrans.NaN", ir.AtmosphericTransmittance(ir.BandMWIR, nan, nan, nan))
	assertFinite(t, "ir.AtmoTrans.Inf", ir.AtmosphericTransmittance(ir.BandLWIR, inf, ninf, inf))

	badIRCfg := ir.TargetConfig{
		AltM:           nan,
		Mach:           inf,
		RelHumidity:    nan,
		WetAreaM2:      ninf,
		SkinEmissivity: inf,
		NozzleType:     ir.NozzleStealth2D,
		NozzleExitArea: nan,
		NozzleTempK:    inf,
		NozzleEmiss:    nan,
		PlumeTempK:     nan,
		PlumeLengthM:   inf,
		PlumeEmiss:     inf,
		AfterburnerOn:  true,
	}
	badSensor := ir.IRSTSpec{Name: "BadIRST", Band: ir.BandMWIR, NEI: nan, SNRMin: inf}
	asp := ir.EvaluateAspect(badIRCfg, badSensor, nan)
	assertFinite(t, "ir.Aspect.SkinTempK", asp.SkinTempK)
	assertFinite(t, "ir.Aspect.TotalIntWsr", asp.TotalIntWsr)
	assertFinite(t, "ir.Aspect.IRSTDetectRangeM", asp.IRSTDetectRangeM)

	repIR := ir.EvaluateSignature(badIRCfg, ir.DefaultFighterIRST(ir.BandMWIR))
	assertFinite(t, "ir.Sig.NoseOn", repIR.NoseOn.TotalIntWsr)
	assertFinite(t, "ir.Sig.TailOn", repIR.TailOn.IRSTDetectRangeM)

	// Engagement with nil RCS, nil IR, empty threats, NaN/Inf ECM and altitude
	bt := engagement.BurnThroughRangeM(aesa.RadarSpec{FreqHz: nan}, nan, engagement.ECMConfig{
		JammerERPWatts: inf,
		JammerBWHz:     nan,
		RadarBWHz:      inf,
		RequiredJSDB:   nan,
	})
	assertFinite(t, "engagement.BurnThrough", bt)

	duels := engagement.EvaluateEngagement(
		aesa.RadarSpec{FreqHz: nan},
		nil,
		nil,
		engagement.ECMConfig{JammerERPWatts: nan, JammerBWHz: nan, RadarBWHz: nan, RequiredJSDB: inf},
		nan,
		nil,
	)
	if len(duels) == 0 {
		t.Fatalf("expected default threat library when threats slice is empty")
	}
	for _, d := range duels {
		assertFinite(t, "duel.OwnDetect", d.OwnDetectThreatKm)
		assertFinite(t, "duel.ThreatDetect", d.ThreatDetectOwnKm)
		assertFinite(t, "duel.AdvantageRatio", d.AdvantageRatio)
		assertFinite(t, "duel.BurnThrough", d.ECMBurnThroughKm)
	}

	// IWB with corrupt aircraft model, NaN bay/ordnance, and empty loadout
	corruptModel := &model.AircraftModel{
		Ref: model.ReferenceGeom{SRef: nan},
		Geometry: model.GeometryTree{
			Wings: []model.WingSpec{
				{
					ID:   "bad_wing",
					Role: "main_wing",
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 4, SweepRad: math.Pi / 2},
						{SpanY: 5, Chord: nan, SweepRad: nan},
					},
				},
				{
					ID:   "bad_vtail",
					Role: "vtail",
					Sections: []model.WingSection{
						{SpanY: 0, Chord: 2, Dihedral: 0},
						{SpanY: 2, Chord: 1, Dihedral: nan},
					},
				},
			},
			Fuselages: []model.FuselageSpec{
				{
					ID: "bad_fus",
					Sections: []model.FuselageSection{
						{StationX: 0, Width: nan, Height: inf},
						{StationX: 10, Width: 2, Height: 2},
					},
				},
			},
			Nacelles: []model.NacelleSpec{
				{ID: "bad_nac", OriginCAD: math3d.Vec3{X: nan, Y: 0, Z: 0}, Length: inf, InletDia: nan},
			},
		},
		MassItems: []model.MassItem{
			{ID: "bad_mass", MassKg: nan, CGCAD: math3d.Vec3{X: inf, Y: 0, Z: 0}},
		},
	}

	corruptAudit := rcs.AuditStealth(corruptModel, nil, rcs.AuditConfig{FreqHz: 10e9})
	assertFinite(t, "corruptAudit.PlanformScore", corruptAudit.PlanformAlignmentScore)
	for _, tc := range corruptAudit.TailCantChecks {
		assertFinite(t, "corruptAudit.TailCant", tc.CantAngleDeg)
	}
	for _, ic := range corruptAudit.IntakeLOSChecks {
		assertFinite(t, "corruptAudit.IntakeLOS", ic.EstCavityDBSM)
	}

	corruptIWB := iwb.ValidateLoadout(corruptModel, iwb.BaySpec{
		ID:           "bad_bay",
		OriginCAD:    math3d.Vec3{X: nan, Y: inf, Z: 0},
		LengthM:      nan,
		WidthM:       inf,
		DepthM:       -2,
		ClearanceM:   nan,
		MaxPayloadKg: nan,
	}, []iwb.LoadoutEntry{
		{
			Ordnance: iwb.OrdnanceSpec{
				ID:            "bad_store",
				LengthM:       nan,
				FinSpanM:      inf,
				MassKg:        nan,
				ExternalCD0A:  inf,
				ExternalRCSM2: ninf,
			},
			Count: 2,
		},
	}, inf)
	assertFinite(t, "corruptIWB.TotalMass", corruptIWB.TotalOrdnanceMassKg)
	assertFinite(t, "corruptIWB.FillFraction", corruptIWB.PackingFillFraction)
	assertFinite(t, "corruptIWB.ExtDeltaCD0", corruptIWB.ExternalDeltaCD0)
	assertFinite(t, "corruptIWB.ExtRCSPenaltyDB", corruptIWB.ExternalRCSPenaltyDB)
	assertFiniteVec3(t, "corruptIWB.CGShift", corruptIWB.ReleaseCGShiftCAD)
}

func TestEdgeCasesLiDARExtremeConfigAndStealthFighter(t *testing.T) {
	stealth5g, err := Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}

	// Extreme RF frequencies (0.1 GHz and 100 GHz) on full 5th-gen pipeline
	ctx := context.Background()
	for _, freqHz := range []float64{0.1e9, 100e9} {
		cfg := DefaultStealthEvalConfig()
		cfg.FreqHz = freqHz
		cfg.SweepStepDeg = 45.0
		rep, err := EvaluateFighterRadarStealth(ctx, stealth5g, cfg)
		if err != nil {
			t.Fatalf("EvaluateFighterRadarStealth(%.1f GHz): %v", freqHz*1e-9, err)
		}
		assertFiniteReport(t, "stealth5g_extreme_freq", rep)
	}

	// LiDAR with NaN/Inf/zero DetectionConfig fields
	summary, err := lidar.ComputeAircraftLiDARStealth(stealth5g, "", lidar.DetectionConfig{
		Sensor:         lidar.SensorSpec{WavelengthNM: math.NaN()},
		Atmosphere:     lidar.AtmosphereSpec{VisibilityKM: math.Inf(-1)},
		AzimuthStepDeg: math.NaN(),
	})
	if err != nil {
		t.Fatalf("ComputeAircraftLiDARStealth(bad cfg): %v", err)
	}
	assertFinite(t, "lidar.MeanLCS_M2", summary.MeanLCS_M2)
	assertFinite(t, "lidar.MaxRange90M", summary.MaxRange90M)
}
