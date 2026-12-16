package app

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/math3d"
)

func newTestTemplateController(t *testing.T) (*Controller, *TemplateStore) {
	t.Helper()
	ctrl, err := NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	t.Cleanup(func() {
		ctrl.CancelBackgroundRefresh()
		SetTemplateStore(ctrl, nil)
	})
	store, err := NewTemplateStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewTemplateStore: %v", err)
	}
	SetTemplateStore(ctrl, store)
	return ctrl, store
}

func TestTemplateFuselagePodRoundTripAndUndo(t *testing.T) {
	ctrl, store := newTestTemplateController(t)
	before := ctrl.Store.Snapshot()
	if len(before.Geometry.Fuselages) == 0 {
		t.Fatal("expected default model to have at least 1 fuselage")
	}
	origFusCount := len(before.Geometry.Fuselages)

	// Select fuselage 1 and save as pod template.
	ctrl.SetSelection(1, "", false)
	tpl, err := SaveSelectionAsTemplate(ctrl, "UAV Recon Pod", "Pods", []string{"uav", "pod"})
	if err != nil {
		t.Fatalf("SaveSelectionAsTemplate(pod): %v", err)
	}
	if tpl.Kind != TemplateKindFuselage {
		t.Fatalf("expected kind %q, got %q", TemplateKindFuselage, tpl.Kind)
	}

	// Verify List & Search.
	all, err := store.List()
	if err != nil || len(all) != 1 {
		t.Fatalf("List() = (%d, %v), want (1, nil)", len(all), err)
	}
	hits, err := store.Search("recon", TemplateKindFuselage, "Pods")
	if err != nil || len(hits) != 1 || hits[0].ID != tpl.ID {
		t.Fatalf("Search(recon) = (%+v, %v), want 1 match %q", hits, err, tpl.ID)
	}

	// Insert twice and verify unique IDs & names with zero collision.
	if err := InsertTemplate(ctrl, tpl.ID); err != nil {
		t.Fatalf("InsertTemplate #1: %v", err)
	}
	if err := InsertTemplate(ctrl, tpl.ID); err != nil {
		t.Fatalf("InsertTemplate #2: %v", err)
	}

	after := ctrl.Store.Snapshot()
	if len(after.Geometry.Fuselages) != origFusCount+2 {
		t.Fatalf("expected %d fuselages after 2 inserts, got %d", origFusCount+2, len(after.Geometry.Fuselages))
	}
	seenIDs := make(map[string]bool)
	seenNames := make(map[string]bool)
	for _, f := range after.Geometry.Fuselages {
		if seenIDs[f.ID] {
			t.Fatalf("duplicate fuselage ID %q after repeated template insert", f.ID)
		}
		if seenNames[f.Name] {
			t.Fatalf("duplicate fuselage Name %q after repeated template insert", f.Name)
		}
		seenIDs[f.ID] = true
		seenNames[f.Name] = true
	}

	// Undo both inserts -> back to exact original count.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo #1: %v", err)
	}
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo #2: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages); got != origFusCount {
		t.Fatalf("expected %d fuselages after 2 Undos, got %d", origFusCount, got)
	}

	// Redo #1 -> restores inserted fuselage.
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo #1: %v", err)
	}
	if got := len(ctrl.Store.Snapshot().Geometry.Fuselages); got != origFusCount+1 {
		t.Fatalf("expected %d fuselages after Redo, got %d", origFusCount+1, got)
	}

	// Delete template and verify gone.
	if err := store.Delete(tpl.ID); err != nil {
		t.Fatalf("Delete(%q): %v", tpl.ID, err)
	}
	rem, err := store.List()
	if err != nil || len(rem) != 0 {
		t.Fatalf("expected 0 templates after delete, got %d (err=%v)", len(rem), err)
	}
}

func TestTemplateTwinBoomWingAssemblyRoundTripAndUndo(t *testing.T) {
	ctrl, store := newTestTemplateController(t)
	m0 := ctrl.Store.Snapshot()
	nFus0 := len(m0.Geometry.Fuselages)
	nWing0 := len(m0.Geometry.Wings)
	if nFus0 == 0 || nWing0 < 2 {
		t.Fatalf("expected default model to have >=1 fuselage and >=2 wings, got %d/%d", nFus0, nWing0)
	}

	// Multi-select fuselage (acting as boom) + first two wings (main wing + tail).
	selComps := []uint32{1, uint32(nFus0 + 1), uint32(nFus0 + 2)}
	ctrl.SetMultiSelection(selComps, nil, false, false)

	tpl, err := SaveSelectionAsTemplate(ctrl, "Twin Boom Tail Assembly", "Wings/Tails", []string{"boom", "tail"})
	if err != nil {
		t.Fatalf("SaveSelectionAsTemplate(assembly): %v", err)
	}
	if tpl.Kind != TemplateKindWingAssembly {
		t.Fatalf("expected kind %q, got %q", TemplateKindWingAssembly, tpl.Kind)
	}
	if len(tpl.Fuselages) != 1 || len(tpl.Wings) != 2 {
		t.Fatalf("expected 1 fuselage + 2 wings in assembly template, got %d + %d", len(tpl.Fuselages), len(tpl.Wings))
	}

	// Verify filter excludes it from Pods and includes it in Wings/Tails.
	pods, err := store.Search("", TemplateKindFuselage, "")
	if err != nil || len(pods) != 0 {
		t.Fatalf("expected 0 pods, got %d (err=%v)", len(pods), err)
	}
	asms, err := store.Search("boom", TemplateKindWingAssembly, "")
	if err != nil || len(asms) != 1 || asms[0].PartCount != 3 {
		t.Fatalf("expected 1 assembly with PartCount=3, got %+v (err=%v)", asms, err)
	}

	// 1-click insert assembly.
	if err := InsertTemplate(ctrl, tpl.ID); err != nil {
		t.Fatalf("InsertTemplate(assembly): %v", err)
	}
	m1 := ctrl.Store.Snapshot()
	if len(m1.Geometry.Fuselages) != nFus0+1 || len(m1.Geometry.Wings) != nWing0+2 {
		t.Fatalf("unexpected part counts after assembly insert: fus=%d wing=%d", len(m1.Geometry.Fuselages), len(m1.Geometry.Wings))
	}

	// Single Undo must revert the entire multi-part assembly atomically.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo(assembly): %v", err)
	}
	mUndo := ctrl.Store.Snapshot()
	if len(mUndo.Geometry.Fuselages) != nFus0 || len(mUndo.Geometry.Wings) != nWing0 {
		t.Fatalf("Undo did not restore prior counts: got fus=%d wing=%d, want %d/%d",
			len(mUndo.Geometry.Fuselages), len(mUndo.Geometry.Wings), nFus0, nWing0)
	}

	// Single Redo must restore the entire assembly atomically.
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo(assembly): %v", err)
	}
	mRedo := ctrl.Store.Snapshot()
	if len(mRedo.Geometry.Fuselages) != nFus0+1 || len(mRedo.Geometry.Wings) != nWing0+2 {
		t.Fatalf("Redo did not restore assembly: got fus=%d wing=%d", len(mRedo.Geometry.Fuselages), len(mRedo.Geometry.Wings))
	}
}

func TestTemplateCSEProfileRoundTripAndUndo(t *testing.T) {
	ctrl, _ := newTestTemplateController(t)
	m0 := ctrl.Store.Snapshot()
	if len(m0.Geometry.Fuselages) == 0 || len(m0.Geometry.Fuselages[0].Sections) < 3 {
		t.Fatal("expected default fuselage with >=3 sections")
	}

	// Save a custom chined CSE profile directly to the store.
	store, err := ctrl.TemplateStore()
	if err != nil {
		t.Fatalf("TemplateStore: %v", err)
	}
	customContour := [][2]float64{
		{0.0, 0.5},
		{-0.5, 0.0},
		{0.0, -0.5},
		{0.5, 0.0},
	}
	srcSec := model.FuselageSection{
		StationX:  1.0,
		Width:     2.0,
		Height:    1.0,
		Shape:     "chine",
		ExpTop:    2.6,
		ExpBot:    1.8,
		RotateDeg: 5.0,
		ContourYZ: customContour,
	}
	prof := CaptureCSEProfileFromSection(srcSec)
	tpl := &Template{
		SchemaVersion: TemplateSchemaVersion,
		ID:            "stealth-chine-loop",
		Name:          "Stealth Chine Loop",
		Kind:          TemplateKindCSEProfile,
		Category:      "CSE Profiles",
		Tags:          []string{"chine", "diamond"},
		CSEProfile:    &prof,
	}
	if err := store.Save(tpl); err != nil {
		t.Fatalf("store.Save(cse): %v", err)
	}

	// Select fuselage 1, station 1, and record original station state.
	ctrl.SetSelection(1, "", false)
	ctrl.SetActiveStation(1)
	origSec := cloneFuselageSectionApp(ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1])
	origEffW, origEffH := FuselageSectionEffectiveDims(origSec)

	// Apply CSE profile template to active station.
	if err := InsertTemplate(ctrl, tpl.ID); err != nil {
		t.Fatalf("InsertTemplate(cse): %v", err)
	}
	appliedSec := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if appliedSec.StationX != origSec.StationX || appliedSec.CenterZ != origSec.CenterZ {
		t.Fatalf("CSE apply altered axial/spine position: got (%.3f, %.3f), want (%.3f, %.3f)",
			appliedSec.StationX, appliedSec.CenterZ, origSec.StationX, origSec.CenterZ)
	}
	if appliedSec.Shape != "chine" || appliedSec.ExpTop != 2.6 || len(appliedSec.ContourYZ) != 4 {
		t.Fatalf("CSE profile fields not applied: %+v", appliedSec)
	}
	// Verify normalized contour was scaled to target station effective dimensions
	// (srcSec's ContourYZ spans [-0.5, +0.5] in Y and Z, so normalized peak is 0.5).
	if origEffW >= 1e-3 && math.Abs(appliedSec.ContourYZ[3][0]-0.5*origEffW) > 1e-6 {
		t.Fatalf("expected scaled contour Y=%.6f, got %.6f", 0.5*origEffW, appliedSec.ContourYZ[3][0])
	}
	if origEffH >= 1e-3 && math.Abs(appliedSec.ContourYZ[0][1]-0.5*origEffH) > 1e-6 {
		t.Fatalf("expected scaled contour Z=%.6f, got %.6f", 0.5*origEffH, appliedSec.ContourYZ[0][1])
	}

	// Also verify SaveActiveCSEProfileAsTemplate captures the applied station cleanly.
	savedCSE, err := SaveActiveCSEProfileAsTemplate(ctrl, "Captured Station 2", "", []string{"captured"})
	if err != nil {
		t.Fatalf("SaveActiveCSEProfileAsTemplate: %v", err)
	}
	if savedCSE.Kind != TemplateKindCSEProfile || savedCSE.CSEProfile == nil || savedCSE.CSEProfile.Shape != "chine" {
		t.Fatalf("unexpected captured CSE template: %+v", savedCSE)
	}

	// Undo restores exact prior station shape.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo(cse): %v", err)
	}
	undoneSec := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if undoneSec.Shape != origSec.Shape || undoneSec.ExpTop != origSec.ExpTop || len(undoneSec.ContourYZ) != len(origSec.ContourYZ) {
		t.Fatalf("Undo did not restore original CSE station: got %+v, want %+v", undoneSec, origSec)
	}

	// Redo reapplies CSE profile.
	if err := ctrl.Redo(); err != nil {
		t.Fatalf("Redo(cse): %v", err)
	}
	redoneSec := ctrl.Store.Snapshot().Geometry.Fuselages[0].Sections[1]
	if redoneSec.Shape != "chine" || len(redoneSec.ContourYZ) != 4 {
		t.Fatalf("Redo did not reapply CSE profile: %+v", redoneSec)
	}
}

func TestTemplateSecurityAndHygiene(t *testing.T) {
	dir := t.TempDir()
	store, err := NewTemplateStore(dir)
	if err != nil {
		t.Fatalf("NewTemplateStore: %v", err)
	}

	// 1. Path traversal & invalid ID rejection.
	badIDs := []string{
		"",
		"../escape",
		"..\\escape",
		"sub/dir",
		"sub\\dir",
		"bad\x00id",
		".hidden",
		"-leading-dash",
		"space name",
	}
	for _, id := range badIDs {
		if err := ValidateTemplateID(id); err == nil {
			t.Errorf("ValidateTemplateID(%q) succeeded, expected error", id)
		}
		if _, err := store.Load(id); err == nil {
			t.Errorf("store.Load(%q) succeeded, expected error", id)
		}
		if err := store.Delete(id); err == nil {
			t.Errorf("store.Delete(%q) succeeded, expected error", id)
		}
	}

	// 2. NaN and Inf rejection across fuselage, wing, and CSE profile.
	nanFus := &Template{
		SchemaVersion: TemplateSchemaVersion,
		ID:            "nan-fus",
		Name:          "Bad Fuselage",
		Kind:          TemplateKindFuselage,
		Fuselage: &model.FuselageSpec{
			ID:        "f1",
			Name:      "F1",
			OriginCAD: math3d.Vec3{X: math.NaN()},
			Sections: []model.FuselageSection{
				{StationX: 0, Width: 1, Height: 1, Shape: "ellipse"},
				{StationX: 1, Width: 1, Height: 1, Shape: "ellipse"},
			},
		},
	}
	if err := store.Save(nanFus); err == nil {
		t.Fatal("expected Save to reject NaN fuselage OriginCAD")
	}

	infWing := &Template{
		SchemaVersion: TemplateSchemaVersion,
		ID:            "inf-wing",
		Name:          "Bad Wing",
		Kind:          TemplateKindWingAssembly,
		Wings: []model.WingSpec{{
			ID:   "w1",
			Name: "W1",
			Sections: []model.WingSection{
				{SpanY: 0, Chord: math.Inf(1)},
				{SpanY: 2, Chord: 1},
			},
		}},
	}
	if err := store.Save(infWing); err == nil {
		t.Fatal("expected Save to reject +Inf wing chord")
	}

	nanCSE := &Template{
		SchemaVersion: TemplateSchemaVersion,
		ID:            "nan-cse",
		Name:          "Bad CSE",
		Kind:          TemplateKindCSEProfile,
		CSEProfile: &CSEProfileTemplate{
			Shape:               "ellipse",
			Width:               1.0,
			Height:              1.0,
			NormalizedContourYZ: [][2]float64{{0, math.Inf(-1)}},
		},
	}
	if err := store.Save(nanCSE); err == nil {
		t.Fatal("expected Save to reject -Inf CSE contour vertex")
	}

	// 3. Corrupt JSON resilience: valid template still lists when corrupt file exists alongside it.
	valid := &Template{
		SchemaVersion: TemplateSchemaVersion,
		ID:            "valid-cse",
		Name:          "Valid Oval",
		Kind:          TemplateKindCSEProfile,
		CSEProfile:    &CSEProfileTemplate{Shape: "ellipse", Width: 1.2, Height: 1.0},
	}
	if err := store.Save(valid); err != nil {
		t.Fatalf("Save(valid): %v", err)
	}
	if err := os.WriteFile(filepath.Join(dir, "corrupt.json"), []byte("{not valid json"), 0o600); err != nil {
		t.Fatalf("write corrupt.json: %v", err)
	}
	if _, err := store.Load("corrupt"); err == nil {
		t.Fatal("expected Load(corrupt) to fail")
	}
	items, err := store.List()
	if err != nil {
		t.Fatalf("List() with corrupt sibling failed: %v", err)
	}
	if len(items) != 1 || items[0].ID != "valid-cse" {
		t.Fatalf("expected only valid-cse in List(), got %+v", items)
	}
}

func TestTemplateStoreConcurrentRace(t *testing.T) {
	store, err := NewTemplateStore(t.TempDir())
	if err != nil {
		t.Fatalf("NewTemplateStore: %v", err)
	}

	const workers = 8
	var wg sync.WaitGroup
	wg.Add(workers)
	for g := 0; g < workers; g++ {
		workerID := g
		go func() {
			defer wg.Done()
			for i := 0; i < 6; i++ {
				id := fmt.Sprintf("worker-%d-item-%d", workerID, i)
				tpl := &Template{
					SchemaVersion: TemplateSchemaVersion,
					ID:            id,
					Name:          fmt.Sprintf("Profile %d-%d", workerID, i),
					Kind:          TemplateKindCSEProfile,
					Category:      "CSE Profiles",
					CSEProfile:    &CSEProfileTemplate{Shape: "ellipse", Width: 1.0, Height: 0.8},
				}
				if err := store.Save(tpl); err != nil {
					t.Errorf("Save(%s): %v", id, err)
					return
				}
				if _, err := store.Load(id); err != nil {
					t.Errorf("Load(%s): %v", id, err)
					return
				}
				if _, err := store.Search("Profile", TemplateKindCSEProfile, ""); err != nil {
					t.Errorf("Search: %v", err)
					return
				}
			}
		}()
	}
	wg.Wait()

	all, err := store.List()
	if err != nil {
		t.Fatalf("List after concurrent writes: %v", err)
	}
	if len(all) != workers*6 {
		t.Fatalf("expected %d templates, got %d", workers*6, len(all))
	}
}
