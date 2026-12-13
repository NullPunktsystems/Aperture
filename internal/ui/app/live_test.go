package app_test

import (
	"bytes"
	"context"
	"image/png"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/hardware"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/refdata"
	"github.com/NullPunktsystems/Aperture/pkg/render"
	"github.com/NullPunktsystems/Gongjang-core/pkg/render/swrast"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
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
	if !ctrl.ObservablesEnabled() {
		t.Skip("observables/stealth suite disabled in commercial build")
	}
	if err := ctrl.LoadReferenceAircraft("5thgen"); err != nil {
		t.Fatalf("LoadReferenceAircraft(5thgen) failed: %v", err)
	}
	if front, ok := ctrl.RadarFrontalDBSM(); !ok || front > -15.0 {
		t.Fatalf("expected low-observable frontal RCS on 5th-Gen fighter, got %.2f dBsm (ok=%v)", front, ok)
	}
	if _, ok := ctrl.RadarBVRDeltaKm(); !ok {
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
	refs := []string{"ref1_c172", "ref2_b747", "ref4_hale"}
	if ctrl.ObservablesEnabled() {
		refs = append(refs, "ref3_f16", "5thgen")
	}
	for _, refID := range refs {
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

func TestLiveHardwareCouplingAndXRayScene(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(ref1_c172) failed: %v", err)
	}
	if ctrl.LiveHardware == nil || len(ctrl.LiveHardware.Items) < 3 {
		t.Fatalf("expected populated default hardware layout on ref1_c172, got %+v", ctrl.LiveHardware)
	}
	if len(ctrl.Scene().HardwareParts) == 0 {
		t.Fatalf("expected Scene().HardwareParts populated on ref1_c172")
	}

	baseMass := ctrl.LiveHWMass.TotalMassKg
	baseCD0 := ctrl.LiveAero.CD0Total
	baseRCS, hasRCS := ctrl.RadarFrontalDBSM()
	baseCmAlpha := ctrl.LiveAero.CmAlpha

	added, err := ctrl.AddHardwareFromCatalog("drop_tank_370gal")
	if err != nil || added == nil {
		t.Fatalf("AddHardwareFromCatalog(drop_tank_370gal) failed: %v", err)
	}
	if ctrl.LiveHWMass.TotalMassKg <= baseMass {
		t.Fatalf("expected total mass to increase after adding drop tank: %.1f -> %.1f", baseMass, ctrl.LiveHWMass.TotalMassKg)
	}
	ctrl.RefreshLivePhysics(context.Background())
	if ctrl.LiveAero.CD0Total <= baseCD0 {
		t.Fatalf("expected CD0 to increase after adding external drop tank: %.5f -> %.5f", baseCD0, ctrl.LiveAero.CD0Total)
	}
	if hasRCS {
		if newRCS, ok := ctrl.RadarFrontalDBSM(); !ok || newRCS <= baseRCS {
			t.Fatalf("expected frontal RCS to increase after adding external drop tank: %.2f -> %.2f", baseRCS, newRCS)
		}
	}

	// Move engine forward and verify CG and Static Margin (CmAlpha) update immediately
	baseCGX := ctrl.LiveHWMass.CG.X
	moveID := ""
	for _, it := range ctrl.LiveHardware.Items {
		if it.DryMassKg > 10.0 {
			moveID = it.ID
			break
		}
	}
	if moveID == "" || !ctrl.MoveHardware(moveID, math3d.Vec3{X: -1.5}) {
		t.Fatalf("MoveHardware(%q) returned false", moveID)
	}
	if ctrl.LiveHWMass.CG.X >= baseCGX {
		t.Fatalf("expected CG.X to shift forward: %.3f -> %.3f", baseCGX, ctrl.LiveHWMass.CG.X)
	}
	ctrl.RefreshLivePhysics(context.Background())
	if ctrl.LiveAero.CmAlpha == baseCmAlpha {
		t.Fatalf("expected CmAlpha (Static Margin) to update after CG shift")
	}

	// Fuel burn shifts mass & CG
	massFull := ctrl.LiveHWMass.TotalMassKg
	ctrl.SetHardwareFuelFraction(0.25)
	if ctrl.LiveHWMass.TotalMassKg >= massFull {
		t.Fatalf("expected fuel burn to reduce total mass: %.1f -> %.1f", massFull, ctrl.LiveHWMass.TotalMassKg)
	}

	// Symmetry toggle and removal
	if !ctrl.SetHardwareSymmetric(added.ID, false) {
		t.Fatalf("SetHardwareSymmetric returned false")
	}
	if !ctrl.RemoveHardware(added.ID) {
		t.Fatalf("RemoveHardware returned false")
	}

	// Render X-Ray cutaway headlessly
	ctrl.Shading = swrast.ShadingXRay
	res, err := render.RenderViewport(context.Background(), render.RenderRequest{
		Backend:     render.BackendSoftware,
		Width:       480,
		Height:      270,
		Scene:       ctrl.Scene(),
		Preset:      render.ViewIso34,
		Shading:     swrast.ShadingXRay,
		ShowMarkers: true,
		Theme:       "dark",
	})
	if err != nil {
		t.Fatalf("RenderViewport XRay failed: %v", err)
	}
	if img, err := png.Decode(bytes.NewReader(res.PNG)); err != nil || img.Bounds().Dx() != 480 {
		t.Fatalf("invalid XRay PNG: err=%v", err)
	}
}

func TestRefreshLivePhysicsSyncsBuiltUpHardwareMassToInspectorAndBlueprints(t *testing.T) {
	m, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	// Simulate an MCP/blank-built aircraft with zero explicit MassItems and stale MRC=0.
	m.MassItems = nil
	m.Ref.MRCCAD = math3d.Vec3{}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()
	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	hw := hardware.DefaultLayoutForModel(m)
	ctrl.SetHardwareLayout(hw)
	ctrl.CancelBackgroundRefresh()
	ctrl.RefreshLivePhysics(context.Background())

	if ctrl.LiveHWMass.TotalMassKg <= 2000 {
		t.Fatalf("expected realistic built-up hardware mass > 2000 kg, got %.1f", ctrl.LiveHWMass.TotalMassKg)
	}
	if math.Abs(ctrl.LiveMass.MassKg-ctrl.LiveHWMass.TotalMassKg) > math.Max(50.0, 0.02*ctrl.LiveHWMass.TotalMassKg) {
		t.Fatalf("LiveMass (%.1f kg) did not sync with LiveHWMass (%.1f kg)", ctrl.LiveMass.MassKg, ctrl.LiveHWMass.TotalMassKg)
	}
	if math.Abs(ctrl.LiveMass.CGCAD.X-ctrl.LiveHWMass.CG.X) > 0.25 {
		t.Fatalf("LiveMass CG X (%.2f m) did not sync with LiveHWMass CG X (%.2f m)", ctrl.LiveMass.CGCAD.X, ctrl.LiveHWMass.CG.X)
	}
	for _, f := range ctrl.DFMFindings {
		if f.RuleID == "BUILD-AERO-003" {
			t.Fatalf("unexpected BUILD-AERO-003 zero-mass blocker when hardware is installed: %+v", f)
		}
	}
}

func TestOpenCustomProjectUpdatesAircraftDisplayName(t *testing.T) {
	m, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	m.Meta.ID = "daphne_01"
	m.Meta.Name = "Daphne-01 — Forward-Swept Stealth Fighter"
	m.Revision = ""

	bundle := &storage.ProjectBundle{
		Schema: storage.SchemaProjectBundle,
		Manifest: storage.ProjectManifest{
			Schema:       model.SchemaProject,
			Name:         m.Meta.Name,
			AircraftFile: "aircraft.json",
		},
		Aircraft: m,
	}
	path := filepath.Join(t.TempDir(), "daphne_01.aperture")
	if err := storage.SaveProjectBundleFile(path, bundle); err != nil {
		t.Fatalf("SaveProjectBundleFile: %v", err)
	}

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.OpenLocalProject(path, ""); err != nil {
		t.Fatalf("OpenLocalProject: %v", err)
	}
	if got := ctrl.ActiveAircraftShortName(); got != "Daphne-01" {
		t.Fatalf("ActiveAircraftShortName() = %q, want %q", got, "Daphne-01")
	}
	if got := ctrl.SelectedComponentLabel(); got != "Aircraft: Daphne-01" {
		t.Fatalf("SelectedComponentLabel() = %q, want %q", got, "Aircraft: Daphne-01")
	}
}

func TestForwardSweptWingPositiveStaticMargin(t *testing.T) {
	m, err := refdata.Ref2B747()
	if err != nil {
		t.Fatalf("Ref2B747: %v", err)
	}
	m.Meta.ID = "daphne_01_fsw"
	m.Meta.Name = "Daphne-01"
	// Forward-swept wing geometry modeled on Daphne-01:
	// wing root LE at X=11.55, forward sweep -26 deg, CG at X=11.21 (dxCG = -0.34 < 0),
	// with aft canted V-tail at X=15.8.
	m.Ref.BRef = 12.6
	m.Ref.SRef = 44.0
	m.Ref.CRef = 3.8
	m.Ref.MRCCAD = math3d.Vec3{X: 11.21, Y: 0, Z: 0}
	m.MassItems = []model.MassItem{
		{ID: "airframe_cg", Name: "Airframe", Category: "structure", MassKg: 14500, CGCAD: math3d.Vec3{X: 11.21, Y: 0, Z: 0}},
	}
	af := m.Geometry.Wings[0].Sections[0].Airfoil
	m.Geometry.Wings = []model.WingSpec{
		{
			ID:        "main_wing",
			Name:      "Forward-Swept Main Wing",
			Role:      "main_wing",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 11.55, Y: 0, Z: 0},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 5.8, SweepRad: -26.0 * math.Pi / 180.0, Airfoil: af},
				{SpanY: 6.3, Chord: 1.6, SweepRad: -26.0 * math.Pi / 180.0, Airfoil: af},
			},
		},
		{
			ID:        "vtail",
			Name:      "Canted V-Tail",
			Role:      "vtail",
			Symmetric: true,
			OriginCAD: math3d.Vec3{X: 15.8, Y: 0.5, Z: 0.3},
			Sections: []model.WingSection{
				{SpanY: 0.0, Chord: 2.6, SweepRad: 35.0 * math.Pi / 180.0, Dihedral: 35.0 * math.Pi / 180.0, Airfoil: af},
				{SpanY: 2.8, Chord: 1.1, SweepRad: 35.0 * math.Pi / 180.0, Dihedral: 35.0 * math.Pi / 180.0, Airfoil: af},
			},
		},
	}
	m.Revision = ""

	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.SetModel(m); err != nil {
		t.Fatalf("SetModel: %v", err)
	}
	ctrl.CancelBackgroundRefresh()
	ctrl.RefreshLivePhysics(context.Background())

	a := ctrl.LiveAero
	if a.CLAlpha <= 0.5 {
		t.Fatalf("expected positive CLAlpha, got %.3f", a.CLAlpha)
	}
	smPct := -a.CmAlpha / a.CLAlpha * 100.0
	t.Logf("Forward-swept Daphne-01: CLAlpha=%.3f CmAlpha=%.3f SM=%.1f%% MAC", a.CLAlpha, a.CmAlpha, smPct)
	if smPct <= 0.0 || smPct > 45.0 {
		t.Fatalf("forward-swept wing Static Margin = %.1f%% MAC, want realistic positive stability margin in (0, 45]%%", smPct)
	}
}
