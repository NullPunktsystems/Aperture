package stkui

import (
	"context"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	"github.com/NullPunktsystems/Aperture/pkg/evalgate"
	"github.com/NullPunktsystems/Aperture/pkg/geom/airfoil"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func TestWave21UAVCoreLoopEndToEnd(t *testing.T) {
	evalgate.EnforceInTests(true)
	t.Cleanup(evalgate.Reset)

	ctrl, sh := newHeadlessTestShell(t)
	tmpDir := t.TempDir()

	var (
		nextOpenPath string
		nextSavePath string
		openCalls    int
		saveCalls    int
	)
	withMockFilePickers(t,
		func(title, filterLabel, pattern string) (string, error) {
			openCalls++
			return nextOpenPath, nil
		},
		func(title, defaultName, filterLabel, pattern string) (string, error) {
			saveCalls++
			if nextSavePath != "" {
				return nextSavePath, nil
			}
			return filepath.Join(tmpDir, defaultName), nil
		},
	)

	// Step 1: Start from an empty scene via file_new_blank.
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.syncState()
	blankSnap := ctrl.Store.Snapshot()
	if len(blankSnap.Geometry.Fuselages) != 0 || len(blankSnap.Geometry.Wings) != 0 ||
		len(blankSnap.Geometry.Nacelles) != 0 {
		t.Fatalf("expected empty scene after file_new_blank, got fus=%d wing=%d nac=%d",
			len(blankSnap.Geometry.Fuselages), len(blankSnap.Geometry.Wings), len(blankSnap.Geometry.Nacelles))
	}
	if hw := ctrl.ActiveHardwareSnapshot(); hw != nil && len(hw.Items) != 0 {
		t.Fatalf("expected 0 hardware items on blank scene, got %d", len(hw.Items))
	}

	// Step 2: Build complete custom UAV using real .stk actions.
	// 2a. Fuselage with Ogive front cap + verify Inspector->CSE->Escape integration.
	sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "fus:0"})
	sh.actions["fus_set_length"](stk.Event{Action: "fus_set_length", Value: float32(1.20)})
	sh.actions["fus_set_front_cap"](stk.Event{Action: "fus_set_front_cap", Value: model.FuselageCapOgive})
	sh.actions["fus_set_front_cap_len"](stk.Event{Action: "fus_set_front_cap_len", Value: float32(0.18)})
	sh.actions["fus_open_cse"](stk.Event{Action: "fus_open_cse"})
	sh.syncState()
	if showCSE, _ := sh.proj.State()["showCSE"].(bool); !showCSE {
		t.Fatal("expected fus_open_cse to set showCSE=true")
	}
	if ctrl.GizmoOverlayVisible() {
		t.Fatal("expected GizmoOverlayVisible()==false while 2D CSE is open")
	}
	sh.handleKey(sh.App(), stk.KeyEvent{Name: "Escape", Pressed: true})
	if ctrl.ShowLoopEditor {
		t.Fatal("expected Escape to close 2D CSE")
	}
	if ctrl.SelectedComp == 0 {
		t.Fatal("expected Escape closing CSE to keep fuselage selected")
	}

	// 2b. Main Wing Wings[0] and Horizontal Tail Wings[1] + Elevator.
	sh.actions["tree_add_wing"](stk.Event{Action: "tree_add_wing"})
	sh.actions["tree_add_wing"](stk.Event{Action: "tree_add_wing"})
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:0"})
	sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: float32(18.0)})      // 1.80 m
	sh.actions["prop_set_root_chord"](stk.Event{Action: "prop_set_root_chord", Value: float32(2.4)}) // 0.24 m

	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:1"})
	sh.actions["prop_set_pos_x"](stk.Event{Action: "prop_set_pos_x", Value: float32(10.0)}) // 1.00 m aft
	sh.actions["wing_add_control_surface"](stk.Event{Action: "wing_add_control_surface", Value: "elevator"})

	// 2c. 0.25 m Electric Propeller.
	sh.actions["tree_add_propeller"](stk.Event{Action: "tree_add_propeller"})
	sh.actions["nac_set_diameter"](stk.Event{Action: "nac_set_diameter", Value: float32(0.25)})
	sh.actions["nac_set_propulsion_type"](stk.Event{Action: "nac_set_propulsion_type", Value: "electric"})

	// 2d. Battery MassItem.
	sh.actions["tree_add_mass_item"](stk.Event{Action: "tree_add_mass_item"})
	sh.actions["mass_set_kg"](stk.Event{Action: "mass_set_kg", Value: float32(1.20)})
	sh.actions["mass_set_pos_x"](stk.Event{Action: "mass_set_pos_x", Value: float32(0.20)})

	// Step 3: Edit Wings[1] span/chord (assert Wings[0] untouched) & move Battery -> verify honest LiveMass/CG/LiveAero.
	snapBeforeW1 := ctrl.Store.Snapshot()
	origW0SpanY := snapBeforeW1.Geometry.Wings[0].Sections[len(snapBeforeW1.Geometry.Wings[0].Sections)-1].SpanY
	origW0RootC := snapBeforeW1.Geometry.Wings[0].Sections[0].Chord

	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:1"})
	sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: float32(5.5)})       // 0.55 m
	sh.actions["prop_set_root_chord"](stk.Event{Action: "prop_set_root_chord", Value: float32(1.4)}) // 0.14 m

	snapAfterW1 := ctrl.Store.Snapshot()
	if math.Abs(snapAfterW1.Geometry.Wings[0].Sections[len(snapAfterW1.Geometry.Wings[0].Sections)-1].SpanY-origW0SpanY) > 1e-6 ||
		math.Abs(snapAfterW1.Geometry.Wings[0].Sections[0].Chord-origW0RootC) > 1e-6 {
		t.Fatal("editing Wings[1] unexpectedly mutated Wings[0]")
	}

	ctrl.RefreshLivePhysics(context.Background())
	aero1, mass1 := ctrl.LiveAeroMassSnapshot()
	if math.IsNaN(mass1.MassKg) || mass1.MassKg <= 0 || math.Abs(mass1.MassKg-1000.0) < 1e-3 {
		t.Fatalf("unexpected LiveMass fallback or non-positive mass: %.3f kg", mass1.MassKg)
	}
	if math.IsNaN(aero1.SRefM2) || aero1.SRefM2 <= 0 {
		t.Fatalf("expected positive finite LiveAero SRefM2, got %.4f", aero1.SRefM2)
	}

	// Move Battery aft from X=0.20 m to X=0.80 m and confirm CG shifts aft.
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "mass:0"})
	sh.actions["mass_set_pos_x"](stk.Event{Action: "mass_set_pos_x", Value: float32(0.80)})
	ctrl.RefreshLivePhysics(context.Background())
	_, mass2 := ctrl.LiveAeroMassSnapshot()
	if mass2.CGCAD.X <= mass1.CGCAD.X+1e-4 {
		t.Fatalf("expected moving Battery aft to shift CG.X aft (before=%.4f after=%.4f)", mass1.CGCAD.X, mass2.CGCAD.X)
	}

	// Step 4: UndoAny -> RedoAny verifies exact state restoration.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(battery move): %v", err)
	}
	if gotX := ctrl.Store.Snapshot().MassItems[0].CGCAD.X; math.Abs(gotX-0.20) > 1e-4 {
		t.Fatalf("after UndoAny battery X = %.4f, want 0.20", gotX)
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("RedoAny(battery move): %v", err)
	}
	if gotX := ctrl.Store.Snapshot().MassItems[0].CGCAD.X; math.Abs(gotX-0.80) > 1e-4 {
		t.Fatalf("after RedoAny battery X = %.4f, want 0.80", gotX)
	}

	// Step 5: Import Selig .dat onto Wings[0], delete source .dat, Save -> New -> Open -> verify full round-trip.
	datPath := filepath.Join(tmpDir, "uav_e2e_airfoil.dat")
	if err := os.WriteFile(datPath, []byte(testSeligDatSample), 0o600); err != nil {
		t.Fatalf("WriteFile(.dat): %v", err)
	}
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:0"})
	nextOpenPath = datPath
	sh.actions["wing_import_selig_dat"](stk.Event{Action: "wing_import_selig_dat"})
	sh.syncState()
	if err := os.Remove(datPath); err != nil {
		t.Fatalf("Remove(.dat): %v", err)
	}

	uavPath := filepath.Join(tmpDir, "custom_uav_e2e.aperture")
	nextSavePath = uavPath
	sh.actions["file_save"](stk.Event{Action: "file_save"})
	sh.syncState()
	if ctrl.Dirty() {
		t.Fatal("expected file_save to clear Dirty()")
	}

	// New blank canvas -> verify zero state leak.
	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.syncState()
	if len(ctrl.Store.Snapshot().Geometry.Wings) != 0 || len(ctrl.Store.Snapshot().MassItems) != 0 {
		t.Fatal("expected zero state leak after file_new_blank")
	}

	// Open saved .aperture -> verify all parts, Ogive cap, inline .dat airfoil, and Battery MassItem survived.
	nextOpenPath = uavPath
	sh.actions["file_open"](stk.Event{Action: "file_open"})
	sh.syncState()

	reloaded := ctrl.Store.Snapshot()
	if len(reloaded.Geometry.Fuselages) != 1 || reloaded.Geometry.Fuselages[0].FrontCapType != model.FuselageCapOgive {
		t.Fatalf("reloaded fuselage/ogive cap mismatch: %+v", reloaded.Geometry.Fuselages)
	}
	if len(reloaded.Geometry.Wings) != 2 {
		t.Fatalf("reloaded wings = %d, want 2", len(reloaded.Geometry.Wings))
	}
	if len(reloaded.Geometry.Nacelles) != 1 {
		t.Fatalf("reloaded nacelles = %d, want 1", len(reloaded.Geometry.Nacelles))
	}
	if len(reloaded.MassItems) != 1 || math.Abs(reloaded.MassItems[0].MassKg-1.20) > 1e-4 || math.Abs(reloaded.MassItems[0].CGCAD.X-0.80) > 1e-4 {
		t.Fatalf("reloaded Battery MassItem mismatch: %+v", reloaded.MassItems)
	}
	af := reloaded.Geometry.Wings[0].Sections[0].Airfoil
	if af.Type != "selig" || !strings.Contains(af.FileRef, "\n") {
		t.Fatalf("expected inline Selig .dat in FileRef, got type=%q FileRef=%q", af.Type, af.FileRef)
	}
	if sec, err := airfoil.FromSpec(af, 41); err != nil || len(sec.Points) < 11 {
		t.Fatalf("airfoil.FromSpec failed after deleting source .dat: err=%v pts=%d", err, len(sec.Points))
	}

	// Step 6: STEP & DXF export with evalgate Pro-gate enforcement.
	saveCallsBeforeGate := saveCalls
	for _, act := range []string{"export_step", "export_dxf"} {
		sh.actions[act](stk.Event{Action: act})
		sh.syncState()
		if saveCalls != saveCallsBeforeGate {
			t.Fatalf("%s called pickSaveFileFn despite Pro-gate block on custom UAV", act)
		}
		vis, level, msg := sh.statusToastSnapshot()
		if !vis || level != "warn" || strings.TrimSpace(msg) == "" {
			t.Fatalf("%s expected visible warn toast on Pro-gate block, got vis=%v level=%q msg=%q", act, vis, level, msg)
		}
	}

	// Load Ref1C172 -> verify Free-Eval STEP & DXF export succeeds with non-empty files and ok toast.
	if err := ctrl.LoadReferenceAircraft("c172"); err != nil {
		t.Fatalf("LoadReferenceAircraft(c172): %v", err)
	}
	sh.syncState()

	stepPath := filepath.Join(tmpDir, "ref_c172_e2e.step")
	nextSavePath = stepPath
	sh.actions["export_step"](stk.Event{Action: "export_step"})
	sh.syncState()
	if info, err := os.Stat(stepPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty Free-Eval STEP export at %s: err=%v", stepPath, err)
	}
	if vis, level, _ := sh.statusToastSnapshot(); !vis || level != "ok" {
		t.Fatalf("expected ok toast after Free-Eval STEP export, got vis=%v level=%q", vis, level)
	}

	dxfPath := filepath.Join(tmpDir, "ref_c172_e2e.dxf")
	nextSavePath = dxfPath
	sh.actions["export_dxf"](stk.Event{Action: "export_dxf"})
	sh.syncState()
	if info, err := os.Stat(dxfPath); err != nil || info.Size() == 0 {
		t.Fatalf("expected non-empty Free-Eval DXF export at %s: err=%v", dxfPath, err)
	}
	if vis, level, _ := sh.statusToastSnapshot(); !vis || level != "ok" {
		t.Fatalf("expected ok toast after Free-Eval DXF export, got vis=%v level=%q", vis, level)
	}
	if openCalls < 2 {
		t.Fatalf("expected open picker to be exercised for .dat and .aperture, got %d calls", openCalls)
	}
}
