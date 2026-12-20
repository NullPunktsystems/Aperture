package app

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/aero/highlift"
	"github.com/NullPunktsystems/Aperture/pkg/aero/staging"
	flightfcs "github.com/NullPunktsystems/Aperture/pkg/flight/fcs"
	"github.com/NullPunktsystems/Aperture/pkg/geom/compgeom"
	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/geom/fov"
	"github.com/NullPunktsystems/Aperture/pkg/geom/gear"
	"github.com/NullPunktsystems/Aperture/pkg/geom/intake"
	geomkin "github.com/NullPunktsystems/Aperture/pkg/geom/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/geom/parenting"
	"github.com/NullPunktsystems/Aperture/pkg/geom/tanks"
	"github.com/NullPunktsystems/Aperture/pkg/mission"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func newWave21CoreTestController(t *testing.T) *Controller {
	t.Helper()
	ctrl, err := NewController(func() {})
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() {
		ctrl.CancelAllAsyncWorkers()
		ctrl.WaitAsyncWorkers()
		ctrl.Close()
	})
	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(ref1_c172): %v", err)
	}
	return ctrl
}

func TestWave21_LoadPresetAndReferenceClearsProjectPathAndWave46(t *testing.T) {
	ctrl := newWave21CoreTestController(t)
	tmpDir := t.TempDir()
	projPath := filepath.Join(tmpDir, "my-airframe.aperture")

	if err := ctrl.CreateNewProjectLocal("My Airframe", "ref1_c172", projPath, false, ""); err != nil {
		t.Fatalf("CreateNewProjectLocal: %v", err)
	}
	if !ctrl.HasProjectPath() {
		t.Fatalf("expected HasProjectPath() == true after CreateNewProjectLocal")
	}

	// Attach a 3-view overlay + Wave 4 fairing, save, and reopen.
	if err := ctrl.SetThreeViewOverlay(ThreeViewOverlayBundle{
		Visible: true,
		Planes: []ThreeViewPlane{
			{View: "top", Opacity: 0.5, ScaleMPerPx: 0.01, Visible: true},
		},
	}); err != nil {
		t.Fatalf("SetThreeViewOverlay: %v", err)
	}
	ctrl.SetWave4Fairings([]compgeom.FairingSpec{{ID: "f_root", FilletRadiusM: 0.2}})
	if _, err := ctrl.SaveActiveProject(context.Background()); err != nil {
		t.Fatalf("SaveActiveProject: %v", err)
	}

	// Reopening a 3-view project must NOT mark it dirty or leave spurious undo entries.
	if err := ctrl.OpenLocalProject(projPath, ""); err != nil {
		t.Fatalf("OpenLocalProject: %v", err)
	}
	if ctrl.Dirty() {
		t.Fatalf("expected !Dirty() immediately after opening 3-view project")
	}
	if ctrl.UndoDepth() != 0 {
		t.Fatalf("expected UndoDepth() == 0 immediately after opening project, got %d", ctrl.UndoDepth())
	}
	if len(ctrl.Wave4Fairings()) != 1 {
		t.Fatalf("expected 1 restored fairing after OpenProjectLocal, got %d", len(ctrl.Wave4Fairings()))
	}

	// Set a simulated RemoteVaultID so we verify it is cleared too.
	ctrl.mu.Lock()
	ctrl.RemoteVaultID = "vault-123"
	ctrl.mu.Unlock()

	// LoadPresetAsync must clear ProjectPath, RemoteVaultID, and Wave46 stores.
	doneCh := make(chan error, 1)
	ctrl.LoadPresetAsync("ref1_c172", func(err error) {
		doneCh <- err
	})
	if err := <-doneCh; err != nil {
		t.Fatalf("LoadPresetAsync: %v", err)
	}
	if ctrl.HasProjectPath() {
		t.Fatalf("expected !HasProjectPath() after LoadPresetAsync")
	}
	ctrl.mu.RLock()
	vaultAfterPreset := ctrl.RemoteVaultID
	ctrl.mu.RUnlock()
	if vaultAfterPreset != "" {
		t.Fatalf("expected empty RemoteVaultID after LoadPresetAsync, got %q", vaultAfterPreset)
	}
	if len(ctrl.Wave4Fairings()) != 0 {
		t.Fatalf("expected Wave4Fairings cleared after LoadPresetAsync, got %d", len(ctrl.Wave4Fairings()))
	}

	// LoadReferenceAircraft must also clear ProjectPath, RemoteVaultID, and Wave46 stores.
	ctrl.mu.Lock()
	ctrl.ProjectPath = projPath
	ctrl.RemoteVaultID = "vault-456"
	ctrl.mu.Unlock()
	ctrl.SetWave4Fairings([]compgeom.FairingSpec{{ID: "f_leak", FilletRadiusM: 0.3}})

	if err := ctrl.LoadReferenceAircraft("ref1_c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft: %v", err)
	}
	if ctrl.HasProjectPath() {
		t.Fatalf("expected !HasProjectPath() after LoadReferenceAircraft")
	}
	ctrl.mu.RLock()
	vaultAfterRef := ctrl.RemoteVaultID
	ctrl.mu.RUnlock()
	if vaultAfterRef != "" {
		t.Fatalf("expected empty RemoteVaultID after LoadReferenceAircraft, got %q", vaultAfterRef)
	}
	if len(ctrl.Wave4Fairings()) != 0 {
		t.Fatalf("expected Wave4Fairings cleared after LoadReferenceAircraft, got %d", len(ctrl.Wave4Fairings()))
	}
}

func TestWave21_RenameActiveProjectUndoSync(t *testing.T) {
	ctrl := newWave21CoreTestController(t)

	origWingX := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD.X
	origName := ctrl.Store.Snapshot().Meta.Name

	// 1. Make a geometry edit.
	if err := ctrl.CommitEditInteractive(&model.FuncCommand{
		CmdID: "w21-move-wing",
		Desc:  "Move wing X +1m",
		DoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings[0].OriginCAD.X = origWingX + 1.0
			return nil
		},
		UndoFn: func(m *model.AircraftModel) error {
			m.Geometry.Wings[0].OriginCAD.X = origWingX
			return nil
		},
	}); err != nil {
		t.Fatalf("CommitEditInteractive: %v", err)
	}

	// 2. Rename active project.
	if _, err := ctrl.RenameActiveProject(context.Background(), "Wave21 Renamed Bird"); err != nil {
		t.Fatalf("RenameActiveProject: %v", err)
	}
	if got := ctrl.Store.Snapshot().Meta.Name; got != "Wave21 Renamed Bird" {
		t.Fatalf("expected renamed Meta.Name, got %q", got)
	}

	// 3. First UndoAny must revert ONLY the rename, leaving the geometry edit intact.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(rename): %v", err)
	}
	snap1 := ctrl.Store.Snapshot()
	if snap1.Meta.Name != origName {
		t.Fatalf("expected Meta.Name %q after undo rename, got %q", origName, snap1.Meta.Name)
	}
	if math.Abs(snap1.Geometry.Wings[0].OriginCAD.X-(origWingX+1.0)) > 1e-9 {
		t.Fatalf("undoing rename corrupted geometry: wing X = %v, want %v", snap1.Geometry.Wings[0].OriginCAD.X, origWingX+1.0)
	}

	// 4. Second UndoAny reverts the geometry edit.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(wing): %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD.X; math.Abs(got-origWingX) > 1e-9 {
		t.Fatalf("expected wing X %v after second undo, got %v", origWingX, got)
	}
}

func TestWave21_Wave46SettersDirtyAndUndo(t *testing.T) {
	ctrl := newWave21CoreTestController(t)

	checkSetter := func(name string, mutate func(), verifyApplied func() bool, verifyReverted func() bool) {
		t.Helper()
		ctrl.MarkSaved()
		depthBefore := ctrl.UndoDepth()
		mutate()
		if !ctrl.Dirty() {
			t.Fatalf("%s: expected Dirty() == true", name)
		}
		if ctrl.UndoDepth() != depthBefore+1 {
			t.Fatalf("%s: expected UndoDepth %d, got %d", name, depthBefore+1, ctrl.UndoDepth())
		}
		if !verifyApplied() {
			t.Fatalf("%s: mutation was not applied", name)
		}
		if err := ctrl.UndoAny(); err != nil {
			t.Fatalf("%s: UndoAny failed: %v", name, err)
		}
		if !verifyReverted() {
			t.Fatalf("%s: UndoAny did not restore previous state", name)
		}
		if err := ctrl.RedoAny(); err != nil {
			t.Fatalf("%s: RedoAny failed: %v", name, err)
		}
		if !verifyApplied() {
			t.Fatalf("%s: RedoAny did not reapply state", name)
		}
	}

	checkSetter("SetWave4ParentingSpecs",
		func() { ctrl.SetWave4ParentingSpecs([]parenting.AttachmentSpec{{ChildID: "w1", ParentID: "f1"}}) },
		func() bool { return len(ctrl.Wave4ParentingSpecs()) == 1 },
		func() bool { return len(ctrl.Wave4ParentingSpecs()) == 0 },
	)
	checkSetter("SetWave4Fairings",
		func() { ctrl.SetWave4Fairings([]compgeom.FairingSpec{{ID: "f1", FilletRadiusM: 0.15}}) },
		func() bool { return len(ctrl.Wave4Fairings()) == 1 },
		func() bool { return len(ctrl.Wave4Fairings()) == 0 },
	)
	checkSetter("SetWave5EquationVariable",
		func() {
			if err := ctrl.SetWave5EquationVariable("w21_span", 12.0); err != nil {
				t.Fatalf("SetWave5EquationVariable: %v", err)
			}
		},
		func() bool { return ctrl.Wave5EquationsSnapshot().Variables["w21_span"] == 12.0 },
		func() bool { _, ok := ctrl.Wave5EquationsSnapshot().Variables["w21_span"]; return !ok },
	)
	checkSetter("SetWave5EquationExpr",
		func() {
			if err := ctrl.SetWave5EquationExpr("w21_half", "w21_span * 0.5"); err != nil {
				t.Fatalf("SetWave5EquationExpr: %v", err)
			}
		},
		func() bool { return ctrl.Wave5EquationsSnapshot().Equations["w21_half"] == "w21_span * 0.5" },
		func() bool { _, ok := ctrl.Wave5EquationsSnapshot().Equations["w21_half"]; return !ok },
	)
	checkSetter("BindWave5Equation",
		func() {
			if err := ctrl.BindWave5Equation("w21_span", "ref.b_ref"); err != nil {
				t.Fatalf("BindWave5Equation: %v", err)
			}
		},
		func() bool { return len(ctrl.Wave5EquationsSnapshot().Bindings) == 1 },
		func() bool { return len(ctrl.Wave5EquationsSnapshot().Bindings) == 0 },
	)
	checkSetter("SetWave5MissionConfig",
		func() {
			ctrl.SetWave5MissionConfig(Wave5MissionBundle{Segments: []mission.MissionSegment{{Name: "Cruise"}}})
		},
		func() bool { return len(ctrl.Wave5MissionConfig().Segments) == 1 },
		func() bool { return len(ctrl.Wave5MissionConfig().Segments) == 0 },
	)
	checkSetter("SetWave5StagingConfig",
		func() { ctrl.SetWave5StagingConfig(&staging.RocketConfig{Name: "TestStage"}) },
		func() bool { c := ctrl.Wave5StagingConfig(); return c != nil && c.Name == "TestStage" },
		func() bool { return ctrl.Wave5StagingConfig() == nil },
	)
	checkSetter("SetWave5SimulationConfig",
		func() {
			ctrl.SetWave5SimulationConfig(Wave5SimulationBundle{RocketPadEnabled: true, ShowWakeStreamlines: true})
		},
		func() bool { return ctrl.Wave5SimulationConfig().RocketPadEnabled },
		func() bool { return !ctrl.Wave5SimulationConfig().RocketPadEnabled },
	)
	checkSetter("SetWave5TraceBridgeConfig",
		func() { ctrl.SetWave5TraceBridgeConfig(Wave5TraceBridgeBundle{}) },
		func() bool { return true },
		func() bool { return true },
	)
	checkSetter("SetWave6HighLiftConfig",
		func() {
			ctrl.SetWave6HighLiftConfig(Wave6HighLiftBundle{Devices: []highlift.DeviceSpec{{Name: "f1"}}})
		},
		func() bool { return len(ctrl.Wave6HighLiftConfig().Devices) == 1 },
		func() bool { return len(ctrl.Wave6HighLiftConfig().Devices) == 0 },
	)
	checkSetter("SetWave6KinematicsConfig",
		func() {
			ctrl.SetWave6KinematicsConfig(Wave6KinematicsBundle{Propulsors: []geomkin.VectoringPropulsor{{ID: "p1"}}})
		},
		func() bool { return len(ctrl.Wave6KinematicsConfig().Propulsors) == 1 },
		func() bool { return len(ctrl.Wave6KinematicsConfig().Propulsors) == 0 },
	)
	checkSetter("SetWave6FlightPhaseSchedule",
		func() {
			if err := ctrl.SetWave6FlightPhaseSchedule(flightfcs.PhaseSchedule{ID: "w21_custom", Name: "Custom"}); err != nil {
				t.Fatalf("SetWave6FlightPhaseSchedule: %v", err)
			}
		},
		func() bool {
			for _, p := range ctrl.wave6State().phases.ListPhases() {
				if p.ID == "w21_custom" {
					return true
				}
			}
			return false
		},
		func() bool {
			for _, p := range ctrl.wave6State().phases.ListPhases() {
				if p.ID == "w21_custom" {
					return false
				}
			}
			return true
		},
	)
	checkSetter("SetWave6LandingGearConfig",
		func() {
			ctrl.SetWave6LandingGearConfig(&gear.GearSystemConfig{Assemblies: []gear.AssemblyConfig{{ID: "g1"}}})
		},
		func() bool { g := ctrl.Wave6LandingGearConfig(); return g != nil && len(g.Assemblies) == 1 },
		func() bool { return ctrl.Wave6LandingGearConfig() == nil },
	)
	checkSetter("SetWave6IntakesConfig",
		func() {
			ctrl.SetWave6IntakesConfig(Wave6IntakesBundle{Intakes: []intake.IntakeSpec{{}}})
		},
		func() bool { return len(ctrl.Wave6IntakesConfig().Intakes) == 1 },
		func() bool { return len(ctrl.Wave6IntakesConfig().Intakes) == 0 },
	)
	checkSetter("SetWave6TanksConfig",
		func() {
			ctrl.SetWave6TanksConfig(Wave6TanksBundle{Wingbox: []tanks.WingboxTankSpec{{ID: "t1"}}})
		},
		func() bool { return len(ctrl.Wave6TanksConfig().Wingbox) == 1 },
		func() bool { return len(ctrl.Wave6TanksConfig().Wingbox) == 0 },
	)
	checkSetter("SetWave6FOVConfig",
		func() {
			ctrl.SetWave6FOVConfig(Wave6FOVBundle{Sensors: []fov.SensorFOVConfig{{ID: "s1"}}})
		},
		func() bool { return len(ctrl.Wave6FOVConfig().Sensors) == 1 },
		func() bool { return len(ctrl.Wave6FOVConfig().Sensors) == 0 },
	)
}

func TestWave21_NacelleDeleteHideAndMicroPropeller(t *testing.T) {
	ctrl := newWave21CoreTestController(t)

	if !ctrl.AddParametricPropeller(0.30, 0.18, 2, 0.04, component.PropConfigTractor) {
		t.Fatalf("AddParametricPropeller #1 failed")
	}
	if !ctrl.AddParametricPropeller(0.25, 0.15, 3, 0.03, component.PropConfigPusher) {
		t.Fatalf("AddParametricPropeller #2 failed")
	}
	if got := len(ctrl.ListNacelles()); got < 2 {
		t.Fatalf("expected >=2 nacelles, got %d", got)
	}

	// Micro-UAV propeller params: 0.01 m diameter, 0.005 m pitch must succeed.
	if !ctrl.UpdatePropellerParams(0, 0.01, 0.005, 2, 0.002, component.PropConfigTractor) {
		t.Fatalf("UpdatePropellerParams(0.01m, 0.005m) returned false")
	}
	nacs := ctrl.ListNacelles()
	wantEncoded := component.EncodePropellerNacelleParams(0.01, 0.005, 2)
	if nacs[0].NozzleType != wantEncoded {
		t.Fatalf("unexpected encoded micro-prop params: got %q want %q", nacs[0].NozzleType, wantEncoded)
	}

	// HiddenCompAndHardwareSets must include hidden nacelle ComponentID.
	nac0CID := ctrl.NacelleCompID(0)
	ctrl.ToggleFeatureHidden("nac:0", "Prop 0")
	skipComps, _ := ctrl.HiddenCompAndHardwareSets(ctrl.Store.Snapshot(), nil)
	if !skipComps[nac0CID] {
		t.Fatalf("expected HiddenCompAndHardwareSets to include nacelle compID %d", nac0CID)
	}
	ctrl.ToggleFeatureHidden("nac:0", "Prop 0")

	// Single nacelle delete via DeleteSelectedComponent.
	beforeCount := len(ctrl.ListNacelles())
	nac1CID := ctrl.NacelleCompID(beforeCount - 1)
	ctrl.SetSelection(nac1CID, "", true)
	if !ctrl.DeleteSelectedComponent() {
		t.Fatalf("DeleteSelectedComponent failed for nacelle compID %d", nac1CID)
	}
	if got := len(ctrl.ListNacelles()); got != beforeCount-1 {
		t.Fatalf("expected %d nacelles after single delete, got %d", beforeCount-1, got)
	}

	// Multi-selection delete including a nacelle + undo.
	cur := ctrl.Store.Snapshot()
	wingCID := uint32(len(cur.Geometry.Fuselages) + 1)
	nacCID := ctrl.NacelleCompID(0)
	wingsBefore := len(cur.Geometry.Wings)
	nacsBefore := len(cur.Geometry.Nacelles)
	ctrl.SetMultiSelection([]uint32{wingCID, nacCID}, nil, false, true)
	if !ctrl.DeleteSelectedComponent() {
		t.Fatalf("DeleteSelectedComponent(multi with nacelle) failed")
	}
	afterMulti := ctrl.Store.Snapshot()
	if len(afterMulti.Geometry.Wings) != wingsBefore-1 || len(afterMulti.Geometry.Nacelles) != nacsBefore-1 {
		t.Fatalf("multi delete did not remove wing+nacelle: wings=%d (want %d), nacs=%d (want %d)",
			len(afterMulti.Geometry.Wings), wingsBefore-1, len(afterMulti.Geometry.Nacelles), nacsBefore-1)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(multi delete): %v", err)
	}
	restored := ctrl.Store.Snapshot()
	if len(restored.Geometry.Wings) != wingsBefore || len(restored.Geometry.Nacelles) != nacsBefore {
		t.Fatalf("undo multi delete failed to restore wing+nacelle")
	}
}

func TestWave21_TranslatePreviewLiveMassAndAeroGenDecouple(t *testing.T) {
	ctrl := newWave21CoreTestController(t)

	_, cgBefore := ctrl.LiveHWMassCG()
	cur := ctrl.Store.Snapshot()
	wingCID := uint32(len(cur.Geometry.Fuselages) + 1)

	// TranslatePreviewComponentInPlace must update LiveHWMassCG immediately.
	if !ctrl.TranslatePreviewComponentInPlace(wingCID, "", math3d.Vec3{X: 2.5}) {
		t.Fatalf("TranslatePreviewComponentInPlace(wing) returned false")
	}
	_, cgAfterMove := ctrl.LiveHWMassCG()
	if math.Abs(cgAfterMove.X-cgBefore.X) < 1e-4 {
		t.Fatalf("expected LiveHWMassCG.X to shift during TranslatePreviewComponentInPlace: before=%v after=%v", cgBefore.X, cgAfterMove.X)
	}
	ctrl.ClearPreview()
	_, cgAfterClear := ctrl.LiveHWMassCG()
	if math.Abs(cgAfterClear.X-cgBefore.X) > 1e-4 {
		t.Fatalf("expected LiveHWMassCG.X restored after ClearPreview: before=%v afterClear=%v", cgBefore.X, cgAfterClear.X)
	}

	// Decoupled physicsGen: preview + Esc/ClearPreview must NOT increment physicsGen,
	// so an in-flight RefreshLivePhysics still commits fresh LiveAero.
	genBeforePreview := ctrl.physicsGen.Load()
	if !ctrl.TranslatePreviewMultiInPlace([]uint32{wingCID}, nil, math3d.Vec3{X: 1.5}) {
		t.Fatalf("TranslatePreviewMultiInPlace returned false")
	}
	ctrl.ClearPreview()
	if got := ctrl.physicsGen.Load(); got != genBeforePreview {
		t.Fatalf("preview/cancel bumped physicsGen from %d to %d (would discard in-flight LiveAero)", genBeforePreview, got)
	}

	// Verify RefreshLivePhysics commits fresh LiveAero even if a preview+cancel occurs.
	ctrl.mu.Lock()
	ctrl.LiveAero = LiveAeroState{}
	ctrl.mu.Unlock()
	ctrl.RefreshLivePhysics(context.Background())
	ctrl.mu.RLock()
	aeroSRef := ctrl.LiveAero.SRefM2
	ctrl.mu.RUnlock()
	if aeroSRef <= 0 {
		t.Fatalf("expected LiveAero.SRefM2 > 0 after RefreshLivePhysics, got %v", aeroSRef)
	}
}

func TestWave21_SuppressedExportFilterAndOnDemandPDFTDPRebuild(t *testing.T) {
	ctrl := newWave21CoreTestController(t)
	tmpDir := t.TempDir()

	// Export unsuppressed STL first.
	stlFull := filepath.Join(tmpDir, "full.stl")
	if _, err := ctrl.ExportFormatToPath("stl", stlFull); err != nil {
		t.Fatalf("ExportFormatToPath(stl full): %v", err)
	}
	fullBytes, err := os.ReadFile(stlFull)
	if err != nil {
		t.Fatalf("ReadFile(stlFull): %v", err)
	}

	// Suppress main wing (wing:0).
	ctrl.ToggleFeatureSuppressed("wing:0", "Main Wing")
	effM := ctrl.EffectiveModelSnapshot()
	if len(effM.Geometry.Wings) != len(ctrl.Store.Snapshot().Geometry.Wings)-1 {
		t.Fatalf("EffectiveModelSnapshot did not exclude suppressed wing: got %d, full %d",
			len(effM.Geometry.Wings), len(ctrl.Store.Snapshot().Geometry.Wings))
	}

	// Export filtered STL and verify it differs from the unsuppressed export.
	stlFiltered := filepath.Join(tmpDir, "filtered.stl")
	if _, err := ctrl.ExportFormatToPath("stl", stlFiltered); err != nil {
		t.Fatalf("ExportFormatToPath(stl filtered): %v", err)
	}
	filtBytes, err := os.ReadFile(stlFiltered)
	if err != nil {
		t.Fatalf("ReadFile(stlFiltered): %v", err)
	}
	if len(filtBytes) >= len(fullBytes) {
		t.Fatalf("expected suppressed STL (%d bytes) to be smaller than full STL (%d bytes)", len(filtBytes), len(fullBytes))
	}

	// Clear LiveBlueprint cache to simulate stale/unbuilt state before PDF & TDP export.
	ctrl.mu.Lock()
	ctrl.LiveBlueprint = LiveBlueprintState{}
	ctrl.mu.Unlock()

	pdfPath := filepath.Join(tmpDir, "sheet.pdf")
	if _, err := ctrl.ExportFormatToPath("pdf", pdfPath); err != nil {
		t.Fatalf("ExportFormatToPath(pdf on-demand rebuild): %v", err)
	}
	if info, err := os.Stat(pdfPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty PDF rebuilt on demand, err=%v", err)
	}

	// Mark LiveBlueprint stale via PhysGen mismatch and verify TDP rebuilds on demand.
	ctrl.mu.Lock()
	ctrl.LiveBlueprint.PhysGen = ctrl.physicsGen.Load() + 999
	ctrl.LiveBlueprint.TDPArchive = nil
	ctrl.mu.Unlock()

	tdpPath := filepath.Join(tmpDir, "package.zip")
	if _, err := ctrl.ExportTDPToPath(tdpPath); err != nil {
		t.Fatalf("ExportTDPToPath(on-demand rebuild): %v", err)
	}
	if info, err := os.Stat(tdpPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty TDP archive rebuilt on demand, err=%v", err)
	}
}
