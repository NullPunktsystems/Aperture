package app

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/NullPunktsystems/Aperture/pkg/airframevcs"
	"github.com/NullPunktsystems/Aperture/pkg/kinematics"
	"github.com/NullPunktsystems/Aperture/pkg/livery"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Aperture/pkg/storage"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
	"github.com/NullPunktsystems/Gongjang-core/pkg/mechatronics"
)

func newTestB5Controller(t *testing.T) *Controller {
	t.Helper()
	ctrl, err := NewControllerWithOptions(nil, ControllerOptions{SkipDefaultBuild: true})
	if err != nil {
		t.Fatalf("NewControllerWithOptions: %v", err)
	}
	t.Cleanup(func() {
		ctrl.StopAutosave(true)
		ctrl.CancelAllAsyncWorkers()
		ctrl.WaitAsyncWorkers()
		ctrl.CancelBackgroundRefresh()
	})
	return ctrl
}

func TestB5_RenameSyncManifestAircraftController(t *testing.T) {
	dir := t.TempDir()
	ctrl := newTestB5Controller(t)
	origPath := filepath.Join(dir, "falcon-alpha.aperture")
	if err := ctrl.CreateNewProjectLocal("Falcon Alpha", "blank", origPath, false, ""); err != nil {
		t.Fatalf("CreateNewProjectLocal: %v", err)
	}

	entries := ScanLocalProjects(dir)
	if len(entries) != 1 || entries[0].Name != "Falcon Alpha" {
		t.Fatalf("ScanLocalProjects = %+v, want human title 'Falcon Alpha'", entries)
	}

	// Rename on disk via project_manage.go and verify Manifest.Name + Aircraft.Meta.Name sync.
	renamedPath, err := RenameLocalProject(dir, origPath, "Kestrel Block II")
	if err != nil {
		t.Fatalf("RenameLocalProject: %v", err)
	}
	bundle, err := storage.LoadProjectBundleFile(renamedPath)
	if err != nil {
		t.Fatalf("LoadProjectBundleFile: %v", err)
	}
	if bundle.Manifest.Name != "Kestrel Block II" {
		t.Fatalf("Manifest.Name = %q, want Kestrel Block II", bundle.Manifest.Name)
	}
	if bundle.Aircraft.Meta.Name != "Kestrel Block II" {
		t.Fatalf("Aircraft.Meta.Name = %q, want Kestrel Block II", bundle.Aircraft.Meta.Name)
	}

	// Open renamed project and rename active project via Controller.
	if err := ctrl.OpenLocalProject(renamedPath, ""); err != nil {
		t.Fatalf("OpenLocalProject: %v", err)
	}
	newPath, err := ctrl.RenameActiveProject(context.Background(), "Valkyrie Mk3")
	if err != nil {
		t.Fatalf("RenameActiveProject: %v", err)
	}
	if ctrl.HumanProjectTitle() != "Valkyrie Mk3" {
		t.Fatalf("HumanProjectTitle = %q, want Valkyrie Mk3", ctrl.HumanProjectTitle())
	}
	if ctrl.ActiveAircraftShortName() != "Valkyrie Mk3" {
		t.Fatalf("ActiveAircraftShortName = %q, want Valkyrie Mk3", ctrl.ActiveAircraftShortName())
	}
	if ctrl.Store.Snapshot().Meta.Name != "Valkyrie Mk3" {
		t.Fatalf("Store Aircraft.Meta.Name = %q, want Valkyrie Mk3", ctrl.Store.Snapshot().Meta.Name)
	}
	reloaded, err := storage.LoadProjectBundleFile(newPath)
	if err != nil {
		t.Fatalf("LoadProjectBundleFile(newPath): %v", err)
	}
	if reloaded.Manifest.Name != "Valkyrie Mk3" || reloaded.Aircraft.Meta.Name != "Valkyrie Mk3" {
		t.Fatalf("reloaded names = (%q, %q), want Valkyrie Mk3", reloaded.Manifest.Name, reloaded.Aircraft.Meta.Name)
	}
}

func TestB5_FullUndoRedoCoverageAnd128Cap(t *testing.T) {
	ctrl := newTestB5Controller(t)

	// 1. Livery / Paint Undo/Redo
	origMat := ""
	if ctrl.ActiveLivery != nil {
		origMat = ctrl.ActiveLivery.ComponentMaterials["fuselage"]
	}
	ctrl.ApplyLiveryWithUndo("Paint fuselage titanium", func(l *livery.LiverySpec) {
		l.ComponentMaterials["fuselage"] = "ti_6al4v_raw"
	})
	if ctrl.ActiveLivery.ComponentMaterials["fuselage"] != "ti_6al4v_raw" {
		t.Fatalf("expected fuselage material ti_6al4v_raw")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("Undo livery: %v", err)
	}
	if ctrl.ActiveLivery != nil && ctrl.ActiveLivery.ComponentMaterials["fuselage"] != origMat {
		t.Fatalf("livery after undo = %q, want %q", ctrl.ActiveLivery.ComponentMaterials["fuselage"], origMat)
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("Redo livery: %v", err)
	}
	if ctrl.ActiveLivery.ComponentMaterials["fuselage"] != "ti_6al4v_raw" {
		t.Fatalf("livery after redo = %q, want ti_6al4v_raw", ctrl.ActiveLivery.ComponentMaterials["fuselage"])
	}

	// 2. ControlMixer Undo/Redo
	origLinkCount := len(ctrl.ControlMixer.Links)
	ctrl.UpdateControlMixerWithUndo("Add custom mixer link", func(mx *kinematics.ControlMixer) {
		mx.Links = append(mx.Links, kinematics.SurfaceLink{
			Channel:         kinematics.ChannelSW1,
			TargetSurfaceID: "custom_flap",
			Gain:            0.75,
		})
	})
	if len(ctrl.ControlMixer.Links) != origLinkCount+1 {
		t.Fatalf("mixer links = %d, want %d", len(ctrl.ControlMixer.Links), origLinkCount+1)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("Undo mixer: %v", err)
	}
	if len(ctrl.ControlMixer.Links) != origLinkCount {
		t.Fatalf("mixer links after undo = %d, want %d", len(ctrl.ControlMixer.Links), origLinkCount)
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("Redo mixer: %v", err)
	}
	if len(ctrl.ControlMixer.Links) != origLinkCount+1 {
		t.Fatalf("mixer links after redo = %d, want %d", len(ctrl.ControlMixer.Links), origLinkCount+1)
	}

	// 3. Hide / Suppress Undo/Redo
	ctrl.ToggleFeatureHiddenWithUndo("wing:0", "Main Wing")
	if !ctrl.IsFeatureHidden("wing:0") {
		t.Fatal("expected wing:0 hidden")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("Undo hide: %v", err)
	}
	if ctrl.IsFeatureHidden("wing:0") {
		t.Fatal("expected wing:0 visible after undo")
	}
	ctrl.ToggleFeatureSuppressedWithUndo("wing:0", "Main Wing")
	if !ctrl.IsFeatureSuppressed("wing:0") {
		t.Fatal("expected wing:0 suppressed")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("Undo suppress: %v", err)
	}
	if ctrl.IsFeatureSuppressed("wing:0") {
		t.Fatal("expected wing:0 unsuppressed after undo")
	}

	// 4. DecideProposal Undo/Redo (both Reject and Accept)
	ctrl.mu.Lock()
	ctrl.Proposals = []*Proposal{
		{
			ID:     "prop-reject",
			Status: ProposalPending,
		},
		{
			ID:     "prop-accept",
			Status: ProposalPending,
			Cmd: &model.FuncCommand{
				CmdID: "prop.name",
				Desc:  "Accept AI rename",
				DoFn: func(m *model.AircraftModel) error {
					m.Meta.Name = "AI Proposed"
					return nil
				},
				UndoFn: func(m *model.AircraftModel) error {
					m.Meta.Name = "Original"
					return nil
				},
			},
		},
	}
	ctrl.mu.Unlock()

	if err := ctrl.DecideProposalWithUndo("prop-reject", false); err != nil {
		t.Fatalf("DecideProposalWithUndo reject: %v", err)
	}
	if ctrl.Proposals[0].Status != ProposalRejected {
		t.Fatalf("proposal 0 status = %s, want rejected", ctrl.Proposals[0].Status)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("Undo reject proposal: %v", err)
	}
	if ctrl.Proposals[0].Status != ProposalPending {
		t.Fatalf("proposal 0 status after undo = %s, want pending", ctrl.Proposals[0].Status)
	}

	if err := ctrl.DecideProposalWithUndo("prop-accept", true); err != nil {
		t.Fatalf("DecideProposalWithUndo accept: %v", err)
	}
	if ctrl.Proposals[1].Status != ProposalAccepted || ctrl.Store.Snapshot().Meta.Name != "AI Proposed" {
		t.Fatalf("accept failed: status=%s name=%q", ctrl.Proposals[1].Status, ctrl.Store.Snapshot().Meta.Name)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("Undo accept proposal: %v", err)
	}
	if ctrl.Proposals[1].Status != ProposalPending || ctrl.Store.Snapshot().Meta.Name == "AI Proposed" {
		t.Fatalf("undo accept failed: status=%s name=%q", ctrl.Proposals[1].Status, ctrl.Store.Snapshot().Meta.Name)
	}

	// 5. .np-board sync Undo/Redo
	prevBoardID := ctrl.SyncedBoard.Board.ID
	newBoard := mechatronics.MountedBoard{
		Board: mechatronics.BoardPackage{
			ID:    "fc-b5-test",
			Name:  "FC-H7 Rev B5",
			MassG: 42.5,
		},
	}
	ctrl.ApplyBoardSyncWithUndo("Sync FC-H7", newBoard, nil, "trace")
	if ctrl.SyncedBoard.Board.ID != "fc-b5-test" {
		t.Fatalf("board ID = %q, want fc-b5-test", ctrl.SyncedBoard.Board.ID)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("Undo board sync: %v", err)
	}
	if ctrl.SyncedBoard.Board.ID != prevBoardID {
		t.Fatalf("board ID after undo = %q, want %q", ctrl.SyncedBoard.Board.ID, prevBoardID)
	}

	// 6. Coalesced Fuel Fraction drags
	depthBefore := ctrl.UndoDepth()
	ctrl.SetHardwareFuelFraction(0.90)
	ctrl.SetHardwareFuelFraction(0.75)
	ctrl.SetHardwareFuelFraction(0.60)
	ctrl.SetHardwareFuelFraction(0.45)
	if ctrl.UndoDepth() != depthBefore+1 {
		t.Fatalf("expected 4 rapid fuel drags to coalesce into 1 undo step; depth=%d want=%d", ctrl.UndoDepth(), depthBefore+1)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("Undo coalesced fuel: %v", err)
	}
	if ctrl.FuelFraction != 1.0 {
		t.Fatalf("FuelFraction after undo = %.2f, want 1.00", ctrl.FuelFraction)
	}

	// 7. 128-step cap + JumpToUndoStep
	for i := 0; i < 150; i++ {
		idx := i
		ctrl.ApplyLiveryWithUndo(fmt.Sprintf("Step %d", idx), func(l *livery.LiverySpec) {
			l.Name = fmt.Sprintf("Livery %d", idx)
		})
	}
	if got := ctrl.UndoDepth(); got != MaxUndoSteps {
		t.Fatalf("UndoDepth = %d, want %d", got, MaxUndoSteps)
	}
	entries := ctrl.UndoHistoryEntries()
	if len(entries) != MaxUndoSteps+1 {
		t.Fatalf("UndoHistoryEntries len = %d, want %d", len(entries), MaxUndoSteps+1)
	}
	if err := ctrl.JumpToUndoStep(100); err != nil {
		t.Fatalf("JumpToUndoStep(100): %v", err)
	}
	if ctrl.UndoDepth() != 100 || ctrl.RedoDepth() != 28 {
		t.Fatalf("after jump(100): undo=%d redo=%d, want 100/28", ctrl.UndoDepth(), ctrl.RedoDepth())
	}
	if err := ctrl.JumpToUndoStep(120); err != nil {
		t.Fatalf("JumpToUndoStep(120): %v", err)
	}
	if ctrl.UndoDepth() != 120 || ctrl.RedoDepth() != 8 {
		t.Fatalf("after jump(120): undo=%d redo=%d, want 120/8", ctrl.UndoDepth(), ctrl.RedoDepth())
	}
}

func TestB5_AutosaveAndCrashRecovery(t *testing.T) {
	dir := t.TempDir()
	projPath := filepath.Join(dir, "autosave-demo.aperture")

	ctrl := newTestB5Controller(t)
	ctrl.SetAutosaveDir(dir)
	if err := ctrl.CreateNewProjectLocal("Autosave Demo", "blank", projPath, false, ""); err != nil {
		t.Fatalf("CreateNewProjectLocal: %v", err)
	}

	// Make a dirty edit and let periodic autosave write atomically.
	ctrl.ApplyLiveryWithUndo("Paint recovery", func(l *livery.LiverySpec) {
		l.Name = "Recovered Livery"
	})
	ctrl.StartAutosave(15 * time.Millisecond)

	autoPath := AutosavePathFor(projPath)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if fi, err := os.Stat(autoPath); err == nil && fi.Size() > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	// Simulate crash (cleanClose=false leaves .aperture.autosave on disk).
	ctrl.StopAutosave(false)

	if _, err := os.Stat(autoPath); err != nil {
		t.Fatalf("expected autosave file at %s: %v", autoPath, err)
	}

	// Relaunch detection & restore.
	ctrl2 := newTestB5Controller(t)
	ctrl2.SetAutosaveDir(dir)
	if !ctrl2.DetectCrashRecovery(projPath) || !ctrl2.HasCrashRecovery() {
		t.Fatalf("expected crash recovery detected for %s", projPath)
	}
	if err := ctrl2.RecoverAutosave(); err != nil {
		t.Fatalf("RecoverAutosave: %v", err)
	}
	if ctrl2.HasCrashRecovery() {
		t.Fatal("expected HasCrashRecovery false after RecoverAutosave")
	}
	if ctrl2.ActiveLivery == nil || ctrl2.ActiveLivery.Name != "Recovered Livery" {
		t.Fatalf("recovered livery = %+v, want Recovered Livery", ctrl2.ActiveLivery)
	}

	// Explicit save cleans up autosave file.
	if _, err := ctrl2.AutosaveNow(); err != nil {
		t.Fatalf("AutosaveNow: %v", err)
	}
	if _, err := ctrl2.SaveActiveProject(context.Background()); err != nil {
		t.Fatalf("SaveActiveProject: %v", err)
	}
	if _, err := os.Stat(autoPath); !os.IsNotExist(err) {
		t.Fatalf("expected autosave cleaned up after SaveActiveProject, err=%v", err)
	}

	// Discard path.
	if _, err := ctrl2.AutosaveNow(); err != nil {
		t.Fatalf("AutosaveNow #2: %v", err)
	}
	ctrl3 := newTestB5Controller(t)
	if !ctrl3.DetectCrashRecovery(projPath) {
		t.Fatal("expected recovery detected before discard")
	}
	if err := ctrl3.DiscardAutosave(); err != nil {
		t.Fatalf("DiscardAutosave: %v", err)
	}
	if ctrl3.HasCrashRecovery() {
		t.Fatal("expected HasCrashRecovery false after discard")
	}
}

func TestB5_ProjectBundleFullRoundTripAndLegacyCompat(t *testing.T) {
	dir := t.TempDir()
	projPath := filepath.Join(dir, "fidelity.aperture")

	ctrl := newTestB5Controller(t)
	if err := ctrl.CreateNewProjectLocal("Fidelity Jet", "blank", projPath, false, ""); err != nil {
		t.Fatalf("CreateNewProjectLocal: %v", err)
	}

	// Populate all #87 fields.
	ctrl.UpdateControlMixerWithUndo("Add mixer", func(mx *kinematics.ControlMixer) {
		mx.Links = append(mx.Links, kinematics.SurfaceLink{
			Channel:         kinematics.ChannelSW2,
			TargetSurfaceID: "speedbrake_b5",
			Gain:            1.2,
		})
	})

	// Path traversal must be rejected on custom mesh assets.
	if err := ctrl.AddCustomMeshAsset(CustomMeshAsset{
		ID:         "bad-mesh",
		Format:     "stl",
		SourcePath: "../../etc/passwd",
	}); err == nil {
		t.Fatal("expected path traversal custom mesh to be rejected")
	}

	meshBytes := []byte("solid tri\nendsolid tri\n")
	if err := ctrl.AddCustomMeshAsset(CustomMeshAsset{
		ID:         "intake-duct",
		Name:       "Intake Duct",
		Format:     "stl",
		SourcePath: "meshes/intake.stl",
		DataBase64: base64.StdEncoding.EncodeToString(meshBytes),
	}); err != nil {
		t.Fatalf("AddCustomMeshAsset: %v", err)
	}

	pngBytes := []byte{0x89, 'P', 'N', 'G', '\r', '\n', 0x1a, '\n'}
	if err := ctrl.SetThreeViewOverlay(ThreeViewOverlayBundle{
		Visible: true,
		Planes: []ThreeViewPlane{{
			View:          "top",
			Name:          "Planform.png",
			PNGDataBase64: base64.StdEncoding.EncodeToString(pngBytes),
			WidthPx:       1024,
			HeightPx:      768,
			ScaleMPerPx:   0.015,
			Opacity:       0.45,
			Visible:       true,
		}},
	}); err != nil {
		t.Fatalf("SetThreeViewOverlay: %v", err)
	}

	ctrl.ToggleFeatureHiddenWithUndo("fus:0", "Fuselage")
	ctrl.ToggleFeatureSuppressedWithUndo("wing:0", "Main Wing")
	if _, err := ctrl.CommentStore().AddComment(airframevcs.SpatialComment{
		PartID:   "wing:0",
		Title:    "Check spar thickness",
		Body:     "Verify 22% root spar web",
		Author:   "engineer",
		AnchorCAD: math3d.Vec3{X: 3.5, Y: 1.2, Z: 0.1},
	}); err != nil {
		t.Fatalf("AddComment: %v", err)
	}

	ctrl.mu.Lock()
	ctrl.AeroMach = 1.45
	ctrl.AeroAltM = 11000
	ctrl.PropPLA = 0.85
	ctrl.PropAltM = 11000
	ctrl.FuelFraction = 0.62
	ctrl.mu.Unlock()

	ctrl.ApplyBoardSyncWithUndo("Sync Avionics", mechatronics.MountedBoard{
		Board: mechatronics.BoardPackage{
			ID:    "avionics-v3",
			Name:  "Avionics Core",
			MassG: 120.0,
		},
	}, nil, "trace")

	if _, err := ctrl.SaveActiveProject(context.Background()); err != nil {
		t.Fatalf("SaveActiveProject: %v", err)
	}

	// Reload into fresh controller and verify every #87 field.
	ctrl2 := newTestB5Controller(t)
	if err := ctrl2.OpenLocalProject(projPath, ""); err != nil {
		t.Fatalf("OpenLocalProject: %v", err)
	}

	foundLink := false
	for _, lk := range ctrl2.ControlMixer.Links {
		if lk.TargetSurfaceID == "speedbrake_b5" && lk.Gain == 1.2 {
			foundLink = true
		}
	}
	if !foundLink {
		t.Fatalf("ControlMixer link did not round-trip: %+v", ctrl2.ControlMixer.Links)
	}
	meshes := ctrl2.CustomMeshAssets()
	if len(meshes) != 1 || meshes[0].ID != "intake-duct" {
		t.Fatalf("CustomMeshAssets did not round-trip: %+v", meshes)
	}
	tv := ctrl2.ThreeViewOverlay()
	if !tv.Visible || len(tv.Planes) != 1 || tv.Planes[0].View != "top" || tv.Planes[0].ScaleMPerPx != 0.015 {
		t.Fatalf("ThreeViewOverlay did not round-trip: %+v", tv)
	}
	if !ctrl2.IsFeatureHidden("fus:0") || !ctrl2.IsFeatureSuppressed("wing:0") {
		t.Fatalf("Hidden/Suppressed masks did not round-trip")
	}
	if comments := ctrl2.CommentStore().List(); len(comments) != 1 || comments[0].Title != "Check spar thickness" {
		t.Fatalf("Comments did not round-trip: %+v", comments)
	}
	if ctrl2.AeroMach != 1.45 || ctrl2.AeroAltM != 11000 || ctrl2.PropPLA != 0.85 || ctrl2.PropAltM != 11000 {
		t.Fatalf("Aero/Prop settings did not round-trip: mach=%.2f alt=%.0f pla=%.2f", ctrl2.AeroMach, ctrl2.AeroAltM, ctrl2.PropPLA)
	}
	if ctrl2.SyncedBoard.Board.ID != "avionics-v3" {
		t.Fatalf("SyncedBoard did not round-trip: %+v", ctrl2.SyncedBoard)
	}

	// Backward compatibility: load legacy bundle with Settings == nil.
	legacyPath := filepath.Join(dir, "legacy.aperture")
	legacyAC, err := ctrl.Store.Snapshot().Clone()
	if err != nil {
		t.Fatalf("Clone legacy aircraft: %v", err)
	}
	legacyBundle := &storage.ProjectBundle{
		Schema:   storage.SchemaProjectBundle,
		Manifest: storage.ProjectManifest{Schema: model.SchemaProject, Name: "Legacy Airframe"},
		Aircraft: legacyAC,
		Settings: nil,
	}
	if err := storage.SaveProjectBundleFile(legacyPath, legacyBundle); err != nil {
		t.Fatalf("SaveProjectBundleFile(legacy): %v", err)
	}
	if err := ctrl2.OpenLocalProject(legacyPath, ""); err != nil {
		t.Fatalf("OpenLocalProject(legacy): %v", err)
	}
	if ctrl2.HumanProjectTitle() != "Legacy Airframe" || len(ctrl2.CustomMeshAssets()) != 0 {
		t.Fatalf("legacy load state unexpected: title=%q meshes=%d", ctrl2.HumanProjectTitle(), len(ctrl2.CustomMeshAssets()))
	}
}

func TestB5_AsyncWorkersCancellationAndRace(t *testing.T) {
	ctrl := newTestB5Controller(t)

	// Rapid propulsion slider updates must never race and must retain final target.
	var mu sync.Mutex
	var completed int
	for i := 0; i < 15; i++ {
		pla := 0.2 + float64(i)*0.05
		alt := float64(i) * 500.0
		ctrl.SetPropConditionAsync(pla, alt, func(err error) {
			if err == nil {
				mu.Lock()
				completed++
				mu.Unlock()
			}
		})
	}

	// Rapid F5 rebuilds, preset switches, and sub-tab switches concurrently under -race.
	ctrl.TriggerFullPhysicsRebuildAsync(nil)
	ctrl.TriggerFullPhysicsRebuildAsync(nil)
	ctrl.SelectSimulateSubTabAsync(1, nil)
	ctrl.SelectSimulateSubTabAsync(2, nil)
	ctrl.NewProjectAsync("blank", nil)
	ctrl.LoadPresetAsync("blank", nil)

	ctrl.WaitAsyncWorkers()

	ctrl.mu.RLock()
	finalPLA := ctrl.PropPLA
	finalTab := ctrl.AnalyzeSubTab
	ctrl.mu.RUnlock()

	if finalTab != 2 {
		t.Fatalf("final AnalyzeSubTab = %d, want 2", finalTab)
	}
	if finalPLA < 0.89 || finalPLA > 0.91 {
		t.Fatalf("final PropPLA = %.3f, want ~0.90", finalPLA)
	}
	if ctrl.IsAsyncLaneRunning(AsyncLanePropulsion) || ctrl.IsAsyncLaneRunning(AsyncLaneProjectLoad) {
		t.Fatal("expected all async lanes idle after WaitAsyncWorkers")
	}
}
