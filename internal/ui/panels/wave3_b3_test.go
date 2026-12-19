package panels

import (
	"image"
	"testing"
	"time"

	"github.com/NullPunktsystems/santokki/f32"
	"github.com/NullPunktsystems/santokki/io/input"
	"github.com/NullPunktsystems/santokki/io/key"
	"github.com/NullPunktsystems/santokki/io/pointer"
	"github.com/NullPunktsystems/santokki/layout"
	"github.com/NullPunktsystems/santokki/op"
	"github.com/NullPunktsystems/santokki/unit"

	"github.com/NullPunktsystems/Aperture/internal/ui/app"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/components"
	"github.com/NullPunktsystems/Gongjang-core/pkg/ui/theme"
)

func TestWave3B3_FeatureTreeBlankSceneRenameCommentContextMenu(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	if err := ctrl.LoadReferenceAircraft("blank"); err != nil {
		t.Fatalf("LoadReferenceAircraft(blank): %v", err)
	}

	ft := NewFeatureTreePanel(ctrl)
	th := theme.New()

	// #16: Blank scene Feature Tree must have 0 rows (no ghost fc_primary_01 PCB).
	if rows := ft.buildRows(ctrl.Store.Snapshot()); len(rows) != 0 {
		t.Fatalf("expected 0 feature rows on blank scene, got %d (%+v)", len(rows), rows)
	}

	ctrl.AddFuselagePrimitive()
	ctrl.AddNeutralWingPrimitive()
	ctrl.SetSelection(1, "", true)

	// #13 & #47: Check visible/hidden & lock state in built rows.
	rows := ft.buildRows(ctrl.Store.Snapshot())
	var fusRow featureRow
	found := false
	for _, r := range rows {
		if r.key == "fus:0" {
			fusRow = r
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected fus:0 row in feature tree")
	}
	if fusRow.hidden || fusRow.locked {
		t.Fatalf("expected fus:0 visible and unlocked initially")
	}

	// #9: Inline rename + TrackEditorFocus hotkey suppression.
	if !ft.BeginRenameSelected() {
		t.Fatalf("expected BeginRenameSelected to succeed")
	}
	if !ft.IsRenaming() {
		t.Fatalf("expected IsRenaming() == true")
	}
	var router input.Router
	var ops op.Ops
	frame := func(ts time.Time) {
		ops.Reset()
		components.ResetTextInputFocus()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Now:         ts,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(280, 500)),
		}
		ft.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}
	now := time.Now()
	frame(now)
	frame(now.Add(16 * time.Millisecond))
	if !components.AnyTextInputFocused() {
		t.Fatalf("expected TrackEditorFocus to report text input focused during inline rename")
	}
	ft.renameEd.SetText("Main Hull")
	if !ft.CommitRename() {
		t.Fatalf("expected CommitRename to succeed")
	}
	if ft.IsRenaming() {
		t.Fatalf("expected IsRenaming() == false after commit")
	}
	if got := ctrl.Store.Snapshot().Geometry.Fuselages[0].Name; got != "Main Hull" {
		t.Fatalf("fuselage name after rename = %q, want %q", got, "Main Hull")
	}

	// #12: Right-click context menu open/render/close.
	ft.OpenContextMenuFor("fus:0", image.Pt(40, 80))
	if !ft.IsContextMenuOpen() {
		t.Fatalf("expected IsContextMenuOpen() == true")
	}
	frame(now.Add(32 * time.Millisecond))
	ft.CloseContextMenu()
	if ft.IsContextMenuOpen() {
		t.Fatalf("expected IsContextMenuOpen() == false")
	}

	// #57: Interactive spatial comment input box + TrackEditorFocus + persistence.
	ft.OpenCommentInput("fus:0")
	if !ft.IsCommentInputOpen() {
		t.Fatalf("expected IsCommentInputOpen() == true")
	}
	frame(now.Add(48 * time.Millisecond))
	frame(now.Add(64 * time.Millisecond))
	if !components.AnyTextInputFocused() {
		t.Fatalf("expected TrackEditorFocus to report text input focused during spatial comment edit")
	}
	if !ft.SubmitCommentText(fusRow, "Reinforce nose frame") {
		t.Fatalf("expected SubmitCommentText to persist comment")
	}
	if ft.IsCommentInputOpen() {
		t.Fatalf("expected comment input to close after submit")
	}
	if comments := ctrl.SpatialCommentsSnapshot(); len(comments) == 0 || comments[len(comments)-1].Title != "Reinforce nose frame" {
		t.Fatalf("expected persisted comment, got %+v", comments)
	}
}

func TestWave3B3_HardwarePopoverStaysOpenOnInternalBackgroundClick(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	vp := NewViewportPanel(ctrl)
	th := theme.New()
	vp.SetHardwareMenuOpen(true)

	var router input.Router
	var ops op.Ops
	now := time.Now()
	render := func(ts time.Time) {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Now:         ts,
			Metric:      unit.Metric{PxPerDp: 1, PxPerSp: 1},
			Constraints: layout.Exact(image.Pt(1024, 720)),
		}
		vp.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	render(now)
	rect := vp.HardwareMenuRect()
	if rect.Empty() {
		t.Fatalf("expected non-empty HardwareMenuRect when popover is open")
	}

	// Click on internal background area of the popover (accounting for the 28dp viewport header bar).
	insidePt := f32.Pt(float32(rect.Min.X+16), float32(rect.Min.Y+48))
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: insidePt},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: insidePt},
	)
	render(now.Add(16 * time.Millisecond))
	if !vp.hwMenuOpen {
		t.Fatalf("expected + Hardware popover to stay open on internal background click (rect=%v, pt=%v)", rect, insidePt)
	}

	// Click outside the popover on the 3D canvas (below the 28dp header bar) -> should dismiss it.
	outsidePt := f32.Pt(20, 60)
	router.Queue(
		pointer.Event{Kind: pointer.Press, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: outsidePt},
		pointer.Event{Kind: pointer.Release, Source: pointer.Mouse, Buttons: pointer.ButtonPrimary, Position: outsidePt},
	)
	render(now.Add(32 * time.Millisecond))
	if vp.hwMenuOpen {
		t.Fatalf("expected + Hardware popover to dismiss on outside click")
	}

	// Re-open and verify Esc / DismissOpenPopups closes it cleanly.
	vp.SetHardwareMenuOpen(true)
	if !vp.DismissOpenPopups() || vp.hwMenuOpen {
		t.Fatalf("expected DismissOpenPopups to close + Hardware popover")
	}
	_ = key.NameEscape
}
