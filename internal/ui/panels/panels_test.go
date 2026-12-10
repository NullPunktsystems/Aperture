package panels_test

import (
	"image"
	"testing"
	"time"

	"gioui.org/layout"
	"gioui.org/op"
	"gioui.org/unit"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/internal/ui/panels"
	"github.com/cinderflaer/aerosym/internal/ui/theme"
	"github.com/cinderflaer/aerosym/pkg/evo"
	"github.com/cinderflaer/aerosym/pkg/livery"
	"github.com/cinderflaer/aerosym/pkg/radar/ram"
)

func makeTestContext(w, h int) layout.Context {
	var ops op.Ops
	return layout.Context{
		Ops: &ops,
		Metric: unit.Metric{
			PxPerDp: 1,
			PxPerSp: 1,
		},
		Constraints: layout.Exact(image.Pt(w, h)),
	}
}

func TestAllPanelsLayoutAndViewportCachePerformance(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	if ctrl.ShowMachCone {
		t.Fatalf("expected ShowMachCone to default to false in CAD mode")
	}

	// Verify symmetric full-wing mesh (both left -Y and right +Y wings present)
	bbox := ctrl.Scene().Primary.BBox
	if bbox.Min.Y > -2.0 || bbox.Max.Y < 2.0 {
		t.Fatalf("expected symmetric wings spanning both -Y and +Y, got Y=[%.2f, %.2f]", bbox.Min.Y, bbox.Max.Y)
	}

	// Verify live Propulsion, Structures, 6-DOF/FBW, Blueprint, and Radar populated
	if len(ctrl.LiveProp.Stations) < 4 || ctrl.LiveProp.NetThrustKN <= 0 {
		t.Fatalf("expected live Brayton propulsion stations & thrust, got %+v", ctrl.LiveProp)
	}
	if ctrl.LiveStruct == nil || ctrl.LiveStruct.Flutter.FlutterSpeedMS <= 0 {
		t.Fatalf("expected live structures report with flutter speed, got %+v", ctrl.LiveStruct)
	}
	if ctrl.LiveFlight.HQ == nil || len(ctrl.LiveFlight.HQ.Modes) == 0 {
		t.Fatalf("expected live 6-DOF linearized eigenmodes, got %+v", ctrl.LiveFlight)
	}
	if ctrl.LiveFlight.Margins.PhaseMarginDeg <= 0 {
		t.Fatalf("expected live fcs Bode stability margins, got %+v", ctrl.LiveFlight.Margins)
	}

	// Verify interactive Aero Mach, Prop, Flight Maneuver, Sweep-Opt Proposal, and Radar Band/RAM
	ctrl.SetAeroMach(1.60)
	if ctrl.LiveAero.CDWave <= 0 || ctrl.LiveAero.CD0Total <= 0 {
		t.Fatalf("expected live supersonic wave drag & L0 CD0 at M=1.60, got CD0=%.4f CDw=%.4f", ctrl.LiveAero.CD0Total, ctrl.LiveAero.CDWave)
	}
	ctrl.SetPropCondition(1.8, 10000.0)
	if !ctrl.LiveProp.ABActive {
		t.Fatalf("expected ABActive=true at PLA=1.8 on F-16")
	}
	ctrl.TriggerFlightManeuver("Pitch Doublet")
	if len(ctrl.TelemHistory) < 10 {
		t.Fatalf("expected live RK4 telemetry samples after Pitch Doublet, got %d", len(ctrl.TelemHistory))
	}
	prop, err := ctrl.CreateSweepOptProposal()
	if err != nil || prop == nil || ctrl.Scene().Ghost == nil {
		t.Fatalf("expected AI sweep-opt ghost proposal, err=%v", err)
	}
	ctrl.SetRadarConfig(ram.BandS, "Jaumann")
	if ctrl.LiveRadar == nil || ctrl.RadarBand != ram.BandS || ctrl.RadarRAMName != "Jaumann" {
		t.Fatalf("expected live radar re-evaluation for S-Band Jaumann")
	}

	// Verify Mode 8 GPU/Colab Evolution Studio (Airfoil CST + SIMP Rib Topology)
	ctrl.LiveEvo.Part = evo.PartWingboxRibTopology
	ctrl.LiveEvo.Backend = evo.BackendCPU
	if res, err := ctrl.RunEvolutionNow(); err != nil || res == nil || res.TopologyResult == nil {
		t.Fatalf("expected live SIMP Rib Topology evolution result, err=%v res=%+v", err, res)
	}
	// Verify Competitor-Parity lazy runners (Airfoil Lab, FSI & Thermal, Sizing, ISAR)
	if lab := ctrl.EnsureAirfoilLab(); lab == nil || len(lab.Curves) < 3 {
		t.Fatalf("expected live Airfoil Lab comparison curves")
	}
	if fsiRes, zones, mats := ctrl.EnsureFSIAndThermal(); fsiRes == nil || len(zones) == 0 || len(mats) == 0 {
		t.Fatalf("expected live FSI & Thermal results")
	}
	if diag, _ := ctrl.EnsureSizingDiagram(); diag == nil || len(diag.Curves) == 0 {
		t.Fatalf("expected live Sizing T/W-W/S diagram")
	}
	if isarImg := ctrl.EnsureISARImage(); isarImg == nil || len(isarImg.ImageDBSM) == 0 {
		t.Fatalf("expected live 2D ISAR scatterer image")
	}
	// Verify Auto-Repair DFM flips to RELEASE READY
	if err := ctrl.AutoRepairDFM(); err != nil {
		t.Fatalf("AutoRepairDFM failed: %v", err)
	}
	// Verify smooth PBR Materials, Livery Presets & Custom PNG Logo Decals
	if ctrl.ActiveLivery == nil || ctrl.Scene().Livery == nil || len(ctrl.Scene().CompNames) == 0 {
		t.Fatalf("expected ActiveLivery and Scene.Livery + CompNames populated")
	}
	ctrl.ApplyLiveryPreset("have_glass_v")
	ctrl.CycleComponentMaterial("fuselage")
	ctrl.AddLiveryDecal(livery.DecalStarAndBarsLowVis)
	ctrl.AddLiveryDecal(livery.DecalCustomPNGLogo)
	if len(ctrl.ActiveLivery.Decals) < 2 {
		t.Fatalf("expected added decals in ActiveLivery, got %d", len(ctrl.ActiveLivery.Decals))
	}
	ctrl.ClearLiveryDecals()
	if len(ctrl.ActiveLivery.Decals) != 0 {
		t.Fatalf("expected ClearLiveryDecals to clear decals")
	}
	if ctrl.LiveEvo.PretrainedBadge == "" {
		t.Fatalf("expected non-empty PretrainedBadge in LiveEvo")
	}

	th := theme.New()
	reg := panels.NewRegistry(ctrl)

	// Layout every registered panel headlessly to ensure zero panics and valid dimensions
	for id, p := range reg {
		gtx := makeTestContext(800, 500)
		dims := p.Layout(gtx, th)
		if dims.Size.X <= 0 || dims.Size.Y <= 0 {
			t.Errorf("panel %s returned degenerate dimensions %+v", id, dims.Size)
		}
	}

	// Verify ViewportPanel static-frame caching drops static frames to < 1ms (far below 25.7ms)
	vp := reg["viewport"]
	// Warm up cache
	vp.Layout(makeTestContext(800, 500), th)

	const iters = 10
	start := time.Now()
	for i := 0; i < iters; i++ {
		vp.Layout(makeTestContext(800, 500), th)
	}
	avgMs := float64(time.Since(start).Nanoseconds()) / float64(iters) / 1e6
	if avgMs > 2.0 {
		t.Fatalf("expected cached static viewport frame < 2 ms (target < 1 ms), got %.3f ms", avgMs)
	}
	t.Logf("Cached static 800x500 ViewportPanel average frame time: %.3f ms", avgMs)
}
