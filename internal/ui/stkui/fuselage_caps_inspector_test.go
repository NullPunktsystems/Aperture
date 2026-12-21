package stkui

import (
	"math"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	uiapp "github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Aperture/pkg/model"
)

func fuselageSceneXSpan(t *testing.T, ctrl *uiapp.Controller) (minX, maxX float64, triCount int) {
	t.Helper()
	sc := ctrl.Scene()
	if sc == nil || sc.Primary == nil || sc.Primary.BBox.IsEmpty() {
		t.Fatalf("expected non-empty 3D primary scene mesh")
	}
	return sc.Primary.BBox.Min.X, sc.Primary.BBox.Max.X, len(sc.Primary.Indices) / 3
}

func TestFuselageInspectorCapTypeDefaultLenAndSingleUndo(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	defer sh.cleanupInspectorAndTreeState()

	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "fus:0"})

	st := sh.Project().State()
	if showF, _ := st["showFrontCapLen"].(bool); showF {
		t.Fatalf("expected showFrontCapLen=false for Open front cap")
	}
	if showR, _ := st["showRearCapLen"].(bool); showR {
		t.Fatalf("expected showRearCapLen=false for Open rear cap")
	}

	origFus := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	wantFrontDefault := 0.5 * model.FuselageSectionMaxRadius(origFus.Sections[0])
	wantRearDefault := 0.5 * model.FuselageSectionMaxRadius(origFus.Sections[len(origFus.Sections)-1])
	minX0, maxX0, tris0 := fuselageSceneXSpan(t, ctrl)
	depth0 := ctrl.UndoDepth()

	// Switch Front Cap from Open -> Round (index 3): initializes 0.5 * sectionMaxRadius and updates 3D mesh.
	sh.actions["fus_set_front_cap"](stk.Event{Action: "fus_set_front_cap", Index: 3})
	f1 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if f1.FrontCapType != model.FuselageCapRound || f1.OpenNose {
		t.Fatalf("front cap = %q (OpenNose=%v), want round (OpenNose=false)", f1.FrontCapType, f1.OpenNose)
	}
	if math.Abs(f1.FrontCapLenM-wantFrontDefault) > 1e-6 {
		t.Fatalf("front default cap len = %.4f, want 0.5*sectionMaxRadius = %.4f", f1.FrontCapLenM, wantFrontDefault)
	}
	if showF, _ := sh.Project().State()["showFrontCapLen"].(bool); !showF {
		t.Fatalf("expected showFrontCapLen=true for Round front cap")
	}
	minX1, _, tris1 := fuselageSceneXSpan(t, ctrl)
	if minX1 >= minX0-0.05 || tris1 <= tris0 {
		t.Fatalf("expected front Round cap to extend nose -X and add triangles: minX %.3f->%.3f, tris %d->%d", minX0, minX1, tris0, tris1)
	}
	if ctrl.UndoDepth() != depth0+1 {
		t.Fatalf("expected single undo step for cap type + default len, got depth %d want %d", ctrl.UndoDepth(), depth0+1)
	}

	// 1-step UndoAny reverts cap type, OpenNose, and default cap length together.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny front cap: %v", err)
	}
	sh.syncInspectorAndTreeState()
	fUndo := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if fUndo.FrontCapType != origFus.FrontCapType || fUndo.FrontCapLenM != origFus.FrontCapLenM || fUndo.OpenNose != origFus.OpenNose {
		t.Fatalf("front cap after 1-step Undo = (%q, %.4f, open=%v), want (%q, %.4f, open=%v)",
			fUndo.FrontCapType, fUndo.FrontCapLenM, fUndo.OpenNose, origFus.FrontCapType, origFus.FrontCapLenM, origFus.OpenNose)
	}
	if showF, _ := sh.Project().State()["showFrontCapLen"].(bool); showF {
		t.Fatalf("expected showFrontCapLen=false after undoing Round cap")
	}

	// Switch Rear Cap Open -> Point (index 2) -> Ogive (index 4) -> Flat (index 1).
	depthRear := ctrl.UndoDepth()
	sh.actions["fus_set_rear_cap"](stk.Event{Action: "fus_set_rear_cap", Index: 2})
	fRear := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if fRear.RearCapType != model.FuselageCapPoint || math.Abs(fRear.RearCapLenM-wantRearDefault) > 1e-6 {
		t.Fatalf("rear Point cap = (%q, %.4f), want (point, %.4f)", fRear.RearCapType, fRear.RearCapLenM, wantRearDefault)
	}
	if showR, _ := sh.Project().State()["showRearCapLen"].(bool); !showR {
		t.Fatalf("expected showRearCapLen=true for Point rear cap")
	}
	_, maxX1, _ := fuselageSceneXSpan(t, ctrl)
	if maxX1 <= maxX0+0.05 {
		t.Fatalf("expected rear Point cap to extend tail +X: %.3f -> %.3f", maxX0, maxX1)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny rear Point cap: %v", err)
	}
	if ctrl.UndoDepth() != depthRear {
		t.Fatalf("expected UndoDepth=%d after rear undo, got %d", depthRear, ctrl.UndoDepth())
	}

	sh.actions["fus_set_rear_cap"](stk.Event{Action: "fus_set_rear_cap", Index: 4})
	if fOgive := ctrl.Store.Snapshot().Geometry.Fuselages[0]; fOgive.RearCapType != model.FuselageCapOgive || math.Abs(fOgive.RearCapLenM-wantRearDefault) > 1e-6 {
		t.Fatalf("rear Ogive cap = (%q, %.4f), want (ogive, %.4f)", fOgive.RearCapType, fOgive.RearCapLenM, wantRearDefault)
	}
	if showR, _ := sh.Project().State()["showRearCapLen"].(bool); !showR {
		t.Fatalf("expected showRearCapLen=true for Ogive rear cap")
	}

	// Flat hides slider.
	sh.actions["fus_set_rear_cap"](stk.Event{Action: "fus_set_rear_cap", Index: 1})
	if showR, _ := sh.Project().State()["showRearCapLen"].(bool); showR {
		t.Fatalf("expected showRearCapLen=false for Flat rear cap")
	}

	// Safe positive fallback for tiny/zero end-station radius.
	tinyFus := model.FuselageSpec{
		Sections: []model.FuselageSection{{StationX: 0, Width: 0, Height: 0}},
	}
	if got := defaultInspectorCapLenM(tinyFus, false); got <= 0 || math.IsNaN(got) {
		t.Fatalf("expected safe positive default cap len for tiny radius, got %.4f", got)
	}
}

func TestFuselageInspectorCapLengthDragCoalescedUndo(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	defer sh.cleanupInspectorAndTreeState()

	sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
	sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "fus:0"})

	// Enable Front Round cap and Rear Ogive cap.
	sh.actions["fus_set_front_cap"](stk.Event{Action: "fus_set_front_cap", Value: model.FuselageCapRound})
	sh.actions["fus_set_rear_cap"](stk.Event{Action: "fus_set_rear_cap", Value: model.FuselageCapOgive})

	origFrontLen := ctrl.Store.Snapshot().Geometry.Fuselages[0].FrontCapLenM
	minXBefore, _, _ := fuselageSceneXSpan(t, ctrl)
	depthBeforeFront := ctrl.UndoDepth()

	// Simulate rapid slider drag on Front Cap Length -> coalesces into 1 Undo step.
	for _, v := range []float32{0.38, 0.46, 0.54, 0.62, 0.72} {
		sh.actions["fus_set_front_cap_len"](stk.Event{Action: "fus_set_front_cap_len", Value: v})
	}
	fAfter := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if math.Abs(fAfter.FrontCapLenM-0.72) > 1e-4 {
		t.Fatalf("front cap len after drag = %.4f, want 0.72", fAfter.FrontCapLenM)
	}
	minXAfter, _, _ := fuselageSceneXSpan(t, ctrl)
	if minXAfter >= minXBefore-0.25 {
		t.Fatalf("expected front cap drag to extend nose -X: %.3f -> %.3f", minXBefore, minXAfter)
	}
	if ctrl.UndoDepth() != depthBeforeFront+1 {
		t.Fatalf("expected 5 rapid front cap drags to coalesce into 1 undo step: depth=%d want=%d", ctrl.UndoDepth(), depthBeforeFront+1)
	}

	// Single UndoAny reverts the entire drag.
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny coalesced front drag: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].FrontCapLenM; math.Abs(got-origFrontLen) > 1e-4 {
		t.Fatalf("front cap len after 1-step Undo = %.4f, want %.4f", got, origFrontLen)
	}
	if err := ctrl.RedoAny(); err != nil {
		t.Fatalf("RedoAny coalesced front drag: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].FrontCapLenM; math.Abs(got-0.72) > 1e-4 {
		t.Fatalf("front cap len after 1-step Redo = %.4f, want 0.72", got)
	}

	// Simulate rapid slider drag on Rear Cap Length -> separate coalesced Undo step.
	origRearLen := ctrl.Store.Snapshot().Geometry.Fuselages[0].RearCapLenM
	depthBeforeRear := ctrl.UndoDepth()
	for _, v := range []float32{0.36, 0.44, 0.55, 0.68} {
		sh.actions["fus_set_rear_cap_len"](stk.Event{Action: "fus_set_rear_cap_len", Value: v})
	}
	if ctrl.UndoDepth() != depthBeforeRear+1 {
		t.Fatalf("expected 4 rapid rear cap drags to coalesce into 1 undo step: depth=%d want=%d", ctrl.UndoDepth(), depthBeforeRear+1)
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny coalesced rear drag: %v", err)
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].RearCapLenM; math.Abs(got-origRearLen) > 1e-4 {
		t.Fatalf("rear cap len after 1-step Undo = %.4f, want %.4f", got, origRearLen)
	}
}

func TestFuselageInspectorCapsAndActionsLayoutInvariants(t *testing.T) {
	sizes := []struct {
		name string
		w, h int
	}{
		{"1280x720", 1280, 720},
		{"1920x1080", 1920, 1080},
		{"2522x1357", 2522, 1357},
	}

	cases := []struct {
		name       string
		frontCap   string
		rearCap    string
		wantFrontS bool
		wantRearS  bool
	}{
		{"CapsHidden_OpenFlat", model.FuselageCapOpen, model.FuselageCapFlat, false, false},
		{"CapsVisible_RoundPoint", model.FuselageCapRound, model.FuselageCapPoint, true, true},
		{"CapsVisible_OgiveOgive", model.FuselageCapOgive, model.FuselageCapOgive, true, true},
	}

	for _, tc := range cases {
		tc := tc
		t.Run(tc.name, func(t *testing.T) {
			ctrl, sh := newShapedLayoutTestShell(t)
			sh.actions["file_new_blank"](stk.Event{Action: "file_new_blank"})
			sh.actions["tree_add_fuselage"](stk.Event{Action: "tree_add_fuselage"})
			sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "fus:0"})
			sh.actions["fus_set_front_cap"](stk.Event{Action: "fus_set_front_cap", Value: tc.frontCap})
			sh.actions["fus_set_rear_cap"](stk.Event{Action: "fus_set_rear_cap", Value: tc.rearCap})
			ctrl.ShowLeftDock = true
			ctrl.ShowRightDock = true
			sh.syncState()

			st := sh.Project().State()
			if got, _ := st["showFrontCapLen"].(bool); got != tc.wantFrontS {
				t.Fatalf("showFrontCapLen = %v, want %v", got, tc.wantFrontS)
			}
			if got, _ := st["showRearCapLen"].(bool); got != tc.wantRearS {
				t.Fatalf("showRearCapLen = %v, want %v", got, tc.wantRearS)
			}

			for _, sz := range sizes {
				sz := sz
				t.Run(sz.name, func(t *testing.T) {
					snap := sh.App().StepFrameSnapshot(sz.w, sz.h, 1.0)
					if snap == nil || len(snap.Nodes) == 0 {
						t.Fatalf("StepFrameSnapshot(%d, %d) returned empty snapshot", sz.w, sz.h)
					}
					if vs := CheckLayoutInvariants(snap); len(vs) > 0 {
						t.Errorf("layout invariant violations (%d) at %s in %s:\n%s",
							len(vs), sz.name, tc.name, formatViolations(vs))
					}
					var foundShape, foundCSE bool
					for _, n := range snap.Nodes {
						if n.Tag == "button" && n.Text == "Edit Shape (3D)" {
							foundShape = true
						}
						if n.Tag == "button" && n.Text == "Edit Cross-Section (2D)" {
							foundCSE = true
						}
					}
					if !foundShape || !foundCSE {
						t.Errorf("expected Inspector fuselage action buttons in snapshot: Edit Shape (3D)=%v, Edit Cross-Section (2D)=%v", foundShape, foundCSE)
					}
				})
			}
		})
	}
}
