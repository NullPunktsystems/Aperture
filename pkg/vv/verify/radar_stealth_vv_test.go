//go:build internal_research

package verify_test

import (
	"context"
	"math"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/geom/mesh"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/radar/aesa"
	"github.com/NullPunktsystems/Aperture/pkg/radar/bridge"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ir"
	"github.com/NullPunktsystems/Aperture/pkg/radar/ram"
	"github.com/NullPunktsystems/Aperture/pkg/radar/rcs"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/vv"
)

func TestVV_RadarElectromagneticsTruth(t *testing.T) {
	const freqHz = 10e9 // X-band 10 GHz
	lambda := ram.Wavelength(freqHz)

	// 1. PEC 1m x 1m square plate normal incidence PO: exact sigma = 4*pi*A^2 / lambda^2
	plate := &mesh.PanelMesh{
		Vertices: []math3d.Vec3{
			{X: 0, Y: -0.5, Z: -0.5},
			{X: 0, Y: 0.5, Z: -0.5},
			{X: 0, Y: 0.5, Z: 0.5},
			{X: 0, Y: -0.5, Z: 0.5},
		},
		Faces: [][4]uint32{
			{0, 2, 1, 1}, // Outward normal -X (facing radar at az=0, el=0)
			{0, 3, 2, 2},
		},
		FaceIsTri: []bool{true, true},
		Normals:   []math3d.Vec3{{X: -1}, {X: -1}},
		Areas:     []float64{0.5, 0.5},
	}
	cfg := rcs.DefaultConfig()
	cfg.FreqHz = freqHz
	cfg.EnableSBR = false
	cfg.EnablePTD = false
	cfg.DefaultRAM = ram.PEC()

	solver := rcs.NewSolver(plate, cfg)
	// Look from -X toward +X (frontal nose-on az=0, el=0)
	ar := solver.SolveAspect(0, 0, nil)
	exactPlate := 4.0 * math.Pi * 1.0 / (lambda * lambda)
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "PEC 1m2 Plate PO", Unit: "m^2", RelTol: 1e-3}, exactPlate, ar.TotalM2); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}

	// 2. PEC Sphere (r = 0.5 m @ 3 GHz, kr = 31.4 >> 10) optical PO limit: sigma = pi * r^2
	sphere := mesh.BuildSphereMesh(0.5, 64, 96)
	sphCfg := cfg
	sphCfg.FreqHz = 3e9
	sphCfg.EnableShadowing = false
	sphSolver := rcs.NewSolver(sphere, sphCfg)
	sphRes := sphSolver.SolveAspect(37.0*math.Pi/180.0, 23.0*math.Pi/180.0, nil)
	exactSphere := math.Pi * 0.5 * 0.5
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "PEC Sphere PO", Unit: "m^2", RelTol: 0.02}, exactSphere, sphRes.TotalM2); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}

	// 3. Salisbury Screen RAM quarter-wave null at 10 GHz (< -30 dB reflection)
	sal := ram.SalisburyScreen(freqHz, 1.0)
	resp := sal.Evaluate(freqHz, 0.0)
	if resp.ReflectTEDB > -30.0 || resp.ReflectTMDB > -30.0 {
		t.Errorf("Salisbury Screen expected <-30 dB null at 10 GHz, got TE=%.2f dB TM=%.2f dB", resp.ReflectTEDB, resp.ReflectTMDB)
	}

	// 4. Exact closed-form Radar Range Equation (< 1e-10 relative error)
	pAvg, gTx, gRx, sigma, tInt, tSys, lSys, snr := 4000.0, 3162.27766, 3162.27766, 1.0, 0.05, 450.0, 2.0, 20.0
	const kB = 1.380649e-23
	wantR := math.Pow((pAvg*gTx*gRx*lambda*lambda*sigma*tInt)/(math.Pow(4*math.Pi, 3)*kB*tSys*lSys*snr), 0.25)
	gotR := aesa.FreeSpaceRangeM(pAvg, gTx, gRx, lambda, sigma, tInt, tSys, lSys, snr)
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "RadarRangeEquation", Unit: "m", RelTol: 1e-10}, wantR, gotR); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}

	// 5. Planck Blackbody Integral @ 1000 K vs Stefan-Boltzmann (sigma_SB * T^4 / pi)
	const tempK = 1000.0
	const sigmaSB = 5.670374419e-8
	wantRad := sigmaSB * math.Pow(tempK, 4) / math.Pi
	gotRad := ir.BandRadiance(tempK, 0.5e-6, 5.0e-6) +
		ir.BandRadiance(tempK, 5.0e-6, 20.0e-6) +
		ir.BandRadiance(tempK, 20.0e-6, 100.0e-6)
	if r := vv.CheckScalar(vv.ToleranceSpec{Name: "PlanckStefanBoltzmann", Unit: "W/(m2*sr)", RelTol: 0.01}, wantRad, gotRad); r.Verdict == vv.VerdictFail {
		t.Errorf("%s", r.Message)
	}
}

func TestVV_5thGenStealthVsF16Comparative(t *testing.T) {
	ctx := context.Background()

	stealthAc, err := bridge.Build5thGenStealthFighter()
	if err != nil {
		t.Fatalf("Build5thGenStealthFighter: %v", err)
	}
	f16Ac, err := refdata.Ref3F16()
	if err != nil {
		t.Fatalf("Ref3F16: %v", err)
	}

	stealthCfg := bridge.DefaultStealthEvalConfig()
	stealthCfg.SweepStepDeg = 10.0
	repStealth, err := bridge.EvaluateFighterRadarStealth(ctx, stealthAc, stealthCfg)
	if err != nil {
		t.Fatalf("EvaluateFighterRadarStealth(5thGen): %v", err)
	}

	f16Cfg := bridge.Default4thGenEvalConfig()
	f16Cfg.SweepStepDeg = 10.0
	repF16, err := bridge.EvaluateFighterRadarStealth(ctx, f16Ac, f16Cfg)
	if err != nil {
		t.Fatalf("EvaluateFighterRadarStealth(F16): %v", err)
	}

	frontalDropDB := repF16.RCS.Frontal.MeanDBSM - repStealth.RCS.Frontal.MeanDBSM
	t.Logf("Frontal X-band RCS: 5thGen=%.2f dBsm vs F-16=%.2f dBsm (reduction=%.2f dB)",
		repStealth.RCS.Frontal.MeanDBSM, repF16.RCS.Frontal.MeanDBSM, frontalDropDB)
	if frontalDropDB < 25.0 {
		t.Errorf("expected >25 dB frontal RCS reduction for 5th-Gen vs F-16, got %.2f dB", frontalDropDB)
	}
	if repStealth.IWBReport == nil || !repStealth.IWBReport.FitsInBay || !repStealth.IWBReport.FitsInFuselage {
		t.Errorf("expected 5th-Gen IWB loadout to fit cleanly: %+v", repStealth.IWBReport)
	}
	if len(repStealth.Engagements) == 0 || repStealth.Engagements[0].FirstLookDeltaKm <= 0 {
		t.Errorf("expected positive BVR First-Look advantage for 5th-Gen fighter: %+v", repStealth.Engagements)
	}
}
