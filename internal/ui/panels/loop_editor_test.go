package panels

import (
	"image"
	"math"
	"testing"

	"gioui.org/f32"
	"gioui.org/io/input"
	"gioui.org/io/pointer"
	"gioui.org/layout"
	"gioui.org/op"

	"github.com/Ingeniumware/aperture/internal/ui/app"
	"github.com/Ingeniumware/gongjang-core/pkg/ui/theme"
)

func TestLoopEditorVertexDragCoalescedPreviewAndSingleCommit(t *testing.T) {
	ctrl, err := app.NewController(nil)
	if err != nil {
		t.Fatalf("NewController failed: %v", err)
	}
	defer ctrl.CancelBackgroundRefresh()

	ctrl.SetLoopEditorOpen(true)
	ctrl.ActiveStation = 2
	p := NewLoopEditorPanel(ctrl)
	th := theme.New()

	var router input.Router
	var ops op.Ops
	frame := func() {
		ops.Reset()
		gtx := layout.Context{
			Ops:         &ops,
			Source:      router.Source(),
			Constraints: layout.Exact(image.Pt(330, 720)),
		}
		p.Layout(gtx, th)
		router.Frame(gtx.Ops)
	}

	// Prime layout so canvas tag is registered in router.
	frame()

	baseRev := ctrl.Store.Snapshot().Revision
	fIdx := ctrl.ActiveFuselageIndex(ctrl.Store.Snapshot())
	sIdx := ctrl.ActiveStation
	origWidth := ctrl.Store.Snapshot().Geometry.Fuselages[fIdx].Sections[sIdx].Width

	// Compute the exact screen position of vertex 0 on the 290dp canvas inside the 330x720 panel.
	// Header (32) + UtilityBar (38) + Canvas top inset (8) = 78px; Canvas left inset = 8px, width = 314px, height = 290px.
	fus := ctrl.Store.Snapshot().Geometry.Fuselages[fIdx]
	sec := fus.Sections[sIdx]
	open, startDeg, endDeg := fus.EffectiveOpenArc(sec)
	pts := loopEditorContourPoints(sec, open, startDeg, endDeg)
	maxHalf := math.Max(math.Max(sec.Width, sec.Height)*0.5, 0.08) * 1.46
	pxPerM := 290.0 * 0.38 / maxHalf
	cx := float32(8) + float32(314)*0.5
	cy := float32(78) + float32(290)*0.48
	v0 := f32.Pt(cx+float32(pts[0][0]*pxPerM), cy-float32(pts[0][1]*pxPerM))

	// Press on vertex 0 and send 6 queued Drag events in a single frame.
	router.Queue(pointer.Event{
		Kind:      pointer.Press,
		Source:    pointer.Mouse,
		Position:  v0,
		Buttons:   pointer.ButtonPrimary,
		PointerID: 1,
	})
	frame()

	if p.dragVert != 0 {
		t.Fatalf("expected Press to capture vertex 0, got dragVert=%d", p.dragVert)
	}

	sceneVerBefore := ctrl.SceneVersion()
	for i := 1; i <= 6; i++ {
		router.Queue(pointer.Event{
			Kind:      pointer.Move,
			Source:    pointer.Mouse,
			Position:  f32.Pt(v0.X+float32(i*6), v0.Y),
			Buttons:   pointer.ButtonPrimary,
			PointerID: 1,
		})
	}
	frame()

	// All 6 drag events in the frame must coalesce into at most 1 scene rebuild and 0 Store commits.
	if got := ctrl.SceneVersion() - sceneVerBefore; got != 1 {
		t.Fatalf("expected 6 queued drag events to coalesce into 1 SceneVersion bump, got %d", got)
	}
	if ctrl.Store.Snapshot().Revision != baseRev {
		t.Fatalf("expected 0 Store.Commit calls during drag, but Revision changed from %s to %s", baseRev, ctrl.Store.Snapshot().Revision)
	}
	if !p.dragHasPreview || !p.dragDirty {
		t.Fatalf("expected active drag preview state (hasPreview=%v dirty=%v)", p.dragHasPreview, p.dragDirty)
	}

	// Release must commit exactly ONE undoable command.
	router.Queue(pointer.Event{
		Kind:      pointer.Release,
		Source:    pointer.Mouse,
		Position:  f32.Pt(v0.X+36, v0.Y),
		PointerID: 1,
	})
	frame()

	if ctrl.Store.Snapshot().Revision == baseRev {
		t.Fatalf("expected 1 Store.Commit on pointer.Release")
	}
	afterWidth := ctrl.Store.Snapshot().Geometry.Fuselages[fIdx].Sections[sIdx].Width
	if math.Abs(afterWidth-origWidth) < 0.05 {
		t.Fatalf("expected committed fuselage station width to change from %.3f, got %.3f", origWidth, afterWidth)
	}

	// Single Undo must revert the entire drag back to baseRev.
	if err := ctrl.Undo(); err != nil {
		t.Fatalf("Undo failed: %v", err)
	}
	if ctrl.Store.Snapshot().Revision != baseRev {
		t.Fatalf("expected single Undo to restore baseRev %s, got %s", baseRev, ctrl.Store.Snapshot().Revision)
	}

	// Now test pointer.Cancel: drag then cancel must leave Store completely untouched.
	router.Queue(pointer.Event{
		Kind:      pointer.Press,
		Source:    pointer.Mouse,
		Position:  v0,
		Buttons:   pointer.ButtonPrimary,
		PointerID: 2,
	})
	frame()
	router.Queue(pointer.Event{
		Kind:      pointer.Move,
		Source:    pointer.Mouse,
		Position:  f32.Pt(v0.X+30, v0.Y),
		Buttons:   pointer.ButtonPrimary,
		PointerID: 2,
	})
	frame()
	router.Queue(pointer.Event{
		Kind:      pointer.Cancel,
		Source:    pointer.Mouse,
		Position:  f32.Pt(v0.X+30, v0.Y),
		PointerID: 2,
	})
	frame()

	if ctrl.Store.Snapshot().Revision != baseRev {
		t.Fatalf("expected pointer.Cancel to leave Store at baseRev %s, got %s", baseRev, ctrl.Store.Snapshot().Revision)
	}
	if p.dragVert != -1 || p.dragHasPreview {
		t.Fatalf("expected pointer.Cancel to reset drag state (dragVert=%d hasPreview=%v)", p.dragVert, p.dragHasPreview)
	}
}
