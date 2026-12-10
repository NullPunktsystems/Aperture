package app_test

import (
	"bytes"
	"context"
	"image/png"
	"os"
	"testing"

	"github.com/cinderflaer/aerosym/internal/ui/app"
	"github.com/cinderflaer/aerosym/pkg/render"
	"github.com/cinderflaer/aerosym/pkg/render/swrast"
)

func TestLiveRef1C172AndRef3F16CpRenderAndTDP(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}

	for _, refID := range []string{"ref1_c172", "ref3_f16"} {
		if err := ctrl.LoadReferenceAircraft(refID); err != nil {
			t.Fatalf("LoadReferenceAircraft(%s) failed: %v", refID, err)
		}
		if ctrl.Scene().Primary.TriangleCount() < 50 {
			t.Fatalf("%s: expected live pkg/geom mesh with >=50 triangles, got %d", refID, ctrl.Scene().Primary.TriangleCount())
		}
		if ctrl.LiveAero.CLAlpha <= 1.0 || len(ctrl.LiveAero.PanelDCp) == 0 {
			t.Fatalf("%s: expected live L2 VLM aero results, got %+v", refID, ctrl.LiveAero)
		}
		if len(ctrl.LiveVn.ManeuverPos) < 3 {
			t.Fatalf("%s: expected live V-n envelope points", refID)
		}
		if len(ctrl.LiveBlueprint.Sheets) == 0 || len(ctrl.LiveBlueprint.TDPArchive) < 100 {
			t.Fatalf("%s: expected live Blueprint Studio sheets & TDP archive", refID)
		}

		// Render real 3D Cp heatmap PNG headlessly
		res, err := render.RenderViewport(context.Background(), render.RenderRequest{
			Backend:      render.BackendSoftware,
			Width:        480,
			Height:       270,
			Scene:        ctrl.Scene(),
			Preset:       render.ViewIso34,
			Shading:      swrast.ShadingColormap,
			Colormap:     "coolwarm",
			ShowColorbar: true,
			ShowMarkers:  true,
			Theme:        "dark",
		})
		if err != nil {
			t.Fatalf("%s: RenderViewport Cp failed: %v", refID, err)
		}
		img, err := png.Decode(bytes.NewReader(res.PNG))
		if err != nil || img.Bounds().Dx() != 480 || img.Bounds().Dy() != 270 {
			t.Fatalf("%s: invalid Cp PNG output", refID)
		}

		// Verify 1-click TDP export writes valid ZIP archive
		outPath, err := ctrl.ExportTDPToTemp()
		if err != nil {
			t.Fatalf("%s: ExportTDPToTemp failed: %v", refID, err)
		}
		if info, err := os.Stat(outPath); err != nil || info.Size() < 100 {
			t.Fatalf("%s: exported TDP file invalid: err=%v", refID, err)
		}
		_ = os.Remove(outPath)
	}
}

func TestWave3StealthRadarStudioAnd5thGenRCSOverlay(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("5thgen"); err != nil {
		t.Fatalf("LoadReferenceAircraft(5thgen) failed: %v", err)
	}
	rep := ctrl.LiveRadar
	if rep == nil || rep.RCS == nil || len(rep.RCS.Samples) < 36 {
		t.Fatalf("expected live 360-deg RCS sweep on 5thgen, got %+v", rep)
	}
	if rep.RCS.Frontal.MedianDBSM > -15.0 {
		t.Fatalf("expected low-observable frontal RCS on 5th-Gen fighter, got %.2f dBsm", rep.RCS.Frontal.MedianDBSM)
	}
	if len(rep.Engagements) == 0 {
		t.Fatalf("expected live BVR engagement duels on 5thgen")
	}

	// Enable 3D per-facet RCS hot-spot overlay and render PNG
	ctrl.ShowRCSOverlay = true
	ctrl.Colormap = "inferno"
	ctrl.Shading = swrast.ShadingColormap
	ctrl.RebuildScene()

	res, err := render.RenderViewport(context.Background(), render.RenderRequest{
		Backend:      render.BackendSoftware,
		Width:        480,
		Height:       270,
		Scene:        ctrl.Scene(),
		Preset:       render.ViewIso34,
		Shading:      swrast.ShadingColormap,
		Colormap:     "inferno",
		ShowColorbar: true,
		ShowMarkers:  true,
		Theme:        "dark",
	})
	if err != nil {
		t.Fatalf("RenderViewport 5thgen RCS overlay failed: %v", err)
	}
	if img, err := png.Decode(bytes.NewReader(res.PNG)); err != nil || img.Bounds().Dx() != 480 {
		t.Fatalf("invalid 5thgen RCS PNG: err=%v", err)
	}
}

func TestAllReferenceAircraftOswaldAndF16StaticMargin(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	for _, refID := range []string{"ref1_c172", "ref2_b747", "ref3_f16", "ref4_hale", "5thgen"} {
		if err := ctrl.LoadReferenceAircraft(refID); err != nil {
			t.Fatalf("LoadReferenceAircraft(%s) failed: %v", refID, err)
		}
		a := ctrl.LiveAero
		smPct := 0.0
		if a.CLAlpha > 0.2 {
			smPct = -a.CmAlpha / a.CLAlpha * 100.0
		}
		t.Logf("%s: M=%.2f OswaldE=%.3f CLAlpha=%.3f CmAlpha=%.3f SM=%.1f%% MAC",
			refID, a.Mach, a.OswaldE, a.CLAlpha, a.CmAlpha, smPct)
		if !(a.OswaldE >= 0.65 && a.OswaldE <= 0.96) {
			t.Errorf("%s: OswaldE=%.4f outside physically realistic [0.65, 0.96]", refID, a.OswaldE)
		}
		if refID == "ref3_f16" {
			if smPct < -15.0 || smPct > 20.0 {
				t.Errorf("ref3_f16: Static Margin=%.1f%% MAC outside realistic fighter range [-15, 20]%%", smPct)
			}
		}
		if len(ctrl.TelemHistory) < 15 {
			t.Errorf("%s: expected pre-seeded multi-sample telemetry buffer (>=15), got %d", refID, len(ctrl.TelemHistory))
		}
	}
}

func TestTelemetryHistoryStrictlyMonotonicOnManeuver(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	assertMonotonic := func(label string) {
		t.Helper()
		if len(ctrl.TelemHistory) < 2 {
			t.Fatalf("%s: expected >=2 telemetry frames, got %d", label, len(ctrl.TelemHistory))
		}
		for i := 1; i < len(ctrl.TelemHistory); i++ {
			prev := ctrl.TelemHistory[i-1].TimeSec
			cur := ctrl.TelemHistory[i].TimeSec
			if !(cur > prev) {
				t.Fatalf("%s: non-monotonic TelemHistory at idx %d: %.4f -> %.4f", label, i, prev, cur)
			}
		}
	}

	assertMonotonic("initial trim preview")

	ctrl.TriggerFlightManeuver("Pitch Doublet")
	assertMonotonic("after Pitch Doublet")

	ctrl.ResetFlightTrim()
	assertMonotonic("after ResetFlightTrim")

	ctrl.StepFlightSim(0.4)
	assertMonotonic("after StepFlightSim")
}
