package stkui

import (
	"math"
	"strings"
	"sync"
	"testing"

	"github.com/NullPunktsystems/santokki/stk"

	"github.com/NullPunktsystems/Aperture/pkg/geom/component"
	"github.com/NullPunktsystems/Aperture/pkg/model"
	"github.com/NullPunktsystems/Gongjang-core/pkg/units"
)

func TestWave21InspectorMultiWingSelectionAndUndo(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	defer sh.cleanupInspectorAndTreeState()

	snap0 := ctrl.Store.Snapshot()
	if len(snap0.Geometry.Wings) < 2 {
		sh.actions["tree_add_wing"](stk.Event{Action: "tree_add_wing"})
		snap0 = ctrl.Store.Snapshot()
	}
	if len(snap0.Geometry.Wings) < 2 {
		t.Fatalf("expected >= 2 wings, got %d", len(snap0.Geometry.Wings))
	}
	origW0Span := snap0.Geometry.Wings[0].Sections[len(snap0.Geometry.Wings[0].Sections)-1].SpanY
	origW0Root := snap0.Geometry.Wings[0].Sections[0].Chord
	origW1Span := snap0.Geometry.Wings[1].Sections[len(snap0.Geometry.Wings[1].Sections)-1].SpanY
	origW1Root := snap0.Geometry.Wings[1].Sections[0].Chord

	// Select Wings[1] via Feature Tree.
	sh.syncInspectorAndTreeState()
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:1"})

	// Edit Wings[1] span (sub-meter UAV scale 0.40 m -> no 1.0 m clamp!), root chord, tip chord, twist, incidence.
	sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Value: float32(4.0)})       // 0.40 m
	sh.actions["prop_set_root_chord"](stk.Event{Action: "prop_set_root_chord", Value: float32(1.2)}) // 0.12 m
	sh.actions["prop_set_tip_chord"](stk.Event{Action: "prop_set_tip_chord", Value: float32(0.8)})   // 0.08 m
	sh.actions["prop_set_twist"](stk.Event{Action: "prop_set_twist", Value: float32(-3.0)})
	sh.actions["prop_set_incidence"](stk.Event{Action: "prop_set_incidence", Value: float32(2.5)})
	sh.actions["wing_add_control_surface"](stk.Event{Action: "wing_add_control_surface", Value: "elevator"})

	snap1 := ctrl.Store.Snapshot()
	w0 := snap1.Geometry.Wings[0]
	w1 := snap1.Geometry.Wings[1]
	if math.Abs(w0.Sections[len(w0.Sections)-1].SpanY-origW0Span) > 1e-6 {
		t.Fatalf("Wings[0] span mutated unexpectedly: got %.4f want %.4f", w0.Sections[len(w0.Sections)-1].SpanY, origW0Span)
	}
	if math.Abs(w0.Sections[0].Chord-origW0Root) > 1e-6 {
		t.Fatalf("Wings[0] root chord mutated unexpectedly: got %.4f want %.4f", w0.Sections[0].Chord, origW0Root)
	}
	wantHalf := 0.40
	if w1.Symmetric {
		wantHalf = 0.20
	}
	gotW1Half := math.Abs(w1.Sections[len(w1.Sections)-1].SpanY)
	if math.Abs(gotW1Half-wantHalf) > 1e-4 {
		t.Fatalf("Wings[1] half-span = %.4f, want %.4f (sub-meter clamp bug?)", gotW1Half, wantHalf)
	}
	if math.Abs(w1.Sections[0].Chord-0.12) > 1e-4 {
		t.Fatalf("Wings[1] root chord = %.4f, want 0.12", w1.Sections[0].Chord)
	}
	if math.Abs(w1.Sections[len(w1.Sections)-1].Chord-0.08) > 1e-4 {
		t.Fatalf("Wings[1] tip chord = %.4f, want 0.08", w1.Sections[len(w1.Sections)-1].Chord)
	}
	if math.Abs(w1.Incidence*180.0/math.Pi-2.5) > 1e-3 {
		t.Fatalf("Wings[1] incidence = %.2f deg, want 2.5", w1.Incidence*180.0/math.Pi)
	}
	foundElev := false
	for _, cs := range snap1.Geometry.Controls {
		if cs.ParentID == w1.ID && cs.Type == "elevator" {
			foundElev = true
			break
		}
	}
	if !foundElev {
		t.Fatalf("expected elevator control surface attached to Wings[1] (%s)", w1.ID)
	}

	// Undo all 6 edits and confirm Wings[1] reverts cleanly.
	for i := 0; i < 6; i++ {
		if err := ctrl.UndoAny(); err != nil {
			t.Fatalf("UndoAny step %d failed: %v", i, err)
		}
	}
	snapUndo := ctrl.Store.Snapshot()
	if math.Abs(snapUndo.Geometry.Wings[1].Sections[len(snapUndo.Geometry.Wings[1].Sections)-1].SpanY-origW1Span) > 1e-4 {
		t.Fatalf("Wings[1] span after undo = %.4f, want %.4f", snapUndo.Geometry.Wings[1].Sections[len(snapUndo.Geometry.Wings[1].Sections)-1].SpanY, origW1Span)
	}
	if math.Abs(snapUndo.Geometry.Wings[1].Sections[0].Chord-origW1Root) > 1e-4 {
		t.Fatalf("Wings[1] root chord after undo = %.4f, want %.4f", snapUndo.Geometry.Wings[1].Sections[0].Chord, origW1Root)
	}
}

func TestWave21InspectorMultiPartFuselagePropellerHardwareMassItem(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	defer sh.cleanupInspectorAndTreeState()

	// 1. Fuselage[0]: length + front/rear end caps + cap length.
	sh.syncInspectorAndTreeState()
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "fus:0"})
	st := sh.Project().State()
	if isFus, _ := st["isSelFuselage"].(bool); !isFus {
		t.Fatalf("expected isSelFuselage=true when fus:0 selected")
	}
	sh.actions["fus_set_length"](stk.Event{Action: "fus_set_length", Value: float32(1.25)})
	sh.actions["fus_set_front_cap"](stk.Event{Action: "fus_set_front_cap", Value: model.FuselageCapOgive})
	sh.actions["fus_set_front_cap_len"](stk.Event{Action: "fus_set_front_cap_len", Value: float32(0.18)})
	sh.actions["fus_set_rear_cap"](stk.Event{Action: "fus_set_rear_cap", Value: model.FuselageCapPoint})
	sh.actions["fus_set_rear_cap_len"](stk.Event{Action: "fus_set_rear_cap_len", Value: float32(0.12)})

	f0 := ctrl.Store.Snapshot().Geometry.Fuselages[0]
	if math.Abs(fuselageLengthM(f0)-1.25) > 1e-3 {
		t.Fatalf("fuselage length = %.4f, want 1.25", fuselageLengthM(f0))
	}
	if f0.FrontCapType != model.FuselageCapOgive || math.Abs(f0.FrontCapLenM-0.18) > 1e-3 {
		t.Fatalf("front cap = %q len=%.3f, want ogive 0.18", f0.FrontCapType, f0.FrontCapLenM)
	}
	if f0.RearCapType != model.FuselageCapPoint || math.Abs(f0.RearCapLenM-0.12) > 1e-3 {
		t.Fatalf("rear cap = %q len=%.3f, want point 0.12", f0.RearCapType, f0.RearCapLenM)
	}

	// 2. Propeller[0]: micro-UAV 0.01 m diameter, 0.005 m pitch, 3 blades, pusher, electric propulsion.
	sh.actions["tree_add_propeller"](stk.Event{Action: "tree_add_propeller"})
	snap := ctrl.Store.Snapshot()
	nacIdx := len(snap.Geometry.Nacelles) - 1
	if nacIdx < 0 {
		t.Fatal("expected propeller nacelle after tree_add_propeller")
	}
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "nac:0"})
	if isProp, _ := sh.Project().State()["isSelPropeller"].(bool); !isProp && nacIdx == 0 {
		t.Fatalf("expected isSelPropeller=true for propeller nacelle")
	}
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "nac:" + string(rune('0'+nacIdx))})
	sh.actions["nac_set_diameter"](stk.Event{Action: "nac_set_diameter", Value: float32(0.01)})
	sh.actions["nac_set_pitch"](stk.Event{Action: "nac_set_pitch", Value: float32(0.005)})
	sh.actions["nac_set_blades"](stk.Event{Action: "nac_set_blades", Value: float32(3)})
	sh.actions["nac_set_config"](stk.Event{Action: "nac_set_config", Value: component.PropConfigPusher})
	sh.actions["nac_set_propulsion_type"](stk.Event{Action: "nac_set_propulsion_type", Value: "electric"})

	nac := ctrl.Store.Snapshot().Geometry.Nacelles[nacIdx]
	if nac.InletType != component.PropConfigPusher {
		t.Fatalf("prop config = %q, want %q", nac.InletType, component.PropConfigPusher)
	}
	if !strings.Contains(nac.NozzleType, "b=3") {
		t.Fatalf("expected 3-blade encoded nozzle params, got %q", nac.NozzleType)
	}
	if gotType := ctrl.Store.Snapshot().Propulsion[0].Type; gotType != "electric" {
		t.Fatalf("propulsion type = %q, want electric", gotType)
	}

	// 3. Hardware[0]: mass + position edits.
	hwItem, err := ctrl.AddHardwareFromCatalog("payload_pod_standard")
	if err != nil || hwItem == nil {
		t.Fatalf("AddHardwareFromCatalog: %v", err)
	}
	sh.syncInspectorAndTreeState()
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "hw:" + hwItem.ID})
	if isHW, _ := sh.Project().State()["isSelHardware"].(bool); !isHW {
		t.Fatalf("expected isSelHardware=true when hw selected")
	}
	sh.actions["mass_set_kg"](stk.Event{Action: "mass_set_kg", Value: float32(2.75)})
	sh.actions["mass_set_pos_x"](stk.Event{Action: "mass_set_pos_x", Value: float32(0.65)})
	hwSnap := ctrl.ActiveHardwareSnapshot()
	gotHW := hwSnap.Find(hwItem.ID)
	if gotHW == nil || math.Abs(gotHW.DryMassKg-2.75) > 1e-4 || math.Abs(gotHW.PositionCAD.X-0.65) > 1e-4 {
		t.Fatalf("hardware after edit = %+v, want DryMassKg=2.75 PosX=0.65", gotHW)
	}

	// 4. Discrete MassItem[0]: add, select, edit mass + X/Y/Z.
	sh.actions["tree_add_mass_item"](stk.Event{Action: "tree_add_mass_item"})
	if isMI, _ := sh.Project().State()["isSelMassItem"].(bool); !isMI {
		t.Fatalf("expected isSelMassItem=true after tree_add_mass_item")
	}
	sh.actions["mass_set_kg"](stk.Event{Action: "mass_set_kg", Value: float32(0.42)})
	sh.actions["mass_set_pos_x"](stk.Event{Action: "mass_set_pos_x", Value: float32(0.15)})
	sh.actions["mass_set_pos_y"](stk.Event{Action: "mass_set_pos_y", Value: float32(-0.05)})
	sh.actions["mass_set_pos_z"](stk.Event{Action: "mass_set_pos_z", Value: float32(0.02)})

	mis := ctrl.Store.Snapshot().MassItems
	lastMI := mis[len(mis)-1]
	if math.Abs(lastMI.MassKg-0.42) > 1e-4 || math.Abs(lastMI.CGCAD.X-0.15) > 1e-4 ||
		math.Abs(lastMI.CGCAD.Y-(-0.05)) > 1e-4 || math.Abs(lastMI.CGCAD.Z-0.02) > 1e-4 {
		t.Fatalf("MassItem after edit = %+v, want 0.42kg at (0.15,-0.05,0.02)", lastMI)
	}
}

func TestWave21InspectorImperialUnitRoundTripNoDrift(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	defer sh.cleanupInspectorAndTreeState()

	// Switch to Imperial units.
	sh.unitSys = units.SystemImperial
	sh.syncInspectorAndTreeState()

	// Display label must use ft, not m.
	spanLbl, _ := sh.Project().State()["wingSpanM"].(string)
	if !strings.HasSuffix(spanLbl, " ft") {
		t.Fatalf("expected Imperial wingSpanM label in ft, got %q", spanLbl)
	}

	// Type 10.0 (feet in Imperial mode) for span via prop_commit_numeric -> must store 3.048 m (zero 3.28x drift).
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:0"})
	sh.actions["prop_commit_numeric"](stk.Event{Action: "prop_commit_numeric", Value: "span=10.0"})

	w0 := ctrl.Store.Snapshot().Geometry.Wings[0]
	gotSpanM := math.Abs(w0.Sections[len(w0.Sections)-1].SpanY)
	if w0.Symmetric {
		gotSpanM *= 2.0
	}
	wantSpanM := units.FeetToMeters(10.0)
	if math.Abs(gotSpanM-wantSpanM) > 1e-4 {
		t.Fatalf("Imperial span=10.0 stored %.5f m, want %.5f m (3.28x drift!)", gotSpanM, wantSpanM)
	}
	// Verify displayed label rounds back to 10.00 ft.
	gotLbl, _ := sh.Project().State()["wingSpanM"].(string)
	if gotLbl != "10.00 ft" {
		t.Fatalf("Imperial round-trip display label = %q, want %q", gotLbl, "10.00 ft")
	}

	// Type mass=2.20462 (lb in Imperial mode) on a MassItem -> must store 1.000 kg.
	sh.actions["tree_add_mass_item"](stk.Event{Action: "tree_add_mass_item"})
	sh.actions["prop_commit_numeric"](stk.Event{Action: "prop_commit_numeric", Value: "mass_kg=2.2046226"})
	mis := ctrl.Store.Snapshot().MassItems
	gotKg := mis[len(mis)-1].MassKg
	if math.Abs(gotKg-1.0) > 1e-3 {
		t.Fatalf("Imperial mass_kg=2.2046226 stored %.5f kg, want 1.000 kg", gotKg)
	}
	massLbl, _ := sh.Project().State()["massItemKgLabel"].(string)
	if !strings.HasSuffix(massLbl, " lb") {
		t.Fatalf("expected Imperial mass label in lb, got %q", massLbl)
	}
}

func TestWave21FeatureTreeActionsAndTextFocusDeleteGuard(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	defer sh.cleanupInspectorAndTreeState()

	sh.syncInspectorAndTreeState()
	// Select fus:0 then Shift+Click wing:0 -> multi-select.
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "fus:0"})
	sh.vp.setShiftHeld(true)
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:0"})
	sh.vp.setShiftHeld(false)
	if !ctrl.HasMultiSelection() || ctrl.SelectionCount() < 2 {
		t.Fatalf("expected Shift+Click multi-select >=2 parts, got %d", ctrl.SelectionCount())
	}

	// Single-select wing:0 -> Visibility (V) & Suppress (S) through WithUndo.
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:0"})
	sh.actions["tree_toggle_vis"](stk.Event{Action: "tree_toggle_vis"})
	if !ctrl.IsFeatureHidden("wing:0") {
		t.Fatal("expected wing:0 to be hidden after tree_toggle_vis")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(vis) failed: %v", err)
	}
	if ctrl.IsFeatureHidden("wing:0") {
		t.Fatal("expected UndoAny to restore wing:0 visibility")
	}

	sh.actions["tree_toggle_suppress"](stk.Event{Action: "tree_toggle_suppress"})
	if !ctrl.IsFeatureSuppressed("wing:0") {
		t.Fatal("expected wing:0 to be suppressed after tree_toggle_suppress")
	}
	if err := ctrl.UndoAny(); err != nil {
		t.Fatalf("UndoAny(suppress) failed: %v", err)
	}
	if ctrl.IsFeatureSuppressed("wing:0") {
		t.Fatal("expected UndoAny to restore wing:0 suppression")
	}

	// Lock blocks rename & delete; unlock allows rename.
	sh.actions["tree_toggle_lock"](stk.Event{Action: "tree_toggle_lock"})
	if !ctrl.IsFeatureLocked("wing:0") {
		t.Fatal("expected wing:0 to be locked")
	}
	origName := ctrl.Store.Snapshot().Geometry.Wings[0].Name
	sh.actions["tree_rename_start"](stk.Event{Action: "tree_rename_start"})
	if !sh.isInspectorOrTreeTextFocused() {
		t.Fatal("expected isInspectorOrTreeTextFocused()==true during tree rename")
	}
	// Delete MUST be suppressed while rename text input is focused!
	beforeWings := len(ctrl.Store.Snapshot().Geometry.Wings)
	sh.actions["tree_delete_selected"](stk.Event{Action: "tree_delete_selected"})
	if len(ctrl.Store.Snapshot().Geometry.Wings) != beforeWings {
		t.Fatal("tree_delete_selected deleted wing while rename text field was focused!")
	}
	sh.actions["tree_rename_commit"](stk.Event{Action: "tree_rename_commit", Value: "Blocked Rename"})
	if sh.isInspectorOrTreeTextFocused() {
		t.Fatal("expected isInspectorOrTreeTextFocused()==false after rename commit")
	}
	if ctrl.Store.Snapshot().Geometry.Wings[0].Name != origName {
		t.Fatalf("locked wing was renamed to %q", ctrl.Store.Snapshot().Geometry.Wings[0].Name)
	}

	// Unlock and rename cleanly.
	sh.actions["tree_toggle_lock"](stk.Event{Action: "tree_toggle_lock"})
	sh.actions["tree_rename_start"](stk.Event{Action: "tree_rename_start"})
	sh.actions["tree_rename_draft"](stk.Event{Action: "tree_rename_draft", Value: "Primary UAV Wing"})
	sh.actions["tree_rename_commit"](stk.Event{Action: "tree_rename_commit"})
	if got := ctrl.Store.Snapshot().Geometry.Wings[0].Name; got != "Primary UAV Wing" {
		t.Fatalf("renamed wing = %q, want %q", got, "Primary UAV Wing")
	}

	// Add an extra wing, verify numeric focus blocks delete, then cancel focus and delete it.
	sh.actions["tree_add_wing"](stk.Event{Action: "tree_add_wing"})
	wingsAfterAdd := len(ctrl.Store.Snapshot().Geometry.Wings)
	sh.actions["edit_span"](stk.Event{Action: "edit_span"})
	if !sh.isInspectorOrTreeTextFocused() {
		t.Fatal("expected isInspectorOrTreeTextFocused()==true during numeric input")
	}
	sh.actions["tree_delete_selected"](stk.Event{Action: "tree_delete_selected"})
	if len(ctrl.Store.Snapshot().Geometry.Wings) != wingsAfterAdd {
		t.Fatal("tree_delete_selected deleted wing while numeric input was focused!")
	}
	sh.actions["prop_numeric_cancel"](stk.Event{Action: "prop_numeric_cancel"})
	sh.actions["tree_delete_selected"](stk.Event{Action: "tree_delete_selected"})
	if len(ctrl.Store.Snapshot().Geometry.Wings) != wingsAfterAdd-1 {
		t.Fatalf("expected wing count %d after delete, got %d", wingsAfterAdd-1, len(ctrl.Store.Snapshot().Geometry.Wings))
	}
}

func TestWave21InspectorSidecarConcurrencyRaceFree(t *testing.T) {
	_, sh := newHeadlessTestShell(t)
	defer sh.cleanupInspectorAndTreeState()

	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 25; j++ {
				_ = sh.isInspectorOrTreeTextFocused()
			}
		}()
	}
	for j := 0; j < 25; j++ {
		sh.syncInspectorAndTreeState()
	}
	wg.Wait()
}

func TestWave21AdaptiveSliderBoundsAnchoredNoRunaway(t *testing.T) {
	ctrl, sh := newHeadlessTestShell(t)
	defer sh.cleanupInspectorAndTreeState()

	// 1. Consecutive adaptive wing span slider ticks (700..704) must stay linear with zero exponential runaway.
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "wing:0"})
	sh.syncState()
	ist := sh.inspectorState()
	ist.mu.Lock()
	anchoredSpan := ist.bounds.SpanM
	anchoredPosX := ist.bounds.PosX
	ist.mu.Unlock()

	var spans []float64
	for norm := 700; norm <= 704; norm++ {
		sh.actions["prop_set_span"](stk.Event{Action: "prop_set_span", Bind: "propSpanNorm", Value: float32(norm)})
		sh.syncState()
		w0 := ctrl.Store.Snapshot().Geometry.Wings[0]
		s := math.Abs(w0.Sections[len(w0.Sections)-1].SpanY)
		if w0.Symmetric {
			s *= 2
		}
		spans = append(spans, s)
	}
	wantLastSpan := valueFromNorm(704, anchoredSpan)
	if math.Abs(spans[len(spans)-1]-wantLastSpan) > 1e-3 {
		t.Fatalf("span slider runaway: got %.4f m after ticks 700..704, want %.4f m (anchored %+v)", spans[len(spans)-1], wantLastSpan, anchoredSpan)
	}

	// 2. Consecutive adaptive Pos X slider ticks (700..702) must not re-center bounds each tick.
	for norm := 700; norm <= 702; norm++ {
		sh.actions["prop_set_pos_x"](stk.Event{Action: "prop_set_pos_x", Bind: "propPosXNorm", Value: float32(norm)})
		sh.syncState()
	}
	gotPosX := ctrl.Store.Snapshot().Geometry.Wings[0].OriginCAD.X
	wantPosX := valueFromNorm(702, anchoredPosX)
	if math.Abs(gotPosX-wantPosX) > 1e-3 {
		t.Fatalf("pos X slider runaway: got %.4f m after ticks 700..702, want %.4f m (anchored %+v)", gotPosX, wantPosX, anchoredPosX)
	}

	// 3. Consecutive CSE width slider ticks (700..704) must stay bounded to anchored maxDim.
	sh.actions["tree_select_part"](stk.Event{Action: "tree_select_part", Value: "fus:0"})
	sh.actions["cse_open"](stk.Event{Action: "cse_open"})
	sh.syncState()
	cst := sh.cseState()
	cst.mu.Lock()
	anchoredMaxDim := cst.maxDim
	cst.mu.Unlock()

	for norm := 700; norm <= 704; norm++ {
		sh.actions["cse_slider_width"](stk.Event{Action: "cse_slider_width", Value: float32(norm)})
		sh.syncState()
	}
	_, sIdx, fus := sh.activeCSEFuselageAndStation()
	gotW := fus.Sections[sIdx].Width
	wantW := 0.01 + 0.704*(anchoredMaxDim-0.01)
	if math.Abs(gotW-wantW) > 1e-2 {
		t.Fatalf("CSE width slider runaway: got %.4f m after ticks 700..704, want ~%.4f m (anchored maxDim=%.4f)", gotW, wantW, anchoredMaxDim)
	}
}
